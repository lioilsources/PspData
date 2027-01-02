"""UC34 §7 — embeddings over all passages, recall table, fine-tuning T2. GPU (profile off). python -I.

Subcommands:
  encode  --model M --dim D [--out-tag T]   all passages → $PSP_DATA/emb/vec_<T>.f16 (+ .json), queries embedded at eval time
  eval    --tags base,ft [--rerank]          recall@1/10/50, MRR@10, print@10 for BM25, vector models, hybrid (RRF k=60),
                                             hybrid + bge-reranker-v2-m3 on the top 50 → recon/uc34_emb.json
  negatives --tag base                       hard negatives for train queries (BM25 top 30 ∪ vector top 30, pos 5–30, 5 random)
  train   --config ml/emb_ft/config.json [--resume]   MNRL inside Matryoshka (1024/512/256), checkpoint, SIGTERM-safe
  export  --tag T --dim D                    index/passage.f16 + index/passage.meta.json
Queries use the model's "query" prompt (Qwen3-Embedding: "Instruct: …\nQuery:"), documents none.
"""
import argparse
import hashlib
import json
import os
import random
import signal
import sys
import time

import numpy as np

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
E = os.path.join(DATA, "emb")
BASE = "Qwen/Qwen3-Embedding-0.6B"
TASK = "Najdi pasáž z projevu v Poslanecké sněmovně, která odpovídá na dotaz"
STOP = {"flag": False}


def jl(path):
    return [json.loads(l) for l in open(path, encoding="utf-8")]


def load_model(name, train=False):
    import torch
    from sentence_transformers import SentenceTransformer
    if not torch.cuda.is_available():
        sys.exit("CUDA not available: refusing to run on CPU")
    # fp32 weights for training (bf16 only under autocast), bf16 for inference
    m = SentenceTransformer(name, device="cuda", model_kwargs={"torch_dtype": torch.float32 if train else torch.bfloat16})
    m.max_seq_length = 512
    return m


def qprompt(m):
    return {"prompt": f"Instruct: {TASK}\nQuery:"}


def passages_meta():
    ids, obd, speech = [], [], []
    for r in jl(os.path.join(E, "passages.jsonl")):
        ids.append(r["id"]), obd.append(r["obdobi"]), speech.append(r["speech_id"])
    return np.array(ids), obd, np.array(speech)


def cmd_encode(a):
    m = load_model(a.model)
    texts, ids = [], []
    for r in jl(os.path.join(E, "passages.jsonl")):
        texts.append(r["text"])
        ids.append(r["id"])
    t0 = time.time()
    v = m.encode(texts, batch_size=128, convert_to_numpy=True, normalize_embeddings=False, show_progress_bar=False)
    secs = time.time() - t0
    v = v[:, : a.dim]
    v = v / np.linalg.norm(v, axis=1, keepdims=True)
    tag = a.out_tag or f"{os.path.basename(a.model.rstrip('/'))}_{a.dim}"
    v.astype("<f2").tofile(os.path.join(E, f"vec_{tag}.f16"))
    json.dump({"model": a.model, "dim": a.dim, "count": len(ids), "passages_per_s": round(len(ids) / secs, 1),
               "ids_sha256": hashlib.sha256(np.array(ids, dtype="<i8").tobytes()).hexdigest()},
              open(os.path.join(E, f"vec_{tag}.json"), "w"))
    print(tag, len(ids), round(len(ids) / secs, 1), "passages/s", flush=True)


def load_vec(tag):
    meta = json.load(open(os.path.join(E, f"vec_{tag}.json")))
    v = np.fromfile(os.path.join(E, f"vec_{tag}.f16"), dtype="<f2").reshape(meta["count"], meta["dim"])
    return v, meta


def topk_dense(qv, pv_gpu, k):
    import torch
    q = torch.from_numpy(qv).to("cuda", torch.float16)
    out = []
    for i in range(0, len(q), 256):
        s = q[i:i + 256] @ pv_gpu.T
        out.append(torch.topk(s, k, dim=1).indices.cpu().numpy())
    return np.concatenate(out)


def rrf(lists, k=60, n=50):
    sc = {}
    for lst in lists:
        for r, pid in enumerate(lst):
            sc[pid] = sc.get(pid, 0) + 1 / (k + r + 1)
    return [p for p, _ in sorted(sc.items(), key=lambda x: -x[1])[:n]]


def metrics(ranked, positives):
    """ranked: list of lists of passage ids; positives: list of sets."""
    r1 = r10 = r50 = mrr = 0.0
    for lst, pos in zip(ranked, positives):
        for i, p in enumerate(lst[:50]):
            if p in pos:
                r1 += i < 1
                r10 += i < 10
                r50 += 1
                mrr += 1 / (i + 1) if i < 10 else 0
                break
    n = max(1, len(ranked))
    return {"n": len(ranked), "recall@1": round(100 * r1 / n, 2), "recall@10": round(100 * r10 / n, 2),
            "recall@50": round(100 * r50 / n, 2), "mrr@10": round(mrr / n, 4)}


def cmd_eval(a):
    import torch
    ids, _, speech = passages_meta()
    pos_of = {int(p): i for i, p in enumerate(ids)}
    qs = [q for q in jl(os.path.join(E, "queries.jsonl")) if q["split"] in ("test", "time")]
    prints = jl(os.path.join(E, "prints.jsonl"))
    bm25 = {r["qid"]: r["hits"] for r in jl(os.path.join(E, "bm25.jsonl"))}
    sets = {"test": [q for q in qs if q["split"] == "test"], "time": [q for q in qs if q["split"] == "time"], "print": prints}
    positives = {name: [set(q.get("positives") or [q["passage_id"]]) for q in s] for name, s in sets.items()}
    res = {"bm25": {}}
    for name, s in sets.items():
        res["bm25"][name] = metrics([bm25.get(q["qid"], []) for q in s], positives[name])
        res["bm25"][name]["bm25_top1_pct"] = res["bm25"][name]["recall@1"]
    rerank = None
    if a.rerank:
        from sentence_transformers import CrossEncoder
        rerank = CrossEncoder("BAAI/bge-reranker-v2-m3", device="cuda", max_length=512)
        texts = {r["id"]: r["text"] for r in jl(os.path.join(E, "passages.jsonl"))}
    for tag in a.tags.split(","):
        v, meta = load_vec(tag)
        m = load_model(meta["model"])
        pv = torch.from_numpy(v).to("cuda", torch.float16)
        for dim in sorted({meta["dim"]} | ({512, 256} if meta["dim"] == 1024 else set()), reverse=True):
            key = f"{tag}@{dim}"
            pvd = pv[:, :dim] / pv[:, :dim].norm(dim=1, keepdim=True)
            res[key] = {}
            for name, s in sets.items():
                qv = m.encode([q["query"] for q in s], batch_size=128, convert_to_numpy=True, **qprompt(m))[:, :dim]
                qv = qv / np.linalg.norm(qv, axis=1, keepdims=True)
                dense = [[int(ids[j]) for j in row] for row in topk_dense(qv, pvd, 50)]
                res[key][name] = metrics(dense, positives[name])
                if dim == meta["dim"]:
                    hyb = [rrf([d, bm25.get(q["qid"], [])]) for d, q in zip(dense, s)]
                    res.setdefault(f"hybrid({tag})", {})[name] = metrics(hyb, positives[name])
                    if rerank is not None:
                        rr = []
                        for q, h in zip(s, hyb):
                            sc = rerank.predict([(q["query"], texts[p]) for p in h], batch_size=64)
                            rr.append([h[i] for i in np.argsort(-sc)])
                        res.setdefault(f"hybrid({tag})+rerank", {})[name] = metrics(rr, positives[name])
            print(key, json.dumps(res[key]), flush=True)
    os.makedirs("recon", exist_ok=True)
    old = json.load(open("recon/uc34_emb.json")) if os.path.exists("recon/uc34_emb.json") else {}
    old.update(res)
    json.dump(old, open("recon/uc34_emb.json", "w"), indent=1)


def cmd_negatives(a):
    import torch
    ids, _, speech = passages_meta()
    sp = {int(p): int(s) for p, s in zip(ids, speech)}
    v, meta = load_vec(a.tag)
    m = load_model(meta["model"])
    pv = torch.from_numpy(v).to("cuda", torch.float16)
    qs = [q for q in jl(os.path.join(E, "queries.jsonl")) if q["split"] in ("train", "dev")]
    # BM25 lists exist only for the evaluation splits (psp emb bm25 --skip-splits train): train
    # negatives come from the dense model alone
    bp = os.path.join(E, "bm25.jsonl")
    bm25 = {r["qid"]: r["hits"] for r in jl(bp)} if os.path.exists(bp) else {}
    qv = m.encode([q["query"] for q in qs], batch_size=128, convert_to_numpy=True, **qprompt(m))
    qv = qv / np.linalg.norm(qv, axis=1, keepdims=True)
    dense = topk_dense(qv, pv, 30)
    rng = random.Random(34)
    with open(os.path.join(E, "train_triples.jsonl"), "w") as f:
        for q, row in zip(qs, dense):
            pos = q["passage_id"]
            bad = {pos}
            cand = []
            for lst in (bm25.get(q["qid"], [])[:30], [int(ids[j]) for j in row]):
                for r, p in enumerate(lst):
                    if r >= 4 and p not in bad and sp.get(p) != sp.get(pos):
                        cand.append(p)
                        bad.add(p)
            f.write(json.dumps({"qid": q["qid"], "split": q["split"], "query": q["query"], "pos": pos,
                                "neg": rng.sample(cand, min(5, len(cand)))}) + "\n")
    print("triples", len(qs))


def on_term(*_):
    STOP["flag"] = True


def cmd_train(a):
    """Plain loop: MNRL with in-batch + hard negatives, Matryoshka over 1024/512/256, lr 1e-5, 1 epoch."""
    import torch
    import torch.nn.functional as F
    signal.signal(signal.SIGTERM, on_term)
    cfg = json.load(open(a.config))
    out = os.path.join(DATA, cfg["out"])
    os.makedirs(out, exist_ok=True)
    texts = {r["id"]: r["text"] for r in jl(os.path.join(E, "passages.jsonl"))}
    tri = [t for t in jl(os.path.join(E, "train_triples.jsonl")) if t["split"] == "train"]
    dev = [t for t in jl(os.path.join(E, "train_triples.jsonl")) if t["split"] == "dev"]
    random.Random(34).shuffle(tri)
    state_p = os.path.join(out, "state.json")
    state = json.load(open(state_p)) if (a.resume and os.path.exists(state_p)) else {"step": 0, "best": None, "evals": []}
    src = os.path.join(out, "last") if (a.resume and os.path.exists(os.path.join(out, "last"))) else cfg["base"]
    m = load_model(src, train=True)
    m[0].auto_model.gradient_checkpointing_enable()  # batch queries + 7 × batch documents × 512 tokens per step
    m.train()
    opt = torch.optim.AdamW(m.parameters(), lr=cfg["lr"])
    if a.resume and os.path.exists(os.path.join(out, "opt.pt")):
        opt.load_state_dict(torch.load(os.path.join(out, "opt.pt")))
    bs, dims, scale = cfg["batch"], cfg["dims"], cfg.get("scale", 20.0)
    total = len(tri) // bs
    sched = torch.optim.lr_scheduler.LambdaLR(opt, lambda s: min(1.0, (s + 1) / cfg.get("warmup", 100)) * max(0.0, 1 - s / total))
    for _ in range(state["step"]):
        sched.step()
    pr = qprompt(m)["prompt"]

    def enc(strs):
        feats = m.tokenize(strs)
        # sentence-transformers 5 also returns non-tensor entries (e.g. the prompt text)
        feats = {k: (v.to("cuda") if hasattr(v, "to") else v) for k, v in feats.items()}
        with torch.autocast("cuda", dtype=torch.bfloat16):
            return m(feats)["sentence_embedding"].float()

    def dev_recall():
        m.eval()
        sub = dev[:1000]
        pool = list({t["pos"] for t in dev} | {n for t in dev for n in t["neg"]})
        pool += random.Random(1).sample(list(texts), min(50000 - len(pool), len(texts)))
        with torch.no_grad():
            pv = m.encode([texts[p] for p in pool], batch_size=128, convert_to_tensor=True, normalize_embeddings=True)
            qv = m.encode([t["query"] for t in sub], batch_size=128, convert_to_tensor=True, normalize_embeddings=True, prompt=pr)
            top = torch.topk(qv @ pv.T, 10, dim=1).indices.cpu().numpy()
        m.train()
        idx = {p: i for i, p in enumerate(pool)}
        return round(100 * float(np.mean([idx[t["pos"]] in row for t, row in zip(sub, top)])), 2)

    t0 = time.time()
    while state["step"] < total:
        b = tri[state["step"] * bs:(state["step"] + 1) * bs]
        q = enc([pr + t["query"] for t in b])
        docs = [texts[t["pos"]] for t in b] + [texts[n] for t in b for n in t["neg"]]
        d = enc(docs)
        loss = 0
        for dim in dims:
            qd, dd = F.normalize(q[:, :dim], dim=1), F.normalize(d[:, :dim], dim=1)
            loss = loss + F.cross_entropy(scale * qd @ dd.T, torch.arange(len(b), device="cuda"))
        loss = loss / len(dims)
        opt.zero_grad(set_to_none=True)
        loss.backward()
        torch.nn.utils.clip_grad_norm_(m.parameters(), 1.0)
        opt.step()
        sched.step()
        state["step"] += 1
        s = state["step"]
        if s % 50 == 0:
            print(json.dumps({"step": s, "of": total, "loss": round(loss.item(), 4), "s": int(time.time() - t0)}), flush=True)
        if s % cfg.get("eval_every", 500) == 0 or s == total:
            r = dev_recall()
            state["evals"].append({"step": s, "dev_recall@10": r})
            if state["best"] is None or r > state["best"]:
                state["best"] = r
                m.save(os.path.join(out, "best"))
            print(json.dumps(state["evals"][-1]), flush=True)
        if STOP["flag"] or s % cfg.get("save_every", 500) == 0:
            m.save(os.path.join(out, "last"))
            torch.save(opt.state_dict(), os.path.join(out, "opt.pt"))
            json.dump(state, open(state_p, "w"))
            if STOP["flag"]:
                print("SIGTERM: saved", s, flush=True)
                return
    m.save(os.path.join(out, "last"))
    json.dump(state, open(state_p, "w"))
    json.dump({"train_triples": len(tri), "steps": state["step"], "gpu_s": int(time.time() - t0), "evals": state["evals"]},
              open("recon/uc34_train.json", "w"), indent=1)


def cmd_export(a):
    v, meta = load_vec(a.tag)
    v = v[:, : a.dim].astype(np.float32)
    v = (v / np.linalg.norm(v, axis=1, keepdims=True)).astype("<f2")
    os.makedirs(os.path.join(DATA, "index"), exist_ok=True)
    p = os.path.join(DATA, "index", "passage.f16")
    v.tofile(p)
    json.dump({"model": meta["model"], "dim": a.dim, "count": meta["count"], "order": "passage.id ascending",
               "query_prompt": f"Instruct: {TASK}\nQuery:", "sha256": hashlib.sha256(open(p, "rb").read()).hexdigest(),
               "ids_sha256": meta["ids_sha256"], "built_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())},
              open(os.path.join(DATA, "index", "passage.meta.json"), "w"), indent=1)


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("encode")
    p.add_argument("--model", default=BASE)
    p.add_argument("--dim", type=int, default=1024)
    p.add_argument("--out-tag", default="")
    p = sub.add_parser("eval")
    p.add_argument("--tags", required=True)
    p.add_argument("--rerank", action="store_true")
    p = sub.add_parser("negatives")
    p.add_argument("--tag", required=True)
    p = sub.add_parser("train")
    p.add_argument("--config", required=True)
    p.add_argument("--resume", action="store_true")
    p = sub.add_parser("export")
    p.add_argument("--tag", required=True)
    p.add_argument("--dim", type=int, default=512)
    a = ap.parse_args()
    import torch
    torch.set_num_threads(4)
    {"encode": cmd_encode, "eval": cmd_eval, "negatives": cmd_negatives, "train": cmd_train, "export": cmd_export}[a.cmd](a)


if __name__ == "__main__":
    main()

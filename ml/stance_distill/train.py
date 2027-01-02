"""UC36 §8.2 — T3: distil the LLM stance labels into a small classifier. GPU (profile off), filler.

Students: jhu-clsp/mmBERT-base (max_len 2560) and FacebookAI/xlm-roberta-large (512 tokens: head + tail).
Weighted cross-entropy by class frequency, lr 2e-5 / 1e-5, 3 epochs, bf16, model selection by macro-F1 on dev.
SIGTERM: save and exit 0; --resume continues. After training: metrics on test-A, test-B and gold (if any),
ECE, GPU speeches/s, ONNX export + dynamic int8 quantisation → recon/uc36_distill.json.
usage: python -I ml/stance_distill/train.py --student mmbert|xlmr [--resume] [--eval-only]
"""
import argparse
import collections
import json
import os
import signal
import sys
import time

import numpy as np
import torch

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
LABELS = ["for", "against", "conditional", "neutral", "unclear", "none"]
STUDENTS = {"mmbert": ("jhu-clsp/mmBERT-base", 2560, 2e-5, 8, 2), "xlmr": ("FacebookAI/xlm-roberta-large", 512, 1e-5, 16, 1)}
STOP = {"flag": False}


def on_term(*_):
    STOP["flag"] = True


def jl(p):
    return [json.loads(l) for l in open(p, encoding="utf-8")]


def encode(tok, texts, max_len, head_tail):
    if not head_tail:
        return tok(texts, truncation=True, max_length=max_len, padding=True, return_tensors="pt")
    ids = []
    for t in texts:
        x = tok(t, add_special_tokens=False)["input_ids"]
        keep = max_len - 2
        if len(x) > keep:
            x = x[: keep // 2] + x[-(keep - keep // 2):]
        ids.append([tok.cls_token_id] + x + [tok.sep_token_id])
    n = max(len(i) for i in ids)
    inp = torch.full((len(ids), n), tok.pad_token_id)
    att = torch.zeros((len(ids), n), dtype=torch.long)
    for k, i in enumerate(ids):
        inp[k, : len(i)] = torch.tensor(i)
        att[k, : len(i)] = 1
    return {"input_ids": inp, "attention_mask": att}


def macro_f1(y, p):
    f = []
    for c in range(len(LABELS)):
        tp = sum(1 for a, b in zip(y, p) if a == c and b == c)
        fp = sum(1 for a, b in zip(y, p) if a != c and b == c)
        fn = sum(1 for a, b in zip(y, p) if a == c and b != c)
        if tp + fp + fn:
            f.append(2 * tp / max(1, 2 * tp + fp + fn))
    return round(100 * float(np.mean(f)), 2) if f else None


def ece(conf, correct, bins=10):
    conf, correct = np.asarray(conf), np.asarray(correct, dtype=float)
    e = 0.0
    for b in range(bins):
        m = (conf > b / bins) & (conf <= (b + 1) / bins)
        if m.any():
            e += m.mean() * abs(conf[m].mean() - correct[m].mean())
    return round(float(e), 4)


@torch.no_grad()
def predict(model, tok, rows, max_len, head_tail, bs):
    model.eval()
    probs = []
    t0 = time.time()
    for i in range(0, len(rows), bs):
        b = encode(tok, [r["input"] for r in rows[i:i + bs]], max_len, head_tail)
        with torch.autocast("cuda", dtype=torch.bfloat16):
            logits = model(**{k: v.to("cuda") for k, v in b.items()}).logits.float()
        probs.append(torch.softmax(logits, -1).cpu().numpy())
    model.train()
    secs = time.time() - t0
    return (np.concatenate(probs) if probs else np.zeros((0, len(LABELS)))), (len(rows) / secs if secs else None)


def report(rows, probs, key):
    y = [LABELS.index(r[key]) for r in rows]
    p = probs.argmax(1).tolist()
    out = {"n": len(rows), "macro_f1": macro_f1(y, p), "accuracy": round(100 * float(np.mean(np.array(y) == np.array(p))), 2) if rows else None,
           "ece": ece(probs.max(1), np.array(y) == np.array(p)) if rows else None}
    fa = [(a, b) for a, b in zip(y, p) if LABELS[a] in ("for", "against")]
    if fa:
        out["for_against_accuracy"] = round(100 * float(np.mean([a == b for a, b in fa])), 2)
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--student", required=True, choices=list(STUDENTS))
    ap.add_argument("--resume", action="store_true")
    ap.add_argument("--eval-only", action="store_true")
    ap.add_argument("--epochs", type=int, default=3)
    a = ap.parse_args()
    if not torch.cuda.is_available():
        sys.exit("CUDA not available: refusing to run on CPU")
    torch.set_num_threads(4)
    signal.signal(signal.SIGTERM, on_term)
    from transformers import AutoModelForSequenceClassification, AutoTokenizer
    base, max_len, lr, bs, accum = STUDENTS[a.student]
    head_tail = a.student == "xlmr"
    out = os.path.join(DATA, "models", "stance-psp", a.student)
    os.makedirs(out, exist_ok=True)
    rows = jl(os.path.join(DATA, "stance", "data.jsonl"))
    by = collections.defaultdict(list)
    for r in rows:
        by[r["split"]].append(r)
    train, dev = by["train"], by["dev"]
    tok = AutoTokenizer.from_pretrained(base)
    state_p = os.path.join(out, "state.json")
    state = json.load(open(state_p)) if (a.resume and os.path.exists(state_p)) else {"step": 0, "best": None, "evals": []}
    src = os.path.join(out, "last") if (a.resume and os.path.exists(os.path.join(out, "last"))) else base
    model = AutoModelForSequenceClassification.from_pretrained(src, num_labels=len(LABELS), torch_dtype=torch.float32).to("cuda")
    if hasattr(model, "gradient_checkpointing_enable"):
        model.gradient_checkpointing_enable()
    counts = collections.Counter(r["label"] for r in train)
    w = torch.tensor([len(train) / (len(LABELS) * max(1, counts[l])) for l in LABELS], device="cuda")
    opt = torch.optim.AdamW(model.parameters(), lr=lr)
    if a.resume and os.path.exists(os.path.join(out, "opt.pt")):
        opt.load_state_dict(torch.load(os.path.join(out, "opt.pt")))
    steps_per_epoch = max(1, len(train) // (bs * accum))
    total = a.epochs * steps_per_epoch
    sched = torch.optim.lr_scheduler.LambdaLR(opt, lambda s: min(1.0, (s + 1) / (0.06 * total)) * max(0.0, 1 - s / total))
    for _ in range(state["step"]):
        sched.step()
    t0 = time.time()
    while not a.eval_only and state["step"] < total:
        ep = state["step"] // steps_per_epoch
        order = np.random.RandomState(36 + ep).permutation(len(train))
        k = state["step"] % steps_per_epoch
        opt.zero_grad(set_to_none=True)
        for j in range(accum):
            idx = order[(k * accum + j) * bs:(k * accum + j + 1) * bs]
            b = encode(tok, [train[i]["input"] for i in idx], max_len, head_tail)
            y = torch.tensor([LABELS.index(train[i]["label"]) for i in idx], device="cuda")
            with torch.autocast("cuda", dtype=torch.bfloat16):
                logits = model(**{kk: v.to("cuda") for kk, v in b.items()}).logits.float()
            loss = torch.nn.functional.cross_entropy(logits, y, weight=w) / accum
            loss.backward()
        torch.nn.utils.clip_grad_norm_(model.parameters(), 1.0)
        opt.step()
        sched.step()
        state["step"] += 1
        s = state["step"]
        if s % 50 == 0:
            print(json.dumps({"step": s, "of": total, "loss": round(loss.item() * accum, 4), "s": int(time.time() - t0)}), flush=True)
        if s % steps_per_epoch == 0 or s == total:
            pr, _ = predict(model, tok, dev, max_len, head_tail, bs * 2)
            f1 = report(dev, pr, "label")["macro_f1"]
            state["evals"].append({"step": s, "dev_macro_f1": f1})
            if state["best"] is None or (f1 or 0) > state["best"]:
                state["best"] = f1
                model.save_pretrained(os.path.join(out, "best"))
                tok.save_pretrained(os.path.join(out, "best"))
            print(json.dumps(state["evals"][-1]), flush=True)
        if STOP["flag"] or s % 500 == 0:
            model.save_pretrained(os.path.join(out, "last"))
            torch.save(opt.state_dict(), os.path.join(out, "opt.pt"))
            json.dump(state, open(state_p, "w"))
            if STOP["flag"]:
                print("SIGTERM: saved", s, flush=True)
                return 0
    json.dump(state, open(state_p, "w"))
    best = AutoModelForSequenceClassification.from_pretrained(os.path.join(out, "best"), torch_dtype=torch.float32).to("cuda")
    res = {"student": base, "max_len": max_len, "train": len(train), "dev": len(dev), "train_gpu_s": int(time.time() - t0),
           "class_counts_train": dict(counts), "evals": state["evals"]}
    for split in ("test-A", "test-B", "gold"):
        rs = by.get(split, [])
        if not rs:
            continue
        pr, rate = predict(best, tok, rs, max_len, head_tail, bs * 2)
        res[split] = {"vs_teacher": report(rs, pr, "label"), "speeches_per_s_gpu": round(rate, 1) if rate else None}
        if split == "gold":
            res[split]["vs_gold_student"] = report(rs, pr, "gold")
            res[split]["vs_gold_teacher"] = report(rs, np.eye(len(LABELS))[[LABELS.index(r["label"]) for r in rs]], "gold")
            clubs = collections.defaultdict(list)
            for r, p in zip(rs, pr.argmax(1)):
                if "id_klub" in r:
                    clubs[r["id_klub"]].append(LABELS[p] == r["gold"])
            acc = {str(k): round(100 * float(np.mean(v)), 1) for k, v in clubs.items() if len(v) >= 10}
            res[split]["club_accuracy_spread_pts"] = round(max(acc.values()) - min(acc.values()), 1) if len(acc) > 1 else None
    if any(r.get("judge") for r in rows):
        jr = [r for r in rows if r.get("judge") in LABELS]
        per = collections.defaultdict(list)
        for r in jr:
            per[r["obdobi"]].append(r["judge"] == r["label"])
        res["teacher_vs_judge_by_period_pct"] = {k: round(100 * float(np.mean(v)), 1) for k, v in sorted(per.items())}
    json.dump(res, open(os.path.join(out, "metrics.json"), "w"), indent=1)
    agg_p = "recon/uc36_distill.json"
    agg = json.load(open(agg_p)) if os.path.exists(agg_p) else {}
    agg[a.student] = res
    json.dump(agg, open(agg_p, "w"), indent=1)
    print(json.dumps({k: v for k, v in res.items() if k != "evals"}), flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())

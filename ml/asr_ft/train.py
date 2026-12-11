"""UC33 §6.4 — T1: fine-tune Whisper large-v3-turbo on ParCzech4Speech (+ FLEURS cs). GPU, profile off, filler.

Plain PyTorch loop so that SIGTERM, resume and the GPU-hour cap behave exactly as the plan asks:
- AdamW lr 1e-5, warmup 500, linear decay; effective batch 64 (batch × accum); bf16 autocast; SpecAugment 0.05;
- eval on asr/dev.jsonl every `eval_every` steps (greedy, cs), save every `save_every`, keep last 2 + best,
  stop after 3 evals without improvement, after `max_epochs` or `max_gpu_hours`;
- SIGTERM: finish the step, save, exit 0; the next start resumes from the last checkpoint (same step, same data order).
Pilot (§6.4 checks): --pilot runs baseline eval, 300 steps with a self-SIGTERM at 100 + resume, eval on 200 dev → recon/uc33_pilot.json.
usage: python -I ml/asr_ft/train.py --config ml/asr_ft/config.json [--resume] [--pilot]
"""
import argparse
import io
import json
import math
import os
import random
import shutil
import signal
import sys
import time

import numpy as np
import torch

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import common_text as T  # noqa: E402

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
PC = os.path.join(DATA, "pc4s", "data")
SR = 16000
STOP = {"flag": False}


def on_term(*_):
    STOP["flag"] = True


def worker_ignores_term(_):
    # qctl signals the whole process group; a DataLoader worker killed by SIGTERM makes the main
    # process raise before it can checkpoint, so workers leave SIGTERM to the main process
    signal.signal(signal.SIGTERM, signal.SIG_IGN)


def read_audio(item):
    import soundfile as sf
    import torchaudio
    if "file" in item:
        x, sr = sf.read(item["file"], dtype="float32", always_2d=True)
        xs = [(x.mean(axis=1), sr)]
    else:
        xs = []
        for p in item["parts"]:
            with open(os.path.join(PC, p["shard"]), "rb") as f:
                f.seek(p["offset"])
                x, sr = sf.read(io.BytesIO(f.read(p["size"])), dtype="float32", always_2d=True)
            xs.append((x.mean(axis=1), sr))
    out = []
    for x, sr in xs:
        if sr != SR:
            x = torchaudio.functional.resample(torch.from_numpy(x), sr, SR).numpy()
        out.append(x)
    return np.concatenate(out)[: 30 * SR]


class Data(torch.utils.data.Dataset):
    def __init__(self, items, proc, prefix):
        self.items, self.proc, self.prefix = items, proc, prefix

    def __len__(self):
        return len(self.items)

    def __getitem__(self, i):
        it = self.items[i]
        try:
            a = read_audio(it)
        except Exception:
            a = np.zeros(SR, dtype=np.float32)
            it = {**it, "text": ""}
        feats = self.proc.feature_extractor(a, sampling_rate=SR, return_tensors="np").input_features[0]
        ids = self.prefix + self.proc.tokenizer(" " + it["text"].strip(), add_special_tokens=False).input_ids[:440] + \
            [self.proc.tokenizer.eos_token_id]
        return feats, ids


def collate(batch):
    feats = torch.from_numpy(np.stack([b[0] for b in batch]))
    n = max(len(b[1]) for b in batch)
    lab = torch.full((len(batch), n), -100, dtype=torch.long)
    for i, b in enumerate(batch):
        lab[i, : len(b[1])] = torch.tensor(b[1])
    return feats, lab


def load_jsonl(p):
    return [json.loads(l) for l in open(p, encoding="utf-8")]


@torch.no_grad()
def evaluate(model, proc, items, bs=32):
    model.eval()
    err = n = 0
    for i in range(0, len(items), bs):
        chunk = items[i: i + bs]
        feats = proc.feature_extractor([read_audio(it) for it in chunk], sampling_rate=SR, return_tensors="pt").input_features
        with torch.autocast("cuda", dtype=torch.bfloat16):
            ids = model.generate(feats.to("cuda", torch.bfloat16), language="cs", task="transcribe",
                                 return_timestamps=False, num_beams=1, max_new_tokens=440)
        for it, h in zip(chunk, proc.batch_decode(ids, skip_special_tokens=True)):
            e, k = T.wer_counts(it["text"], h)
            err += e
            n += k
    model.train()
    return round(100 * err / max(1, n), 3)


def ckpts(out):
    return sorted((d for d in os.listdir(out) if d.startswith("step-")), key=lambda d: int(d.split("-")[1])) if os.path.isdir(out) else []


def save(out, step, model, opt, sched, state, keep=2):
    d = os.path.join(out, f"step-{step}")
    tmp = d + ".tmp"
    shutil.rmtree(tmp, ignore_errors=True)
    model.save_pretrained(tmp, safe_serialization=True)
    torch.save({"opt": opt.state_dict(), "sched": sched.state_dict(), "torch_rng": torch.get_rng_state(),
                "cuda_rng": torch.cuda.get_rng_state()}, os.path.join(tmp, "train_state.pt"))
    json.dump(state, open(os.path.join(tmp, "state.json"), "w"), indent=1)
    shutil.rmtree(d, ignore_errors=True)
    os.rename(tmp, d)
    best = state.get("best_dir")
    for old in ckpts(out)[:-keep]:
        if os.path.join(out, old) != best:
            shutil.rmtree(os.path.join(out, old), ignore_errors=True)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--config", required=True)
    ap.add_argument("--resume", action="store_true")
    ap.add_argument("--pilot", action="store_true")
    ap.add_argument("--sigterm-at", type=int, default=0, help="test hook: SIGTERM self after this step")
    ap.add_argument("--max-steps", type=int, default=0)
    args = ap.parse_args()
    cfg = json.load(open(args.config))
    if not torch.cuda.is_available():
        sys.exit("CUDA not available: refusing to run on CPU")
    torch.set_num_threads(4)
    signal.signal(signal.SIGTERM, on_term)
    from transformers import AutoProcessor, WhisperForConditionalGeneration, get_linear_schedule_with_warmup

    out = os.path.join(DATA, cfg.get("out", "models/whisper-psp-turbo/run"))
    os.makedirs(out, exist_ok=True)
    last = ckpts(out)[-1] if (args.resume and ckpts(out)) else None
    # "init": continue from earlier weights (path under $PSP_DATA) with a fresh optimizer and schedule
    init = os.path.join(DATA, cfg["init"]) if cfg.get("init") else cfg["base"]
    src = os.path.join(out, last) if last else init
    proc = AutoProcessor.from_pretrained(cfg["base"])
    model = WhisperForConditionalGeneration.from_pretrained(src, torch_dtype=torch.float32).to("cuda")
    model.config.apply_spec_augment, model.config.mask_time_prob = True, cfg.get("mask_time_prob", 0.05)
    model.generation_config.forced_decoder_ids = None
    # non-reentrant: the reentrant variant fails with a second backward through the decoder graph
    model.gradient_checkpointing_enable(gradient_checkpointing_kwargs={"use_reentrant": False})
    model.config.use_cache = False
    # labels start after <|startoftranscript|>: the model shifts labels right and prepends it itself
    prefix = proc.tokenizer.convert_tokens_to_ids(["<|cs|>", "<|transcribe|>", "<|notimestamps|>"])

    train = load_jsonl(os.path.join(DATA, "asr", "train.jsonl"))
    dev = load_jsonl(os.path.join(DATA, "asr", "dev.jsonl"))
    bs, accum = cfg["batch"], cfg["accum"]
    steps_per_epoch = len(train) // (bs * accum)
    total = min(cfg.get("max_epochs", 3) * steps_per_epoch, cfg.get("max_steps") or 10**9)
    if args.max_steps:
        total = args.max_steps
    opt = torch.optim.AdamW(model.parameters(), lr=cfg.get("lr", 1e-5), weight_decay=0.0, fused=True)
    sched = get_linear_schedule_with_warmup(opt, cfg.get("warmup", 500), total)
    state = {"step": 0, "epoch": 0, "pos": 0, "gpu_s": 0.0, "evals": [], "best_wer": None, "best_dir": None, "no_improve": 0}
    if last:
        ts = torch.load(os.path.join(out, last, "train_state.pt"), weights_only=False)
        opt.load_state_dict(ts["opt"])
        sched.load_state_dict(ts["sched"])
        torch.set_rng_state(ts["torch_rng"])
        torch.cuda.set_rng_state(ts["cuda_rng"])
        state = json.load(open(os.path.join(out, last, "state.json")))
        print(f"resumed from {last} at step {state['step']}", flush=True)
    pilot = {}
    if args.pilot and not last:
        t0 = time.time()
        pilot["baseline_dev_wer"] = evaluate(model, proc, dev)
        pilot["baseline_eval_s"] = round(time.time() - t0, 1)
        print("baseline dev WER", pilot["baseline_dev_wer"], flush=True)

    def order(epoch):
        idx = list(range(len(train)))
        random.Random(cfg.get("seed", 33) + epoch).shuffle(idx)
        return idx

    idx = order(state["epoch"])
    loader_items = [train[i] for i in idx[state["pos"]:]]
    ds = Data(loader_items, proc, prefix)
    dl = torch.utils.data.DataLoader(ds, batch_size=bs, collate_fn=collate, num_workers=cfg.get("workers", 4),
                                     prefetch_factor=4, persistent_workers=False, worker_init_fn=worker_ignores_term)
    it = iter(dl)
    model.train()
    torch.cuda.reset_peak_memory_stats()
    t_run = time.time()
    losses = []
    max_gpu_s = cfg.get("max_gpu_hours", 36) * 3600
    def micro_steps(n):
        """Forward/backward over n micro-batches; None when the last epoch ran out."""
        nonlocal it, dl, total
        lsum = 0.0
        for _ in range(n):
            try:
                feats, lab = next(it)
            except StopIteration:
                state["epoch"] += 1
                state["pos"] = 0
                if state["epoch"] >= cfg.get("max_epochs", 3):
                    total = state["step"]
                    return None
                idx = order(state["epoch"])
                dl = torch.utils.data.DataLoader(Data([train[i] for i in idx], proc, prefix), batch_size=bs, collate_fn=collate,
                                                 num_workers=cfg.get("workers", 4), prefetch_factor=4,
                                                 worker_init_fn=worker_ignores_term)
                it = iter(dl)
                feats, lab = next(it)
            state["pos"] += len(lab)
            with torch.autocast("cuda", dtype=torch.bfloat16):
                loss = model(input_features=feats.to("cuda"), labels=lab.to("cuda")).loss / n
            loss.backward()
            lsum += loss.item()
        return lsum

    while state["step"] < total:
        t_step = time.time()
        opt.zero_grad(set_to_none=True)
        lsum = 0.0
        pos0, epoch0 = state["pos"], state["epoch"]
        try:
            lsum = micro_steps(accum)
        except RuntimeError as e:
            if not (STOP["flag"] or "killed by signal" in str(e)):
                raise
            # interrupted inside a step: keep the last finished step and its data position
            state["pos"], state["epoch"] = pos0, epoch0
            save(out, state["step"], model, opt, sched, state)
            print(f"SIGTERM inside a step: saved step {state['step']}, exiting", flush=True)
            return 0
        if lsum is None:
            break
        if state["step"] >= total:
            break
        torch.nn.utils.clip_grad_norm_(model.parameters(), 1.0)
        opt.step()
        sched.step()
        state["step"] += 1
        state["gpu_s"] += time.time() - t_step
        losses.append(lsum)
        s = state["step"]
        if s % 50 == 0:
            print(json.dumps({"step": s, "loss": round(sum(losses[-50:]) / len(losses[-50:]), 4), "lr": sched.get_last_lr()[0],
                              "epoch": state["epoch"], "gpu_h": round(state["gpu_s"] / 3600, 2)}), flush=True)
        if args.sigterm_at and s == args.sigterm_at:
            os.kill(os.getpid(), signal.SIGTERM)
        if s % cfg.get("eval_every", 1000) == 0:
            w = evaluate(model, proc, dev)
            state["evals"].append({"step": s, "dev_wer": w})
            if state["best_wer"] is None or w < state["best_wer"]:
                state["best_wer"], state["no_improve"] = w, 0
                bd = os.path.join(out, "best")
                shutil.rmtree(bd, ignore_errors=True)
                model.save_pretrained(bd, safe_serialization=True)
                proc.save_pretrained(bd)
                json.dump({"step": s, "dev_wer": w}, open(os.path.join(bd, "best.json"), "w"))
            else:
                state["no_improve"] += 1
            print(json.dumps({"eval": state["evals"][-1], "best": state["best_wer"]}), flush=True)
            if state["no_improve"] >= 3:
                save(out, s, model, opt, sched, state)
                print("early stop", flush=True)
                break
        if s % cfg.get("save_every", 500) == 0 or STOP["flag"] or state["gpu_s"] >= max_gpu_s:
            save(out, s, model, opt, sched, state)
        if STOP["flag"]:
            print(f"SIGTERM: saved step {s}, exiting", flush=True)
            if args.pilot:
                pilot.update({"sigterm_step": s})
                json.dump(pilot, open(os.path.join(out, "pilot_part1.json"), "w"))
            return 0
        if state["gpu_s"] >= max_gpu_s:
            print("GPU-hour cap reached", flush=True)
            break
    save(out, state["step"], model, opt, sched, state)
    if args.pilot:
        p1 = os.path.join(out, "pilot_part1.json")
        if os.path.exists(p1):
            pilot = {**json.load(open(p1)), **pilot}
        pilot["resumed_from_step"] = int(last.split("-")[1]) if last else None
        pilot["steps"] = state["step"]
        pilot["loss_first_50"] = round(sum(losses[:50]) / max(1, len(losses[:50])), 4)
        pilot["loss_last_50"] = round(sum(losses[-50:]) / max(1, len(losses[-50:])), 4)
        el = time.time() - t_run
        pilot["steps_per_h"] = round(len(losses) / el * 3600, 1)
        pilot["vram_peak_gb"] = round(torch.cuda.max_memory_allocated() / 2**30, 2)
        pilot["dev200_wer_after"] = evaluate(model, proc, dev[:200])
        pilot["batch"], pilot["accum"] = bs, accum
        pilot["train_items"], pilot["steps_per_epoch"] = len(train), steps_per_epoch
        pilot["hours_for_3_epochs"] = round(3 * steps_per_epoch / max(1e-9, pilot["steps_per_h"]), 1)
        json.dump(pilot, open("recon/uc33_pilot.json", "w"), indent=1)
        print(json.dumps(pilot), flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())

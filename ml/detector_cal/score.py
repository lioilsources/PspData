"""UC39 §11.1 — score genuine parliament speech and public spoof sets with two detectors (ONNX, GPU).

Genuine: the A0 bona fide sample (audio/bona/<id>.flac, 10 s, 48 kHz) in four forms:
  orig (decoded as stored), aac128, opus24, band8k (8 kHz sample rate and back).
Spoof sets (U13): SpeechAntiSpoofingBenchmarks/ASVspoof2019_LA (ODC-By) and /InTheWild (Apache-2.0),
up to --per-set utterances each (seed 39), same four forms.
Czech synthetic speech: MLAAD fake/cs (CC BY-NC 4.0, all 7 TTS systems; evaluation only), with genuine
Czech outside parliament (FLEURS cs_cz train, CC BY 4.0, seed 39) as its control.
Check: the 600 R7c segments (seed 32, ml/detector_fp selection) on orig MP3 and AAC 128.
Detector input as in the cards: first 64 600 samples at 16 kHz (tile if shorter); output P(bona fide).
Writes $PSP_DATA/det/scores.jsonl (one line per item × form × detector). Nothing is labelled fake.
usage: python -I ml/detector_cal/score.py [--per-set 5000] [--only check]
"""
import argparse
import glob
import json
import os
import random
import signal
import subprocess
import sys
import tempfile
from concurrent.futures import ProcessPoolExecutor

import numpy as np

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
SR, CUT = 16000, 64600
FORMS = ("orig", "aac128", "opus24", "band8k")
DETECTORS = {
    "W2V2-AASIST": "/srv/hf/hub/models--SpeechAntiSpoofingBenchmarks--W2V2-AASIST/snapshots/*/w2v2-aasist.onnx",
    "XLSR-SLS": "/srv/hf/hub/models--SpeechAntiSpoofingBenchmarks--XLSR-SLS/snapshots/*/xlsr-sls.onnx",
}


def ff(args, inp=None):
    return subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-threads", "1"] + args, input=inp, check=True,
                          capture_output=True).stdout


def to16k(path_or_bytes, start=None, dur=None):
    args = []
    if start is not None:
        args += ["-ss", str(start)]
    if dur is not None:
        args += ["-t", str(dur)]
    if isinstance(path_or_bytes, bytes):
        raw = ff(args + ["-i", "pipe:0", "-ac", "1", "-ar", str(SR), "-f", "f32le", "-"], path_or_bytes)
    else:
        raw = ff(args + ["-i", path_or_bytes, "-ac", "1", "-ar", str(SR), "-f", "f32le", "-"])
    return np.frombuffer(raw, dtype=np.float32)


def form(src, kind, start=None, dur=None):
    """src: path or bytes. Returns the first CUT samples at 16 kHz after the given transformation."""
    if kind == "orig":
        x = to16k(src, start, dur)
    else:
        # AAC goes through an .m4a file as in R7c: the MP4 edit list trims the encoder priming
        # samples, a raw ADTS stream does not (and shifts the 64 600-sample window)
        enc, ext = {"aac128": (["-c:a", "aac", "-b:a", "128k"], ".m4a"),
                    "opus24": (["-c:a", "libopus", "-b:a", "24k"], ".ogg"),
                    "band8k": (["-ar", "8000", "-c:a", "pcm_s16le"], ".wav")}[kind]
        pre = []
        if start is not None:
            pre += ["-ss", str(start)]
        if dur is not None:
            pre += ["-t", str(dur)]
        fd, tmp = tempfile.mkstemp(suffix=ext)
        os.close(fd)
        try:
            if isinstance(src, bytes):
                ff(pre + ["-i", "pipe:0", "-ac", "1"] + enc + ["-y", tmp], src)
            else:
                ff(pre + ["-i", src, "-ac", "1"] + enc + ["-y", tmp])
            x = to16k(tmp)
        finally:
            os.remove(tmp)
    if len(x) < SR:  # under 1 s (empty decode, segment past the end of the file): not scored
        return None
    if len(x) >= CUT:
        return x[:CUT].astype(np.float16)
    return np.tile(x, CUT // max(len(x), 1) + 1)[:CUT].astype(np.float16)


def _job(a):
    src, kind, start, dur = a
    try:
        return form(src, kind, start, dur)
    except Exception:
        return None


def items_bona():
    plan = json.load(open(os.path.join(DATA, "audio", "plan.json")))
    out = []
    for b in plan["bona"]:
        p = os.path.join(DATA, "audio", "bona", b["id"] + ".flac")
        if os.path.exists(p):
            out.append({"set": "bona", "id": b["id"], "src": p, "year": b["date"][:4], "id_steno": b["id_steno"], "label": "bonafide"})
    return out


def items_spoof(name, per_set, rng):
    import pyarrow.parquet as pq
    d = os.path.join(DATA, "spoof", name, "data")
    labels = pq.read_table(os.path.join(d, "labels.parquet")).to_pylist() if os.path.exists(os.path.join(d, "labels.parquet")) else None
    rows = []
    for f in sorted(glob.glob(os.path.join(d, "test-*.parquet"))):
        t = pq.read_table(f)
        rows.extend(t.to_pylist())
    rng.shuffle(rows)
    out = []
    for r in rows[:per_set]:
        audio = r.get("audio") or {}
        b = audio.get("bytes") if isinstance(audio, dict) else None
        lab = r.get("label")
        if isinstance(lab, int):
            lab = {0: "spoof", 1: "bonafide"}.get(lab, str(lab)) if labels is None else lab
        out.append({"set": name, "id": str(r.get("id") or r.get("utt_id") or r.get("file") or len(out)), "src": b,
                    "label": str(lab), "attack": r.get("attack") or r.get("system_id")})
    return out, (list(rows[0].keys()) if rows else [])


def items_mlaad():
    root = os.path.join(DATA, "mlaad_cs", "fake", "cs")
    files = sorted(glob.glob(os.path.join(root, "*", "*.wav")))
    return [{"set": "mlaad_cs", "id": os.path.relpath(p, root), "src": p, "label": "spoof",
             "attack": os.path.basename(os.path.dirname(p))} for p in files]


def items_fleurs(n, seed=39):
    files = sorted(glob.glob(os.path.join(DATA, "fleurs", "train_wav", "**", "*.wav"), recursive=True))
    random.Random(seed).shuffle(files)
    return [{"set": "fleurs_cs", "id": os.path.basename(p), "src": p, "label": "bonafide"} for p in files[:n]]


def items_check():
    sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "detector_fp"))
    sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    import run as r7c  # noqa: E402
    segs = r7c.segments(random.Random(32))
    return [{"set": "r7c", "id": f"r7c{i}", "src": s["file"], "start": s["start"], "dur": 10, "year": s["group"], "label": "bonafide"}
            for i, s in enumerate(segs)]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--per-set", type=int, default=5000)
    ap.add_argument("--only", default="")
    ap.add_argument("--workers", type=int, default=6)
    args = ap.parse_args()
    # filler job: on SIGTERM finish the (set, form) block in progress (about a minute), then exit 0;
    # the next start skips blocks already in scores.jsonl
    stop = {"flag": False}
    signal.signal(signal.SIGTERM, lambda *_: stop.update(flag=True))
    import onnxruntime as ort
    try:
        ort.preload_dlls()
    except Exception as e:  # noqa: BLE001
        print("preload_dlls:", e)
    sessions = {}
    for name, pat in DETECTORS.items():
        s = ort.InferenceSession(glob.glob(pat)[0], providers=["CUDAExecutionProvider", "CPUExecutionProvider"])
        if s.get_providers()[0] != "CUDAExecutionProvider":
            sys.exit(f"{name}: CUDAExecutionProvider not active, refusing CPU fallback")
        sessions[name] = s
    rng = random.Random(39)
    groups = {"check": lambda: (items_check(), ("orig", "aac128"))}
    groups["bona"] = lambda: (items_bona(), FORMS)
    meta = {}

    def spoof(name):
        def f():
            it, cols = items_spoof(name, args.per_set, rng)
            meta[name] = {"columns": cols, "n": len(it)}
            return it, FORMS
        return f
    groups["asvspoof2019_la"] = spoof("asvspoof2019_la")
    groups["inthewild"] = spoof("inthewild")
    groups["mlaad_cs"] = lambda: (items_mlaad(), FORMS)
    groups["fleurs_cs"] = lambda: (items_fleurs(2000), FORMS)
    os.makedirs(os.path.join(DATA, "det"), exist_ok=True)
    outp = os.path.join(DATA, "det", "scores.jsonl")
    done = set()
    if os.path.exists(outp):
        for l in open(outp):
            d = json.loads(l)
            done.add((d["set"], d["form"]))
    with open(outp, "a") as out, ProcessPoolExecutor(args.workers) as ex:
        for g, fn in groups.items():
            if args.only and g not in args.only.split(","):
                continue
            items, forms = fn()
            if not items:
                sys.exit(f"{g}: no input files")
            for kind in forms:
                if stop["flag"]:
                    print("SIGTERM: stopping between blocks", flush=True)
                    out.flush()
                    os._exit(0)
                if (items[0]["set"] if items else g, kind) in done:
                    continue
                xs = list(ex.map(_job, [(it["src"], kind, it.get("start"), it.get("dur")) for it in items], chunksize=16))
                ok = [i for i, x in enumerate(xs) if x is not None]
                batch = np.stack([xs[i] for i in ok]).astype(np.float32) if ok else np.zeros((0, CUT), np.float32)
                scores = {}
                for name, s in sessions.items():
                    ps = []
                    for b in range(0, len(batch), 32):
                        logits = s.run(None, {"wav": batch[b:b + 32]})[0]
                        p = np.exp(logits - logits.max(axis=1, keepdims=True))
                        ps.extend((p[:, 1] / p.sum(axis=1)).tolist())
                    scores[name] = ps
                for j, i in enumerate(ok):
                    it = items[i]
                    rec = {k: v for k, v in it.items() if k not in ("src", "start", "dur")}
                    for name in sessions:
                        out.write(json.dumps({**rec, "form": kind, "det": name, "p_bona": round(scores[name][j], 6)}) + "\n")
                out.flush()
                print(g, kind, len(ok), "of", len(items), flush=True)
    if meta:
        json.dump(meta, open(os.path.join(DATA, "det", "spoof_meta.json"), "w"))


if __name__ == "__main__":
    main()

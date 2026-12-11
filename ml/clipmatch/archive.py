"""UC35 §10 — clip → archive over the whole AudioPSP (2013–2023). python -I.

  build  (CPU)  test clips from audio/clipsrc (seed 35) → $PSP_DATA/clips/<id>.<ext> + clips/truth.jsonl
  asr    (GPU)  transcripts with faster-whisper (turbo, or --model PATH for the T1 model) → clips/asr.jsonl
  [Go]          psp clip text → clips/text.jsonl (quotation search → part → candidate windows)
  audio  (GPU)  envelope NCC against candidate windows; 5 s sub-segments; blind search over all
                27 608 envelopes when the text path found nothing → clips/result.jsonl
  score  (CPU)  metrics per group and transform → recon/uc35_clip.json
Thresholds fixed in advance: NCC ≥ 0.85 = match; splice = sub-segments match but in different
windows or with offsets that disagree by > 2 s. Never a "fake" label: found / not found with reasons.
"""
import argparse
import glob
import json
import os
import random
import subprocess
import sys
import time

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from run import envelope, ncc  # noqa: E402  (R7b, same 10 ms log-energy envelope)

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
C = os.path.join(DATA, "clips")
SR, HOP = 16000, 160
NCC_MATCH = 0.85
COVER = ("2013-11-25", "2023-07-26")
TRANSFORMS = {
    "aac128": (["-c:a", "aac", "-b:a", "128k"], "m4a"),
    "aac64": (["-c:a", "aac", "-b:a", "64k"], "m4a"),
    "mp3_64_16k": (["-ar", "16000", "-c:a", "libmp3lame", "-b:a", "64k"], "mp3"),
    "opus24": (["-c:a", "libopus", "-b:a", "24k"], "ogg"),
    "band8k": (["-ar", "8000", "-c:a", "pcm_s16le"], "wav"),
    "gain-12db": (["-af", "volume=-12dB", "-c:a", "aac", "-b:a", "128k"], "m4a"),
}


def ff(args, inp=None):
    return subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-y", "-threads", "2"] + args, input=inp, check=True, capture_output=True).stdout


def decode(path, start=None, dur=None):
    a = []
    if start is not None:
        a += ["-ss", str(start)]
    if dur is not None:
        a += ["-t", str(dur)]
    return np.frombuffer(ff(a + ["-i", path, "-ac", "1", "-ar", str(SR), "-f", "f32le", "-"]), dtype=np.float32).copy()


def write(x, dst, enc):
    ff(["-f", "f32le", "-ar", str(SR), "-ac", "1", "-i", "-"] + enc + [dst], x.astype(np.float32).tobytes())


def cmd_build(a):
    rng = random.Random(35)
    os.makedirs(C, exist_ok=True)
    meta = {m["name"]: m for m in map(json.loads, open(os.path.join(DATA, "audio", "clipsrc_meta.jsonl")))}
    src = sorted(glob.glob(os.path.join(DATA, "audio", "clipsrc", "*.mp3")))
    names = [os.path.basename(s)[:-4] for s in src]
    truth = []

    def emit(cid, group, x, transform, enc_ext, **kw):
        enc, ext = enc_ext
        p = os.path.join(C, f"{cid}.{ext}")
        write(x, p, enc)
        truth.append({"id": cid, "group": group, "transform": transform, "file": os.path.basename(p), **kw})

    def pick(dur):
        n = rng.choice(names)
        off = round(rng.uniform(120, 720 - dur), 2)  # inside the part span of the window
        return n, off, decode(os.path.join(DATA, "audio", "clipsrc", n + ".mp3"), off, dur)

    tkeys = list(TRANSFORMS)
    for i in range(300):
        n, off, x = pick(30)
        t = tkeys[i % len(tkeys)]
        emit(f"faithful{i:03d}", "faithful", x, t, TRANSFORMS[t], window=n, offset_s=off, id_steno=meta.get(n, {}).get("id_steno"))
    for i in range(100):
        d = 5 if i % 2 == 0 else 10
        n, off, x = pick(d)
        emit(f"short{i:03d}", "short", x, f"aac128_{d}s", TRANSFORMS["aac128"], window=n, offset_s=off, id_steno=meta.get(n, {}).get("id_steno"))
    for i in range(60):
        n, off, x = pick(31)
        f = 1.03 if i % 2 == 0 else 0.97
        y = np.frombuffer(ff(["-f", "f32le", "-ar", str(SR), "-ac", "1", "-i", "-", "-af", f"atempo={f}", "-f", "f32le", "-"], x.tobytes()), dtype=np.float32)
        emit(f"speed{i:03d}", "speed", y, f"atempo_{f}", TRANSFORMS["aac128"], window=n, offset_s=off, id_steno=meta.get(n, {}).get("id_steno"))
    for i in range(60):
        n, off, x = pick(30)
        if i % 2 == 0:
            _, _, other = pick(30)
            noise, label = other, "babble_10db"
            snr = 10
        else:
            w = np.random.RandomState(i).randn(len(x)).astype(np.float32)
            f = np.fft.rfft(w)
            f /= np.sqrt(np.arange(1, len(f) + 1))
            noise, label, snr = np.fft.irfft(f, len(x)).astype(np.float32), "pink_15db", 15
        p_s, p_n = np.mean(x ** 2) + 1e-12, np.mean(noise ** 2) + 1e-12
        y = x + noise * np.sqrt(p_s / (p_n * 10 ** (snr / 10)))
        emit(f"noise{i:03d}", "noise", y, label, TRANSFORMS["aac128"], window=n, offset_s=off, id_steno=meta.get(n, {}).get("id_steno"))
    # splices: two non-adjacent 15 s passages of the same speaker (the part's dominant speaker)
    by_spk = {}
    for n in names:
        s = meta.get(n, {}).get("speaker")
        if s:
            by_spk.setdefault(s, []).append(n)
    singles = [n for n in names if meta.get(n, {}).get("speaker")]
    k = 0
    while k < 100 and singles:
        n = rng.choice(singles)
        pool = by_spk[meta[n]["speaker"]]
        if len(pool) > 1 and rng.random() < 0.5:  # across windows of the same speaker
            m = rng.choice([p for p in pool if p != n])
            o1, o2 = round(rng.uniform(120, 700), 2), round(rng.uniform(120, 700), 2)
        else:  # within one window, ≥ 60 s apart
            m = n
            o1 = round(rng.uniform(120, 400), 2)
            o2 = round(rng.uniform(o1 + 75, 705), 2)
        x = np.concatenate([decode(os.path.join(DATA, "audio", "clipsrc", n + ".mp3"), o1, 15),
                            decode(os.path.join(DATA, "audio", "clipsrc", m + ".mp3"), o2, 15)])
        emit(f"splice{k:03d}", "splice", x, "aac128", TRANSFORMS["aac128"], window=n, offset_s=o1, window2=m, offset2_s=o2,
             id_steno=meta[n]["id_steno"])
        k += 1
    # foreign: Czech speech outside the archive (FLEURS cs test sentences, ~20 s each)
    import csv
    import tarfile
    fl = os.path.join(DATA, "fleurs", "data", "cs_cz")
    with tarfile.open(os.path.join(fl, "audio", "test.tar.gz")) as tf:
        wavs = [(m.name, tf.extractfile(m).read()) for m in tf if m.isfile() and m.name.endswith(".wav")]
    rng.shuffle(wavs)
    j = 0
    for i in range(100):
        parts = []
        while sum(len(p) for p in parts) < 20 * SR and j < len(wavs):
            parts.append(np.frombuffer(ff(["-i", "pipe:0", "-ac", "1", "-ar", str(SR), "-f", "f32le", "-"], wavs[j][1]), dtype=np.float32))
            j += 1
        emit(f"foreign{i:03d}", "foreign", np.concatenate(parts), "aac128", TRANSFORMS["aac128"])
    with open(os.path.join(C, "truth.jsonl"), "w") as f:
        for t in truth:
            f.write(json.dumps(t) + "\n")
    print("clips", len(truth), "splices", k)


def decode16k(path):
    raw = subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-i", path, "-ac", "1", "-ar", "16000", "-f", "f32le", "-"],
                         check=True, capture_output=True).stdout
    return np.frombuffer(raw, dtype=np.float32).copy()


def cmd_asr(a):
    from faster_whisper import WhisperModel
    import torch
    if not torch.cuda.is_available():
        sys.exit("CUDA not available")
    m = WhisperModel(a.model, device="cuda", compute_type="float16")
    truth = [json.loads(l) for l in open(os.path.join(C, "truth.jsonl"))]
    out = os.path.join(C, a.out)
    with open(out, "w") as f:
        for t in truth:
            t0 = time.time()
            # decode with ffmpeg: faster-whisper's PyAV call does not match the installed av
            audio = decode16k(os.path.join(C, t["file"]))
            segs, _ = m.transcribe(audio, language="cs", beam_size=1, vad_filter=True)
            f.write(json.dumps({"id": t["id"], "text": " ".join(s.text.strip() for s in segs), "asr_s": round(time.time() - t0, 3)},
                               ensure_ascii=False) + "\n")
    print("asr", len(truth), "→", out)


_ENV_CACHE = {}


def env_of(name):
    if name not in _ENV_CACHE:
        p = glob.glob(os.path.join(DATA, "audio", "env", name[:4], name + ".npy"))
        _ENV_CACHE[name] = np.load(p[0]).astype(np.float64) if p else None
    return _ENV_CACHE[name]


TEMPOS = (1.0, 0.97, 0.98, 0.99, 1.01, 1.02, 1.03)


def stretch(e, f):
    """Envelope of a clip played at tempo f, mapped back to archive time (length × f)."""
    if f == 1.0:
        return e
    n = max(2, int(round(len(e) * f)))
    return np.interp(np.linspace(0, len(e) - 1, n), np.arange(len(e)), e)


def best_in(windows, e):
    best = (-1.0, None, None)
    for w in windows:
        L = env_of(w)
        if L is None:
            continue
        c = ncc(L, e)
        i = int(np.argmax(c))
        if c[i] > best[0]:
            best = (float(c[i]), w, i * HOP / SR)
    return best


def blind(e, all_names, torch_env):
    """NCC of the clip envelope against every window on the GPU (FFT, batched)."""
    import torch
    m = len(e)
    s = torch.tensor((e - e.mean()) / (e.std() + 1e-9), device="cuda", dtype=torch.float32)
    best = (-1.0, None, None)
    for names, L in torch_env:
        n = L.shape[1]
        nfft = 1 << int(np.ceil(np.log2(n + m)))
        corr = torch.fft.irfft(torch.fft.rfft(L, nfft) * torch.conj(torch.fft.rfft(s, nfft)), nfft)[:, : n - m + 1]
        # local mean/variance in float64 on row-centred data: float32 cumulative sums over 84 000
        # frames cancel catastrophically, and padded or silent stretches have no variance at all;
        # both gave "NCC" far above 1 (blind search found every foreign clip)
        Lc = (L - L.mean(1, keepdim=True)).double()
        c1 = torch.nn.functional.pad(torch.cumsum(Lc, 1), (1, 0))
        c2 = torch.nn.functional.pad(torch.cumsum(Lc * Lc, 1), (1, 0))
        mu = (c1[:, m:] - c1[:, :-m]) / m
        var = (c2[:, m:] - c2[:, :-m]) / m - mu * mu
        c = (corr.double() / (m * torch.sqrt(torch.clamp(var, min=1e-9)))).float()
        c = torch.where(var.float() > 1e-2, c, torch.full_like(c, -1.0)).clamp(max=1.0)
        v, idx = c.max(1)
        k = int(torch.argmax(v))
        if float(v[k]) > best[0]:
            best = (float(v[k]), names[k], int(idx[k]) * HOP / SR)
    return best


def load_all_env():
    import torch
    files = sorted(glob.glob(os.path.join(DATA, "audio", "env", "*", "*.npy")))
    chunks, names, arr = [], [], []
    n = 84000
    for p in files:
        x = np.load(p).astype(np.float32)
        x = np.pad(x[:n], (0, max(0, n - len(x))), constant_values=float(x.min()) if len(x) else 0)
        arr.append(x)
        names.append(os.path.basename(p)[:-4])
        if len(arr) == 512:
            chunks.append((names, torch.tensor(np.stack(arr), device="cuda")))
            names, arr = [], []
    if arr:
        chunks.append((names, torch.tensor(np.stack(arr), device="cuda")))
    return chunks


def cmd_audio(a):
    truth = {t["id"]: t for t in map(json.loads, open(os.path.join(C, "truth.jsonl")))}
    text = {t["id"]: t for t in map(json.loads, open(os.path.join(C, a.text)))}
    torch_env = load_all_env() if a.blind else None
    out = open(os.path.join(C, a.out), "w")
    for cid, t in truth.items():
        t0 = time.time()
        x = decode(os.path.join(C, t["file"]))
        e = envelope(x)
        tx = text.get(cid, {})
        reasons = []
        res = {"id": cid, "found": False, "text_score": tx.get("score", 0.0), "audio_ncc": 0.0, "part": None,
               "window": None, "offset_s": None, "consistent": None, "reasons": reasons}
        cands = tx.get("windows") or []
        path = "text"
        tempo = 1.0
        if tx.get("match") in ("exact", "found", "partial") and cands:
            # a re-encoded clip may be sped up or slowed down a little: try tempo factors
            score, w, off, tempo = -1.0, None, None, 1.0
            for f in TEMPOS:
                s1, w1, o1 = best_in(cands, stretch(e, f))
                if s1 > score:
                    score, w, off, tempo = s1, w1, o1, f
                if f == 1.0 and s1 >= NCC_MATCH:
                    break
        elif torch_env is not None:
            path = "blind"
            score, w, off = blind(e, None, torch_env)
        else:
            score, w, off = -1.0, None, None
        res["audio_ncc"], res["path"], res["tempo"] = round(score, 4), path, tempo
        et = stretch(e, tempo)
        seg = 500  # 5 s sub-segments
        if score < NCC_MATCH and path == "text" and len(et) >= 2 * seg:
            # no single place matches the whole clip: match its 5 s pieces; two or more pieces at
            # different places of the archive are a splice
            sub = [(k,) + best_in(cands, et[k:k + seg]) for k in range(0, len(et) - seg + 1, seg)]
            good = [(k, w2, o2 - k * HOP / SR) for k, s2, w2, o2 in sub if s2 >= NCC_MATCH]
            if len(good) >= 2:
                k0, w, off = good[0]
                res["sub_matches"] = [{"from_s": round(k * HOP / SR, 1), "window": w2, "offset_s": round(o2, 2)} for k, w2, o2 in good]
                consistent = all(w2 == w and abs(o2 - off) <= 2.0 for _, w2, o2 in good)
                res.update(found=True, window=w, offset_s=round(off, 2), part=tx.get("id_steno"), consistent=consistent,
                           audio_ncc=round(max(s2 for _, s2, _, _ in sub), 4))
                if not consistent:
                    reasons.append("úseky klipu odpovídají různým místům archivu (sestřih)")
        if res["found"]:
            pass
        elif score >= NCC_MATCH:
            res.update(found=True, window=w, offset_s=round(off, 2), part=tx.get("id_steno"))
            sub = []
            for k in range(0, len(et) - seg + 1, seg):
                s2, w2, o2 = best_in(cands or [w], et[k:k + seg]) if path == "text" else best_in([w], et[k:k + seg])
                sub.append((s2, w2, (o2 - k * HOP / SR) if o2 is not None else None))
            good = [(w2, o2) for s2, w2, o2 in sub if s2 >= NCC_MATCH]
            consistent = all(w2 == w and abs(o2 - off) <= 2.0 for w2, o2 in good) and len(good) >= max(1, len(sub) - 1)
            res["consistent"] = bool(consistent)
            if not consistent:
                reasons.append("úseky klipu odpovídají různým místům archivu (sestřih)")
        else:
            reasons.append("zvuk klipu neodpovídá žádnému oknu archivu nad prahem 0,85")
            if tx.get("match") in (None, "not_found"):
                reasons.append("přepis klipu nebyl ve stenozáznamech nalezen")
            reasons.append(f"archiv pokrývá jen plénum {COVER[0]} až {COVER[1]}")
        res["seconds"] = round(time.time() - t0, 3)
        out.write(json.dumps(res, ensure_ascii=False) + "\n")
    out.close()


def cmd_score(a):
    truth = {t["id"]: t for t in map(json.loads, open(os.path.join(C, "truth.jsonl")))}
    res = {r["id"]: r for r in map(json.loads, open(os.path.join(C, a.result)))}
    groups = {}
    for cid, t in truth.items():
        r = res.get(cid)
        if r is None:
            continue
        g = groups.setdefault(t["group"], {"n": 0, "found": 0, "offset_err": [], "splice_flag": 0, "by_transform": {}, "secs": []})
        g["n"] += 1
        g["secs"].append(r.get("seconds", 0))
        correct = r["found"] and r["window"] in (t.get("window"), t.get("window2"))
        g["found"] += bool(correct) if t["group"] != "foreign" else (not r["found"])
        if correct and r.get("offset_s") is not None and t["group"] != "splice":
            g["offset_err"].append(abs(r["offset_s"] - t["offset_s"]))
        if r["found"] and r.get("consistent") is False:
            g["splice_flag"] += 1
        bt = g["by_transform"].setdefault(t["transform"], [0, 0])
        bt[0] += 1
        bt[1] += bool(correct) if t["group"] != "foreign" else (not r["found"])
    out = {"thresholds": {"ncc_match": NCC_MATCH, "splice_offset_s": 2.0}, "groups": {}}
    for name, g in groups.items():
        row = {"n": g["n"], ("rejected_pct" if name == "foreign" else "found_pct"): round(100 * g["found"] / g["n"], 1),
               "seconds_median": round(float(np.median(g["secs"])), 3),
               "by_transform_pct": {k: round(100 * v[1] / v[0], 1) for k, v in g["by_transform"].items()}}
        if g["offset_err"]:
            row["offset_error_median_s"] = round(float(np.median(g["offset_err"])), 2)
        row["flagged_as_splice_pct"] = round(100 * g["splice_flag"] / g["n"], 1)
        out["groups"][name] = row
    os.makedirs("recon", exist_ok=True)
    old = json.load(open("recon/uc35_clip.json")) if os.path.exists("recon/uc35_clip.json") else {}
    old[a.tag] = out
    json.dump(old, open("recon/uc35_clip.json", "w"), indent=1, ensure_ascii=False)
    print(json.dumps(out, indent=1, ensure_ascii=False))


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    sub.add_parser("build")
    p = sub.add_parser("asr")
    p.add_argument("--model", default="deepdml/faster-whisper-large-v3-turbo-ct2")
    p.add_argument("--out", default="asr.jsonl")
    p = sub.add_parser("audio")
    p.add_argument("--text", default="text.jsonl")
    p.add_argument("--out", default="result.jsonl")
    p.add_argument("--blind", action="store_true")
    p = sub.add_parser("score")
    p.add_argument("--result", default="result.jsonl")
    p.add_argument("--tag", default="turbo")
    a = ap.parse_args()
    {"build": cmd_build, "asr": cmd_asr, "audio": cmd_audio, "score": cmd_score}[a.cmd](a)


if __name__ == "__main__":
    main()

"""A0 of plan 2 (§5.2): one pass over AudioPSP 24.01 (CC0, LINDAT), no GPU.

For every quarter tar in audio/plan.json (from `psp audio plan`):
  1. `psp audio tar NAME` downloads and unpacks it (one connection, Range resume) and deletes the tar,
  2. every MP3 → 10 ms log-energy envelope (float16, same as R7b) in audio/env/<YYYY>/<name>.npy,
  3. picks from the plan: bona fide 10 s FLAC 48 kHz (audio/bona/), long-form MP3 (audio/longform/),
     clip material MP3 (audio/clipsrc/), ffprobe on 1 %,
  4. manifest lines → audio/manifest.jsonl, the quarter directory is deleted, done marker written.
Resumable: quarters with audio/done/<tar>.json are skipped. Run with `python -I` under nohup.
"""
import argparse
import json
import os
import shutil
import subprocess
import sys
import time
from concurrent.futures import ProcessPoolExecutor

import numpy as np

SR = 16000
HOP = 160
DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
A = os.path.join(DATA, "audio")
RESERVE = 40 << 30  # keep at least 40 GB free on the data disk (§5.1)


def envelope(x):
    n = len(x) // HOP
    fr = x[: n * HOP].reshape(n, HOP)
    return np.log(np.mean(fr * fr, axis=1) + 1e-8).astype(np.float16)


def process(job):
    path, f, picks, keep, probe = job
    out = {"name": f["name"], "archive": f["archive"], "date": f["date"], "from": f["from"], "to": f["to"],
           "id_steno": f.get("id_steno"), "obdobi": f.get("obdobi")}
    try:
        raw = subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-threads", "1", "-i", path, "-ac", "1", "-ar", str(SR),
                              "-f", "f32le", "-"], check=True, capture_output=True).stdout
        x = np.frombuffer(raw, dtype=np.float32)
        out["dur_s"] = round(len(x) / SR, 2)
        d = os.path.join(A, "env", f["date"][:4])
        os.makedirs(d, exist_ok=True)
        np.save(os.path.join(d, f["name"] + ".npy"), envelope(x))
        for p in picks:
            subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-y", "-threads", "1", "-ss", str(p["offset_s"]), "-t", "10",
                            "-i", path, "-ac", "1", "-ar", "48000", "-c:a", "flac", os.path.join(A, "bona", p["id"] + ".flac")],
                           check=True)
        for sub in keep:
            shutil.copy(path, os.path.join(A, sub, f["name"] + ".mp3"))
        if probe:
            pr = subprocess.run(["ffprobe", "-v", "error", "-show_entries", "stream=codec_name,sample_rate,channels,bit_rate",
                                 "-of", "json", path], check=True, capture_output=True, text=True).stdout
            out["probe"] = json.loads(pr).get("streams", [{}])[0]
    except Exception as e:  # recorded per file; the quarter goes on
        out["error"] = str(e)[:300]
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--psp", default="bin/psp-linux")
    ap.add_argument("--workers", type=int, default=6)
    ap.add_argument("--only", default="", help="comma-separated tar names (default all)")
    args = ap.parse_args()
    plan = json.load(open(os.path.join(A, "plan.json")))
    by_name = {f["name"]: f for f in plan["files"]}
    bona = {}
    for b in plan["bona"]:
        bona.setdefault(b["name"], []).append(b)
    longform, clipsrc, probe = set(plan["longform"]), set(plan["clipsrc"]), set(plan["probe"])
    for sub in ("env", "bona", "longform", "clipsrc", "done", "work"):
        os.makedirs(os.path.join(A, sub), exist_ok=True)
    only = set(filter(None, args.only.split(",")))
    for t in plan["tars"]:
        if only and t["name"] not in only:
            continue
        marker = os.path.join(A, "done", t["name"] + ".json")
        if os.path.exists(marker):
            continue
        free = shutil.disk_usage(A).free
        if free - 2 * t["size"] < RESERVE:  # tar + unpacked copy
            sys.exit(f"not enough space for {t['name']}: free {free >> 30} GB")
        t0 = time.time()
        subprocess.run([args.psp, "audio", "tar", t["name"], "--dir", os.path.join(A, "work"), "--plan", os.path.join(A, "plan.json")],
                       check=True)
        qdir = os.path.join(A, "work", t["name"][:-4])
        t_dl = time.time() - t0
        jobs = []
        for fn in sorted(os.listdir(qdir)):
            if not fn.endswith(".mp3"):
                continue
            name = fn[:-4]
            f = by_name.get(name, {"name": name, "archive": t["name"], "date": f"{name[:4]}-{name[4:6]}-{name[6:8]}",
                                   "from": "", "to": ""})
            keep = [s for s, sel in (("longform", longform), ("clipsrc", clipsrc)) if name in sel]
            jobs.append((os.path.join(qdir, fn), f, bona.get(name, []), keep, name in probe))
        with ProcessPoolExecutor(args.workers) as ex:
            rows = list(ex.map(process, jobs, chunksize=4))
        with open(os.path.join(A, "manifest.jsonl"), "a", encoding="utf-8") as mf:
            for r in rows:
                mf.write(json.dumps(r, ensure_ascii=False) + "\n")
        tarinfo = json.load(open(os.path.join(qdir, "_tar.json")))
        shutil.rmtree(qdir)
        durs = [r["dur_s"] for r in rows if "dur_s" in r]
        summary = {**tarinfo, "files": len(rows), "errors": sum(1 for r in rows if "error" in r),
                   "dur_out_of_838_840": sum(1 for d in durs if not 838 <= d <= 840.5),
                   "audio_h": round(sum(durs) / 3600, 1), "download_and_unpack_s": int(t_dl),
                   "decode_s": int(time.time() - t0 - t_dl)}
        json.dump(summary, open(marker, "w"))
        print(json.dumps(summary), flush=True)


if __name__ == "__main__":
    main()

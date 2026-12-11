"""UC33 §6.3 — training data for T1 from ParCzech4Speech segmented (webdataset tars on disk).

No audio is copied: manifests point at (shard, byte offset, size) of FLAC members inside the tars.
Steps: inspect dev (U1) → recon/pc4s_inspect.json; speakers of dev/test out of train (U4);
duration 1–30 s; drop the worst 5 % by wav2vec_rec_edit_dist / chars (threshold from dev, U3);
merge consecutive sentences of one utterance up to 28 s (80 %, seed 33); FLEURS cs train 3× (CC BY 4.0).
Outputs: $PSP_DATA/asr/train.jsonl, asr/dev.jsonl (1 000 dev segments, seed 33), recon/uc33_data.json.
CPU only: python -I ml/asr_ft/prep.py
"""
import collections
import csv
import hashlib
import io
import json
import os
import random
import re
import tarfile

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
PC = os.path.join(DATA, "pc4s", "data")
MAX_S, MIN_S, MAX_MERGED = 30.0, 1.0, 28.0
RE_TOK = re.compile(r"^(?P<utt>.+\.u\d+)\.p(?P<p>\d+)\.s(?P<s>\d+)\.w(?P<w>\d+)$")


def index_split(split):
    """[(shard, key, flac_offset, flac_size, meta)] in tar order."""
    out = []
    for fn in sorted(f for f in os.listdir(PC) if f.startswith(split + "-") and f.endswith(".tar")):
        cur = {}
        with tarfile.open(os.path.join(PC, fn)) as tf:
            for m in tf:
                if not m.isfile():
                    continue
                key, _, ext = m.name.partition(".")
                if ext == "json":
                    cur.setdefault(key, {})["meta"] = json.loads(tf.extractfile(m).read())
                else:
                    cur.setdefault(key, {})["audio"] = (m.offset_data, m.size, ext)
                c = cur.get(key, {})
                if "meta" in c and "audio" in c:
                    off, size, ext = c["audio"]
                    out.append({"shard": fn, "key": key, "offset": off, "size": size, "ext": ext, **c["meta"]})
                    del cur[key]
    return out


def tok(t):
    m = RE_TOK.match(t or "")
    return (m["utt"], int(m["p"]), int(m["s"])) if m else None


def follows(a, b):
    """b is the next sentence after a in the same utterance (same vert and speaker checked by caller)."""
    ta, tb = tok(a["end_token_id"]), tok(b["start_token_id"])
    if not ta or not tb or ta[0] != tb[0]:
        return False
    return (tb[1] == ta[1] and tb[2] == ta[2] + 1) or (tb[1] == ta[1] + 1 and tb[2] == 1)


def bad_ratio(r):
    return float(r.get("wav2vec_rec_edit_dist") or 0) / max(1, len(r.get("true_text") or ""))


def pct(xs, q):
    xs = sorted(xs)
    return xs[min(len(xs) - 1, int(q * len(xs)))] if xs else None


def main():
    rng = random.Random(33)
    dev, test = index_split("dev"), index_split("test")
    # U1: inspection of dev
    sr = None
    try:
        import soundfile as sf
        with open(os.path.join(PC, dev[0]["shard"]), "rb") as f:
            f.seek(dev[0]["offset"])
            sr = sf.info(io.BytesIO(f.read(dev[0]["size"]))).samplerate
    except Exception as e:  # recorded, not fatal
        sr = f"unknown: {e}"
    adj = sum(1 for a, b in zip(dev, dev[1:]) if a["vert"] == b["vert"] and a["speaker"] == b["speaker"] and follows(a, b))
    inspect = {"dev": {"segments": len(dev), "hours": round(sum(r["dur"] for r in dev) / 3600, 2)},
               "test": {"segments": len(test), "hours": round(sum(r["dur"] for r in test) / 3600, 2)},
               "card": {"dev": [5094, 10.14], "test": [11379, 20.63], "train": [682254, 1131]},
               "audio_ext": collections.Counter(r["ext"] for r in dev).most_common(), "sample_rate": sr,
               "key_example": dev[0]["key"], "fields": sorted(k for k in dev[0] if k not in ("shard", "offset", "size", "ext")),
               "dev_adjacent_pairs_in_tar_order": adj, "dev_adjacent_pct": round(100 * adj / max(1, len(dev) - 1), 1),
               "token_id_example": [dev[0]["start_token_id"], dev[0]["end_token_id"]],
               "dev_quantiles": {f: {q: pct([float(r.get(f) or 0) for r in dev], q) for q in (0.5, 0.9, 0.95, 0.99)}
                                 for f in ("seg_edit_dist", "align_edit_dist_max", "wav2vec_rec_edit_dist")}}
    thr = pct([bad_ratio(r) for r in dev], 0.95)
    inspect["U3_threshold_wav2vec_ratio_p95"] = thr
    # 20 dropped dev examples to read (U3), text only
    dropped_dev = [r for r in dev if bad_ratio(r) > thr]
    inspect["U3_dropped_examples"] = [{"true_text": r["true_text"], "wav2vec_rec": r.get("wav2vec_rec"), "dur": r["dur"]}
                                      for r in rng.sample(dropped_dev, min(20, len(dropped_dev)))]
    os.makedirs("recon", exist_ok=True)
    json.dump(inspect, open("recon/pc4s_inspect.json", "w"), indent=1, ensure_ascii=False)

    train = index_split("train")
    held = {r["speaker"] for r in dev + test}
    stats = collections.Counter()
    stats["train_segments_on_disk"] = len(train)
    stats["train_hours_on_disk_x100"] = int(100 * sum(r["dur"] for r in train) / 3600)
    keep = []
    for r in train:
        if r["speaker"] in held:
            stats["drop_heldout_speaker"] += 1
            continue
        if not MIN_S <= r["dur"] <= MAX_S:
            stats["drop_duration"] += 1
            continue
        if bad_ratio(r) > thr:
            stats["drop_wav2vec"] += 1
            continue
        keep.append(r)
    hours_left = sum(r["dur"] for r in keep) / 3600
    stats["hours_after_filters_x100"] = int(100 * hours_left)
    if hours_left < 600:  # §6.3/2: keep held-out speakers, split the test instead
        stats["heldout_speakers_kept_because_under_600h"] = 1
    # merge
    items, i = [], 0
    while i < len(keep):
        r = keep[i]
        group = [r]
        if rng.random() >= 0.2:
            while i + 1 < len(keep):
                n = keep[i + 1]
                if n["shard"] == r["shard"] and n["vert"] == r["vert"] and n["speaker"] == r["speaker"] and follows(group[-1], n) \
                        and sum(g["dur"] for g in group) + n["dur"] <= MAX_MERGED:
                    group.append(n)
                    i += 1
                else:
                    break
        i += 1
        items.append({"id": "pc4s:" + group[0]["shard"][:-4] + ":" + group[0]["key"],
                      "parts": [{"shard": g["shard"], "offset": g["offset"], "size": g["size"]} for g in group],
                      "text": " ".join(g["true_text"].strip() for g in group), "dur": round(sum(g["dur"] for g in group), 2)})
    stats["train_items_pc4s"] = len(items)
    stats["merged_items"] = sum(1 for it in items if len(it["parts"]) > 1)
    # FLEURS cs train, 3× (extracted once to WAV)
    fl = os.path.join(DATA, "fleurs", "data", "cs_cz")
    wavdir = os.path.join(DATA, "fleurs", "train_wav")
    if os.path.exists(os.path.join(fl, "train.tsv")):
        os.makedirs(wavdir, exist_ok=True)
        refs = {}
        for row in csv.reader(open(os.path.join(fl, "train.tsv"), encoding="utf-8"), delimiter="\t", quoting=csv.QUOTE_NONE):
            refs[row[1]] = (row[2], int(row[5]) / 16000 if len(row) > 5 and row[5].isdigit() else 0)
        with tarfile.open(os.path.join(fl, "audio", "train.tar.gz")) as tf:
            for m in tf:
                name = os.path.basename(m.name)
                if m.isfile() and name in refs and not os.path.exists(os.path.join(wavdir, name)):
                    with open(os.path.join(wavdir, name), "wb") as w:
                        w.write(tf.extractfile(m).read())
        n_fl = 0
        for name, (text, dur) in sorted(refs.items()):
            if os.path.exists(os.path.join(wavdir, name)):
                for k in range(3):
                    items.append({"id": f"fleurs:{name}:{k}", "file": os.path.join(wavdir, name), "text": text, "dur": round(dur, 2)})
                n_fl += 1
        stats["fleurs_train_files"] = n_fl
        stats["fleurs_hours_x100"] = int(100 * sum(d for _, d in refs.values()) / 3600)
    rng.shuffle(items)
    os.makedirs(os.path.join(DATA, "asr"), exist_ok=True)
    with open(os.path.join(DATA, "asr", "train.jsonl"), "w", encoding="utf-8") as f:
        for it in items:
            f.write(json.dumps(it, ensure_ascii=False) + "\n")
    devsel = rng.sample(dev, 1000)
    with open(os.path.join(DATA, "asr", "dev.jsonl"), "w", encoding="utf-8") as f:
        for r in devsel:
            f.write(json.dumps({"id": "pc4s:" + r["shard"][:-4] + ":" + r["key"],
                                "parts": [{"shard": r["shard"], "offset": r["offset"], "size": r["size"]}],
                                "text": r["true_text"], "dur": r["dur"], "speaker": r["speaker"]}, ensure_ascii=False) + "\n")
    h = {n: hashlib.sha256(open(os.path.join(DATA, "asr", n), "rb").read()).hexdigest() for n in ("train.jsonl", "dev.jsonl")}
    out = {**{k: v for k, v in stats.items()}, "train_items_total": len(items),
           "train_hours_total": round(sum(it["dur"] for it in items) / 3600, 1), "heldout_speakers": len(held),
           "wav2vec_threshold": thr, "sha256": h,
           "voxpopuli": "not mixed (U5 open); FLEURS cs_cz train CC BY 4.0 mixed 3x"}
    json.dump(out, open("recon/uc33_data.json", "w"), indent=1)
    print(json.dumps(out))


if __name__ == "__main__":
    main()

"""R7b — clip → archive microtest (S3): can a re-encoded clip be traced to its steno part and MP3 offset?

16 clips (seed 16): 6 faithful 30 s excerpts × 2 encodings (AAC 128k; MP3 64k @16 kHz),
2 splices (two non-adjacent passages joined), 2 "foreign" clips (speech not in the searched index:
a different day, 2018-02-27). The searched archive = all parts of 2023-05-31.
Text path: Whisper transcript → word-trigram overlap with each part → best part.
Audio path: 10 ms log-energy envelope, normalised cross-correlation against every window of the day;
5 s sub-segments checked for consistency (splice detection). chromaprint/fpcalc is not installed on the VM.
Nothing is labelled fake: the output only records what the tools return.
usage: python -I run.py
"""
import json
import os
import random
import sys
import tempfile
import time

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import common as C  # noqa: E402

DAY, PERIOD, FOREIGN_DAY = "2023-05-31", "2021ps", "2018-02-27"
HOP = 160  # 10 ms at 16 kHz
TEXT_FOUND = 0.25  # share of clip trigrams present in the best part
NCC_FOUND = 0.5


def envelope(x):
    n = len(x) // HOP
    fr = x[: n * HOP].reshape(n, HOP)
    e = np.log(np.mean(fr * fr, axis=1) + 1e-8)
    return e.astype(np.float64)


def ncc(long, short):
    """Normalised cross-correlation of `short` sliding over `long` (valid positions)."""
    m = len(short)
    if len(long) < m:
        return np.array([-1.0])
    s = (short - short.mean()) / (short.std() + 1e-9)
    nfft = 1 << int(np.ceil(np.log2(len(long) + m)))
    corr = np.fft.irfft(np.fft.rfft(long, nfft) * np.conj(np.fft.rfft(s, nfft)), nfft)[: len(long) - m + 1]
    c1 = np.concatenate([[0], np.cumsum(long)])
    c2 = np.concatenate([[0], np.cumsum(long * long)])
    mu = (c1[m:] - c1[:-m]) / m
    var = np.maximum((c2[m:] - c2[:-m]) / m - mu * mu, 1e-9)
    return corr / (m * np.sqrt(var))


def trigrams(words):
    return {tuple(words[i:i + 3]) for i in range(len(words) - 2)}


def main():
    rng = random.Random(16)
    tmp = tempfile.mkdtemp(prefix="psp_clips_")
    wins = C.day_windows(DAY)
    speeches = C.load_steno(PERIOD, wins[0]["schuze"])
    parts = {w["cast"]: C.norm_words(C.strip_notes(C.part_text(speeches, w["cast"]))) for w in wins}
    part_tri = {k: trigrams(v) for k, v in parts.items()}
    win_env = {w["name"]: envelope(C.decode(w["file"])) for w in wins}
    by_cast = {w["cast"]: w for w in wins}

    clips = []
    # 6 faithful × 2 encodings
    for i in range(6):
        w = rng.choice(wins)
        off = rng.uniform(130, 690)
        for codec, ext in (("aac128", "m4a"), ("mp3_64_16k", "mp3")):
            p = os.path.join(tmp, f"faithful{i}_{codec}.{ext}")
            C.encode(w["file"], p, off, 30, codec)
            clips.append({"id": f"faithful{i}_{codec}", "kind": "faithful", "codec": codec, "path": p,
                          "truth": {"window": w["name"], "cast": w["cast"], "offset_s": round(off, 2)}})
    # 2 splices: same dominant speaker in two non-adjacent parts if available
    dom = {}
    for w in wins:
        sp = [s for s in speeches if s["cast"] == w["cast"] and s["id_osoba"]]
        tot = sum(len(s["text"]) for s in sp) or 1
        best = max(sp, key=lambda s: len(s["text"]), default=None)
        if best and len(best["text"]) / tot >= 0.7:
            dom.setdefault(best["id_osoba"], []).append(w)
    pairs = [(a, b) for ws in dom.values() for a in ws for b in ws if b["cast"] - a["cast"] >= 2]
    same_speaker = bool(pairs)
    if not pairs:
        pairs = [(a, b) for a in wins for b in wins if b["cast"] - a["cast"] >= 2]
    for i in range(2):
        a, b = rng.choice(pairs)
        oa, ob = rng.uniform(150, 650), rng.uniform(150, 650)
        xa, xb = C.decode(a["file"], oa, 15), C.decode(b["file"], ob, 15)
        wav = os.path.join(tmp, f"splice{i}.wav")
        C.write_wav_float(wav, np.concatenate([xa, xb]))
        p = os.path.join(tmp, f"splice{i}_aac128.m4a")
        C.encode(wav, p, 0, 30, "aac128")
        clips.append({"id": f"splice{i}_aac128", "kind": "splice", "codec": "aac128", "path": p, "same_speaker": same_speaker,
                      "truth": {"first": {"window": a["name"], "cast": a["cast"], "offset_s": round(oa, 2)},
                                "second": {"window": b["name"], "cast": b["cast"], "offset_s": round(ob, 2)}}})
    # 2 foreign
    fw = C.day_windows(FOREIGN_DAY)
    for i in range(2):
        w = rng.choice(fw)
        off = rng.uniform(130, 690)
        p = os.path.join(tmp, f"foreign{i}_aac128.m4a")
        C.encode(w["file"], p, off, 30, "aac128")
        clips.append({"id": f"foreign{i}_aac128", "kind": "foreign", "codec": "aac128", "path": p,
                      "truth": {"note": f"parliament speech from {FOREIGN_DAY}, not in the searched index ({DAY})"}})

    model = C.whisper()
    results = []
    for c in clips:
        t0 = time.time()
        x = C.decode(c["path"])
        hyp = C.norm_words(C.transcribe(model, x))
        tri = trigrams(hyp)
        scores = {k: (len(tri & v) / len(tri) if tri else 0.0) for k, v in part_tri.items()}
        best_cast = max(scores, key=scores.get)
        text_found = scores[best_cast] >= TEXT_FOUND
        t_text = time.time() - t0
        # audio path on the found part's window (offset), plus 5 s sub-segments against all windows (splice)
        env = envelope(x)
        r = {"id": c["id"], "kind": c["kind"], "codec": c["codec"], "truth": c["truth"],
             "text": {"best_cast": best_cast, "score": round(scores[best_cast], 3), "found": text_found,
                      "url": f"https://www.psp.cz/eknih/{PERIOD}/stenprot/{by_cast[best_cast]['schuze']:03d}schuz/s{by_cast[best_cast]['schuze']:03d}{best_cast:03d}.htm"}}
        if text_found:
            wn = by_cast[best_cast]["name"]
            cc = ncc(win_env[wn], env)
            k = int(np.argmax(cc))
            r["audio"] = {"window": wn, "offset_s": round(k * HOP / C.SR, 2), "ncc": round(float(cc[k]), 3), "found": float(cc[k]) >= NCC_FOUND}
        else:
            r["audio"] = {"found": False, "note": "not searched: text path returned 'nenalezeno'"}
        segs = []
        seg = 500  # 5 s in 10 ms frames
        for s0 in range(0, len(env) - seg + 1, seg):
            e = env[s0:s0 + seg]
            best = (None, -1.0, 0)
            for wn, we in win_env.items():
                cc = ncc(we, e)
                k = int(np.argmax(cc))
                if cc[k] > best[1]:
                    best = (wn, float(cc[k]), k)
            segs.append({"seg_start_s": s0 / 100, "window": best[0], "offset_s": round(best[2] / 100, 2), "ncc": round(best[1], 3)})
        consistent = all(a["window"] == b["window"] and abs((b["offset_s"] - a["offset_s"]) - 5.0) <= 0.5
                         for a, b in zip(segs, segs[1:]))
        strong = [s for s in segs if s["ncc"] >= NCC_FOUND]
        r["segments"] = segs
        r["splice_detected"] = (not consistent) and len(strong) == len(segs)
        r["acoustic_all_segments_strong"] = len(strong) == len(segs)
        if c["kind"] == "faithful":
            r["correct_part"] = text_found and best_cast == c["truth"]["cast"]
            if r["audio"].get("found"):
                r["offset_error_s"] = round(abs(r["audio"]["offset_s"] - c["truth"]["offset_s"]), 2) if r["audio"]["window"] == c["truth"]["window"] else None
        if c["kind"] == "foreign":
            r["correctly_not_found"] = (not text_found) and not r["acoustic_all_segments_strong"]
        r["seconds"] = round(time.time() - t0, 2)
        r["seconds_text_path"] = round(t_text, 2)
        results.append(r)
        print(c["id"], r["text"]["found"], r["text"]["score"], r.get("offset_error_s"), r["splice_detected"])
    fa = [r for r in results if r["kind"] == "faithful"]
    summary = {
        "faithful_found_text": sum(r["text"]["found"] for r in fa), "faithful_correct_part": sum(r["correct_part"] for r in fa), "faithful_total": len(fa),
        "faithful_offset_errors_s": [r.get("offset_error_s") for r in fa],
        "splices_detected": sum(r["splice_detected"] for r in results if r["kind"] == "splice"),
        "faithful_false_splice": sum(r["splice_detected"] for r in fa),
        "foreign_correctly_not_found": sum(r.get("correctly_not_found", False) for r in results if r["kind"] == "foreign"),
        "mean_seconds_per_clip": round(float(np.mean([r["seconds"] for r in results])), 2),
        "thresholds": {"text_trigram_share": TEXT_FOUND, "ncc": NCC_FOUND},
        "splice_same_speaker_available": same_speaker,
    }
    json.dump({"summary": summary, "clips": results, "method": __doc__}, open(os.path.join(C.DATA, "recon", "clipmatch.json"), "w"), ensure_ascii=False, indent=2)
    print(json.dumps(summary))


if __name__ == "__main__":
    main()

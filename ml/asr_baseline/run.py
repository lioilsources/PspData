"""R7a — ASR microtest: faster-whisper large-v3-turbo vs. stenographic record.

9 consecutive windows of one day; from each window only the 10-minute span of its steno part
(offset 120 s, formula from R5) is kept and concatenated. WER/CER over the whole run after
trimming the first and last 100 words. Repeated on one 2018 window.
usage: python -I run.py
"""
import collections
import json
import os
import sys
import time

import jiwer
import numpy as np

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import common as C  # noqa: E402

PART_OFFSET, PART_LEN, TRIM = 120.0, 600.0, 100


def run_case(model, day, period, windows):
    audio = np.concatenate([C.decode(w["file"], PART_OFFSET, PART_LEN) for w in windows])
    speeches = C.load_steno(period, windows[0]["schuze"])
    ref_raw = "\n".join(C.part_text(speeches, w["cast"]) for w in windows)
    ref_words = C.norm_words(C.strip_notes(ref_raw))
    t0 = time.time()
    hyp_raw = C.transcribe(model, audio)
    elapsed = time.time() - t0
    hyp_words = C.norm_words(hyp_raw)
    ref_t, hyp_t = ref_words[TRIM:-TRIM], hyp_words[TRIM:-TRIM]
    ref_s, hyp_s = " ".join(ref_t), " ".join(hyp_t)
    wo = jiwer.process_words(ref_s, hyp_s)
    cer = jiwer.cer(ref_s, hyp_s)
    subs = collections.Counter()
    diffs = []
    for chunk in wo.alignments[0]:
        r = ref_t[chunk.ref_start_idx:chunk.ref_end_idx]
        h = hyp_t[chunk.hyp_start_idx:chunk.hyp_end_idx]
        if chunk.type == "substitute":
            for a, b in zip(r, h):
                subs[(a, b)] += 1
        if chunk.type != "equal" and max(len(r), len(h)) >= 5:
            ctx_l = ref_t[max(0, chunk.ref_start_idx - 6):chunk.ref_start_idx]
            ctx_r = ref_t[chunk.ref_end_idx:chunk.ref_end_idx + 6]
            diffs.append({"type": chunk.type, "context_before": " ".join(ctx_l), "steno": " ".join(r), "asr": " ".join(h), "context_after": " ".join(ctx_r)})
    numerals = sum(n for (a, b), n in subs.items() if any(ch.isdigit() for ch in a + b))
    dur = len(audio) / C.SR
    return {
        "day": day, "period": period, "windows": [w["name"] for w in windows],
        "parts": [f'{w["schuze"]}/{w["cast"]} {w["part_range"]}' for w in windows],
        "audio_seconds": round(dur, 1), "transcribe_seconds": round(elapsed, 1), "rtf": round(elapsed / dur, 4),
        "ref_words": len(ref_t), "hyp_words": len(hyp_t),
        "wer": round(wo.wer, 4), "cer": round(cer, 4),
        "substitutions": wo.substitutions, "deletions": wo.deletions, "insertions": wo.insertions, "hits": wo.hits,
        "substitutions_with_digits": numerals,
        "top30_substitutions": [{"steno": a, "asr": b, "n": n} for (a, b), n in subs.most_common(30)],
        "diff_examples_first10_len_ge5": diffs[:10], "diff_regions_len_ge5": len(diffs),
        "hyp_sample_first_400_chars": hyp_raw[:400],
    }


def main():
    model = C.whisper()
    out = {"model": C.WHISPER + " (CTranslate2, float16, beam 5, VAD on, language cs)",
           "method": "9 consecutive windows; each cut to [120 s, 720 s] = its steno part (window starts 2 min before the part); "
                     "reference = text of the same parts without notes in parentheses; lowercase, no punctuation; "
                     "first/last 100 words trimmed; WER/CER over the whole run. Audio from AudioPSP 24.01 (CC0), "
                     "since psp.cz robots.txt disallows *.mp3."}
    def full(w):  # part spans the full 10 minutes
        a, b = w["part_range"].split("-")
        m = lambda t: int(t.split(":")[0]) * 60 + int(t.split(":")[1])
        return m(b) - m(a) == 10
    w = C.day_windows("2023-05-31")
    out["current_parts_full_10min"] = all(full(x) for x in w[:9])
    out["current"] = run_case(model, "2023-05-31", "2021ps", w[:9])
    w18 = [w for w in C.day_windows("2018-02-27") if full(w)]
    out["y2018"] = run_case(model, "2018-02-27", "2017ps", w18[1:2])
    json.dump(out, open(os.path.join(C.DATA, "recon", "asr_baseline.json"), "w"), ensure_ascii=False, indent=2)
    print(json.dumps({k: {kk: v[kk] for kk in ("wer", "cer", "rtf", "ref_words")} for k, v in out.items() if isinstance(v, dict)}))


if __name__ == "__main__":
    main()

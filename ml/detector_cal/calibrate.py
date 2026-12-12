"""UC39 §11.1/5–6 — false alarms on genuine parliament speech, thresholds and logistic calibration (CPU).

Reads $PSP_DATA/det/scores.jsonl from score.py. Score s = P(bona fide); "flagged" = s < threshold.
- check vs R7c (seed-32 segments): flagged share at the default 0.5, per group and form;
- genuine speech: FPR at 0.5 by year × form × detector (aggregates only, no names);
- thresholds giving FPR ≤ 1 % and ≤ 0.1 % on genuine parliament speech, TPR on the public spoof sets at them;
- Czech synthetic speech (MLAAD) at the same thresholds, per TTS system, with FLEURS cs as genuine control;
- K1: logistic calibration of logit(s) fitted on half the data (genuine split by sitting day, spoof by id hash),
  ECE (10 bins) on the other half.
Writes recon/detector_calibration.json.
"""
import collections
import hashlib
import json
import math
import os

import numpy as np

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
R7C = {"W2V2-AASIST": {"orig": 73.2, "aac128": 73.5}, "XLSR-SLS": {"orig": 14.3, "aac128": 19.7}}


# SpeechAntiSpoofingBenchmarks parquet labels: 0 = bona fide, 1 = spoof (ASVspoof 2019 LA eval has
# ~10 % bona fide: 479 of 4921 here, all with p_bona ≈ 1)
BONA = ("bonafide", "bona-fide", "real", "0")
SPOOF = ("spoof", "fake", "1")
# evaluation only: never in the calibration fit (MLAAD is CC BY-NC, and it has to stay an unseen test)
EVAL_ONLY = ("r7c", "mlaad_cs", "fleurs_cs")


def logit(p):
    p = np.clip(np.asarray(p, dtype=np.float64), 1e-7, 1 - 1e-7)
    return np.log(p / (1 - p))


def half(key):
    return int(hashlib.sha256(key.encode()).hexdigest()[:2], 16) < 128


def ece(prob, y, bins=10):
    prob, y = np.asarray(prob), np.asarray(y)
    e = 0.0
    for b in range(bins):
        m = (prob >= b / bins) & (prob < (b + 1) / bins if b < bins - 1 else prob <= 1)
        if m.any():
            e += m.mean() * abs(prob[m].mean() - y[m].mean())
    return round(float(e), 4)


def main():
    rows = [json.loads(l) for l in open(os.path.join(DATA, "det", "scores.jsonl"))]
    plan = json.load(open(os.path.join(DATA, "audio", "plan.json")))
    day = {b["id"]: b["date"] for b in plan["bona"]}
    g = collections.defaultdict(list)
    for r in rows:
        g[(r["set"], r["det"], r["form"])].append(r)
    out = {"score": "P(bona fide) from the detector's log-softmax; flagged = below threshold",
           "check_r7c": {}, "genuine_fpr_default": {}, "thresholds": {}, "czech_synthetic": {}, "calibration": {}, "counts": {}}
    for (s, d, f), rs in sorted(g.items()):
        out["counts"][f"{s}|{d}|{f}"] = len(rs)
    # check
    for d in R7C:
        for f in ("orig", "aac128"):
            rs = g.get(("r7c", d, f), [])
            if not rs:
                continue
            by = collections.defaultdict(list)
            for r in rs:
                by["all"].append(r["p_bona"] < 0.5)
                by[r["year"]].append(r["p_bona"] < 0.5)
            res = {k: round(100 * float(np.mean(v)), 1) for k, v in by.items()}
            res["r7c_all"] = R7C[d][f]
            res["within_1pt"] = abs(res["all"] - R7C[d][f]) <= 1.0
            out["check_r7c"][f"{d}|{f}"] = res
    dets = sorted({r["det"] for r in rows})
    forms = sorted({r["form"] for r in rows if r["set"] == "bona"})
    for d in dets:
        for f in forms:
            bona = g.get(("bona", d, f), [])
            if not bona:
                continue
            s = np.array([r["p_bona"] for r in bona])
            by_year = collections.defaultdict(list)
            for r in bona:
                by_year[r["year"]].append(r["p_bona"] < 0.5)
            out["genuine_fpr_default"][f"{d}|{f}"] = {
                "n": len(bona), "fpr_pct": round(100 * float(np.mean(s < 0.5)), 2),
                "by_year_pct": {y: round(100 * float(np.mean(v)), 1) for y, v in sorted(by_year.items())},
                "p_bona_quantiles": {q: round(float(np.quantile(s, q)), 4) for q in (0.001, 0.01, 0.05, 0.25, 0.5)}}
            th = {}
            for fpr in (0.01, 0.001):
                t = float(np.quantile(s, fpr))  # below t: at most `fpr` of genuine speech flagged
                tp = {}
                for sp in ("asvspoof2019_la", "inthewild"):
                    rs = g.get((sp, d, f), [])
                    sc = np.array([r["p_bona"] for r in rs if r["label"] in SPOOF])
                    gen = np.array([r["p_bona"] for r in rs if r["label"] in BONA])
                    if len(sc):
                        tp[sp] = {"tpr_pct": round(100 * float(np.mean(sc < t)), 2), "n_spoof": int(len(sc)),
                                  "own_bonafide_fpr_pct": round(100 * float(np.mean(gen < t)), 2) if len(gen) else None}
                cs = g.get(("mlaad_cs", d, f), [])
                if cs:
                    by = collections.defaultdict(list)
                    for r in cs:
                        by[r["attack"]].append(r["p_bona"] < t)
                    fl = [r["p_bona"] < t for r in g.get(("fleurs_cs", d, f), [])]
                    out["czech_synthetic"].setdefault(f"{d}|{f}", {})[f"fpr_{fpr}"] = {
                        "threshold": round(t, 6), "n_spoof": len(cs),
                        "tpr_pct": round(100 * float(np.mean([r["p_bona"] < t for r in cs])), 2),
                        "by_tts_pct": {k: round(100 * float(np.mean(v)), 1) for k, v in sorted(by.items())},
                        "n_fleurs": len(fl), "fleurs_fpr_pct": round(100 * float(np.mean(fl)), 2) if fl else None}
                th[f"fpr_{fpr}"] = {"threshold": round(t, 6), "spoof_sets": tp}
            out["thresholds"][f"{d}|{f}"] = th
        # K1: one logistic calibration per detector over all forms; y = 1 bona fide
        fit_x, fit_y, ev_x, ev_y = [], [], [], []
        for (s, dd, f), rs in g.items():
            if dd != d or s in EVAL_ONLY:
                continue
            for r in rs:
                y = 1 if (s == "bona" or r["label"] in BONA) else 0
                key = day.get(r["id"], "") if s == "bona" else s + r["id"]
                (fit_x if half(key) else ev_x).append(r["p_bona"])
                (fit_y if half(key) else ev_y).append(y)
        if len(set(fit_y)) == 2:
            from sklearn.linear_model import LogisticRegression
            lr = LogisticRegression().fit(logit(fit_x).reshape(-1, 1), fit_y)
            a, b = float(lr.coef_[0][0]), float(lr.intercept_[0])
            cal = 1 / (1 + np.exp(-(a * logit(ev_x) + b)))
            out["calibration"][d] = {"formula": "P(bona fide) = 1 / (1 + exp(-(a * logit(s) + b)))", "a": round(a, 5), "b": round(b, 5),
                                     "fit_n": len(fit_y), "eval_n": len(ev_y), "ece_raw": ece(ev_x, ev_y), "ece_calibrated": ece(cal, ev_y)}
    out["not_measured"] = ["own Czech synthesis of parliament-like speech (E5)",
                           "per-speaker and per-gender FPR: needs speaker attribution of 2013ps/2017ps parts (H0)"]
    os.makedirs("recon", exist_ok=True)
    json.dump(out, open("recon/detector_calibration.json", "w"), indent=1, ensure_ascii=False)
    print(json.dumps({k: out[k] for k in ("check_r7c", "calibration")}, indent=1))


if __name__ == "__main__":
    main()

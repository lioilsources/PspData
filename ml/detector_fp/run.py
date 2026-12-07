"""R7c — false-alarm rate of synthetic-speech detectors on genuine parliament speech (S4).

Detectors (Pravdoměr PRAVDOMER_MODELS.md §7): W2V2-AASIST and XLSR-SLS, ONNX exports from
SpeechAntiSpoofingBenchmarks (MIT). Input = first 64,600 samples (16 kHz) of each segment, as in the model
cards; output log-softmax, index 1 = bona fide; default decision = argmax.
600 random 10 s segments (seed 32): 300 from 2023 days, 300 from 2018-02-27; each scored on the original
MP3 and after an AAC 128 kb/s re-encode. No synthetic speech is produced. Nothing is labelled fake:
the output only records what the detectors return.
usage: python -I run.py
"""
import glob
import json
import os
import random
import sys
import tempfile

import numpy as np
import onnxruntime as ort

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import common as C  # noqa: E402

N_PER_GROUP, CUT = 300, 64600
DETECTORS = {
    "W2V2-AASIST": "/srv/hf/hub/models--SpeechAntiSpoofingBenchmarks--W2V2-AASIST/snapshots/*/w2v2-aasist.onnx",
    "XLSR-SLS": "/srv/hf/hub/models--SpeechAntiSpoofingBenchmarks--XLSR-SLS/snapshots/*/xlsr-sls.onnx",
}


def segments(rng):
    groups = {"2023": glob.glob(os.path.join(C.DATA, "raw", "audio_sample", "audioPSP-2023-Q2", "*", "*.mp3")),
              "2018": glob.glob(os.path.join(C.DATA, "raw", "audio_sample", "audioPSP-2018-Q1", "*", "*.mp3"))}
    out = []
    for g, files in groups.items():
        files.sort()
        for i in range(N_PER_GROUP):
            out.append({"group": g, "file": rng.choice(files), "start": round(rng.uniform(0, 828), 2)})
    return out


def main():
    try:
        ort.preload_dlls()  # CUDA/cuDNN from the torch wheels in the same venv
    except Exception as e:  # noqa: BLE001
        print("preload_dlls:", e)
    rng = random.Random(32)
    segs = segments(rng)
    tmp = tempfile.mkdtemp(prefix="psp_det_")
    audio = {"mp3_orig": [], "aac128": []}
    for i, s in enumerate(segs):
        audio["mp3_orig"].append(C.decode(s["file"], s["start"], 10))
        p = os.path.join(tmp, f"s{i}.m4a")
        C.encode(s["file"], p, s["start"], 10, "aac128")
        audio["aac128"].append(C.decode(p))
        os.remove(p)

    def window(x):
        if len(x) >= CUT:
            return x[:CUT]
        return np.tile(x, CUT // max(len(x), 1) + 1)[:CUT]

    res = {"method": __doc__, "segments": len(segs), "detectors": {}}
    for name, pat in DETECTORS.items():
        path = glob.glob(pat)[0]
        sess = ort.InferenceSession(path, providers=["CUDAExecutionProvider", "CPUExecutionProvider"])
        if sess.get_providers()[0] != "CUDAExecutionProvider":
            raise SystemExit(f"{name}: CUDAExecutionProvider not active ({sess.get_providers()}), refusing CPU fallback")
        det = {"onnx": path.split("/hub/")[1], "provider": sess.get_providers()[0], "onnxruntime": ort.__version__, "by_codec": {}}
        for codec, xs in audio.items():
            scores = []
            for b in range(0, len(xs), 16):
                batch = np.stack([window(x) for x in xs[b:b + 16]]).astype(np.float32)
                logits = sess.run(None, {"wav": batch})[0]
                p = np.exp(logits - logits.max(axis=1, keepdims=True))
                p = p / p.sum(axis=1, keepdims=True)
                scores.extend(p[:, 1].tolist())  # P(bona fide)
            scores = np.array(scores)
            groups = np.array([s["group"] for s in segs])
            d = {}
            for g in ("all", "2023", "2018"):
                sel = scores if g == "all" else scores[groups == g]
                d[g] = {"n": int(len(sel)), "flagged_synthetic_share": round(float(np.mean(sel < 0.5)), 4),
                        "p_bonafide_quantiles": {q: round(float(np.quantile(sel, float(q))), 4) for q in ("0.01", "0.05", "0.25", "0.5", "0.75", "0.95")},
                        "histogram_p_bonafide_10bins": np.histogram(sel, bins=10, range=(0, 1))[0].tolist()}
            det["by_codec"][codec] = d
            print(name, codec, d["all"]["flagged_synthetic_share"], d["2023"]["flagged_synthetic_share"], d["2018"]["flagged_synthetic_share"])
        res["detectors"][name] = det
    json.dump(res, open(os.path.join(C.DATA, "recon", "detector_fp.json"), "w"), ensure_ascii=False, indent=2)


if __name__ == "__main__":
    main()

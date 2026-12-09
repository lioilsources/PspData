"""UC36 §8.2/U12 — export the best student to ONNX, dynamic int8 for CPU, check label agreement and CPU speed.

Agreement ONNX(int8) vs PyTorch on test-A (gate ≥ 99 %), speeches/s and peak RSS on 2 threads
(run inside a container limited to 2 CPUs / 4 GB for the U12 number). Writes recon/uc36_onnx.json.
usage: python -I ml/stance_distill/export.py --student mmbert [--n 500] [--threads 2]
"""
import argparse
import json
import os
import resource
import sys
import time

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from train import DATA, LABELS, STUDENTS, encode, jl  # noqa: E402


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--student", required=True, choices=list(STUDENTS))
    ap.add_argument("--n", type=int, default=500)
    ap.add_argument("--threads", type=int, default=2)
    a = ap.parse_args()
    import onnxruntime as ort
    import torch
    from onnxruntime.quantization import QuantType, quantize_dynamic
    from transformers import AutoModelForSequenceClassification, AutoTokenizer
    torch.set_num_threads(a.threads)
    base, max_len, _, _, _ = STUDENTS[a.student]
    head_tail = a.student == "xlmr"
    d = os.path.join(DATA, "models", "stance-psp", a.student)
    best = os.path.join(d, "best")
    tok = AutoTokenizer.from_pretrained(best)
    model = AutoModelForSequenceClassification.from_pretrained(best, torch_dtype=torch.float32).eval()
    rows = [r for r in jl(os.path.join(DATA, "stance", "data.jsonl")) if r["split"] == "test-A"][: a.n]
    onnx_p, q_p = os.path.join(d, "model.onnx"), os.path.join(d, "model.int8.onnx")
    dummy = encode(tok, [rows[0]["input"]], max_len, head_tail)
    torch.onnx.export(model, (dummy["input_ids"], dummy["attention_mask"]), onnx_p, input_names=["input_ids", "attention_mask"],
                      output_names=["logits"], dynamic_axes={"input_ids": {0: "b", 1: "t"}, "attention_mask": {0: "b", 1: "t"}, "logits": {0: "b"}},
                      opset_version=17, dynamo=False)  # TorchScript exporter: no onnxscript dependency
    quantize_dynamic(onnx_p, q_p, weight_type=QuantType.QInt8)
    so = ort.SessionOptions()
    so.intra_op_num_threads = a.threads
    sess = ort.InferenceSession(q_p, so, providers=["CPUExecutionProvider"])
    agree, t_onnx = [], 0.0
    for r in rows:
        b = encode(tok, [r["input"]], max_len, head_tail)
        with torch.no_grad():
            pt = model(**b).logits.numpy().argmax(1)[0]
        t0 = time.time()
        ox = sess.run(None, {"input_ids": b["input_ids"].numpy(), "attention_mask": b["attention_mask"].numpy()})[0].argmax(1)[0]
        t_onnx += time.time() - t0
        agree.append(pt == ox)
    res = {"student": base, "n": len(rows), "threads": a.threads, "label_agreement_int8_vs_torch_pct": round(100 * float(np.mean(agree)), 2),
           "gate_99": float(np.mean(agree)) >= 0.99, "cpu_int8_speeches_per_s": round(len(rows) / t_onnx, 2),
           "peak_rss_mb": round(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024, 1),
           "onnx_mb": round(os.path.getsize(q_p) / 2**20, 1), "labels": LABELS}
    agg = json.load(open("recon/uc36_onnx.json")) if os.path.exists("recon/uc36_onnx.json") else {}
    agg[a.student] = res
    json.dump(agg, open("recon/uc36_onnx.json", "w"), indent=1)
    print(json.dumps(res))


if __name__ == "__main__":
    main()

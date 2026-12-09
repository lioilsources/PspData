"""UC36 §8.2/U12 — export the best student to ONNX, dynamic int8 for CPU, check label agreement and CPU speed.

Agreement ONNX(int8) vs PyTorch on test-A (gate ≥ 99 %), speeches/s and peak RSS on 2 threads
(run inside a container limited to 2 CPUs / 4 GB for the U12 number). Writes recon/uc36_onnx.json.
usage: python -I ml/stance_distill/export.py --student mmbert [--n 500] [--threads 2]
       python -I ml/stance_distill/export.py --student mmbert --bench-only   (fresh process, no PyTorch model:
       CPU speed and peak RSS of the int8 model alone; run under `taskset -c 0,1` for the U12 number)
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
    ap.add_argument("--bench-only", action="store_true", help="measure an exported model without loading PyTorch weights")
    ap.add_argument("--variant", choices=["int8", "fp32"], default="int8", help="--bench-only: which ONNX file")
    a = ap.parse_args()
    if a.bench_only:
        return bench(a)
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
    import shutil
    import tempfile

    import onnx
    tmp = tempfile.mkdtemp(dir=d)
    try:
        # a model over 2 GB is written with one external file per tensor: export to a temp dir,
        # then save next to the other files with all weights in model.onnx.data
        torch.onnx.export(model, (dummy["input_ids"], dummy["attention_mask"]), os.path.join(tmp, "model.onnx"),
                          input_names=["input_ids", "attention_mask"], output_names=["logits"],
                          dynamic_axes={"input_ids": {0: "b", 1: "t"}, "attention_mask": {0: "b", 1: "t"}, "logits": {0: "b"}},
                          opset_version=17, dynamo=False)  # TorchScript exporter: no onnxscript dependency
        m = onnx.load(os.path.join(tmp, "model.onnx"))
        for f in ("model.onnx", "model.onnx.data"):
            if os.path.exists(os.path.join(d, f)):
                os.remove(os.path.join(d, f))
        onnx.save_model(m, onnx_p, save_as_external_data=True, all_tensors_to_one_file=True, location="model.onnx.data",
                        size_threshold=1024)
        del m
    finally:
        shutil.rmtree(tmp)
    # per-channel weights: on mmBERT 77 % label agreement vs 69 % per-tensor (100 test-A speeches); still below the gate
    quantize_dynamic(onnx_p, q_p, weight_type=QuantType.QInt8, per_channel=True)
    so = ort.SessionOptions()
    so.intra_op_num_threads = a.threads
    sessions = {"int8": ort.InferenceSession(q_p, so, providers=["CPUExecutionProvider"]),
                "fp32": ort.InferenceSession(onnx_p, so, providers=["CPUExecutionProvider"])}
    agree = {k: [] for k in sessions}
    t_onnx = {k: 0.0 for k in sessions}
    teacher, labels = [], {k: [] for k in ["torch"] + list(sessions)}
    for r in rows:
        b = encode(tok, [r["input"]], max_len, head_tail)
        with torch.no_grad():
            pt = model(**b).logits.numpy().argmax(1)[0]
        labels["torch"].append(pt)
        teacher.append(LABELS.index(r["label"]))
        for k, sess in sessions.items():
            t0 = time.time()
            ox = sess.run(None, {"input_ids": b["input_ids"].numpy(), "attention_mask": b["attention_mask"].numpy()})[0].argmax(1)[0]
            t_onnx[k] += time.time() - t0
            agree[k].append(pt == ox)
            labels[k].append(ox)
    teacher = np.array(teacher)
    res = {"student": base, "n": len(rows), "threads": a.threads,
           "label_agreement_int8_vs_torch_pct": round(100 * float(np.mean(agree["int8"])), 2),
           "label_agreement_fp32_vs_torch_pct": round(100 * float(np.mean(agree["fp32"])), 2),
           "accuracy_vs_teacher_pct": {k: round(100 * float(np.mean(np.array(v) == teacher)), 1) for k, v in labels.items()},
           "gate_99": float(np.mean(agree["int8"])) >= 0.99, "cpu_int8_speeches_per_s": round(len(rows) / t_onnx["int8"], 2),
           "cpu_fp32_speeches_per_s": round(len(rows) / t_onnx["fp32"], 2),
           "onnx_fp32_mb": round(sum(os.path.getsize(os.path.join(d, f)) for f in ("model.onnx", "model.onnx.data")
                                     if os.path.exists(os.path.join(d, f))) / 2**20, 1),
           "peak_rss_mb": round(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024, 1),
           "onnx_mb": round(os.path.getsize(q_p) / 2**20, 1), "labels": LABELS}
    agg = json.load(open("recon/uc36_onnx.json")) if os.path.exists("recon/uc36_onnx.json") else {}
    agg.setdefault(a.student, {}).update(res)  # keeps bench_only_* entries
    json.dump(agg, open("recon/uc36_onnx.json", "w"), indent=1)
    print(json.dumps(res))


def bench(a):
    """U12: one ONNX model alone, a.threads intra-op threads; peak RSS includes the torch import used by the tokenizer helper."""
    import onnxruntime as ort
    from transformers import AutoTokenizer
    base, max_len, _, _, _ = STUDENTS[a.student]
    head_tail = a.student == "xlmr"
    d = os.path.join(DATA, "models", "stance-psp", a.student)
    tok = AutoTokenizer.from_pretrained(os.path.join(d, "best"))
    rows = [r for r in jl(os.path.join(DATA, "stance", "data.jsonl")) if r["split"] == "test-A"][: a.n]
    rss0 = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024
    so = ort.SessionOptions()
    so.intra_op_num_threads = a.threads
    so.inter_op_num_threads = 1
    sess = ort.InferenceSession(os.path.join(d, "model.int8.onnx" if a.variant == "int8" else "model.onnx"), so,
                                providers=["CPUExecutionProvider"])
    lens, t = [], 0.0
    for r in rows:
        b = encode(tok, [r["input"]], max_len, head_tail)
        lens.append(int(b["attention_mask"].sum()))
        t0 = time.time()
        sess.run(None, {"input_ids": b["input_ids"].numpy(), "attention_mask": b["attention_mask"].numpy()})
        t += time.time() - t0
    res = {"student": base, "variant": a.variant, "n": len(rows), "threads": a.threads, "cpu_speeches_per_s": round(len(rows) / t, 2),
           "median_tokens": int(np.median(lens)), "rss_before_model_mb": round(rss0, 1),
           "peak_rss_mb": round(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024, 1),
           "affinity_cpus": len(os.sched_getaffinity(0))}
    agg = json.load(open("recon/uc36_onnx.json")) if os.path.exists("recon/uc36_onnx.json") else {}
    agg.setdefault(a.student, {})["bench_only_" + a.variant] = res
    json.dump(agg, open("recon/uc36_onnx.json", "w"), indent=1)
    print(json.dumps(res))


if __name__ == "__main__":
    main()

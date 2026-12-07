"""Token/char ratio of parsed steno sample with a real LLM tokenizer from the local HF cache.

usage: python -I count.py <data_dir> <hf_model_id>
"""
import glob
import json
import os
import sys

from transformers import AutoTokenizer

data, model = sys.argv[1], sys.argv[2]
tok = AutoTokenizer.from_pretrained(model, local_files_only=True)
out = {"tokenizer": model, "per_period": {}}
for period in sorted(os.listdir(os.path.join(data, "raw", "steno_sample"))):
    chars = toks = n = 0
    for f in glob.glob(os.path.join(data, "raw", "steno_sample", period, "*.jsonl")):
        for line in open(f, encoding="utf-8"):
            t = json.loads(line)["text"]
            chars += len(t)
            toks += len(tok.encode(t, add_special_tokens=False))
            n += 1
    if n:
        out["per_period"][period] = {"speeches": n, "chars": chars, "tokens": toks, "tokens_per_char": round(toks / chars, 4)}
json.dump(out, open(os.path.join(data, "recon", "tokens.json"), "w"), indent=2)
print(json.dumps(out))

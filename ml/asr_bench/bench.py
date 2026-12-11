"""UC33 §6.2 — one ASR procedure for every model and set. Run with `python -I` on the GPU (profile off).

Sets:  P  = ParCzech4Speech segmented test (webdataset tars, target `true_text`)
       Ps = P segments shorter than 4 s (computed from P, no separate run)
       F  = FLEURS cs_cz test
       L  = long-form 2021ps windows from A0 against the stenographic record (R7a method)
Models: fw-turbo (faster-whisper CT2), hf-turbo, hf-v3 (transformers), or a local path (T1 model).
Greedy decoding, language cs, no timestamps. Hypotheses go to $PSP_DATA/asr/hyp/<model>__<set>.jsonl
(resumable); metrics are merged into recon/uc33_bench.json.
usage: python -I ml/asr_bench/bench.py --model hf-turbo --sets P,F [--limit N]
"""
import argparse
import io
import json
import os
import sys
import subprocess
import tarfile
import time

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import common_text as T  # noqa: E402

DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
SR = 16000
MODELS = {"fw-turbo": "deepdml/faster-whisper-large-v3-turbo-ct2", "hf-turbo": "openai/whisper-large-v3-turbo",
          "hf-v3": "openai/whisper-large-v3", "nemo-canary": "nvidia/canary-1b-v2", "nemo-parakeet": "nvidia/parakeet-tdt-0.6b-v3"}


def load_audio_bytes(b, ext):
    import soundfile as sf
    x, sr = sf.read(io.BytesIO(b), dtype="float32", always_2d=True)
    x = x.mean(axis=1)
    if sr != SR:  # torchaudio is not in every venv (NeMo): resample with ffmpeg
        raw = subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-f", "f32le", "-ar", str(sr), "-ac", "1", "-i", "-",
                              "-ar", str(SR), "-f", "f32le", "-"], input=x.astype(np.float32).tobytes(), check=True, capture_output=True).stdout
        x = np.frombuffer(raw, dtype=np.float32).copy()
    return x


def decode_file(path, start=None, dur=None):
    cmd = ["ffmpeg", "-v", "error", "-nostdin"]
    if start is not None:
        cmd += ["-ss", str(start)]
    if dur is not None:
        cmd += ["-t", str(dur)]
    cmd += ["-i", path, "-ac", "1", "-ar", str(SR), "-f", "f32le", "-"]
    return np.frombuffer(subprocess.run(cmd, check=True, capture_output=True).stdout, dtype=np.float32).copy()


def iter_pc4s(split):
    """Yields dicts id, audio, ref, dur, speaker from the webdataset tars of one split."""
    d = os.path.join(DATA, "pc4s", "data")
    for fn in sorted(f for f in os.listdir(d) if f.startswith(split + "-") and f.endswith(".tar")):
        cur, key = {}, None
        with tarfile.open(os.path.join(d, fn)) as tf:
            for m in tf:
                if not m.isfile():
                    continue
                k, _, ext = m.name.partition(".")
                if key is not None and k != key:
                    yield from _pc4s_sample(key, cur)
                    cur = {}
                key = k
                cur[ext] = tf.extractfile(m).read()
        if key is not None:
            yield from _pc4s_sample(key, cur)


def _pc4s_sample(key, cur):
    meta = next((json.loads(v) for e, v in cur.items() if e.endswith("json")), None)
    aud = next(((e, v) for e, v in cur.items() if e.split(".")[-1] in ("flac", "wav", "mp3", "ogg")), None)
    if meta is None or aud is None:
        return
    yield {"id": key, "audio_bytes": aud[1], "ext": aud[0], "ref": meta.get("true_text", ""),
           "dur": float(meta.get("dur") or 0), "speaker": meta.get("speaker")}


def iter_fleurs(split="test"):
    import csv
    d = os.path.join(DATA, "fleurs", "data", "cs_cz")
    refs = {}
    with open(os.path.join(d, f"{split}.tsv"), encoding="utf-8") as f:
        for row in csv.reader(f, delimiter="\t", quoting=csv.QUOTE_NONE):
            refs[row[1]] = row[2]  # file name → raw transcription
    with tarfile.open(os.path.join(d, "audio", f"{split}.tar.gz")) as tf:
        for m in tf:
            name = os.path.basename(m.name)
            if m.isfile() and name in refs:
                yield {"id": name, "audio_bytes": tf.extractfile(m).read(), "ext": "wav", "ref": refs[name], "dur": 0, "speaker": None}


def iter_longform():
    """One item per sitting day: the 10 consecutive windows, part span (120–720 s) of each, vs. steno text."""
    lf = os.path.join(DATA, "asr", "longform.jsonl")  # written by `psp asr longform` (Go, from A0 + app.sqlite)
    for line in open(lf, encoding="utf-8"):
        d = json.loads(line)
        audio = np.concatenate([decode_file(os.path.join(DATA, "audio", "longform", w + ".mp3"), 120, 600) for w in d["windows"]])
        yield {"id": d["date"], "audio": audio, "ref": d["text"], "dur": len(audio) / SR, "speaker": None, "long": True}


class Model:
    def __init__(self, name, chunked=False):
        import torch
        self.name = name
        self.chunked = chunked
        src = MODELS.get(name, name)
        if not torch.cuda.is_available():
            sys.exit("CUDA not available: refusing to run on CPU")
        if name.startswith("nemo-"):  # separate venv /cold/venvs/nemo (U14)
            import nemo.collections.asr as nemo_asr
            self.kind = "nemo"
            self.m = nemo_asr.models.ASRModel.from_pretrained(src).to("cuda").eval()
            self.nemo_kw = {"source_lang": "cs", "target_lang": "cs"} if "canary" in name else {}
            return
        if name.startswith("fw-") or os.path.exists(os.path.join(src, "model.bin")):
            from faster_whisper import WhisperModel
            self.kind, self.m = "fw", WhisperModel(src, device="cuda", compute_type="float16")
            if chunked:  # long form as VAD chunks ≤ 30 s without timestamps (fine-tuned models lose timestamp tokens)
                from faster_whisper import BatchedInferencePipeline
                self.batched = BatchedInferencePipeline(self.m)
                self.name = name.rstrip("/") + "@chunks"
        else:
            from transformers import AutoProcessor, WhisperForConditionalGeneration, pipeline
            self.kind = "hf"
            self.proc = AutoProcessor.from_pretrained(src)
            self.m = WhisperForConditionalGeneration.from_pretrained(src, torch_dtype=torch.float16).to("cuda").eval()
            self.pipe = pipeline("automatic-speech-recognition", model=self.m, tokenizer=self.proc.tokenizer,
                                 feature_extractor=self.proc.feature_extractor, chunk_length_s=30, batch_size=16,
                                 torch_dtype=torch.float16, device="cuda")

    def _nemo(self, audios):
        import tempfile
        import soundfile as sf
        with tempfile.TemporaryDirectory() as d:
            paths = []
            for i, a in enumerate(audios):
                p = os.path.join(d, f"{i}.wav")
                sf.write(p, a, SR)
                paths.append(p)
            out = self.m.transcribe(paths, batch_size=len(paths), verbose=False, **self.nemo_kw)
        return [o.text if hasattr(o, "text") else str(o) for o in out]

    def short(self, audios):
        """Batch of ≤ 30 s clips → texts."""
        if self.kind == "nemo":
            return self._nemo(audios)
        if self.kind == "fw":
            out = []
            for a in audios:
                segs, _ = self.m.transcribe(a, language="cs", beam_size=1, without_timestamps=True, vad_filter=False,
                                            condition_on_previous_text=False)
                out.append(" ".join(s.text.strip() for s in segs))
            return out
        import torch
        feats = self.proc.feature_extractor(audios, sampling_rate=SR, return_tensors="pt").input_features
        with torch.inference_mode():
            ids = self.m.generate(feats.to("cuda", torch.float16), language="cs", task="transcribe",
                                  return_timestamps=False, num_beams=1, max_new_tokens=440)
        return self.proc.batch_decode(ids, skip_special_tokens=True)

    def long(self, audio):
        if self.kind == "nemo":  # plain 30 s chunks; no overlap merging
            chunks = [audio[i:i + 30 * SR] for i in range(0, len(audio), 30 * SR)]
            return " ".join(t for k in range(0, len(chunks), 16) for t in self._nemo(chunks[k:k + 16]))
        if self.kind == "fw" and self.chunked:
            segs, _ = self.batched.transcribe(audio, language="cs", beam_size=1, batch_size=16, without_timestamps=True,
                                              condition_on_previous_text=False)
            return " ".join(s.text.strip() for s in segs)
        if self.kind == "fw":
            segs, _ = self.m.transcribe(audio, language="cs", beam_size=1, vad_filter=True)
            return " ".join(s.text.strip() for s in segs)
        r = self.pipe(audio, generate_kwargs={"language": "cs", "task": "transcribe", "num_beams": 1})
        return r["text"]


def run_set(model, set_name, limit, batch):
    import torch
    hyp_dir = os.path.join(DATA, "asr", "hyp")
    os.makedirs(hyp_dir, exist_ok=True)
    tag = os.path.basename(model.name.rstrip("/"))
    path = os.path.join(hyp_dir, f"{tag}__{set_name}.jsonl")
    done = set()
    if os.path.exists(path):
        done = {json.loads(l)["id"] for l in open(path, encoding="utf-8")}
    it = {"P": lambda: iter_pc4s("test"), "D": lambda: iter_pc4s("dev"), "F": iter_fleurs, "L": iter_longform}[set_name]()
    audio_s = compute_s = 0.0
    torch.cuda.reset_peak_memory_stats()
    with open(path, "a", encoding="utf-8") as out:
        buf = []

        def flush():
            nonlocal audio_s, compute_s
            if not buf:
                return
            t0 = time.time()
            texts = model.short([b["audio"] for b in buf])
            compute_s += time.time() - t0
            for b, h in zip(buf, texts):
                audio_s += len(b["audio"]) / SR
                out.write(json.dumps({"id": b["id"], "ref": b["ref"], "hyp": h, "dur": round(len(b["audio"]) / SR, 2),
                                      "speaker": b["speaker"]}, ensure_ascii=False) + "\n")
            out.flush()
            buf.clear()

        n = 0
        for s in it:
            n += 1
            if limit and n > limit:
                break
            if s["id"] in done:
                continue
            if s.get("long"):
                t0 = time.time()
                h = model.long(s["audio"])
                compute_s += time.time() - t0
                audio_s += s["dur"]
                out.write(json.dumps({"id": s["id"], "ref": s["ref"], "hyp": h, "dur": round(s["dur"], 1), "long": True},
                                     ensure_ascii=False) + "\n")
                out.flush()
                continue
            s["audio"] = load_audio_bytes(s.pop("audio_bytes"), s["ext"])
            buf.append(s)
            if len(buf) >= batch:
                flush()
        flush()
    return path, {"rtf": round(compute_s / audio_s, 4) if audio_s else None,
                  "vram_peak_gb": round(torch.cuda.max_memory_allocated() / 2**30, 2)}


def score(path, long_trim=100):
    rows = [json.loads(l) for l in open(path, encoding="utf-8")]
    agg = {"all": [0, 0], "no_digit": [0, 0], "cer": [0, 0]}
    short = {"n": 0, "double_words": 0, "err": [0, 0]}
    for r in rows:
        ref, hyp = r["ref"], r["hyp"]
        if r.get("long"):
            rw, hw = T.normalize(T.strip_notes(ref)).split(), T.normalize(hyp).split()
            ref, hyp = " ".join(rw[long_trim:-long_trim]), " ".join(hw[long_trim:-long_trim])
        e, n = T.wer_counts(ref, hyp)
        agg["all"][0] += e
        agg["all"][1] += n
        if not (T.has_digit(ref) or T.has_digit(hyp)):
            agg["no_digit"][0] += e
            agg["no_digit"][1] += n
        ce, cn = T.cer_counts(ref, hyp) if len(ref) < 4000 else (0, 0)
        agg["cer"][0] += ce
        agg["cer"][1] += cn
        if not r.get("long") and 0 < r.get("dur", 0) < 4:
            short["n"] += 1
            short["err"][0] += e
            short["err"][1] += n
            if len(T.normalize(hyp).split()) >= 2 * max(1, len(T.normalize(ref).split())):
                short["double_words"] += 1
    pct = lambda p: round(100 * p[0] / p[1], 2) if p[1] else None  # noqa: E731
    res = {"segments": len(rows), "wer": pct(agg["all"]), "wer_no_digit": pct(agg["no_digit"]), "cer": pct(agg["cer"])}
    if short["n"]:
        res["short"] = {"segments": short["n"], "wer": pct(short["err"]),
                        "double_words_pct": round(100 * short["double_words"] / short["n"], 2)}
    return res


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--model", required=True)
    ap.add_argument("--sets", default="P,F")
    ap.add_argument("--limit", type=int, default=0)
    ap.add_argument("--batch", type=int, default=24)
    ap.add_argument("--out", default="recon/uc33_bench.json")
    ap.add_argument("--chunked", action="store_true", help="faster-whisper long form: batched VAD chunks, no timestamps")
    args = ap.parse_args()
    import torch
    torch.set_num_threads(4)
    model = Model(args.model, args.chunked)
    res = json.load(open(args.out)) if os.path.exists(args.out) else {}
    for s in args.sets.split(","):
        path, perf = run_set(model, s, args.limit, args.batch)
        r = {**score(path), **perf}
        if args.limit:
            r["limit"] = args.limit
        res.setdefault(os.path.basename(model.name.rstrip("/")), {})[s] = r
        json.dump(res, open(args.out, "w"), indent=2, ensure_ascii=False)
        print(s, json.dumps(r), flush=True)


if __name__ == "__main__":
    main()

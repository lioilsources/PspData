"""Shared helpers for the recon microtests (R7a–R7c). Run every script with `python -I`."""
import glob
import json
import os
import re
import subprocess
import unicodedata

import numpy as np

SR = 16000
DATA = os.environ.get("PSP_DATA", "/cold/datasets/psp")
WHISPER = "deepdml/faster-whisper-large-v3-turbo-ct2"


def decode(path, start=None, dur=None, sr=SR):
    """Decode any audio file to mono float32 at `sr` with ffmpeg."""
    cmd = ["ffmpeg", "-v", "error", "-nostdin"]
    if start is not None:
        cmd += ["-ss", str(start)]
    if dur is not None:
        cmd += ["-t", str(dur)]
    cmd += ["-i", path, "-ac", "1", "-ar", str(sr), "-f", "f32le", "-"]
    out = subprocess.run(cmd, check=True, capture_output=True).stdout
    return np.frombuffer(out, dtype=np.float32).copy()


def encode(src, dst, start, dur, codec):
    """Cut [start, start+dur) from src and encode: 'aac128' (m4a) or 'mp3_64_16k'."""
    args = {"aac128": ["-c:a", "aac", "-b:a", "128k"],
            "mp3_64_16k": ["-ar", "16000", "-c:a", "libmp3lame", "-b:a", "64k"]}[codec]
    subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-y", "-ss", str(start), "-t", str(dur), "-i", src, "-ac", "1"] + args + [dst], check=True)


def write_wav_float(path, audio, sr=SR):
    subprocess.run(["ffmpeg", "-v", "error", "-nostdin", "-y", "-f", "f32le", "-ar", str(sr), "-ac", "1", "-i", "-", path],
                   input=audio.astype(np.float32).tobytes(), check=True)


RE_NOTE = re.compile(r"\([^()]*\)")


def strip_notes(text):
    """Remove stenographer notes in parentheses and '***' markers."""
    prev = None
    while prev != text:
        prev, text = text, RE_NOTE.sub(" ", text)
    return text.replace("***", " ")


def norm_words(text):
    """Lowercase, no punctuation; numbers kept as written (a known error source)."""
    text = unicodedata.normalize("NFC", text).lower().replace("⁠", "")
    text = re.sub(r"[^\w\s]", " ", text)
    return text.split()


def load_steno(period, schuze):
    """Parsed speeches of one meeting (JSONL from `psp steno parse`)."""
    path = os.path.join(DATA, "raw", "steno_sample", period, f"{schuze:03d}schuz.jsonl")
    return [json.loads(line) for line in open(path, encoding="utf-8")]


def part_text(speeches, cast):
    return "\n".join(s["text"] for s in speeches if s["cast"] == cast)


def day_windows(day):
    """Windows of a microtest day with their steno parts (from recon/audio_microtest_days.json) and local MP3 paths."""
    m = json.load(open(os.path.join(DATA, "recon", "audio_microtest_days.json")))[day]
    out = []
    for w in m:
        files = glob.glob(os.path.join(DATA, "raw", "audio_sample", "*", day, w["file"]))
        if files and w["steno"]:
            schuze, _, cast, rng = w["steno"][0]
            out.append({"file": files[0], "name": w["file"], "schuze": int(schuze), "cast": int(cast), "part_range": rng})
    return sorted(out, key=lambda x: x["name"])


def whisper():
    from faster_whisper import WhisperModel
    return WhisperModel(WHISPER, device="cuda", compute_type="float16", local_files_only=True)


def transcribe(model, audio):
    segs, info = model.transcribe(audio, language="cs", beam_size=5, vad_filter=True)
    return " ".join(s.text.strip() for s in segs)

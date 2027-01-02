"""One text normalisation for every ASR model and set (plan 2, §6.1).

NFC, lower case, no punctuation, single spaces. Numerals are not converted; `has_digit`
lets reports give WER without segments that contain a digit.
"""
import re
import unicodedata

_PUNCT = re.compile(r"[^\w\s]|_")
_SPACE = re.compile(r"\s+")
_NOTE = re.compile(r"\([^()]*\)")


def normalize(text):
    text = unicodedata.normalize("NFC", text or "").lower()
    text = text.replace("⁠", "").replace(" ", " ")
    text = _PUNCT.sub(" ", text)
    return _SPACE.sub(" ", text).strip()


def strip_notes(text):
    """Remove stenographer notes in parentheses and '***' markers."""
    prev = None
    while prev != text:
        prev, text = text, _NOTE.sub(" ", text)
    return text.replace("***", " ")


def has_digit(text):
    return any(ch.isdigit() for ch in text or "")


def wer_counts(ref, hyp):
    """(errors, reference words) on normalised text; Levenshtein over words."""
    r, h = normalize(ref).split(), normalize(hyp).split()
    prev = list(range(len(h) + 1))
    for i in range(1, len(r) + 1):
        cur = [i] + [0] * len(h)
        for j in range(1, len(h) + 1):
            cur[j] = min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (r[i - 1] != h[j - 1]))
        prev = cur
    return prev[len(h)], len(r)


def cer_counts(ref, hyp):
    r, h = normalize(ref), normalize(hyp)
    prev = list(range(len(h) + 1))
    for i in range(1, len(r) + 1):
        cur = [i] + [0] * len(h)
        for j in range(1, len(h) + 1):
            cur[j] = min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (r[i - 1] != h[j - 1]))
        prev = cur
    return prev[len(h)], len(r)

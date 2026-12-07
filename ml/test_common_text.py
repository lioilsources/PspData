"""Run: python -I -m unittest ml/test_common_text.py (from the repo root, with ml/ on the path)."""
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import common_text as T  # noqa: E402


class TestNormalize(unittest.TestCase):
    def test_basic(self):
        self.assertEqual(T.normalize("Dobrý den, Paní Předsedající!"), "dobrý den paní předsedající")

    def test_nfc(self):
        self.assertEqual(T.normalize("čé"), "čé")

    def test_digits_kept(self):
        self.assertEqual(T.normalize("zákon č. 89/2012 Sb."), "zákon č 89 2012 sb")
        self.assertTrue(T.has_digit("89/2012"))
        self.assertFalse(T.has_digit("osmdesát devět"))

    def test_spaces(self):
        self.assertEqual(T.normalize("  a  –  b\n"), "a b")

    def test_notes(self):
        self.assertEqual(T.normalize(T.strip_notes("Ano (Potlesk.) ne *** (Hluk (v sále).)")), "ano ne")

    def test_wer(self):
        self.assertEqual(T.wer_counts("a b c d", "a x c"), (2, 4))
        self.assertEqual(T.wer_counts("Ahoj, světe.", "ahoj světe"), (0, 2))
        self.assertEqual(T.cer_counts("abc", "abd"), (1, 3))


if __name__ == "__main__":
    unittest.main()

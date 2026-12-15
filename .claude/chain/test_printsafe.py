"""Tests for printsafe.py. Run by `make hooktest`."""

import os
import sys
import unittest
from datetime import datetime, timezone

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import printsafe  # noqa: E402


class Clean(unittest.TestCase):
    def test_controls_become_question_marks(self):
        # C0 (tab and newline too), DEL, C1 and ESC: one field, one line.
        self.assertEqual(printsafe.clean("a\x1b[31mb\tc\nd\x7fe\x9bf\x00"), "a?[31mb?c?d?e?f?")

    def test_bidi_controls_become_question_marks(self):
        for cp in (0x061C, 0x200E, 0x200F, 0x202A, 0x202B, 0x202C, 0x202D, 0x202E, 0x2066, 0x2067, 0x2068, 0x2069):
            self.assertEqual(printsafe.clean("a" + chr(cp) + "b"), "a?b", hex(cp))

    def test_plain_text_is_kept(self):
        self.assertEqual(printsafe.clean("caf\u00e9 \u2713 #12"), "caf\u00e9 \u2713 #12")

    def test_limit_cuts_with_an_ellipsis(self):
        self.assertEqual(printsafe.clean("abcdef", 4), "abc\u2026")
        self.assertEqual(printsafe.clean("abcd", 4), "abcd")

    def test_takes_what_is_not_a_string(self):
        self.assertEqual(printsafe.clean(12), "12")
        self.assertEqual(printsafe.clean(None), "None")


class ParseTime(unittest.TestCase):
    def test_reads_github_and_iso_times(self):
        want = datetime(2026, 12, 14, 9, 30, tzinfo=timezone.utc)
        self.assertEqual(printsafe.parse_time("2026-12-14T09:30:00Z"), want)
        self.assertEqual(printsafe.parse_time("2026-12-14T09:30:00+00:00"), want)

    def test_anything_else_is_none(self):
        for bad in ("", "soon", None, 5):
            self.assertIsNone(printsafe.parse_time(bad), repr(bad))


if __name__ == "__main__":
    unittest.main()

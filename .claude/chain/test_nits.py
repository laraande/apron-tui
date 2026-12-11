"""Tests for nits.py. Run by `make hooktest`."""

import contextlib
import io
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import nits  # noqa: E402

GOOD = """# Nit patterns

| # | Pattern | Could be prevented by | PRs | Count | Status |
|---|---|---|---|---|---|
| T1 | Wrong § cited | an archtest | #162 | 1 | open |
| T2 | A bit mask in a log | a brief line | #162, #170 | 2 | open |
| T3 | A stale comment | a prompt line | #150, #162, #170 | 3 | R2 |
| T4 | Odd names | a lint | #140, #150 | 2 | declined 2026-12-10: taste |
| T5 | A `go test \\| tail` in docs | a skill line | #150, #170 | 2 | open |
"""

PROPOSALS = """# Chain proposals

| # | Proposal | Where | Runs | Count | Status |
|---|---|---|---|---|---|
| R1 | Scratch worktrees | `audit_run.py` | wf_077ac3cc-e6b | 1 | applied #146 |
| R2 | Builder prompt: re-read a comment above changed code | slice-build.js builder | T3 | 3 | open |

## Swept

- 2026-12-10: 2026-12-10-M2.3f-wf_077ac3cc-e6b
"""


class NitsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.ledger = os.path.join(self.tmp.name, "nits.md")
        self.proposals = os.path.join(self.tmp.name, "proposals.md")
        self.write(GOOD, PROPOSALS)

    def tearDown(self):
        self.tmp.cleanup()

    def write(self, text=None, ptext=None):
        for path, t in ((self.ledger, text), (self.proposals, ptext)):
            if t is not None:
                with open(path, "w") as f:
                    f.write(t)

    def run_(self, *argv):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = nits.main(list(argv))
        return code, out.getvalue()

    def check(self):
        return self.run_("check", "--ledger", self.ledger, "--proposals", self.proposals)

    def test_good_ledger_checks(self):
        self.assertEqual(self.check(), (0, ""))

    def test_watch_lists_open_rows_at_two_or_more(self):
        code, out = self.run_("watch", "--ledger", self.ledger)
        self.assertEqual(code, 0)
        self.assertEqual([line.split()[0] for line in out.splitlines()], ["T2", "T5"])
        self.assertIn("go test | tail", out)  # the escaped pipe
        self.assertIn("#162, #170", out)

    def test_check_finds_each_problem(self):
        bad = GOOD.replace("| #162 | 1 | open |", "| #162 | 2 | open |", 1)  # count
        bad = bad.replace("| 2 | declined 2026-12-10: taste |", "| 2 | later |", 1)  # status
        bad = bad.replace("| T5 |", "| T2 |", 1)  # id twice
        bad = bad.replace("| #162, #170 | 2 |", "| 162, #162 | 2 |", 1)  # not #<n>
        self.write(bad)
        code, out = self.check()
        self.assertEqual(code, 1)
        for want in ("Count 2, but 1 PRs", "status 'later'", "id T2 is used twice", "PRs must be #<n>"):
            self.assertIn(want, out)

    def test_check_refuses_odd_rows(self):
        self.write(GOOD.replace("| T1 | Wrong § cited | an archtest | #162 | 1 | open |",
                                "| N1 | | | #162, #162 | 1 | open |\n| T9 | a | b |"))
        code, out = self.check()
        self.assertEqual(code, 1)
        for want in ("id 'N1' is not T<n>", "no pattern", "nothing that could prevent it", "a PR is named twice",
                     "3 cells, not 6"):
            self.assertIn(want, out)
        self.write(GOOD.replace("| # | Pattern |", "| Id | Pattern |"))
        self.assertIn("header is not", self.check()[1])
        self.write("# Nit patterns\n")
        self.assertIn("no nit patterns table", self.check()[1])

    def test_open_at_three_must_be_promoted(self):
        self.write(GOOD.replace("| #162, #170 | 2 | open |", "| #162, #170, #171 | 3 | open |", 1))
        code, out = self.check()
        self.assertEqual(code, 1)
        self.assertIn("T2 is at count 3: make it a proposals row", out)

    def test_promoted_row_must_match_the_proposals_ledger(self):
        self.write(GOOD.replace("| 3 | R2 |", "| 3 | R9 |"))
        self.assertIn("T3's status R9 is no proposals row", self.check()[1])
        self.write(GOOD, PROPOSALS.replace("| T3 | 3 | open |", "| T4 | 3 | open |"))
        _, out = self.check()
        self.assertIn("proposals row R2's Runs are not T3", out)
        self.assertIn("proposals row R2 names T4, whose status is not R2", out)
        self.write(GOOD, PROPOSALS.replace("| T3 | 3 | open |", "| T3 | 2 | open |"))
        self.assertIn("proposals row R2's Count 2, but T3 is at 3", self.check()[1])

    def test_check_needs_both_ledgers(self):
        os.remove(self.proposals)
        self.assertIn("no proposals ledger", self.check()[1])
        self.write(None, PROPOSALS.replace("| 1 | applied #146 |", "| 1 | maybe |"))
        self.assertIn("the proposals ledger has problems", self.check()[1])
        os.remove(self.ledger)
        self.assertEqual(self.check()[0], 1)
        self.assertEqual(self.run_("watch", "--ledger", self.ledger)[0], 1)

    def test_watch_refuses_a_bad_ledger(self):
        self.write(GOOD.replace("| #162 | 1 |", "| #162 | 9 |", 1))
        self.assertEqual(self.run_("watch", "--ledger", self.ledger)[0], 1)

    def test_printed_text_is_cleaned(self):
        self.write(GOOD.replace("A bit mask in a log", "A mask \x1b]52;c;eA==\x07 \u202e"))
        _, out = self.run_("watch", "--ledger", self.ledger)
        self.assertNotIn("\x1b", out)
        self.assertNotIn("\u202e", out)

    def test_default_ledgers_are_the_checkouts(self):
        repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
        self.assertEqual(nits.LEDGER, os.path.join(repo, "docs", "chain", "nits.md"))
        cwd = os.getcwd()
        os.chdir(self.tmp.name)
        try:
            self.assertEqual(self.run_("check"), (0, ""))
        finally:
            os.chdir(cwd)


if __name__ == "__main__":
    unittest.main()

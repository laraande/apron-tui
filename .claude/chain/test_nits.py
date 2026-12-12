"""Tests for nits.py. Run by `make hooktest`."""

import contextlib
import io
import os
import shutil
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import nits  # noqa: E402

PATTERNS = {
    "wrong-section-cited": """# A comment cites the wrong § for a spec rule

- T-number: T1
- Prevented by: an archtest that checks a cited § exists
- Status: open
- Seen before the move: #162
""",
    "bit-mask-in-a-log": """# A bit mask in a log

- T-number: T2
- Prevented by: a brief line
- Status: open
- Seen before the move: #162, #170
""",
    "stale-comment": """# A stale comment above changed code

- T-number: T3
- Prevented by: a prompt line
- Status: R2
- Seen before the move: #150, #162, #170
""",
    "odd-names": """# Odd names

- Prevented by: a lint
- Status: declined 2026-12-10: taste
""",
    "pipe-in-docs": """# A `go test | tail` in docs

- Prevented by: a skill line
- Status: open
""",
}

NITS = {
    "fix/one": """# Nits: fix/one

- 1 fixed [odd-names]: a name
- 2 dropped [pipe-in-docs]: a pipe
- 3 fixed [pipe-in-docs]: another pipe, the same PR
""",
    "chore/two": """# Nits: chore/two

- 1 deferred [pipe-in-docs]: a pipe
- 2 fixed [bit-mask-in-a-log]: a mask
""",
}

PROPOSALS = """# Chain proposals

| # | Proposal | Where | Runs | Count | Status |
|---|---|---|---|---|---|
| R1 | Scratch worktrees | `audit_run.py` | wf_077ac3cc-e6b | 1 | applied #146 |
| R2 | Builder prompt: re-read a comment above changed code | slice-build.js builder | patterns/stale-comment | 3 | open |

## Swept

- 2026-12-10: 2026-12-10-M2.3f-wf_077ac3cc-e6b
"""


class NitsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.review = os.path.join(self.tmp.name, "review")
        self.proposals = os.path.join(self.tmp.name, "proposals.md")
        for slug, text in PATTERNS.items():
            self.pattern(slug, text)
        for branch, text in NITS.items():
            self.nits(branch, text)
        self.write_proposals(PROPOSALS)

    def tearDown(self):
        self.tmp.cleanup()

    def put(self, path, text):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)

    def pattern(self, slug, text):
        self.put(os.path.join(self.review, "patterns", slug + ".md"), text)

    def nits(self, branch, text):
        self.put(os.path.join(self.review, "nits", branch + ".md"), text)

    def write_proposals(self, text):
        self.put(self.proposals, text)

    def run_(self, *argv):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = nits.main(list(argv))
        return code, out.getvalue()

    def check(self):
        return self.run_("check", "--review", self.review, "--proposals", self.proposals)

    def test_good_tree_checks(self):
        self.assertEqual(self.check(), (0, ""))

    def test_count_adds_moved_sightings_and_branches(self):
        code, out = self.run_("count", "--review", self.review)
        self.assertEqual(code, 0)
        lines = out.splitlines()
        # bit-mask 3 (#162, #170, chore/two), stale 3, pipe 2 (a branch counts once), then the 1s by slug.
        self.assertEqual([line.split()[0] for line in lines],
                         ["bit-mask-in-a-log", "stale-comment", "pipe-in-docs", "odd-names", "wrong-section-cited"])
        self.assertEqual([line.split()[1] for line in lines], ["3", "3", "2", "1", "1"])
        self.assertIn("#162, #170, chore/two", lines[0])
        self.assertIn("go test | tail", out)

    def test_count_marks_an_open_pattern_at_three_as_due(self):
        _, out = self.run_("count", "--review", self.review)
        due = [line.split()[0] for line in out.splitlines() if " due " in line]
        self.assertEqual(due, ["bit-mask-in-a-log"])  # stale-comment is R2, not open

    def test_count_min(self):
        _, out = self.run_("count", "--review", self.review, "--min", "3")
        self.assertEqual([line.split()[0] for line in out.splitlines()], ["bit-mask-in-a-log", "stale-comment"])

    def test_open_at_three_is_not_refused(self):
        # The user, 2026-12-11: a pattern at three is listed for the maintainer; nothing fails while it waits.
        self.assertEqual(self.check(), (0, ""))

    def test_watch_lists_open_patterns_at_two_or_more(self):
        code, out = self.run_("watch", "--review", self.review)
        self.assertEqual(code, 0)
        self.assertEqual([line.split()[0] for line in out.splitlines()], ["bit-mask-in-a-log", "pipe-in-docs"])

    def test_check_finds_pattern_problems(self):
        self.pattern("odd-names", "# \n\n- Prevented by: \n- Status: later\n- Colour: red\n")
        self.pattern("Bad_Slug", PATTERNS["pipe-in-docs"])
        self.pattern("dup-t", PATTERNS["wrong-section-cited"])
        self.pattern("no-status", "# A title\n\n- Prevented by: x\n- T-number: 7\n- Seen before the move: 162\n")
        code, out = self.check()
        self.assertEqual(code, 1)
        for want in ("odd-names.md: no title", "odd-names.md: nothing that could prevent it",
                     "odd-names.md: status 'later'", "odd-names.md: unknown field 'Colour'",
                     "'Bad_Slug' is not a slug", "T-number T1 is used by dup-t, wrong-section-cited",
                     "no-status.md: no Status", "no-status.md: T-number '7' is not T<n>",
                     "no-status.md: Seen before the move must be #<n>"):
            self.assertIn(want, out)

    def test_check_finds_nits_file_problems(self):
        self.nits("fix/one", "# Nits: fix/other\n\n- 1 fixed [nope]: x\n- 1 dropped [odd-names]: y\n- two\n")
        code, out = self.check()
        self.assertEqual(code, 1)
        for want in ("fix/one.md: the title is not `# Nits: fix/one`", "fix/one.md: nit 1 names no pattern 'nope'",
                     "fix/one.md: nit 1 is used twice", "fix/one.md line 5: not `- <n> <fixed|dropped|deferred>"):
            self.assertIn(want, out)

    def test_an_empty_nits_file_is_a_problem(self):
        self.nits("fix/none", "# Nits: fix/none\n")
        self.assertIn("fix/none.md: no nits", self.check()[1])

    def test_check_matches_the_proposals_ledger(self):
        self.pattern("stale-comment", PATTERNS["stale-comment"].replace("Status: R2", "Status: R9"))
        _, out = self.check()
        self.assertIn("stale-comment.md: status R9 is no proposals row", out)
        self.assertIn("proposals row R2 names patterns/stale-comment, whose status is not R2", out)
        self.pattern("stale-comment", PATTERNS["stale-comment"].replace("Status: R2", "Status: R1"))
        self.assertIn("stale-comment.md: proposals row R1's Runs are not patterns/stale-comment", self.check()[1])
        self.pattern("stale-comment", PATTERNS["stale-comment"])
        self.write_proposals(PROPOSALS.replace("patterns/stale-comment", "patterns/gone"))
        self.assertIn("proposals row R2 names patterns/gone, which is no pattern", self.check()[1])

    def test_check_needs_the_proposals_ledger(self):
        os.remove(self.proposals)
        self.assertIn("no proposals ledger", self.check()[1])
        self.write_proposals(PROPOSALS.replace("| 1 | applied #146 |", "| 1 | maybe |"))
        self.assertIn("the proposals ledger has problems", self.check()[1])

    def test_no_patterns_is_a_problem(self):
        shutil.rmtree(os.path.join(self.review, "patterns"))
        self.assertEqual(self.check()[0], 1)
        self.assertEqual(self.run_("count", "--review", self.review)[0], 1)

    def test_count_refuses_a_bad_tree(self):
        self.pattern("odd-names", "# x\n")
        code, out = self.run_("count", "--review", self.review)
        self.assertEqual(code, 1)
        self.assertIn("run nits.py check", out)

    def test_printed_text_is_cleaned(self):
        self.pattern("bit-mask-in-a-log", PATTERNS["bit-mask-in-a-log"].replace(
            "A bit mask in a log", "A mask \x1b]52;c;eA==\x07 \u202e"))
        _, out = self.run_("count", "--review", self.review)
        self.assertNotIn("\x1b", out)
        self.assertNotIn("\u202e", out)

    def test_find_by_t_number(self):
        code, out = self.run_("find", "T3", "--review", self.review)
        self.assertEqual((code, out.strip()), (0, os.path.join(self.review, "patterns", "stale-comment.md")))
        self.assertEqual(self.run_("find", "T99", "--review", self.review)[0], 1)

    def test_live_counts_for_proposals(self):
        counts = nits.counts(self.review)
        self.assertEqual(counts["stale-comment"], 3)
        self.assertEqual(counts["pipe-in-docs"], 2)
        self.assertIsNone(nits.counts(os.path.join(self.tmp.name, "none")))

    def test_default_tree_is_the_checkouts(self):
        repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
        self.assertEqual(nits.REVIEW, os.path.join(repo, "docs", "review"))
        cwd = os.getcwd()
        os.chdir(self.tmp.name)
        try:
            self.assertEqual(self.run_("check"), (0, ""))
        finally:
            os.chdir(cwd)


if __name__ == "__main__":
    unittest.main()

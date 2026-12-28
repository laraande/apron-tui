"""Tests for next_pr.py. Run by `make hooktest`."""

import contextlib
import io
import json
import os
import subprocess
import sys
import unittest
import unittest.mock

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import next_pr  # noqa: E402

SCRIPT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "next_pr.py")
RED = [{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "FAILURE"}]


def pr(number, at=None, state="CLEAN", mergeable="MERGEABLE", draft=False, checks=(), base="main"):
    """An open PR as gh gives it; `at`: the minute auto-merge was turned on, None for not."""
    if state == "DIRTY":
        mergeable = "CONFLICTING"
    return {"number": number, "isDraft": draft, "mergeable": mergeable, "mergeStateStatus": state,
            "statusCheckRollup": list(checks), "baseRefName": base,
            "autoMergeRequest": None if at is None else {"enabledAt": "2026-12-28T20:%02d:00Z" % at}}


class DecideTest(unittest.TestCase):
    def check(self, prs, want):
        """`want`: each PR's (word, number)."""
        for n, answer in want.items():
            self.assertEqual(next_pr.decide(prs, n), answer, "#%d" % n)

    def test_only_the_first_accepted_is_updated(self):
        # Accepted first, not numbered first; every watcher gives the same answer.
        prs = [pr(5, at=9, state="BEHIND"), pr(8, at=2, state="BEHIND"), pr(9, state="BEHIND")]
        self.check(prs, {5: ("update", 8), 8: ("update", 8), 9: ("update", 8)})

    def test_not_accepted_is_left_behind(self):
        self.check([pr(5, state="BEHIND"), pr(6, state="BEHIND")], {5: ("wait", None), 6: ("wait", None)})

    def test_the_next_one_is_waited_for(self):
        prs = [pr(5, at=1, state="BLOCKED"), pr(6, at=2, state="BEHIND")]
        self.check(prs, {5: ("wait", 5), 6: ("wait", 5)})

    def test_drafts_red_ones_and_other_bases_are_not_next(self):
        prs = [pr(1, at=1, state="BEHIND", draft=True), pr(2, at=2, state="BEHIND", checks=RED),
               pr(3, at=3, state="BEHIND", base="m3/x"), pr(4, at=4, state="BEHIND")]
        self.check(prs, {1: ("update", 4), 2: ("red", 2), 4: ("update", 4)})

    def test_a_red_pr_is_its_sessions_accepted_or_not(self):
        self.check([pr(2, checks=RED), pr(4, at=4, state="BEHIND")], {2: ("red", 2)})

    def test_a_conflict_is_fixed_when_first_and_passed_over_meanwhile(self):
        # #723 and #724: both accepted, both in conflict.
        prs = [pr(723, at=1, state="DIRTY"), pr(724, at=2, state="DIRTY"), pr(730, at=3, state="BEHIND")]
        self.check(prs, {723: ("fix", 723), 724: ("update", 730), 730: ("update", 730)})

    def test_conflicts_only_the_first_is_fixed(self):
        prs = [pr(723, at=1, state="DIRTY"), pr(724, at=2, state="DIRTY")]
        self.check(prs, {723: ("fix", 723), 724: ("wait", 723)})

    def test_a_conflict_not_accepted_waits_for_the_queue_to_empty(self):
        self.check([pr(5, state="DIRTY"), pr(6, at=1, state="BLOCKED")], {5: ("wait", 6)})
        self.check([pr(5, state="DIRTY"), pr(6, state="BEHIND")], {5: ("fix", 5)})
        self.check([pr(5, state="DIRTY"), pr(6, at=1, checks=RED)], {5: ("fix", 5)})

    def test_unknown_is_asked_again(self):
        # GitHub works mergeable out after each merge to main, and answers UNKNOWN until then.
        prs = [pr(5, at=1, state="UNKNOWN", mergeable="UNKNOWN"), pr(6, at=2, state="BEHIND"), pr(7, state="DIRTY")]
        self.check(prs, {5: ("unknown", 5), 6: ("unknown", 5), 7: ("unknown", 5)})
        self.check([pr(5, state="UNKNOWN", mergeable="UNKNOWN")], {5: ("unknown", 5)})

    def test_a_later_unknown_does_not_stop_the_first(self):
        prs = [pr(5, at=1, state="BEHIND"), pr(6, at=2, state="UNKNOWN", mergeable="UNKNOWN")]
        self.check(prs, {5: ("update", 5), 6: ("update", 5)})

    def test_not_open(self):
        self.check([pr(5, at=1, state="BEHIND")], {9: ("gone", 9)})


class MainTest(unittest.TestCase):
    def main(self, argv, stdout="[]", code=0, error=None):
        self.calls = []

        def run(cmd, **kw):
            self.calls.append(cmd)
            if error:
                raise error
            return subprocess.CompletedProcess(cmd, code, stdout, "")
        out, err = io.StringIO(), io.StringIO()
        with unittest.mock.patch.object(next_pr.subprocess, "run", run), \
                contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            got = next_pr.main(argv)
        return got, out.getvalue(), err.getvalue()

    def test_prints_the_word_and_the_number(self):
        prs = json.dumps([pr(5, at=1, state="BEHIND"), pr(6)])
        self.assertEqual(self.main(["6"], prs), (0, "update 5\n", ""))
        self.assertEqual(self.main(["6"], json.dumps([pr(6)])), (0, "wait -\n", ""))

    def test_only_reads(self):
        self.main(["6"])
        self.assertEqual([c[:3] for c in self.calls], [["gh", "pr", "list"]])

    def test_a_failed_read_prints_no_word(self):
        for kw in ({"code": 1}, {"stdout": "not json"}, {"stdout": "{}"}, {"error": FileNotFoundError("gh")},
                   {"error": subprocess.TimeoutExpired("gh", 60)}):
            code, out, err = self.main(["6"], **kw)
            self.assertEqual((code, out), (1, ""), kw)
            self.assertIn("could not read", err)

    def test_usage(self):
        for argv in ([], ["x"], ["5", "6"], ["-1"], ["--help"]):
            code, out, err = self.main(argv)
            self.assertEqual((code, out, self.calls), (2, "", []), argv)
            self.assertIn("usage: next_pr.py", err)

    def test_runs_as_a_script(self):
        r = subprocess.run([sys.executable, "-I", "-B", SCRIPT], capture_output=True, text=True, timeout=60)
        self.assertEqual(r.returncode, 2)


if __name__ == "__main__":
    unittest.main()

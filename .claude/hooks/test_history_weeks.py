"""Tests for .claude/hooks/history_weeks.py, the check of the week each HISTORY.md entry is under.

Run by `make check` (make hooktest). The pure cases call problems; the
repo cases build a scratch git repo whose origin/main has dated merges,
then run the real script on a branch.
"""

import datetime
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import history_weeks as h  # noqa: E402

SCRIPT = os.path.join(HERE, "history_weeks.py")
URL = "https://github.com/laraande/apron-tui/"
TUESDAY = datetime.date(2026, 12, 22)
OLD = datetime.date(2026, 12, 20)  # the Sunday that ends the week before


def entry(*prs, kind="New feature"):
    return "- **%s:** x. (%s)" % (kind, ", ".join("[#%d](%spull/%d)" % (n, URL, n) for n in prs))


def page(*rows):
    return "".join(r + "\n" for r in rows)


class ProblemsTest(unittest.TestCase):
    PRS = {1: TUESDAY, 2: OLD}
    COMMITS = {"abcdef1234" + "0" * 30: TUESDAY}

    def check(self, *rows):
        return h.problems(page(*rows), self.PRS, self.COMMITS)

    def test_right_weeks_pass(self):
        self.assertEqual(self.check("## Week of 2026-12-21", "", entry(1), "", "## Week of 2026-12-14", "", entry(2)), [])

    def test_an_entry_a_week_too_low(self):
        # What the nightly job did in #593.
        got = self.check("## Week of 2026-12-21", "", "## Week of 2026-12-14", entry(1))
        self.assertEqual(got, [(4, "#1 landed on 2026-12-22: it belongs in the week of 2026-12-21, not 2026-12-14")])

    def test_an_entry_a_week_too_high(self):
        self.assertEqual([n for n, _ in self.check("## Week of 2026-12-21", entry(2))], [2])

    def test_every_link_counts(self):
        got = self.check("## Week of 2026-12-21", entry(1, 2))
        self.assertEqual(len(got), 1)
        self.assertIn("#2 landed", got[0][1])

    def test_commit_links(self):
        row = "- **Fixed:** x. ([abcdef1](%scommit/abcdef1))" % URL
        self.assertEqual(self.check("## Week of 2026-12-21", row), [])
        self.assertEqual(len(self.check("## Week of 2026-12-14", row)), 1)

    def test_unknown_pull_request(self):
        self.assertIn("#9 is not on", self.check("## Week of 2026-12-21", entry(9))[0][1])

    def test_another_repository_is_no_evidence(self):
        row = "- **Fixed:** x. ([#1](https://github.com/apron-chat/apron-web/pull/1))"
        self.assertIn("links no pull request", self.check("## Week of 2026-12-21", row)[0][1])

    def test_entry_under_no_week(self):
        self.assertIn("no valid week", self.check(entry(1))[0][1])

    def test_week_that_starts_on_no_monday(self):
        self.assertIn("Monday", self.check("## Week of 2026-12-22")[0][1])
        self.assertIn("Monday", self.check("## Week of 2026-13-45")[0][1])

    def test_a_malformed_heading_is_not_the_week_above(self):
        for bad in ("## Week of Dec 7", "## Week of 2026-12-14:", "## Other"):
            got = self.check("## Week of 2026-12-21", bad, entry(1))
            self.assertEqual([n for n, _ in got], [2, 3], bad)

    def test_weeks_newest_first_and_once(self):
        got = self.check("## Week of 2026-12-14", "## Week of 2026-12-21", "## Week of 2026-12-21")
        self.assertEqual([n for n, _ in got], [2, 3])
        self.assertIn("not older", got[0][1])

    def test_an_item_not_written_as_an_entry(self):
        for bad in ("* **Fixed:** x", "- Fixed: x", "  - **Fixed:** x"):
            got = self.check("## Week of 2026-12-21", bad)
            self.assertEqual([n for n, _ in got], [2], bad)

    def test_the_rules_comment_is_skipped(self):
        self.assertEqual(self.check("<!--", entry(9), "## Week of 2026-12-22", "-->", "## Week of 2026-12-21", entry(1)), [])


class ScriptTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = os.path.realpath(self.tmp.name)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
                        GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
        self.git("init", "-q", "-b", "main")
        self.write(page("# History"))
        self.commit("start", "2026-12-01T12:00:00Z")
        # 07:30 UTC on Monday is still Sunday in Pacific time.
        self.commit("Merge pull request #1 from x/y", "2026-12-21T07:30:00Z")
        self.commit("feat: squashed (#2)", "2026-12-21T08:30:00Z")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "-c", "work")

    def git(self, *args, **env):
        subprocess.run(["git", *args], cwd=self.root, env={**self.env, **env}, check=True, capture_output=True)

    def write(self, text):
        with open(os.path.join(self.root, "HISTORY.md"), "w", encoding="utf-8") as f:
            f.write(text)

    def commit(self, subject, date):
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", subject, GIT_AUTHOR_DATE=date, GIT_COMMITTER_DATE=date)

    def run_script(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", SCRIPT, *args], cwd=self.root, env=self.env,
                              capture_output=True, text=True)

    def test_weeks_turn_at_midnight_pacific(self):
        self.write(page("## Week of 2026-12-21", entry(2), "## Week of 2026-12-14", entry(1)))
        r = self.run_script("origin/main")
        self.assertEqual((r.returncode, r.stdout), (0, ""), r.stderr)

    def test_wrong_week_fails_and_names_the_line(self):
        self.write(page("## Week of 2026-12-21", "## Week of 2026-12-14", entry(2)))
        r = self.run_script("origin/main")
        self.assertEqual(r.returncode, 1)
        self.assertTrue(r.stdout.startswith("HISTORY.md:3: #2 landed on 2026-12-21"), r.stdout)

    def test_a_branch_that_leaves_the_file_alone_passes(self):
        self.write(page("## Week of 2026-12-14", entry(2)))
        self.commit("wrong on main", "2026-12-21T09:00:00Z")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.assertEqual(self.run_script("origin/main").returncode, 0)

    def test_usage_and_git_errors(self):
        self.assertEqual(self.run_script().returncode, 2)
        r = self.run_script("origin/none")
        self.assertEqual(r.returncode, 2)
        self.assertIn("origin/none", r.stderr)


if __name__ == "__main__":
    unittest.main()

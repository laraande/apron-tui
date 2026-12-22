"""Tests for .claude/scripts/notes_numbers.py, the clash check of NOTES.md's entry numbers.

Run by `make check` (make hooktest). Each case builds a bare origin with
main and pull request refs, pushed from another clone, and a clone on a
branch, then runs the real script there with a fake `gh` first on PATH.
"""

import json
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import notes_numbers as m  # noqa: E402

SCRIPT = os.path.join(HERE, "notes_numbers.py")

FAKE_GH = """#!/bin/sh
echo run >>"$FAKE_GH_LOG"
[ -f "$FAKE_GH_OUT" ] || { echo "gh: not signed in" >&2; exit 1; }
cat "$FAKE_GH_OUT"
"""


def notes(*numbers):
    rows = "".join("| N%d | q | ours | M1 | - | open |\n" % n for n in numbers)
    entries = "".join("### N%d. Question %d (ours)\n\nText naming N999.\n\n" % (n, n) for n in numbers)
    return "# Spec notes\n\n| ID | Q |\n|---|---|\n" + rows + "\n## Open\n\n" + entries


class NumbersTest(unittest.TestCase):
    def test_entries_and_rows_count_and_prose_does_not(self):
        self.assertEqual(m.numbers("### N3. A\n| N4 | b |\nSee N9.\n#### N7. x\n"), {3, 4})

    def test_a_closed_entry_counts(self):
        self.assertEqual(m.numbers("### N9. `client_id` (§4.12.2) — closed\n"), {9})

    def test_a_number_on_two_entries_or_two_rows_is_a_duplicate(self):
        self.assertEqual(m.duplicates(notes(1, 2)), set())
        self.assertEqual(m.duplicates("### N2. a\n### N2. b\n"), {2})
        self.assertEqual(m.duplicates("| N3 | a |\n| N3 | b |\n"), {3})


class RepoTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = os.path.realpath(tmp.name)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        bindir = os.path.join(self.tmp, "bin")
        os.mkdir(bindir)
        gh = os.path.join(bindir, "gh")
        with open(gh, "w") as f:
            f.write(FAKE_GH)
        os.chmod(gh, 0o755)
        self.gh_out = os.path.join(self.tmp, "gh.json")
        self.gh_log = os.path.join(self.tmp, "gh.log")
        self.env.update(PATH=bindir + os.pathsep + self.env["PATH"], FAKE_GH_OUT=self.gh_out,
                        FAKE_GH_LOG=self.gh_log, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
                        GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
        self.origin = os.path.join(self.tmp, "origin.git")
        self.repo = os.path.join(self.tmp, "clone")
        self.git("init", "-q", "--bare", "-b", "main", self.origin, cwd=self.tmp)
        self.git("init", "-q", "-b", "main", self.repo, cwd=self.tmp)
        self.git("remote", "add", "origin", self.origin)
        self.commit(notes(1, 2))
        self.git("push", "-q", "origin", "main")
        self.git("fetch", "-q", "origin")
        self.prs = []
        self.set_prs()

    def git(self, *args, cwd=None):
        r = subprocess.run(["git", *args], cwd=cwd or self.repo, env=self.env, capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        return r.stdout.strip()

    def commit(self, text, cwd=None):
        # The clone's name in the message: two clones' commits of one text in
        # one second would otherwise be the same commit.
        cwd = cwd or self.repo
        with open(os.path.join(cwd, "NOTES.md"), "w") as f:
            f.write(text)
        self.git("add", "NOTES.md", cwd=cwd)
        self.git("commit", "-q", "-m", os.path.basename(cwd), cwd=cwd)
        return self.git("rev-parse", "HEAD", cwd=cwd)

    def set_prs(self):
        with open(self.gh_out, "w") as f:
            json.dump(self.prs, f)

    def elsewhere(self, text, ref):
        """A commit on main with text, pushed to ref from another clone: this
        clone has neither the commit nor a fresh origin/main."""
        author = os.path.join(self.tmp, "author")
        if not os.path.exists(author):
            self.git("clone", "-q", self.origin, author, cwd=self.tmp)
        self.git("fetch", "-q", "origin", cwd=author)
        self.git("checkout", "-q", "--detach", "origin/main", cwd=author)
        sha = self.commit(text, author)
        self.git("push", "-q", "origin", "HEAD:" + ref, cwd=author)
        return sha

    def main_moves(self, text):
        return self.elsewhere(text, "refs/heads/main")

    def open_pr(self, number, branch, text, draft=False):
        sha = self.elsewhere(text, "refs/pull/%d/head" % number)
        self.prs.append({"number": number, "headRefName": branch, "headRefOid": sha, "isDraft": draft})
        self.set_prs()

    def branch(self, text=None, name="fix/mine"):
        self.git("checkout", "-q", "-b", name, "origin/main")
        if text is not None:
            self.commit(text)

    def run_script(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", SCRIPT, *args], cwd=self.repo, env=self.env,
                              capture_output=True, text=True)

    # next

    def test_next_is_past_main_as_origin_has_it(self):
        self.main_moves(notes(1, 2, 3))
        self.branch()
        r = self.run_script("next")
        self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "N4\n", ""))

    def test_next_is_past_an_open_pr_a_draft_too(self):
        self.open_pr(7, "fix/other", notes(1, 2, 3), draft=True)
        self.branch()
        self.assertEqual(self.run_script("next").stdout, "N4\n")

    def test_next_is_past_another_worktrees_uncommitted_entry(self):
        self.branch()
        other = os.path.join(self.tmp, "other tree")
        self.git("worktree", "add", "-q", "--detach", other, "origin/main")
        with open(os.path.join(other, "NOTES.md"), "w") as f:
            f.write(notes(1, 2, 3, 4))
        self.assertEqual(self.run_script("next").stdout, "N5\n")

    def test_next_skips_a_worktree_whose_folder_is_gone(self):
        self.branch()
        other = os.path.join(self.tmp, "gone")
        self.git("worktree", "add", "-q", "--detach", other, "origin/main")
        os.rename(other, other + "-moved")
        r = self.run_script("next")
        self.assertEqual((r.returncode, r.stdout), (0, "N3\n"))

    def test_next_without_gh_gives_a_number_and_says_what_it_missed(self):
        self.branch()
        os.remove(self.gh_out)
        r = self.run_script("next")
        self.assertEqual((r.returncode, r.stdout), (0, "N3\n"))
        self.assertIn("open pull requests not read", r.stderr)
        self.assertIn("not signed in", r.stderr)

    def test_next_without_origin_reads_the_local_main_and_says_so(self):
        self.branch()
        self.git("remote", "set-url", "origin", os.path.join(self.tmp, "nowhere"))
        r = self.run_script("next")
        self.assertEqual((r.returncode, r.stdout), (0, "N3\n"))
        self.assertIn("git fetch failed", r.stderr)

    # check

    def test_check_passes_a_free_number(self):
        self.open_pr(7, "fix/other", notes(1, 2, 3))
        self.branch(notes(1, 2, 4))
        r = self.run_script("check")
        self.assertEqual((r.returncode, r.stderr), (0, ""))

    def test_check_refuses_a_number_main_took_meanwhile(self):
        # #508's N170, #504's N173, #535's N177.
        self.main_moves(notes(1, 2, 3))
        self.branch(notes(1, 2, 3))
        r = self.run_script("check")
        self.assertEqual(r.returncode, 1)
        self.assertIn("N3 is also a new entry on main", r.stderr)
        self.assertIn("notes_numbers.py next", r.stderr)

    def test_check_refuses_a_number_a_ready_pr_took(self):
        # #407 and #408 both took N154.
        self.open_pr(7, "fix/other", notes(1, 2, 3))
        self.branch(notes(1, 2, 3))
        r = self.run_script("check")
        self.assertEqual(r.returncode, 1)
        self.assertIn("N3 is also a new entry in #7", r.stderr)

    def test_check_names_a_drafts_clash_and_passes(self):
        # The draft meets this check itself before it is marked ready.
        self.open_pr(7, "fix/other", notes(1, 2, 3), draft=True)
        self.branch(notes(1, 2, 3))
        r = self.run_script("check")
        self.assertEqual(r.returncode, 0)
        self.assertIn("N3 is also a new entry in draft #7", r.stderr)

    def test_check_does_not_clash_with_its_own_pr(self):
        self.open_pr(7, "fix/mine", notes(1, 2, 3))
        self.branch(notes(1, 2, 3))
        r = self.run_script("check")
        self.assertEqual((r.returncode, r.stderr), (0, ""))

    def test_check_ignores_a_prs_number_that_main_gave_it(self):
        # A pull request that merged main holds main's entries: not its own.
        self.main_moves(notes(1, 2, 3))
        self.git("fetch", "-q", "origin")
        self.open_pr(7, "fix/other", notes(1, 2, 3, 4))
        self.branch(notes(1, 2, 3, 5))
        r = self.run_script("check")
        self.assertEqual((r.returncode, r.stderr), (0, ""))

    def test_check_refuses_two_entries_with_one_number(self):
        # What a rebase leaves when both sides' entries are kept.
        self.branch(notes(1, 2) + "### N2. Another question (ours)\n")
        r = self.run_script("check")
        self.assertEqual(r.returncode, 1)
        self.assertIn("N2 is on two entries", r.stderr)

    def test_check_asks_nothing_for_a_branch_that_adds_no_number(self):
        self.branch(notes(1, 2) + "More text.\n")
        os.remove(self.gh_out)
        self.git("remote", "set-url", "origin", os.path.join(self.tmp, "nowhere"))
        r = self.run_script("check")
        self.assertEqual((r.returncode, r.stderr), (0, ""))
        self.assertFalse(os.path.exists(self.gh_log))

    def test_check_passes_a_repo_without_notes(self):
        self.git("checkout", "-q", "-b", "fix/none", "origin/main")
        self.git("rm", "-q", "NOTES.md")
        self.git("commit", "-q", "-m", "x")
        self.assertEqual(self.run_script("check").returncode, 0)

    def test_check_exits_2_when_it_cannot_ask(self):
        self.branch(notes(1, 2, 3))
        os.remove(self.gh_out)
        r = self.run_script("check")
        self.assertEqual(r.returncode, 2)
        self.assertIn("gh pr list failed", r.stderr)
        self.assertNotIn("Traceback", r.stderr)

    def test_check_exits_2_when_the_fetch_fails(self):
        self.branch(notes(1, 2, 3))
        self.git("remote", "set-url", "origin", os.path.join(self.tmp, "nowhere"))
        r = self.run_script("check")
        self.assertEqual(r.returncode, 2)
        self.assertIn("git fetch failed", r.stderr)

    def test_a_wrong_call_prints_the_usage(self):
        for args in ((), ("take",), ("next", "x")):
            r = self.run_script(*args)
            self.assertEqual(r.returncode, 2, args)
            self.assertIn("usage: notes_numbers.py next|check", r.stderr)


if __name__ == "__main__":
    unittest.main()

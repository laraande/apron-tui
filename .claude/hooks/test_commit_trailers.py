"""Tests for .claude/hooks/commit_trailers.py, the session-link check of a branch's commit messages.

Run by `make check` (make hooktest). The pure cases call session_links;
the repo cases build a scratch git repo with a base on origin/main and
a branch, then run the real script on it.
"""

import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import commit_trailers as m  # noqa: E402

SCRIPT = os.path.join(HERE, "commit_trailers.py")
CO = "Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
LINK = "https://claude.ai/code/session_0123abc"


class SessionLinksTest(unittest.TestCase):
    def test_co_authored_by_alone_passes(self):
        self.assertEqual(m.session_links("fix(ui): x\n\nBody.\n\n" + CO + "\n"), [])

    def test_a_session_trailer_is_found(self):
        msg = "fix(ui): x\n\n" + CO + "\nClaude-Session: " + LINK + "\n"
        self.assertEqual(m.session_links(msg), ["Claude-Session: " + LINK])

    def test_the_trailer_key_in_any_case(self):
        self.assertEqual(len(m.session_links("x\n\nclaude-session: abc\n")), 1)
        self.assertEqual(len(m.session_links("x\n\nCLAUDE-SESSION:abc\n")), 1)

    def test_a_session_link_anywhere_is_found(self):
        self.assertEqual(m.session_links("x\n\nSee " + LINK + " for the run.\n"),
                         ["See " + LINK + " for the run."])
        self.assertEqual(len(m.session_links("x\n\nclaude.ai/code/session_9\n")), 1)

    def test_prose_naming_the_trailer_passes(self):
        # This fix's own messages name the trailer without carrying one.
        msg = ("fix(hooks): refuse a session link\n\nThe builder ended its commit with a\n"
               "Claude-Session trailer; a claude.ai link to a session is refused.\n")
        self.assertEqual(m.session_links(msg), [])

    def test_other_claude_links_pass(self):
        self.assertEqual(m.session_links("x\n\nhttps://claude.ai/code\nhttps://claude.com/claude-code\n"), [])


def clean_env():
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_CONFIG_GLOBAL"] = os.devnull
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    return env


class ScriptTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = self.tmp.name
        self.env = clean_env()
        self.git("init", "-q", "-b", "main")
        self.commit("base")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "-c", "work")

    def git(self, *args):
        return subprocess.run(
            ["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", *args],
            cwd=self.root, env=self.env, check=True, capture_output=True, text=True,
        ).stdout

    def commit(self, msg):
        self.git("commit", "-q", "--allow-empty", "-m", msg)
        return self.git("rev-parse", "HEAD").strip()

    def run_script(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", SCRIPT, *args], cwd=self.root, env=self.env,
                              capture_output=True, text=True)

    def test_clean_branch_exits_0(self):
        self.commit("fix(ui): one\n\n" + CO)
        r = self.run_script("origin/main")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(r.stdout, "")

    def test_a_branch_commit_with_a_session_link_exits_1(self):
        self.commit("fix(ui): one\n\n" + CO)
        sha = self.commit("fix(ui): two\n\n" + CO + "\nClaude-Session: " + LINK)
        r = self.run_script("origin/main")
        self.assertEqual(r.returncode, 1)
        self.assertIn(sha[:12] + " fix(ui): two: Claude-Session: " + LINK, r.stdout)
        self.assertNotIn("one", r.stdout)
        self.assertIn("--fixup=reword:", r.stderr)

    def test_commits_on_the_base_do_not_count(self):
        self.git("switch", "-q", "main")
        self.commit("old\n\nClaude-Session: " + LINK)
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "work")
        self.git("merge", "-q", "--no-edit", "main")
        self.commit("fix(ui): one\n\n" + CO)
        r = self.run_script("origin/main")
        self.assertEqual(r.returncode, 0, r.stdout)

    def test_a_folded_reword_clears_it(self):
        sha = self.commit("fix(ui): one\n\n" + CO + "\nClaude-Session: " + LINK)
        self.assertEqual(self.run_script("origin/main").returncode, 1)
        # --fixup=reword takes no -m: an editor writes the new message,
        # keeping the amend! subject git put on its first line.
        editor = os.path.join(self.root, ".git", "editor.sh")
        with open(editor, "w") as f:
            f.write('#!/bin/sh\nhead -n 1 "$1" > "$1.new"\nprintf "\\nfix(ui): one\\n\\n%s\\n" "$CO" >> "$1.new"\n'
                    'mv "$1.new" "$1"\n')
        os.chmod(editor, 0o755)
        self.env.update(GIT_EDITOR=editor, CO=CO)
        self.git("commit", "-q", "--allow-empty", "--fixup=reword:" + sha)
        self.git("-c", "sequence.editor=true", "rebase", "-q", "-i", "--autosquash", "origin/main")
        r = self.run_script("origin/main")
        self.assertEqual(r.returncode, 0, r.stdout)

    def test_a_bad_base_exits_2(self):
        r = self.run_script("origin/nope")
        self.assertEqual(r.returncode, 2)
        self.assertIn("is origin/nope a ref?", r.stderr)

    def test_usage_exits_2(self):
        self.assertEqual(self.run_script().returncode, 2)


if __name__ == "__main__":
    unittest.main()

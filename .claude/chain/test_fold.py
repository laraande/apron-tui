"""Tests for fold.py. Run by `make check` (make hooktest)."""

import contextlib
import io
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

# git here runs on the tests' own scratch repositories (see test_check_validation).
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import fold  # noqa: E402
import test_fix_lane  # noqa: E402


def sh(cwd, *args, **kw):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True, **kw).stdout


class FoldTest(unittest.TestCase):
    """base: go.mod, pkg/a.go (Two returns 1); then the commits a test adds."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = os.path.realpath(self.tmp.name)
        self.wt = os.path.join(root, "wt")
        self.out = os.path.join(root, "out")
        os.makedirs(self.wt)
        os.makedirs(self.out)
        sh(self.wt, "git", "init", "-q", "-b", "main")
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(self.wt, "git", "config", k, v)
        self.write("go.mod", "module example.com/x\n\ngo 1.21\n")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 1 }\n")
        self.commit("base")
        self.base = self.rev("HEAD")
        sh(self.wt, "git", "switch", "-q", "-c", "m2/x")

    def write(self, rel, text):
        p = os.path.join(self.wt, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(text)

    def commit(self, msg, fixup=None):
        sh(self.wt, "git", "add", "-A")
        sh(self.wt, "git", "commit", "-q", "--allow-empty", *(["--fixup=" + fixup] if fixup else ["-m", msg]))
        return self.rev("HEAD")

    def rev(self, r):
        return sh(self.wt, "git", "rev-parse", r).strip()

    def rehearse(self, *extra):
        argv = ["fold.py", "rehearse", "--worktree", self.wt, "--base", self.base, "--scratch", self.out + "/scratch/fold",
                "--report", self.out + "/fold-rehearsal.json"] + list(extra)
        so, se = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(so), contextlib.redirect_stderr(se):
            code = fold.main(argv)
        return code, (json.loads(so.getvalue()) if so.getvalue() else None), se.getvalue()

    def assertUntouched(self, head):
        self.assertEqual(self.rev("HEAD"), head)
        self.assertEqual(sh(self.wt, "git", "status", "--porcelain"), "")
        self.assertFalse(os.path.exists(self.out + "/scratch/fold"))
        self.assertEqual(sh(self.wt, "git", "branch", "--list", "chain-fold-rehearsal-*"), "")
        self.assertEqual(len(sh(self.wt, "git", "worktree", "list").splitlines()), 1)

    def test_a_clean_fold_passes_every_commit(self):
        a = self.commit("feat: two")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.write("pkg/a_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal()\n\t}\n}\n")
        self.commit("", fixup=a)
        self.write("pkg/b.go", "package pkg\n\nfunc Three() int { return 3 }\n")
        self.commit("feat: three")
        head = self.rev("HEAD")
        code, got, err = self.rehearse()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual([c["go_test"] for c in got["commits"]], ["pass", "pass"])
        self.assertEqual(got["commits"][0]["was"], a[:12])
        self.assertUntouched(head)

    def test_a_fixup_on_the_wrong_commit_leaves_it_red(self):
        # M2.4a1: fixups aimed at the first commit used code a later one
        # adds. Each commit passes as built; folded, the first does not.
        a = self.commit("feat: two")
        self.write("pkg/h.go", "package pkg\n\nfunc helper() int { return 2 }\n")
        self.commit("feat: helper")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return helper() }\n")
        self.commit("", fixup=a)
        head = self.rev("HEAD")
        code, got, _ = self.rehearse()
        self.assertEqual((code, got["verdict"]), (1, "fail"))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["fail", "not run"])
        with open(self.out + "/fold-rehearsal.json") as f:
            rep = json.load(f)
        self.assertEqual(rep["failed"]["subject"], "feat: two")
        self.assertIn("helper", rep["failed"]["go_test"])
        self.assertNotIn("helper", json.dumps(got))  # go test's output stays in the report
        self.assertUntouched(head)

    def test_a_conflict_is_reported_and_aborted(self):
        a = self.commit("feat: two")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 22 }\n")
        self.commit("feat: twenty-two")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 222 }\n")
        self.commit("", fixup=a)
        head = self.rev("HEAD")
        code, got, _ = self.rehearse()
        self.assertEqual((code, got["verdict"], got["commits"]), (1, "conflict", []))
        self.assertUntouched(head)

    def test_a_fix_moves_its_red_test_before_testing(self):
        # The brief commit holds the red reproducing test: folded without
        # the move it fails; with fix_lane.py's move every commit passes.
        self.write("docs/briefs/fix-a.md", "# fix-a\n")
        self.write("pkg/a_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal()\n\t}\n}\n")
        pin = self.commit("docs(briefs): fix-a")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 3 }\n")
        fx = self.commit("fix(pkg): two")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.commit("", fixup=fx)
        head = self.rev("HEAD")
        code, got, _ = self.rehearse()
        self.assertEqual((code, got["commits"][0]["go_test"]), (1, "fail"))
        code, got, err = self.rehearse("--brief-commit", pin, "--brief", "docs/briefs/fix-a.md")
        self.assertEqual((code, [c["go_test"] for c in got["commits"]]), (0, ["pass", "pass"]), err)
        self.assertUntouched(head)

    def test_a_reword_fixup_folds_into_the_new_message(self):
        # A finding marks a commit message stale: the fixer commits
        # `git commit --fixup=reword:<sha>` (an amend! commit), and the
        # fold's autosquash gives the commit its new message.
        a = self.commit("feat: tow")
        self.write("pkg/b.go", "package pkg\n\nfunc Three() int { return 3 }\n")
        self.commit("feat: three")
        editor = "printf 'amend! feat: tow\\n\\nfeat: two\\n\\nthe new body\\n' >"
        sh(self.wt, "git", "commit", "-q", "--fixup=reword:" + a, env=dict(os.environ, GIT_EDITOR=editor))
        self.assertEqual(sh(self.wt, "git", "log", "-1", "--format=%s").strip(), "amend! feat: tow")
        head = self.rev("HEAD")
        code, got, err = self.rehearse()
        self.assertEqual((code, got["verdict"], [c["go_test"] for c in got["commits"]]), (0, "ok", ["pass", "pass"]), err)
        self.assertEqual(got["commits"][0]["was"], a[:12])
        self.assertUntouched(head)
        # The fold itself, as the workflow runs it.
        sh(self.wt, "git", "rebase", "-q", "--autosquash", self.base, env=dict(os.environ, GIT_EDITOR="false"))
        self.assertEqual(sh(self.wt, "git", "log", "-1", "--format=%B", "HEAD~1").strip(), "feat: two\n\nthe new body")
        self.assertEqual(sh(self.wt, "git", "log", "--format=%s", "%s..HEAD" % self.base).splitlines(), ["feat: three", "feat: two"])

    def test_a_deadline_stops_go_test_and_still_cleans_up(self):
        # Code review: a runner killed at its timeout never reaches the
        # finally, leaving the worktree and branch. fold.py stops itself
        # first, at --deadline, and cleans up.
        self.write("pkg/slow_test.go", "package pkg\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) { time.Sleep(20 * time.Second) }\n")
        self.commit("test: slow")
        head = self.rev("HEAD")
        code, got, _ = self.rehearse("--deadline", "2")
        self.assertEqual((code, got["verdict"], got["commits"][0]["go_test"]), (1, "timeout", "timeout"))
        self.assertUntouched(head)

    def test_a_deadline_stops_the_submodule_step_and_still_cleans_up(self):
        # Found while fixing gates.py --on-base's submodule step: the
        # update before each commit's go test ran outside the deadline, so
        # a submodule update that hangs left the worktree and branch to the
        # runner's kill.
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat: b")
        head = self.rev("HEAD")
        path, pidfile = test_fix_lane.hanging_git(self.out + "/hang")
        start = time.monotonic()
        with mock.patch.dict(os.environ, {"PATH": path}):
            code, got, _ = self.rehearse("--deadline", "2")
        self.assertLess(time.monotonic() - start, 20)
        # go test never started: the commit says which step ran out of time.
        self.assertEqual((code, got["verdict"], got["commits"][0]["go_test"], got["commits"][0].get("submodule")),
                         (1, "timeout", "not run", "timeout"))
        with open(self.out + "/fold-rehearsal.json") as f:
            self.assertEqual(json.load(f)["timeout"]["step"], "submodule")
        self.assertTrue(test_fix_lane.gone(pidfile))
        self.assertUntouched(head)

    def main_moves(self, text):
        """main gains a commit changing pkg/a.go; the branch stays on the old base. Returns main's head."""
        head = self.rev("HEAD")
        sh(self.wt, "git", "switch", "-q", "main")
        self.write("pkg/a.go", text)
        m = self.commit("main moves")
        sh(self.wt, "git", "switch", "-q", "m2/x")
        self.assertEqual(self.rev("HEAD"), head)
        return m

    def test_conflicts_only_onto_a_moved_main(self):
        # The preflight's rehearsal onto origin/main: main moved, no
        # conflict: ok, with no go test (a red commit is not its business)
        # and no tree check (the folded tree has main's changes).
        a = self.commit("feat: two")
        self.write("pkg/b.go", "package pkg\n\nfunc Three() int { return 4 }\n")
        self.write("pkg/b_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestThree(t *testing.T) {\n\tif Three() != 3 {\n\t\tt.Fatal()\n\t}\n}\n")
        self.commit("", fixup=a)
        head = self.rev("HEAD")
        m = self.main_moves("package pkg\n\n// Two is two.\nfunc Two() int { return 1 }\n")
        code, got, err = self.rehearse_onto(m)
        self.assertEqual((code, got["verdict"], [c["go_test"] for c in got["commits"]]), (0, "ok", ["not run"]), err)
        self.assertUntouched(head)

    def test_conflicts_only_reports_a_conflict_with_main(self):
        a = self.commit("feat: two")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.commit("", fixup=a)
        head = self.rev("HEAD")
        m = self.main_moves("package pkg\n\nfunc Two() int { return 3 }\n")
        code, got, _ = self.rehearse_onto(m)
        self.assertEqual((code, got["verdict"]), (1, "conflict"))
        self.assertUntouched(head)

    def test_update_refs_in_the_users_config_moves_no_other_branch(self):
        a = self.commit("feat: two")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("", fixup=a)
        sh(self.wt, "git", "branch", "keep", a)
        sh(self.wt, "git", "config", "rebase.updateRefs", "true")
        code, got, err = self.rehearse()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(self.rev("keep"), a)

    def rehearse_onto(self, m, *extra):
        argv = ["fold.py", "rehearse", "--worktree", self.wt, "--base", m, "--scratch", self.out + "/scratch/fold",
                "--report", self.out + "/fold-main.json", "--conflicts-only", "yes"] + list(extra)
        so, se = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(so), contextlib.redirect_stderr(se):
            code = fold.main(argv)
        return code, (json.loads(so.getvalue()) if so.getvalue() else None), se.getvalue()

    def test_usage(self):
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(self.rehearse("--conflicts-only", "no")[0], 2)
            self.assertEqual(self.rehearse_onto(self.base, "--brief-commit", self.base, "--brief", "docs/briefs/fix-a.md")[0], 2)
        os.makedirs(self.out + "/scratch/fold")
        self.assertEqual(self.rehearse()[0], 2)
        self.assertEqual(self.rehearse("--brief-commit", self.base)[0], 2)
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(fold.main(["fold.py", "rehearse", "--worktree"]), 2)
            self.assertEqual(fold.main(["fold.py"]), 2)
            self.assertEqual(fold.main(["fold.py", "squash"]), 2)


if __name__ == "__main__":
    unittest.main()

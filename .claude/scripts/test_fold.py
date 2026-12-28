"""Tests for fold.py. Run by `make check` (make hooktest)."""

import contextlib
import hashlib
import io
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

# git here runs on the tests' own scratch repositories: a GIT_DIR inherited
# from the caller (git rebase --exec in a worktree) would point it elsewhere.
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import fold  # noqa: E402
import test_fix_lane  # noqa: E402


def sh(cwd, *args, **kw):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True, **kw).stdout


class Repo(unittest.TestCase):
    """A repository at --worktree. base: go.mod, pkg/a.go (Two returns 1); then the commits a test adds."""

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



class FoldTest(Repo):
    """fold.py rehearse."""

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

    def test_a_claim_that_merged_main_folds_from_origins_head(self):
        # The workflow's final check on a claim rebase.py refuses (#534): a
        # mockup and a merge of main on origin, then the built commits and
        # a fixup. The base is origin's head of the branch.
        self.write("docs/mockups/x.html", "<p>\n")
        self.commit("docs(mockups): x")
        sh(self.wt, "git", "switch", "-q", "main")
        sh(self.wt, "git", "switch", "-q", "-c", "other")
        self.write("pkg/c.go", "package pkg\n")
        self.commit("feat: other")
        sh(self.wt, "git", "switch", "-q", "main")
        sh(self.wt, "git", "merge", "-q", "--no-ff", "--no-edit", "other")
        sh(self.wt, "git", "switch", "-q", "m2/x")
        sh(self.wt, "git", "merge", "-q", "--no-edit", "main")
        self.base = "refs/remotes/origin/m2/x"
        sh(self.wt, "git", "update-ref", self.base, "HEAD")
        self.write("pkg/b.go", "package pkg\n\nfunc Three() int { return 3 }\n")
        b = self.commit("feat: three")
        self.write("pkg/b.go", "package pkg\n\nfunc Three() int { return 1 + 2 }\n")
        self.commit("", fixup=b)
        head = self.rev("HEAD")
        code, got, err = self.rehearse("--deadline", "3600")
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual([(c["was"], c["go_test"]) for c in got["commits"]], [(b[:12], "pass")])
        self.assertUntouched(head)

    def test_a_fixup_of_a_commit_before_the_base_is_a_fail(self):
        # Code review of #569: a fixup of a commit origin holds folds
        # nowhere, and its exit 2 passed for a refusal, which ends no run.
        self.write("docs/mockups/x.html", "<p>\n")
        mockup = self.base = self.commit("docs(mockups): x")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat: b")
        self.write("docs/mockups/x.html", "<p>x\n")
        self.commit("", fixup=mockup)
        head = self.rev("HEAD")
        code, got, err = self.rehearse()
        self.assertEqual((code, got["verdict"], got["commits"]), (1, "fail", []), err)
        with open(got["report"], encoding="utf-8") as f:
            self.assertIn("2 commits after the fold, 1 expected", json.load(f)["fold"])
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

    def test_a_submodule_the_branch_moved_comes_from_its_own_worktree(self):
        # The commit is in the branch worktree's own copy only, and no URL
        # answers.
        root = os.path.dirname(self.wt)
        sub, top = os.path.join(root, "sub"), self.wt
        c = ("-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false")
        os.makedirs(sub)
        sh(sub, "git", "init", "-q", "-b", "main")
        sh(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "a")
        sh(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "protocol")
        self.base = self.commit("the spec")
        self.wt = os.path.join(root, "branch")
        sh(top, "git", "worktree", "add", "-q", "-b", "m2/y", self.wt, "HEAD")
        fold.fix_lane.submodules(self.wt)
        sh(os.path.join(self.wt, "protocol"), "git", *c, "commit", "-q", "--allow-empty", "-m", "b")
        self.commit("chore: bump the spec")
        os.rename(sub, sub + "-away")
        code, got, err = self.rehearse()
        self.assertEqual((code, got and got["verdict"]), (0, "ok"), err)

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


class PushedTest(Repo):
    """fold.py pushed: a slice claimed as a draft PR pushes its claim
    (PLAN, BACKLOG and brief edits) without -u, so the fold asks origin which commits it holds
    and refuses a fixup or amend! that would fold into one of them. Each
    case also checks git's own autosquash agrees: origin's head stays on
    the folded branch exactly when the check lets the fold go on."""

    def setUp(self):
        super().setUp()
        self.origin = os.path.join(os.path.dirname(self.wt), "origin.git")
        sh(os.path.dirname(self.wt), "git", "init", "-q", "--bare", self.origin)
        sh(self.wt, "git", "remote", "add", "origin", self.origin)

    def claim(self):
        """The draft PR's claim: push without -u (no upstream)."""
        sh(self.wt, "git", "push", "-q", "origin", "m2/x")
        self.assertEqual(subprocess.run(["git", "-C", self.wt, "rev-parse", "-q", "--verify", "@{u}"],
                                        capture_output=True).returncode, 1)
        return self.rev("HEAD")

    def pushed(self):
        so, se = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(so), contextlib.redirect_stderr(se):
            code = fold.main(["fold.py", "pushed", "--worktree", self.wt, "--base", self.base])
        return code, so.getvalue() + se.getvalue()

    def git_keeps(self, r):
        """Whether git's autosquash onto base keeps origin's head r on the
        branch, folded in a scratch worktree."""
        scratch = os.path.join(self.out, "agree")
        sh(self.wt, "git", "worktree", "add", "-q", "--detach", scratch, "HEAD")
        try:
            sh(scratch, "git", "-c", "rebase.updateRefs=false", "rebase", "-q", "--autosquash", self.base,
               env=dict(os.environ, GIT_EDITOR="true", GIT_SEQUENCE_EDITOR="true"))
            return subprocess.run(["git", "-C", scratch, "merge-base", "--is-ancestor", r, "HEAD"]).returncode == 0
        finally:
            sh(self.wt, "git", "worktree", "remove", "--force", scratch)

    def assertPushed(self, r, code, want):
        got, said = self.pushed()
        self.assertEqual(got, code, said)
        self.assertEqual(self.git_keeps(r), code == 0, "git's autosquash disagrees")
        if want:
            self.assertIn(want, said)
        return said

    def plan_and_brief(self):
        self.write("docs/PLAN.md", "plan\n")
        plan = self.commit("docs(plan): x")
        self.write("docs/briefs/M2.x.md", "brief\n")
        brief = self.commit("docs(briefs): M2.x")
        return plan, brief

    def test_no_branch_on_origin_goes_on(self):
        a = self.commit("feat: two")
        self.commit("", fixup=a)
        self.assertEqual(self.pushed(), (0, ""))

    def test_a_claim_at_base_holds_nothing(self):
        r = self.claim()  # pushed before the first commit
        a = self.commit("feat: two")
        self.commit("", fixup=a)
        self.assertPushed(r, 0, None)

    def test_a_fixup_of_a_built_commit_goes_on(self):
        self.plan_and_brief()
        r = self.claim()
        a = self.commit("feat: two")
        self.commit("", fixup=a)
        self.assertPushed(r, 0, None)

    def test_a_fixup_of_the_pushed_plan_edit_is_refused(self):
        plan, _ = self.plan_and_brief()
        r = self.claim()
        self.commit("feat: two")
        self.write("docs/PLAN.md", "plan 2\n")
        f = self.commit("", fixup=plan)
        said = self.assertPushed(r, 1, f[:12])
        self.assertIn(plan[:12], said)
        self.assertIn("without -u", said)

    def test_an_amend_of_a_pushed_commit_is_refused(self):
        _, brief = self.plan_and_brief()
        r = self.claim()
        # What `git commit --fixup=reword:<sha>` makes, with a new message.
        sh(self.wt, "git", "commit", "-q", "--allow-empty", "-m", "amend! docs(briefs): M2.x", "-m", "docs(briefs): M2.x, reworded")
        self.assertPushed(r, 1, brief[:12])

    def test_a_fixup_of_a_fixup_of_a_pushed_commit_is_refused(self):
        plan, _ = self.plan_and_brief()
        r = self.claim()
        a = self.commit("feat: two")
        self.commit("", fixup=a)
        self.write("docs/PLAN.md", "plan 2\n")
        f1 = self.commit("", fixup=plan)
        self.write("docs/PLAN.md", "plan 3\n")
        self.commit("", fixup=f1)  # fixup! fixup! docs(plan): x
        self.assertPushed(r, 1, plan[:12])

    def test_a_fixup_naming_a_pushed_commit_by_sha_is_refused(self):
        plan, _ = self.plan_and_brief()
        r = self.claim()
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("fixup! " + plan[:10])
        self.assertPushed(r, 1, plan[:12])

    def test_a_fixup_naming_a_pushed_subject_by_its_start_is_refused(self):
        plan, _ = self.plan_and_brief()
        r = self.claim()
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("fixup! docs(plan)")
        self.assertPushed(r, 1, plan[:12])

    def test_a_whole_subject_wins_over_an_earlier_one_it_starts(self):
        # git's autosquash takes a commit whose whole subject matches before
        # an earlier one the subject only starts: here the built commit.
        self.write("docs/PLAN.md", "plan\n")
        self.commit("docs(plan): x, the row")
        r = self.claim()
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("docs(plan): x")
        self.write("docs/PLAN.md", "plan 3\n")
        self.commit("fixup! docs(plan): x")
        self.assertPushed(r, 0, None)

    def test_a_branch_whose_name_ends_in_this_ones_is_not_read(self):
        # ls-remote's pattern matches the end of a name: a/refs/heads/m2/x,
        # at base, sorts first and must not stand for origin's m2/x.
        plan, _ = self.plan_and_brief()
        r = self.claim()
        sh(self.wt, "git", "push", "-q", "origin", self.base + ":refs/heads/a/refs/heads/m2/x")
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("", fixup=plan)
        self.assertPushed(r, 1, plan[:12])

    def test_origin_holding_a_fixup_is_refused(self):
        plan, _ = self.plan_and_brief()
        self.write("docs/PLAN.md", "plan 2\n")
        f = self.commit("", fixup=plan)
        r = self.claim()
        self.assertPushed(r, 1, f[:12])

    def test_origin_ahead_of_the_branch_is_refused(self):
        self.plan_and_brief()
        self.claim()
        sh(self.wt, "git", "commit", "-q", "--amend", "-m", "docs(briefs): M2.x, reworded")
        code, said = self.pushed()
        self.assertEqual(code, 1, said)
        self.assertIn("not on this branch", said)

    def main_moves(self):
        """A commit on main after base, merged into the branch."""
        sh(self.wt, "git", "switch", "-q", "main")
        self.write("m.txt", "m\n")
        m = self.commit("chore: main moves")
        sh(self.wt, "git", "switch", "-q", "m2/x")
        sh(self.wt, "git", "merge", "-q", "--no-ff", "-m", "Merge main into m2/x", "main")
        return m

    def test_origin_holding_a_merge_is_refused(self):
        # The fold's rebase drops merges: one origin holds would leave
        # origin's head off the branch, though no fixup aims at it.
        self.plan_and_brief()
        self.main_moves()
        r = self.claim()
        a = self.commit("feat: two")
        self.commit("", fixup=a)
        self.assertPushed(r, 1, "merge")

    def test_a_base_off_origins_line_is_refused(self):
        # Origin's claim sits on an older base: the rebase onto --base
        # replays the pushed commits onto a new parent.
        self.plan_and_brief()
        r = self.claim()
        self.base = self.main_moves()
        a = self.commit("feat: two")
        self.commit("", fixup=a)
        self.assertPushed(r, 1, "not on origin's line")

    def test_a_fixup_naming_a_pushed_commit_by_message_search_is_refused(self):
        # :/<regex> names the youngest commit whose message matches: git
        # resolves the name whole, before any ^{commit}.
        self.plan_and_brief()
        r = self.claim()
        self.commit("feat: two")
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("fixup! :/^docs")
        self.assertPushed(r, 1, None)

    def test_a_short_sha_shared_with_a_blob_names_the_commit(self):
        # git's autosquash prefers the commit when a short name also
        # starts another object's id (core.disambiguate=committish).
        plan, _ = self.plan_and_brief()
        r = self.claim()
        n = 0
        while not hashlib.sha1(b"blob %d\0" % len(str(n)) + str(n).encode()).hexdigest().startswith(plan[:4]):
            n += 1
        blob = subprocess.run(["git", "-C", self.wt, "hash-object", "-w", "--stdin"], input=str(n), capture_output=True,
                              text=True, check=True).stdout.strip()
        self.assertTrue(blob.startswith(plan[:4]))
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("fixup! " + plan[:4])
        self.assertPushed(r, 1, plan[:12])

    def test_a_squash_of_a_pushed_commit_is_refused(self):
        plan, _ = self.plan_and_brief()
        r = self.claim()
        self.write("docs/PLAN.md", "plan 2\n")
        sh(self.wt, "git", "add", "-A")
        sh(self.wt, "git", "commit", "-q", "-m", "squash! docs(plan): x", "-m", "more")
        self.assertPushed(r, 1, plan[:12])

    def test_unicode_space_after_the_prefix_is_no_target(self):
        # git skips only ' \t\n\r' after fixup!: an NBSP keeps the subject
        # from matching, so git leaves the commit a pick.
        self.plan_and_brief()
        r = self.claim()
        self.write("docs/PLAN.md", "plan 2\n")
        self.commit("fixup!  docs(plan): x")
        self.assertPushed(r, 0, None)

    def test_a_name_resolving_to_a_later_commit_is_no_target(self):
        # git's todo list finds a name only among the commits before it.
        a = self.commit("feat: two")
        self.commit("fixup! m2/x")
        c = self.commit("feat: three")
        commits = [a, self.rev("HEAD~1"), c]
        subjects = ["feat: two", "fixup! m2/x", "feat: three"]
        self.assertEqual(fold.roots(self.wt, commits, subjects), {})

    def test_a_base_naming_no_commit_is_a_usage_error(self):
        # Even with no branch on origin to compare it with.
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(fold.main(["fold.py", "pushed", "--worktree", self.wt, "--base", "nosuchref"]), 2)

    def test_usage_and_origin_unreachable(self):
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(fold.main(["fold.py", "pushed", "--worktree", self.wt]), 2)
            self.assertEqual(fold.main(["fold.py", "pushed", "--worktree", self.wt, "--base", "-x"]), 2)
        sh(self.wt, "git", "remote", "set-url", "origin", os.path.join(self.out, "missing.git"))
        self.assertEqual(self.pushed()[0], 2)
        sh(self.wt, "git", "remote", "set-url", "origin", self.origin)
        sh(self.wt, "git", "switch", "-q", "--detach")
        self.assertEqual(self.pushed()[0], 2)


if __name__ == "__main__":
    unittest.main()

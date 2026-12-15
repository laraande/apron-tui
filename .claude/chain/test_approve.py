"""Tests for approve.py. Run by `make check` (make hooktest)."""

import contextlib
import errno
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest

# git here runs on the tests' own scratch repositories (see test_check_validation).
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import approve  # noqa: E402


def sh(cwd, *args):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True).stdout


class Repo(unittest.TestCase):
    """A repository with a linked worktree wt (branch m2/x) and an out prefix."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        t = os.path.realpath(self.tmp.name)
        self.main = os.path.join(t, "main")
        os.makedirs(self.main)
        sh(self.main, "git", "init", "-q", "-b", "main")
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(self.main, "git", "config", k, v)
        sh(self.main, "git", "commit", "-q", "--allow-empty", "-m", "base")
        self.wt = os.path.join(t, "wt")
        sh(self.main, "git", "worktree", "add", "-q", "-b", "m2/x", self.wt)
        self.prefix = os.path.join(t, "out")
        self.args = {"row": "M2.3e", "worktree": self.wt, "brief": self.wt + "/docs/briefs/M2.3e.md",
                     "briefCommit": "abcdef1", "base": "b" * 40, "out": self.prefix}
        self.n = 0

    def run_(self, *argv, cwd=None):
        out, err = io.StringIO(), io.StringIO()
        old = os.getcwd()
        os.chdir(cwd or self.main)
        try:
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = approve.main(list(argv))
        finally:
            os.chdir(old)
        return code, out.getvalue(), err.getvalue()

    def pending(self, args=None, wt=None):
        f = os.path.join(self.tmp.name, "args.json")
        with open(f, "w") as fh:
            json.dump(args or self.args, fh)
        return self.run_("pending", "--worktree", wt or self.wt, "--args", f)

    def out(self, n=None):
        self.n += 1
        d = "%s-20261212T00000%dZ-abcdef" % (self.prefix, n if n is not None else self.n)
        os.makedirs(d)
        return d

    def check(self, args=None):
        return self.run_("check", "--worktree", self.wt, "--args", json.dumps(args or self.args))

    def take(self, args=None, out=None):
        return self.run_("take", "--worktree", self.wt, "--args", json.dumps(args or self.args), "--out", out or self.out())

    def gitdir(self, wt=None):
        return approve.git_dir(wt or self.wt)


class ApproveTest(Repo):
    def test_pending_then_approve_then_take_passes_once(self):
        self.assertEqual(self.pending()[0], 0)
        code, out, _ = self.run_("approve")
        self.assertEqual(code, 0)
        self.assertIn("briefCommit", out)
        self.assertEqual(self.check()[0], 0)
        o = self.out()
        code, out, err = self.take(out=o)
        self.assertEqual(code, 0, err)
        self.assertEqual(out.strip(), "TAKEN=" + approve.sha256(approve.canonical(self.args)))
        self.assertTrue(os.path.exists(os.path.join(o, approve.TAKEN)))
        # One approval, one run.
        for step in (self.check, self.take):
            code, _, err = step()
            self.assertEqual(code, 3)
            self.assertIn("no approved arguments", err)

    def test_check_names_each_difference(self):
        self.pending()
        self.run_("approve")
        changed = dict(self.args, base="c" * 40, briefCommit="1234567")
        code, out, err = self.check(changed)
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("base: approved \"" + "b" * 40 + "\", given \"" + "c" * 40 + "\"", err)
        self.assertIn("briefCommit: approved \"abcdef1\", given \"1234567\"", err)
        self.assertNotIn("row:", err)
        # Refused, the approval stays: the same arguments still pass.
        self.assertEqual(self.check()[0], 0)

    def test_check_names_an_added_or_missing_argument(self):
        self.pending()
        self.run_("approve")
        code, _, err = self.check(dict(self.args, kind="fix"))
        self.assertEqual(code, 3)
        self.assertIn("kind: approved \"(none)\", given \"fix\"", err)

    def test_script_is_not_compared(self):
        self.pending()
        self.run_("approve")
        self.assertEqual(self.check(dict(self.args, script={"preflight": []}))[0], 0)

    def test_pending_alone_is_not_an_approval(self):
        self.pending()
        code, _, err = self.check()
        self.assertEqual(code, 3)
        self.assertIn("make approve", err)

    def test_new_pending_withdraws_the_earlier_approval(self):
        self.pending()
        self.run_("approve")
        self.pending(dict(self.args, base="c" * 40))
        code, _, err = self.check()
        self.assertEqual(code, 3)
        self.assertIn("no approved arguments", err)

    def test_pending_refuses_another_worktree(self):
        code, _, err = self.pending(dict(self.args, worktree="/elsewhere"))
        self.assertEqual(code, 3)
        self.assertIn("/elsewhere", err)
        self.assertFalse(os.path.exists(os.path.join(self.gitdir(), approve.PENDING)))

    def test_pending_refuses_a_nested_value(self):
        code, _, err = self.pending(dict(self.args, base={"x": 1}))
        self.assertEqual(code, 2)
        self.assertIn("base", err)

    def test_approve_without_pending(self):
        code, _, err = self.run_("approve")
        self.assertEqual(code, 3)
        self.assertIn("no worktree has pending", err)

    def test_approve_finds_the_worktree_from_the_main_checkout(self):
        self.pending()
        self.assertEqual(self.run_("approve", cwd=self.main)[0], 0)
        self.assertTrue(os.path.exists(os.path.join(self.gitdir(), approve.APPROVED)))

    def test_approve_refuses_a_linked_worktree(self):
        # Its Makefile and approve.py are the branch's, which a builder may change.
        self.pending()
        code, _, err = self.run_("approve", cwd=self.wt)
        self.assertEqual(code, 3)
        self.assertIn("main checkout", err)
        self.assertFalse(os.path.exists(os.path.join(self.gitdir(), approve.APPROVED)))

    def test_approve_refuses_a_linked_pending_file(self):
        # A link would let a later edit of its target change what was approved.
        target = os.path.join(self.tmp.name, "a.json")
        with open(target, "w") as f:
            json.dump(self.args, f)
        for make in (os.symlink, os.link):
            p = os.path.join(self.gitdir(), approve.PENDING)
            make(target, p)
            code, _, err = self.run_("approve")
            self.assertEqual(code, 3, make)
            self.assertIn("is a link", err)
            os.remove(p)
        self.assertFalse(os.path.lexists(os.path.join(self.gitdir(), approve.APPROVED)))

    def test_approve_writes_its_own_file(self):
        self.pending()
        self.run_("approve")
        a = os.path.join(self.gitdir(), approve.APPROVED)
        self.assertFalse(os.path.islink(a))
        self.assertEqual(os.stat(a).st_nlink, 1)
        self.assertFalse(os.path.exists(os.path.join(self.gitdir(), approve.PENDING)))

    def test_pending_prints_the_sha(self):
        _, out, _ = self.pending()
        self.assertIn("sha256 " + approve.sha256(approve.canonical(self.args))[:12], out)

    def test_approve_with_two_pending_asks_which(self):
        self.pending()
        wt2 = self.wt + "2"
        sh(self.main, "git", "worktree", "add", "-q", "-b", "m2/y", wt2)
        self.pending(dict(self.args, worktree=wt2), wt=wt2)
        code, _, err = self.run_("approve")
        self.assertEqual(code, 3)
        self.assertIn("WT=", err)
        self.assertIn(wt2, err)
        self.assertEqual(self.run_("approve", "--worktree", wt2)[0], 0)
        self.assertTrue(os.path.exists(os.path.join(self.gitdir(wt2), approve.APPROVED)))
        self.assertFalse(os.path.exists(os.path.join(self.gitdir(), approve.APPROVED)))

    def test_files_stay_out_of_the_worktree(self):
        self.pending()
        self.run_("approve")
        self.assertEqual(sh(self.wt, "git", "status", "--porcelain"), "")


class CheckTest(Repo):
    def test_out_on_another_file_system(self):
        # A rename from the git dir into out fails across devices (EXDEV).
        self.pending()
        self.run_("approve")
        real = os.replace
        d = self.gitdir()

        def replace(src, dst):
            if os.path.dirname(os.path.realpath(src)) != os.path.dirname(os.path.realpath(dst)) and d in (src + dst):
                raise OSError(errno.EXDEV, "Invalid cross-device link")
            return real(src, dst)
        approve.os.replace = replace
        try:
            code, out, err = self.take()
        finally:
            approve.os.replace = real
        self.assertEqual(code, 0, err)
        self.assertTrue(out.startswith("TAKEN="))
        self.assertEqual(os.listdir(d).count(approve.CLAIMED), 0)

    def test_a_type_difference_is_refused_and_keeps_the_approval(self):
        self.args["draft"] = True
        self.pending()
        self.run_("approve")
        code, _, err = self.check(dict(self.args, draft=1))
        self.assertEqual(code, 3)
        self.assertIn("not the approved ones", err)
        self.assertTrue(os.path.exists(os.path.join(self.gitdir(), approve.APPROVED)))
        self.assertEqual(self.check()[0], 0)

    def test_a_refusal_keeps_the_approval(self):
        self.pending()
        self.run_("approve")
        self.assertEqual(self.check(dict(self.args, base="c" * 40))[0], 3)
        self.assertEqual(self.check()[0], 0)

    def test_no_out_directory(self):
        self.pending()
        self.run_("approve")
        code, _, err = self.take(out=os.path.join(self.tmp.name, "none"))
        self.assertEqual(code, 2)
        self.assertIn("no out directory", err)

    def test_refuses_a_linked_approval(self):
        target = os.path.join(self.tmp.name, "a.json")
        with open(target, "w") as f:
            f.write(approve.canonical(self.args))
        os.symlink(target, os.path.join(self.gitdir(), approve.APPROVED))
        for step in (self.check, self.take):
            code, _, err = step()
            self.assertEqual(code, 3)
            self.assertIn("is a link", err)


class TakeTest(Repo):
    """R140: check holds the approval; take, once the workflow has read the
    preflight's lines, moves it into the run's out."""

    def test_check_takes_nothing(self):
        self.pending()
        self.run_("approve")
        for _ in range(2):
            code, out, err = self.check()
            self.assertEqual(code, 0, err)
            self.assertEqual(out.strip(), "APPROVED=" + approve.sha256(approve.canonical(self.args)))
        self.assertTrue(os.path.exists(os.path.join(self.gitdir(), approve.APPROVED)))

    def test_take_refuses_other_arguments_and_keeps_the_approval(self):
        self.pending()
        self.run_("approve")
        o = self.out()
        code, out, err = self.take(dict(self.args, base="c" * 40), out=o)
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("base: approved", err)
        self.assertFalse(os.path.exists(os.path.join(o, approve.TAKEN)))
        self.assertEqual(self.take()[0], 0)

    def test_take_again_into_the_same_out(self):
        # A take whose TAKEN line the runner lost, or a resume after the
        # take ran: this run holds the approval, so take says so again; no
        # other run (another out) and no other arguments get it.
        self.pending()
        self.run_("approve")
        o = self.out()
        self.assertEqual(self.take(out=o)[0], 0)
        code, out, err = self.take(out=o)
        self.assertEqual(code, 0, err)
        self.assertEqual(out.strip(), "TAKEN=" + approve.sha256(approve.canonical(self.args)))
        code, _, err = self.take(dict(self.args, base="c" * 40), out=o)
        self.assertEqual(code, 3)
        self.assertIn("no approved arguments", err)
        code, _, err = self.take()
        self.assertEqual(code, 3)
        self.assertIn("no approved arguments", err)

    def test_take_into_a_taken_out_uses_a_live_approval(self):
        # A relay that names an earlier run's out, the same arguments
        # approved again: the live approval is taken, never left for
        # another run.
        self.pending()
        self.run_("approve")
        o = self.out()
        self.assertEqual(self.take(out=o)[0], 0)
        self.pending()
        self.run_("approve")
        code, out, err = self.take(out=o)
        self.assertEqual(code, 0, err)
        self.assertFalse(os.path.exists(os.path.join(self.gitdir(), approve.APPROVED)))
        code, _, err = self.check()
        self.assertEqual(code, 3)
        self.assertIn("no approved arguments", err)

    def test_take_again_refuses_a_linked_taken_file(self):
        self.pending()
        self.run_("approve")
        o = self.out()
        self.assertEqual(self.take(out=o)[0], 0)
        t = os.path.join(o, approve.TAKEN)
        os.rename(t, t + ".real")
        os.symlink(t + ".real", t)
        code, _, err = self.take(out=o)
        self.assertEqual(code, 3)
        self.assertIn("is a link", err)

    def test_take_without_an_approval(self):
        code, _, err = self.take()
        self.assertEqual(code, 3)
        self.assertIn("no approved arguments", err)

    def test_no_again_option(self):
        # The rerun that reused a taken approval is gone: nothing is taken
        # before the workflow has read the preflight's lines.
        with contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit):
                approve.main(["check", "--worktree", self.wt, "--args", "{}", "--again", "/x"])


class CanonicalTest(unittest.TestCase):
    def test_sorted_compact_unicode(self):
        self.assertEqual(approve.canonical({"b": "é", "a": True, "script": {"x": 1}}), '{"a":true,"b":"é"}')


if __name__ == "__main__":
    unittest.main()

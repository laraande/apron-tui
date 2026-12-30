"""Tests for fix_lane.py. Run by `make check` (make hooktest)."""

import contextlib
import io
import json
import os
import shutil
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
import fix_lane  # noqa: E402

BRIEF = "docs/briefs/fix-a.md"
FAILING = "package pkg\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal(\"want 2\")\n\t}\n}\n"


def sh(cwd, *args, **kw):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True, **kw).stdout


def hanging_git(d):
    """A git on PATH whose `submodule` subcommand hangs, as a stalled clone
    from the configured URL does, with a child that holds its output
    open (killed only with its process group); every other command is
    the real git. Returns (the PATH to set, the file the child's pid goes
    to, which is moved into place, so it is never there without the pid)."""
    real = shutil.which("git")
    bindir, pidfile = os.path.join(d, "bin"), os.path.join(d, "sleep.pid")
    os.makedirs(bindir)
    with open(os.path.join(bindir, "git"), "w") as f:
        f.write('#!/bin/sh\nfor a in "$@"; do\n  if [ "$a" = submodule ]; then\n'
                '    sleep 30 &\n    echo $! > "%s.new" && mv "%s.new" "%s"\n    wait\n    exit 1\n  fi\ndone\nexec "%s" "$@"\n' % (pidfile, pidfile, pidfile, real))
    os.chmod(os.path.join(bindir, "git"), 0o755)
    return bindir + os.pathsep + os.environ.get("PATH", ""), pidfile


def gone(pidfile, wait=5.0):
    """Whether the process whose pid pidfile holds has ended (within wait seconds)."""
    with open(pidfile) as f:
        pid = int(f.read())
    end = time.monotonic() + wait
    while time.monotonic() < end:
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            return True
        time.sleep(0.05)
    return False


class Repo(unittest.TestCase):
    """base: go.mod, pkg/a.go (Two returns 1); then the commits a test adds."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.wt = os.path.join(self.tmp.name, "wt")
        os.makedirs(self.wt)
        sh(self.wt, "git", "init", "-q", "-b", "main")
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(self.wt, "git", "config", k, v)
        self.write("go.mod", "module example.com/x\n\ngo 1.21\n")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 1 }\n")
        self.write("pkg/old_test.go", "package pkg\n")
        self.commit("base")
        self.base = self.rev("HEAD")
        sh(self.wt, "git", "switch", "-q", "-c", "fix/a")

    def write(self, rel, text):
        p = os.path.join(self.wt, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(text)

    def commit(self, msg, date=None):
        sh(self.wt, "git", "add", "-A")
        e = dict(os.environ, GIT_AUTHOR_DATE=date) if date else None
        sh(self.wt, "git", "commit", "-q", "-m", msg, env=e)
        return self.rev("HEAD")

    def rev(self, r):
        return sh(self.wt, "git", "rev-parse", r).strip()

    def files(self, c):
        return sh(self.wt, "git", "diff-tree", "--root", "--no-commit-id", "--name-only", "-r", c).split()

    def brief_with_red_test(self):
        self.write(BRIEF, "# fix-a: a\n")
        self.write("pkg/a_test.go", FAILING)
        self.write("pkg/old_test.go", "package pkg\n\n// changed\n")
        return self.commit("docs(briefs): brief for fix-a", date="1700000000 +0100")

    def fix(self):
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        return self.commit("fix(pkg): two\n\nBody line.\n\nCo-Authored-By: x <x@example.com>")


class MoveTest(Repo):
    def move(self, pin, brief=BRIEF):
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            return fix_lane.move(self.wt, self.base, pin, brief)

    def test_moves_the_test_into_the_fix_commit(self):
        pin = self.brief_with_red_test()
        fix = self.fix()
        self.write("README", "docs\n")
        self.commit("docs: more")
        head_tree = self.rev("HEAD^{tree}")
        old_msg = sh(self.wt, "git", "log", "-1", "--format=%B", fix)
        out = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "fix_lane.py"), "move", "--worktree", self.wt,
                              "--base", self.base, "--brief-commit", pin, "--brief", BRIEF], capture_output=True, text=True)
        self.assertEqual(out.returncode, 0, out.stderr)
        new_pin = out.stdout.strip()
        self.assertIn("moved pkg/a_test.go, pkg/old_test.go into", out.stderr)
        log = sh(self.wt, "git", "rev-list", "--reverse", "%s..HEAD" % self.base).split()
        self.assertEqual(len(log), 3)
        self.assertEqual(log[0], new_pin)
        self.assertEqual(self.files(log[0]), [BRIEF])
        self.assertEqual(self.files(log[1]), ["pkg/a.go", "pkg/a_test.go", "pkg/old_test.go"])
        self.assertEqual(self.files(log[2]), ["README"])
        # HEAD's tree, the messages and the authors' dates are kept; the worktree is clean.
        self.assertEqual(self.rev("HEAD^{tree}"), head_tree)
        self.assertEqual(sh(self.wt, "git", "log", "-1", "--format=%B", log[1]), old_msg)
        self.assertEqual(sh(self.wt, "git", "log", "-1", "--date=raw", "--format=%ad", log[0]).strip(), "1700000000 +0100")
        self.assertEqual(sh(self.wt, "git", "status", "--porcelain"), "")
        # The old test file is back to base in the brief commit.
        self.assertEqual(sh(self.wt, "git", "show", "%s:pkg/old_test.go" % log[0]), "package pkg\n")
        # Again: nothing to move, nothing changes.
        head = self.rev("HEAD")
        self.move(new_pin)
        self.assertEqual(self.rev("HEAD"), head)

    def test_the_brief_commit_after_the_move_passes_go_test(self):
        if shutil.which("go") is None:
            self.skipTest("no go")
        pin = self.brief_with_red_test()
        self.fix()
        self.move(pin)
        for c in sh(self.wt, "git", "rev-list", "%s..HEAD" % self.base).split():
            sh(self.wt, "git", "checkout", "-q", c)
            r = subprocess.run(["go", "test", "./..."], cwd=self.wt, capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, c + r.stdout + r.stderr)

    def test_keeps_odd_paths_messages_and_authors(self):
        # Review: --index-info without -z, text-mode pipes, git log for the author.
        sh(self.wt, "git", "config", "log.showSignature", "true")
        self.write(BRIEF, "# fix-a: a\n")
        self.write('pkg/testdata/"q".golden', "x\n")
        self.write('"q"/a_test.go', "package q\n")  # a path that starts with a quote: --index-info needs -z
        self.write("pkg/a_test.go", FAILING)
        sh(self.wt, "git", "add", "-A")
        sh(self.wt, "git", "commit", "-q", "--cleanup=verbatim", "-m", "brief\r\n\r\nline\r\n",
           env=dict(os.environ, GIT_AUTHOR_NAME="Ünïcode Name", GIT_AUTHOR_EMAIL="u@example.com"))
        pin = self.rev("HEAD")
        raw_before = subprocess.run(["git", "-C", self.wt, "cat-file", "commit", pin], capture_output=True).stdout
        self.fix()
        self.move(pin)
        new_pin = self.rev("HEAD~1")
        self.assertEqual(self.files(new_pin), [BRIEF])
        self.assertIn('pkg/testdata/"q".golden', sh(self.wt, "git", "ls-tree", "-z", "-r", "--name-only", "HEAD", "--", "pkg/testdata/").split("\0"))
        self.assertNotIn("testdata", sh(self.wt, "git", "ls-tree", "-r", "--name-only", new_pin))
        self.assertNotIn("a_test.go", sh(self.wt, "git", "ls-tree", "-r", "--name-only", new_pin))
        raw = subprocess.run(["git", "-C", self.wt, "cat-file", "commit", new_pin], capture_output=True).stdout
        self.assertEqual(raw.split(b"\n\n", 1)[1], raw_before.split(b"\n\n", 1)[1])
        author = lambda b: [l for l in b.split(b"\n") if l.startswith(b"author ")]
        self.assertEqual(author(raw), author(raw_before))

    def test_a_brief_alone_is_left_as_is(self):
        self.write(BRIEF, "# fix-a: a\n")
        pin = self.commit("brief")
        self.fix()
        head = self.rev("HEAD")
        self.move(pin)
        self.assertEqual(self.rev("HEAD"), head)

    def test_refusals(self):
        pin = self.brief_with_red_test()
        with self.assertRaisesRegex(fix_lane.Refused, "no commit after the brief commit"):
            self.move(pin)
        self.fix()
        with self.assertRaises(fix_lane.UsageError):
            self.move(pin, brief="docs/briefs/M2.3e.md")
        self.write("x", "dirty\n")
        with self.assertRaisesRegex(fix_lane.Refused, "uncommitted changes"):
            self.move(pin)
        os.remove(os.path.join(self.wt, "x"))
        with self.assertRaisesRegex(fix_lane.Refused, "not on the branch after base"):
            self.move(self.base)

    def test_refuses_a_commit_before_the_brief(self):
        self.write("y.txt", "y\n")
        self.commit("first")
        pin = self.brief_with_red_test()
        self.fix()
        with self.assertRaisesRegex(fix_lane.Refused, "starts with its brief"):
            self.move(pin)

    def test_refuses_a_merge(self):
        pin = self.brief_with_red_test()
        sh(self.wt, "git", "switch", "-q", "-c", "side", self.base)
        self.write("side.txt", "s\n")
        self.commit("side")
        sh(self.wt, "git", "switch", "-q", "fix/a")
        sh(self.wt, "git", "merge", "-q", "--no-edit", "side")
        self.fix()
        with self.assertRaisesRegex(fix_lane.Refused, "a fix branch has none"):
            self.move(pin)


BACKLOG = "# Backlog\n\n## Bugs\n\nEntries: [backlog/bugs/](backlog/bugs/)\n"
ENTRIES = {"two": "# `Two` is one\n\n- Fix: two.\n", "three": "# `Three` is one\n\n- Fix: three.\n", "other": "# Other\n\n- Fix: no.\n"}
BATCH = """# fix-a: a

## Symptom

"`Two` is one" and "`Three` is one".

## Reproducing test

### Bug 1: "`Two` is one"

`TestTwo` fails.

### Bug 2: "`Three` is one"

`TestThree` fails, with `pkg/testdata/three`.
"""


def numbered(name, n):
    return "package pkg\n\nimport \"testing\"\n\nfunc Test%s(t *testing.T) {\n\tif %s() != %d {\n\t\tt.Fatal()\n\t}\n}\n" % (name, name, n)


class BatchTest(Repo):
    """A batch: one brief commit with every bug's red tests, one fix commit
    per bug (#600, whose first fix commit failed go test on the other
    bugs' tests)."""

    def setUp(self):
        super().setUp()
        sh(self.wt, "git", "switch", "-q", "main")
        self.write("docs/BACKLOG.md", BACKLOG)
        for name, text in ENTRIES.items():
            self.write("docs/backlog/bugs/%s.md" % name, text)
        self.write("pkg/a.go", self.code(1, 1))
        self.base = self.commit("base 2")
        sh(self.wt, "git", "branch", "-f", "fix/a", "main")
        sh(self.wt, "git", "switch", "-q", "fix/a")

    def code(self, two, three):
        return "package pkg\n\nfunc Two() int { return %d }\n\n// between\n\nfunc Three() int { return %d }\n" % (two, three)

    def drop(self, title):
        name = next(n for n, text in ENTRIES.items() if text.startswith("# %s\n" % title))
        os.remove(os.path.join(self.wt, "docs/backlog/bugs/%s.md" % name))

    def brief(self, text=BATCH):
        self.write(BRIEF, text)
        self.write("pkg/two_test.go", numbered("Two", 2))
        self.write("pkg/three_test.go", numbered("Three", 3))
        self.write("pkg/testdata/three", "3\n")
        self.write("pkg/testdata/any", "any\n")
        return self.commit("docs(briefs): brief for fix-a")

    def fix_two(self, three=1):
        self.write("pkg/a.go", self.code(2, three))
        self.drop("`Two` is one")
        return self.commit("fix(pkg): two")

    def fix_three(self, two=2):
        self.write("pkg/a.go", self.code(two, 3))
        self.drop("`Three` is one")
        return self.commit("fix(pkg): three")

    def move(self, pin):
        err = io.StringIO()
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(err):
            fix_lane.move(self.wt, self.base, pin, BRIEF)
        return sh(self.wt, "git", "rev-list", "--reverse", "%s..HEAD" % self.base).split(), err.getvalue()

    def assertEachPasses(self, commits):
        for c in commits:
            sh(self.wt, "git", "checkout", "-q", "--detach", c)
            r = subprocess.run(["go", "test", "./..."], cwd=self.wt, capture_output=True, text=True, env=fix_lane.env())
            self.assertEqual(r.returncode, 0, r.stdout + r.stderr)

    def test_each_bugs_tests_go_to_its_commit(self):
        pin = self.brief()
        self.fix_two()
        self.fix_three()
        self.write("README", "docs\n")
        self.commit("docs: more")
        tree = self.rev("HEAD^{tree}")
        log, err = self.move(pin)
        self.assertEqual(self.rev("HEAD^{tree}"), tree)
        self.assertEqual([self.files(c) for c in log], [
            [BRIEF],
            ["docs/backlog/bugs/two.md", "pkg/a.go", "pkg/testdata/any", "pkg/two_test.go"],
            ["docs/backlog/bugs/three.md", "pkg/a.go", "pkg/testdata/three", "pkg/three_test.go"],
            ["README"]])
        self.assertIn("bug 1: moved pkg/testdata/any, pkg/two_test.go into " + log[1][:12], err)
        self.assertIn("bug 2: moved pkg/testdata/three, pkg/three_test.go into " + log[2][:12], err)
        self.assertEachPasses(log)

    def test_the_commits_may_come_in_another_order(self):
        # A docs commit first, and bug 2 before bug 1: the entry each
        # commit removes says whose it is. A file no bug names goes with
        # the first fix commit.
        pin = self.brief()
        self.write("README", "docs\n")
        self.commit("docs: more")
        self.fix_three(two=1)
        self.fix_two(three=3)
        log, _ = self.move(pin)
        self.assertEqual([[f for f in self.files(c) if f.startswith("pkg/t")] for c in log], [
            [], [], ["pkg/testdata/any", "pkg/testdata/three", "pkg/three_test.go"], ["pkg/two_test.go"]])
        self.assertEachPasses(log)

    def test_a_test_changed_in_its_fix_commit_stays_as_changed(self):
        pin = self.brief()
        self.fix_two()
        self.write("pkg/three_test.go", numbered("Three", 3) + "\n// tighter\n")
        self.fix_three()
        log, _ = self.move(pin)
        self.assertIn("// tighter", sh(self.wt, "git", "show", log[2] + ":pkg/three_test.go"))
        self.assertEachPasses(log)

    def test_an_entry_closed_in_part_marks_its_commit(self):
        pin = self.brief()
        self.fix_two()
        self.write("pkg/a.go", self.code(2, 3))
        self.write("docs/backlog/bugs/three.md", ENTRIES["three"].replace("three.", "what is left of three."))
        self.commit("fix(pkg): three, in part")
        log, _ = self.move(pin)
        self.assertIn("pkg/three_test.go", self.files(log[2]))
        self.assertEachPasses(log)

    def test_moving_twice_changes_nothing(self):
        pin = self.brief()
        self.fix_two()
        self.fix_three()
        log, _ = self.move(pin)
        again, err = self.move(log[0])
        self.assertEqual(again, log)
        self.assertIn("nothing to move", err)

    def test_refusals(self):
        pin = self.brief()
        self.fix_two()
        head = self.rev("HEAD")
        with self.assertRaisesRegex(fix_lane.Refused, "bug 2.*no commit after the brief commit removes or changes"):
            self.move(pin)
        self.assertEqual(self.rev("HEAD"), head)

    def test_a_reworded_entry_goes_to_the_commit_that_removes_it(self):
        # Bug 1's commit also rewords bug 2's entry (a cross-reference).
        pin = self.brief()
        self.write("pkg/a.go", self.code(2, 1))
        self.drop("`Two` is one")
        self.write("docs/backlog/bugs/three.md", ENTRIES["three"].replace("three.", "three, alone."))
        self.commit("fix(pkg): two")
        self.fix_three()
        log, _ = self.move(pin)
        self.assertIn("pkg/two_test.go", self.files(log[1]))
        self.assertIn("pkg/three_test.go", self.files(log[2]))
        self.assertEachPasses(log)

    def test_refuses_one_commit_for_two_bugs(self):
        # The fix commits leave BACKLOG alone and a closing docs commit
        # removes both entries: each test would land there.
        pin = self.brief()
        self.write("pkg/a.go", self.code(2, 1))
        self.commit("fix(pkg): two")
        self.write("pkg/a.go", self.code(2, 3))
        self.commit("fix(pkg): three")
        self.drop("`Two` is one")
        self.drop("`Three` is one")
        self.commit("docs(backlog): remove")
        with self.assertRaisesRegex(fix_lane.BatchRefused, "bugs 1 and 2: commit " + self.rev("HEAD")[:12]):
            self.move(pin)

    def test_the_nearest_named_path_owns_a_file(self):
        pin = self.brief(BATCH.replace("`TestTwo` fails.", "`TestTwo` fails, with `pkg/testdata/`."))
        self.fix_two()
        self.fix_three()
        log, _ = self.move(pin)
        self.assertIn("pkg/testdata/any", self.files(log[1]))
        self.assertIn("pkg/testdata/three", self.files(log[2]))

    def test_refuses_a_file_two_bugs_name(self):
        pin = self.brief(BATCH.replace("`TestTwo` fails.", "`TestTwo` fails, with `pkg/testdata/three`."))
        self.fix_two()
        self.fix_three()
        with self.assertRaisesRegex(fix_lane.BatchRefused, "pkg/testdata/three is named under bugs 1 and 2"):
            self.move(pin)

    def test_red_runs_each_bug_without_the_others_files(self):
        # TestTwo passes, and TestThree's file doesn't build: run together,
        # the package that doesn't build made both count as red.
        self.write(BRIEF, BATCH)
        self.write("pkg/two_test.go", numbered("Two", 1))
        self.write("pkg/three_test.go", numbered("Three", 3).replace("Three() !=", "NotYet() !="))
        pin = self.commit("docs(briefs): brief for fix-a")
        bugs = fix_lane.check_brief().parse(BATCH)["bugs"]
        v, bad, _ = fix_lane.red_at(self.wt, self.base, pin, ["TestTwo", "TestThree"], bugs)
        self.assertEqual((v, bad), ({"TestTwo": "pass", "TestThree": "build"}, ["TestTwo"]))
        self.assertEqual(sh(self.wt, "git", "status", "--porcelain"), "")

    def test_refuses_an_entry_backlog_does_not_have(self):
        pin = self.brief(BATCH.replace("`Three` is one", "`Three` is two"))
        self.fix_two()
        self.fix_three()
        with self.assertRaisesRegex(fix_lane.Refused, "bug 2.*docs/BACKLOG.md has no entry"):
            self.move(pin)

    def test_refuses_a_file_with_two_bugs_tests(self):
        self.write(BRIEF, BATCH)
        self.write("pkg/both_test.go", numbered("Two", 2) + numbered("Three", 3).split("\n\n", 2)[2])
        pin = self.commit("docs(briefs): brief for fix-a")
        self.fix_two()
        self.fix_three()
        with self.assertRaisesRegex(fix_lane.Refused, "pkg/both_test.go holds the tests of bugs 1 and 2"):
            self.move(pin)


class RedTest(Repo):
    def setUp(self):
        if shutil.which("go") is None:
            self.skipTest("no go")
        super().setUp()

    def red(self, pin, tests, *extra):
        out = os.path.join(self.tmp.name, "out")
        os.makedirs(out, exist_ok=True)
        with open(os.path.join(out, "checklist.json"), "w") as f:
            json.dump({"kind": "fix", "tests": tests}, f)
        with open(os.path.join(out, "input.json"), "w") as f:
            json.dump({"worktree": self.wt, "base": self.base, "brief_commit": pin, "checklist": os.path.join(out, "checklist.json")}, f)
        scratch = os.path.join(self.tmp.name, "scratch", "red")
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "fix_lane.py"), "red",
                            "--input", os.path.join(out, "input.json"), "--scratch", scratch] + list(extra), capture_output=True, text=True)
        # The scratch worktree is always removed.
        self.assertFalse(os.path.exists(scratch))
        self.assertNotIn("red", sh(self.wt, "git", "worktree", "list"))
        return r

    def test_red_at_the_brief_commit(self):
        pin = self.brief_with_red_test()
        self.fix()
        r = self.red(pin, ["TestA"])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(r.stdout, "RED TestA: fails at %s\nRED=ok\n" % pin[:12])

    def test_a_test_of_an_api_the_fix_adds(self):
        self.write(BRIEF, "# fix-a: a\n")
        self.write("pkg/b_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) { Three() }\n")
        pin = self.commit("brief")
        r = self.red(pin, ["TestB"])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("RED TestB: its package does not build", r.stdout)

    def test_refuses_a_test_that_passes_or_does_not_run(self):
        self.write(BRIEF, "# fix-a: a\n")
        self.write("pkg/a_test.go", FAILING + "\nfunc TestPasses(t *testing.T) {}\n")
        pin = self.commit("brief")
        r = self.red(pin, ["TestA", "TestPasses"])
        self.assertEqual(r.returncode, 1)
        self.assertIn("RED TestPasses: PASSES", r.stdout)
        self.assertIn("not red at the brief commit: TestPasses", r.stderr)
        r = self.red(pin, ["TestMissing"])
        self.assertEqual(r.returncode, 1)
        self.assertIn("RED TestMissing: did not run", r.stdout)

    def test_a_build_failure_elsewhere_does_not_make_a_test_red(self):
        # Review: one flag for the whole output let a test that never ran pass.
        self.write(BRIEF, "# fix-a: a\n")
        self.write("other/b_test.go", "package other\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) { Three() }\n")
        self.write("pkg/a_test.go", FAILING)
        pin = self.commit("brief")
        r = self.red(pin, ["TestA", "TestTypo"])
        self.assertEqual(r.returncode, 1, r.stdout)
        self.assertIn("RED TestTypo: did not run", r.stdout)
        self.assertIn("RED TestA: fails", r.stdout)

    def red_in(self, body):
        self.write("pkg/a_test.go", 'package pkg\n\nimport "testing"\n\n' + body)
        self.commit("brief")
        return fix_lane.red_in(self.wt, ["TestA"])

    def test_a_test_that_hangs_is_red(self):
        # Go prints no `--- FAIL` line for a test its timeout stops.
        self.addCleanup(setattr, fix_lane, "RED_TIMEOUT", fix_lane.RED_TIMEOUT)
        fix_lane.RED_TIMEOUT = "1s"
        v, bad, tail = self.red_in('func TestA(t *testing.T) { t.Run("sub", func(t *testing.T) { select {} }) }\n')
        self.assertEqual((v, bad), ({"TestA": "fail"}, None), tail)

    def test_output_that_is_not_utf8(self):
        v, bad, _ = self.red_in('func TestA(t *testing.T) { t.Fatal("\\xff\\xfe") }\n')
        self.assertEqual((v, bad), ({"TestA": "fail"}, None))

    def test_a_moved_test_passes_only_on_a_resume(self):
        pin = self.brief_with_red_test()
        self.fix()
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            fix_lane.move(self.wt, self.base, pin, BRIEF)
        new_pin = self.rev("HEAD~1")
        r = self.red(new_pin, ["TestA"])
        self.assertEqual(r.returncode, 1)
        self.assertIn("carries no test", r.stderr)
        r = self.red(new_pin, ["TestA"], "--moved-ok", "yes")
        self.assertEqual((r.returncode, r.stdout), (0, "RED=moved\n"), r.stderr)
        # Moved, not missing: a test HEAD lacks is no proof.
        r = self.red(new_pin, ["TestA", "TestNowhere"], "--moved-ok", "yes")
        self.assertEqual(r.returncode, 1)
        self.assertIn("HEAD has no TestNowhere", r.stderr)

    def test_refuses_a_slice_brief(self):
        out = os.path.join(self.tmp.name, "o")
        os.makedirs(out)
        with open(os.path.join(out, "checklist.json"), "w") as f:
            json.dump({"kind": "slice", "tests": []}, f)
        with open(os.path.join(out, "input.json"), "w") as f:
            json.dump({"worktree": self.wt, "brief_commit": self.base, "checklist": os.path.join(out, "checklist.json")}, f)
        with self.assertRaisesRegex(fix_lane.UsageError, "not a fix brief"):
            fix_lane.red(os.path.join(out, "input.json"), os.path.join(self.tmp.name, "s"))


class VerdictsTest(unittest.TestCase):
    def test_reads_go_test_output(self):
        out = "=== RUN   TestA\n--- FAIL: TestA (0.00s)\n=== RUN   TestAB\n--- PASS: TestAB (0.00s)\n    --- SKIP: TestC (0.00s)\n"
        self.assertEqual(fix_lane.verdicts(out, ["TestA", "TestAB", "TestC", "TestD"]),
                         {"TestA": "fail", "TestAB": "pass", "TestC": "skip", "TestD": "none"})
        built = "# example.com/x/pkg [example.com/x/pkg.test]\nFAIL\texample.com/x/pkg [build failed]\n"
        self.assertEqual(fix_lane.verdicts(built, ["TestA"], {"TestA": ["example.com/x/pkg"]}), {"TestA": "build"})
        # Only the test's own package: not another's, not a prefix of it.
        self.assertEqual(fix_lane.verdicts(built, ["TestA"], {"TestA": ["example.com/x/other"]}), {"TestA": "none"})
        self.assertEqual(fix_lane.verdicts(built, ["TestA"], {"TestA": ["example.com/x/pk"]}), {"TestA": "none"})
        self.assertEqual(fix_lane.verdicts(built, ["TestA"]), {"TestA": "none"})
        # Stopped by the timeout: the tests still running, not one that
        # finished before, nor one whose name only starts the same.
        hung = ("=== RUN   TestP\n--- PASS: TestP (0.00s)\n=== RUN   TestA\npanic: test timed out after 1s\n"
                "\trunning tests:\n\t\tTestA (1s)\n\t\tTestB/sub_1 (1s)\n\ngoroutine 1 [running]:\n\t\tTestQ (1s)\n")
        self.assertEqual(fix_lane.verdicts(hung, ["TestA", "TestB", "TestP", "Test", "TestQ"]),
                         {"TestA": "fail", "TestB": "fail", "TestP": "pass", "Test": "none", "TestQ": "none"})


class CliTest(unittest.TestCase):
    def test_usage(self):
        for args in ([], ["nope"], ["red"], ["red", "--input", "x"], ["move", "--worktree", "w"],
                     ["red", "--input", "x", "--scratch", "s", "--moved-ok", "no"]):
            r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "fix_lane.py")] + args, capture_output=True, text=True)
            self.assertEqual(r.returncode, 2, args)



class SubmodulesTest(unittest.TestCase):
    def test_a_scratch_worktree_takes_the_submodule_from_the_local_copy(self):
        # The shared config points the submodule at a URL that fails (GitHub
        # over SSH, agent refused): a scratch worktree must not need it.
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            run = lambda cwd, *a: subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True).stdout
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sub, top = os.path.join(d, "sub"), os.path.join(d, "top")
            for r in (sub, top):
                os.makedirs(r)
                run(r, "git", "init", "-q", "-b", "main")
            with open(os.path.join(sub, "f"), "w") as f:
                f.write("x\n")
            run(sub, "git", "add", "f")
            run(sub, "git", *c, "commit", "-q", "-m", "0")
            run(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "protocol")
            run(top, "git", *c, "commit", "-q", "-m", "1")
            gone = "https://invalid.invalid/apron"
            run(top, "git", "config", "-f", ".gitmodules", "submodule.protocol.url", gone)
            run(top, "git", "config", "submodule.protocol.url", gone)
            run(top, "git", *c, "commit", "-q", "-am", "2")
            shutil.rmtree(sub)
            scratch = os.path.join(d, "scratch")
            run(top, "git", "worktree", "add", "-q", "--detach", scratch, "HEAD")
            fix_lane.submodules(scratch)
            self.assertTrue(os.path.exists(os.path.join(scratch, "protocol", "f")))

    def test_the_local_copy_that_holds_the_commit_is_taken(self):
        # A caller may pass another worktree's own git dir (also):
        # a stale copy there must not win over the repository's copy that
        # holds the commit the checkout pins (re-check of chore/chain-e1-retro).
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            run = lambda cwd, *a: subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True).stdout
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sub, top, stale = os.path.join(d, "sub"), os.path.join(d, "top"), os.path.join(d, "stale")
            for r in (sub, top):
                os.makedirs(r)
                run(r, "git", "init", "-q", "-b", "main")
            for name in ("f", "f2"):
                with open(os.path.join(sub, name), "w") as f:
                    f.write("x\n")
                run(sub, "git", "add", name)
                run(sub, "git", *c, "commit", "-q", "-m", name)
                if name == "f":
                    run(d, "git", "clone", "-q", "--bare", sub, os.path.join(stale, "modules", "protocol"))
            run(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "protocol")
            gone = "https://invalid.invalid/apron"
            run(top, "git", "config", "-f", ".gitmodules", "submodule.protocol.url", gone)
            run(top, "git", "config", "submodule.protocol.url", gone)
            run(top, "git", *c, "commit", "-q", "-am", "1")
            shutil.rmtree(sub)
            scratch = os.path.join(d, "scratch")
            run(top, "git", "worktree", "add", "-q", "--detach", scratch, "HEAD")
            fix_lane.submodules(scratch, also=[stale])
            self.assertTrue(os.path.exists(os.path.join(scratch, "protocol", "f2")))

    def test_a_clone_already_there_takes_a_moved_pin_from_the_local_copy(self):
        # A branch worktree's own clone, once main moved the submodule
        # (#717): git submodule update fetches from the clone's origin,
        # whatever submodule.<name>.url says, so the commit must be put
        # there first.
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            run = lambda cwd, *a: subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True).stdout
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sub, top, wt = (os.path.join(d, x) for x in ("sub", "top", "wt"))
            for r in (sub, top):
                os.makedirs(r)
                run(r, "git", "init", "-q", "-b", "main")
            run(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "a")
            run(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "spec dir")
            run(top, "git", *c, "commit", "-q", "-m", "1")
            run(top, "git", "worktree", "add", "-q", "--detach", wt, "HEAD")
            fix_lane.submodules(wt)
            run(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "b")
            new = run(sub, "git", "rev-parse", "HEAD").strip()
            run(os.path.join(top, "spec dir"), "git", "fetch", "-q", "origin")
            run(top, "git", "update-index", "--cacheinfo", "160000,%s,spec dir" % new)
            run(top, "git", *c, "commit", "-q", "-m", "bump")
            shutil.rmtree(sub)
            gone, clone = os.path.join(d, "gone"), os.path.join(wt, "spec dir")
            run(top, "git", "config", "submodule.spec dir.url", gone)
            run(clone, "git", "remote", "set-url", "origin", gone)
            run(clone, "git", "config", "protocol.file.allow", "never")
            refs = run(clone, "git", "for-each-ref")
            run(wt, "git", "checkout", "-q", "--detach", "main")
            fix_lane.submodules(wt)
            self.assertEqual(run(clone, "git", "rev-parse", "HEAD").strip(), new)
            self.assertEqual(run(clone, "git", "remote", "get-url", "origin").strip(), gone)
            self.assertEqual(run(clone, "git", "for-each-ref"), refs)  # no ref of ours left

    def test_a_commit_given_to_a_clone_is_kept_for_the_second_try(self):
        # Two submodules main moved: z's commit is in the local copy only,
        # b's at its configured URL only. The first update fails on b; the
        # second must still find z's commit in the clone.
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            run = lambda cwd, *a: subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True).stdout
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            top, wt = os.path.join(d, "top"), os.path.join(d, "wt")
            for n in ("top", "b", "z"):
                os.makedirs(os.path.join(d, n))
                run(os.path.join(d, n), "git", "init", "-q", "-b", "main")
            for n in ("b", "z"):
                run(os.path.join(d, n), "git", *c, "commit", "-q", "--allow-empty", "-m", "1")
                run(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", os.path.join(d, n), n)
            run(top, "git", *c, "commit", "-q", "-m", "1")
            run(top, "git", "worktree", "add", "-q", "--detach", wt, "HEAD")
            fix_lane.submodules(wt)
            new = {}
            for n in ("b", "z"):
                run(os.path.join(d, n), "git", *c, "commit", "-q", "--allow-empty", "-m", "2")
                new[n] = run(os.path.join(d, n), "git", "rev-parse", "HEAD").strip()
                run(top, "git", "update-index", "--cacheinfo", "160000,%s,%s" % (new[n], n))
            run(os.path.join(top, "z"), "git", "fetch", "-q", "origin")
            run(top, "git", *c, "commit", "-q", "-m", "bump")
            shutil.rmtree(os.path.join(d, "z"))
            run(wt, "git", "checkout", "-q", "--detach", "main")
            fix_lane.submodules(wt)
            for n in ("b", "z"):
                self.assertEqual(run(os.path.join(wt, n), "git", "rev-parse", "HEAD").strip(), new[n])
                self.assertNotIn("fix-lane", run(os.path.join(wt, n), "git", "for-each-ref"))

    def test_a_commit_the_local_copy_lacks_comes_from_the_configured_url(self):
        # Short review: a submodule bumped in another worktree is in that
        # worktree's own copy only; the update falls back to the URL.
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            run = lambda cwd, *a: subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True).stdout
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sub, top = os.path.join(d, "sub"), os.path.join(d, "top")
            for r in (sub, top):
                os.makedirs(r)
                run(r, "git", "init", "-q", "-b", "main")
            run(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "a")
            run(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "protocol")
            run(top, "git", *c, "commit", "-q", "-m", "1")
            with open(os.path.join(sub, "f"), "w") as f:
                f.write("new\n")
            run(sub, "git", "add", "f")
            run(sub, "git", *c, "commit", "-q", "-m", "b")
            new = run(sub, "git", "rev-parse", "HEAD").strip()
            run(top, "git", "update-index", "--cacheinfo", "160000,%s,protocol" % new)
            run(top, "git", *c, "commit", "-q", "-m", "bump")
            scratch = os.path.join(d, "scratch")
            run(top, "git", "worktree", "add", "-q", "--detach", scratch, "HEAD")
            fork = os.path.join(d, "fork")
            run(d, "git", "clone", "-q", sub, fork)
            run(top, "git", "config", "submodule.protocol.url", fork)  # the shared config, as the user set it: not .gitmodules' URL
            before = run(top, "git", "config", "--list", "--local")
            fix_lane.submodules(scratch)
            self.assertEqual(run(os.path.join(scratch, "protocol"), "git", "rev-parse", "HEAD").strip(), new)
            self.assertEqual(run(top, "git", "config", "--list", "--local"), before)  # short review: no write to it

    def test_a_stalled_clone_is_killed_at_the_timeout(self):
        # fold.py rehearse counts the submodule step
        # against its deadline: with no local copy of the submodule, the
        # clone from the configured URL that hangs is killed, with its
        # process group, once the time given has passed.
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            run = lambda cwd, *a: subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True).stdout
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sub, top = os.path.join(d, "sub"), os.path.join(d, "top")
            for r in (sub, top):
                os.makedirs(r)
                run(r, "git", "init", "-q", "-b", "main")
            run(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "a")
            run(top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "protocol")
            run(top, "git", *c, "commit", "-q", "-m", "1")
            scratch = os.path.join(d, "scratch")
            run(top, "git", "worktree", "add", "-q", "--detach", scratch, "HEAD")
            shutil.rmtree(os.path.join(top, ".git", "modules", "protocol"))  # no local copy
            path, pidfile = hanging_git(d)
            start = time.monotonic()
            with mock.patch.dict(os.environ, {"PATH": path}):
                with self.assertRaises(fix_lane.TimedOut):
                    fix_lane.submodules(scratch, timeout=1)
            self.assertLess(time.monotonic() - start, 10)
            self.assertTrue(gone(pidfile))
            self.assertTrue(issubclass(fix_lane.TimedOut, fix_lane.Refused))

    def test_a_timeout_already_past_runs_no_git(self):
        # fold.py passes a floor, and a caller's time left may be
        # spent already: nothing starts, TimedOut says so.
        with tempfile.TemporaryDirectory() as d:
            d = os.path.realpath(d)
            path, pidfile = hanging_git(d)
            with mock.patch.dict(os.environ, {"PATH": path}):
                with self.assertRaisesRegex(fix_lane.TimedOut, "not run"):
                    fix_lane.update(d, ["submodule", "update"], time.monotonic() - 1)
            self.assertFalse(os.path.exists(pidfile))

    def interrupted(self, end):
        """update() whose wait is interrupted once the fake git's child runs;
        returns (seconds it took, the child's pidfile)."""
        d = os.path.realpath(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, d, True)
        path, pidfile = hanging_git(d)

        def interrupt(self, timeout=None):
            limit = time.monotonic() + 10
            while not os.path.exists(pidfile):
                if time.monotonic() > limit:
                    raise AssertionError("the fake git never started its child")
                time.sleep(0.02)
            raise KeyboardInterrupt
        real = subprocess.Popen.communicate
        calls = []

        def communicate(p, timeout=None):
            calls.append(timeout)
            return interrupt(p, timeout) if len(calls) == 1 else real(p, timeout=timeout)
        start = time.monotonic()
        with mock.patch.dict(os.environ, {"PATH": path}), mock.patch.object(subprocess.Popen, "communicate", communicate):
            with self.assertRaises(KeyboardInterrupt):
                fix_lane.update(d, ["submodule", "update"], end)
        return time.monotonic() - start, pidfile

    def test_an_interrupt_kills_the_clone_too(self):
        # In its own process group, a Ctrl-C to the caller's group would not
        # reach the clone: update() kills the group before letting it go.
        _, pidfile = self.interrupted(time.monotonic() + 30)
        self.assertTrue(gone(pidfile))

    def test_an_interrupt_without_a_deadline_goes_through_at_once(self):
        # Without a timeout (worktree.py) the clone shares the caller's
        # group, as before: the interrupt is not held up waiting for the
        # clone's children, which still hold its output open.
        took, _ = self.interrupted(None)
        self.assertLess(took, 10)


if __name__ == "__main__":
    unittest.main()

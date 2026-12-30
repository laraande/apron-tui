"""Tests for hooktest.py. Run by `make hooktest`."""

import contextlib
import io
import os
import subprocess
import sys
import tempfile
import unittest
import unittest.mock

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import hooktest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
DOCS_ONLY = os.path.join(REPO, ".github", "scripts", "docs-only.sh")

COUPLED = """# a comment

*/testdata/*   full
README.md
docs/PROCESS.md  full
docs/PLAN.md   go test ./tools/pages-index
docs/mixed.md  go test ./x; echo ran-mixed
docs/review/*  echo ran-review
docs/chain/*   echo ran-review
docs/bad.md    exit 3
"""

PASSING = """import unittest
class T(unittest.TestCase):
    def test_a(self):
        print("noise of a passing test")
"""
FAILING = """import unittest
class T(unittest.TestCase):
    def test_broken(self):
        self.fail("the reason")
"""
# Passes only while the other of the two runs too.
MEETS = """import os, time, unittest
class T(unittest.TestCase):
    def test_meets(self):
        here = os.path.dirname(os.path.abspath(__file__))
        open(os.path.join(here, "%s"), "w").close()
        end = time.monotonic() + 30
        while not os.path.exists(os.path.join(here, "%s")):
            self.assertLess(time.monotonic(), end, "ran alone")
            time.sleep(0.02)
"""


def clean_env():
    # A git hook or rebase --exec exports GIT_DIR and friends.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_CONFIG_GLOBAL"] = os.devnull
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    return env


class Scratch(unittest.TestCase):
    """A scratch repo with one passing test file in each test directory."""

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = os.path.realpath(tmp.name)
        env = unittest.mock.patch.dict(os.environ, clean_env(), clear=True)
        env.start()
        self.addCleanup(env.stop)
        self.git("init", "-q", "-b", "main")
        for d in hooktest.DIRS:
            self.write(d + "/test_ok.py", PASSING)
        self.write(".github/scripts/docs-coupled.txt", COUPLED)
        self.write("internal/ui/a.go", "package ui\n")
        self.write("docs/GUIDE.md", "guide\n")
        self.write("Makefile", "x:\n")
        self.commit()
        self.git("branch", "base")

    def git(self, *args):
        return subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.com",
                               "-c", "commit.gpgsign=false", *args],
                              cwd=self.root, check=True, capture_output=True, text=True).stdout

    def write(self, path, text="changed\n"):
        full = os.path.join(self.root, path)
        os.makedirs(os.path.dirname(full), exist_ok=True)
        with open(full, "w") as f:
            f.write(text)

    def commit(self):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", "c")

    def main(self, *args):
        """(exit code, output) of hooktest.py run on the scratch repo."""
        out = io.StringIO()
        with unittest.mock.patch.object(hooktest, "REPO", self.root), \
                contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
            code = hooktest.main(["hooktest.py", *args])
        return code, out.getvalue()


class Run(Scratch):
    def test_passing_files_get_a_line_each_and_no_noise(self):
        code, out = self.main()
        self.assertEqual(code, 0, out)
        for d in hooktest.DIRS:
            self.assertRegex(out, r"(?m)^ok +[0-9.]+s +%s/test_ok\.py: Ran 1 test" % d)
        self.assertNotIn("noise", out)

    def test_a_failure_shows_its_output_last_and_the_others_still_run(self):
        self.write(".claude/hooks/test_bad.py", FAILING)
        self.write(".claude/scripts/test_import.py", "import no_such_module\n")
        code, out = self.main()
        self.assertEqual(code, 1)
        # mark-ready.sh greps these from the line's start.
        self.assertRegex(out, r"(?m)^FAIL: test_broken ")
        self.assertRegex(out, r"(?m)^ERROR: test_import ")
        self.assertIn("the reason", out)
        lines = out.splitlines()
        oks = [i for i, l in enumerate(lines) if l.startswith("ok ")]
        self.assertEqual(len(oks), len(hooktest.DIRS))
        self.assertLess(oks[-1], next(i for i, l in enumerate(lines) if "the reason" in l))
        self.assertIn("failed: .claude/hooks/test_bad.py, .claude/scripts/test_import.py", out.splitlines()[-1])

    def test_files_run_side_by_side(self):
        self.write(".claude/hooks/test_m1.py", MEETS % ("m1", "m2"))
        self.write(".claude/hooks/test_m2.py", MEETS % ("m2", "m1"))
        with unittest.mock.patch.object(hooktest, "jobs", lambda: 6):
            code, out = self.main()
        self.assertEqual(code, 0, out)

    def test_a_directory_without_tests_is_an_error(self):
        os.remove(os.path.join(self.root, hooktest.DIRS[0], "test_ok.py"))
        code, out = self.main()
        self.assertEqual(code, 2)
        self.assertIn(hooktest.DIRS[0], out)

    def test_usage(self):
        for args in (["--since"], ["x"], ["--since", "a", "b"], ["--since", "--all"]):
            code, out = self.main(*args)
            self.assertEqual(code, 2, args)
            self.assertIn("usage", out)


class Skip(Scratch):
    def assertSkips(self, want):
        code, out = self.main("--since", "base")
        self.assertEqual(code, 0, out)
        self.assertEqual("hook tests skipped" in out, want, out)
        self.assertEqual("test_ok.py" in out, not want, out)
        return out

    def test_product_changes_skip(self):
        for p in ("cmd/apron-tui/main.go", "internal/ui/a.go", "internal/ui/testdata/x y.golden",
                  "handcheck/a.hc", "docs/GUIDE.md", "docs/PLAN.md", "NOTES.md"):
            self.write(p)
        self.commit()
        self.assertSkips(True)

    def test_one_other_file_runs_them(self):
        for p in ("Makefile", "go.mod", ".claude/hooks/x.py", ".claude/skills/x/SKILL.md", ".github/a.yml",
                  "tools/roi/main.go", "internal/archtest/a_test.go", "CLAUDE.md", "internal/ui/CLAUDE.md",
                  "cmd/CLAUDE.md", "internal/ui/claude.md", "internal/ui/CLAUDE.local.md",
                  "internal/ui/.claude/settings.json", "docs/claude.md", "internal/archtest/a.md", "handcheck/handcheck.conf", "handcheck/README.txt",
                  "handcheck/sub/a.hc", "README.md", "docs/PROCESS.md", "docs/testdata/a.md",
                  "docs/techtree.json", "internalx/a.go", "protocol", "docs/a\nb.txt"):
            with self.subTest(path=p):
                self.git("checkout", "-q", "-B", "work", "base")
                self.write("internal/ui/a.go")
                self.write(p)
                self.commit()
                self.assertIn(repr(p), self.assertSkips(False))

    def test_uncommitted_and_untracked_files_count(self):
        self.write("internal/ui/a.go")
        self.commit()
        self.write("Makefile")
        self.assertSkips(False)
        self.git("checkout", "-q", "Makefile")
        self.assertSkips(True)
        self.write(".claude/hooks/new.py")
        self.assertSkips(False)

    def test_deleted_renamed_and_mode_changed_files_count(self):
        def rename():
            self.git("mv", "Makefile", "internal/ui/Makefile")
        def delete():
            self.git("rm", "-q", "Makefile")
        def mode():
            os.chmod(os.path.join(self.root, "Makefile"), 0o755)
        for change in (rename, delete, mode):
            with self.subTest(change=change.__name__):
                self.git("checkout", "-q", "-B", "work", "base")
                change()
                self.commit()
                self.assertSkips(False)

    def test_no_change_runs_them(self):
        self.assertSkips(False)

    def test_a_failing_git_runs_them(self):
        self.write("internal/ui/a.go")
        code, out = self.main("--since", "no-such-ref")
        self.assertEqual(code, 0, out)
        self.assertIn("test_ok.py", out)
        self.assertIn("no-such-ref", out)

    def test_an_unreadable_list_runs_them(self):
        self.write("docs/GUIDE.md")
        self.commit()
        os.remove(os.path.join(self.root, ".github/scripts/docs-coupled.txt"))
        self.git("update-index", "--assume-unchanged", ".github/scripts/docs-coupled.txt")
        self.assertIn("docs-coupled.txt", self.assertSkips(False))

    def test_a_changed_docs_own_tests_run_once(self):
        self.write("docs/review/nits/a.md")
        self.write("docs/chain/a.md")
        self.write("docs/mixed.md")
        self.commit()
        out = self.assertSkips(True)
        self.assertEqual(out.splitlines().count("ran-review"), 1, out)
        # go test alone is left to make check's go test ./...; anything more runs.
        self.assertIn("hook tests: go test ./x; echo ran-mixed", out)

    def test_a_changed_docs_failing_test_fails(self):
        self.write("docs/bad.md")
        self.commit()
        code, out = self.main("--since", "base")
        self.assertEqual(code, 1, out)
        self.assertIn("exit 3", out)


class Real(unittest.TestCase):
    """The repo's own files."""

    def test_docs_read_as_docs_only_sh_reads_them(self):
        with open(os.path.join(REPO, ".github/scripts/docs-coupled.txt")) as f:
            text = f.read()
        with tempfile.TemporaryDirectory() as root:
            def git(*args):
                subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.com",
                                "-c", "commit.gpgsign=false", *args],
                               cwd=root, env=clean_env(), check=True, capture_output=True)
            git("init", "-q", "-b", "main")
            git("commit", "-q", "--allow-empty", "-m", "base")
            for p in ("docs/GUIDE.md", "docs/PLAN.md", "docs/PROCESS.md", "README.md", "docs/README.md",
                      "docs/review/nits/a.md", "docs/chain/testdata/a.md", "docs/tooling/now/a.md", "x/CLAUDE.md"):
                git("checkout", "-q", "-B", "work", "main")
                os.makedirs(os.path.dirname(os.path.join(root, p)), exist_ok=True)
                with open(os.path.join(root, p), "w") as f:
                    f.write("x\n")
                git("add", "-A")
                git("commit", "-q", "-m", "c")
                want = subprocess.run([DOCS_ONLY, "main", "HEAD"], cwd=root, env=clean_env(), check=True,
                                      capture_output=True, text=True).stdout.splitlines()
                got = hooktest.doc_command(p, hooktest.coupled(text))
                self.assertEqual(["false"] if got == "full" else ["true"] + ([got] if got else []), want, p)

    def test_only_make_check_may_skip(self):
        with open(os.path.join(REPO, "Makefile")) as f:
            lines = f.read().splitlines()
        runs = [l.strip() for l in lines if l.startswith("\t") and "hooktest.py" in l]
        self.assertEqual(runs, ["python3 -I -B .claude/scripts/hooktest.py --since origin/main",
                                "python3 -I -B .claude/scripts/hooktest.py"])
        self.assertEqual(lines[lines.index("hooktest:") + 1].strip(), runs[1])
        with open(os.path.join(REPO, ".github/workflows/ci.yml")) as f:
            self.assertIn("run: make hooktest\n", f.read())

    def test_every_test_file_is_in_a_directory_it_runs(self):
        out = subprocess.run(["git", "ls-files", "-z", "--", ".claude/**/test_*.py"], cwd=REPO, env=clean_env(),
                             check=True, capture_output=True, text=True).stdout
        self.assertEqual({os.path.dirname(p) for p in out.split("\0") if p}, set(hooktest.DIRS))


if __name__ == "__main__":
    unittest.main()

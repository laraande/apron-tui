"""Tests for result_check.py. Run by `make check` (make hooktest).

git runs for real on a scratch repository: main holds a README, a protected
file and an executable script; each test cuts a branch from it.
"""

import contextlib
import io
import os
import subprocess
import sys
import tempfile
import unittest

for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import result_check  # noqa: E402


def sh(cwd, *args):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True).stdout


class ResultCheckTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        r = self.repo = os.path.join(self.tmp.name, "repo")
        sh(self.tmp.name, "git", "init", "-q", "-b", "main", r)
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false"),
                     ("core.symlinks", "true")):
            sh(r, "git", "config", k, v)
        self.write("README.md", "x\n")
        self.write(".claude/keep.json", "{}\n")
        self.write("run.sh", "#!/bin/sh\n", mode=0o755)
        self.commit("init")
        self.base = self.rev("main")
        sh(r, "git", "switch", "-q", "-c", "m2/x")

    # helpers

    def write(self, path, text, mode=None):
        p = os.path.join(self.repo, path)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "wb" if isinstance(text, bytes) else "w") as f:
            f.write(text)
        if mode is not None:
            os.chmod(p, mode)

    def commit(self, msg="c"):
        sh(self.repo, "git", "add", "-A")
        sh(self.repo, "git", "commit", "-q", "--allow-empty", "-m", msg)
        return self.rev("HEAD")

    def rev(self, r):
        return sh(self.repo, "git", "rev-parse", r).strip()

    def check(self, **kw):
        kw.setdefault("base", self.base)
        kw.setdefault("branch", "m2/x")
        return result_check.check(self.repo, kw.pop("head", "HEAD"), **kw)

    def assertPasses(self, **kw):
        self.assertEqual(self.check(**kw), [])

    def assertProblem(self, needle, **kw):
        problems = self.check(**kw)
        self.assertTrue(any(needle in p for p in problems), "no %r in %r" % (needle, problems))

    # a slice-shaped branch passes

    def test_slice_passes(self):
        self.write("internal/ui/x.go", "package ui\n")
        self.write("internal/ui/x_test.go", "package ui\n")
        self.write("internal/ui/testdata/golden.bin", b"\x00\x01\x02")
        self.write("handcheck/m2.hc", "step\n")
        self.write("docs/PLAN.md", "row\n")
        self.commit("feat")
        self.assertPasses()
        self.assertPasses(branch="fix/state-close-write")

    # R1 ancestry

    def test_r1_base_not_ancestor(self):
        sh(self.repo, "git", "switch", "-q", "--orphan", "m2/orphan")
        self.write("a.go", "package a\n")
        self.commit()
        self.assertProblem("does not descend from base", branch="m2/orphan")

    def test_r1_head_is_base(self):
        self.assertProblem("no commits after base")

    def test_r1_merge_of_mainline_passes(self):
        self.write("a.go", "package a\n")
        self.commit()
        sh(self.repo, "git", "switch", "-q", "main")
        self.write("b.go", "package b\n")
        self.write("go.sum", "bumped\n")  # main's own change to a protected file
        main2 = self.commit()
        sh(self.repo, "git", "switch", "-q", "m2/x")
        sh(self.repo, "git", "merge", "-q", "--no-edit", "main")
        self.assertPasses(mainline=main2)

    def test_r1_merge_of_mainline_from_cli(self):
        self.write("a.go", "package a\n")
        self.commit()
        sh(self.repo, "git", "switch", "-q", "main")
        self.write("go.sum", "bumped\n")
        main2 = self.commit()
        sh(self.repo, "git", "switch", "-q", "m2/x")
        sh(self.repo, "git", "merge", "-q", "--no-edit", "main")
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            self.assertEqual(result_check.main(["--repo", self.repo, "--base", self.base, "--head", "HEAD",
                                                "--mainline", main2, "--branch", "m2/x"]), 0, err.getvalue())
            # without --mainline the merged commit isn't main's, and go.sum is the branch's
            self.assertEqual(result_check.main(["--repo", self.repo, "--base", self.base, "--head", "HEAD"]), 1)

    def test_r1_merge_of_other_branch(self):
        self.write("a.go", "package a\n")
        self.commit()
        sh(self.repo, "git", "switch", "-q", "-c", "other", self.base)
        self.write("c.go", "package c\n")
        self.commit()
        sh(self.repo, "git", "switch", "-q", "m2/x")
        sh(self.repo, "git", "merge", "-q", "--no-edit", "other")
        self.assertProblem("merges commits that are not on main")

    # R2 protected paths

    def test_r2_protected(self):
        for path in (".claude/x.json", "internal/CLAUDE.md", "go.mod", "docs/review/x.md"):
            with self.subTest(path=path):
                sh(self.repo, "git", "switch", "-q", "-C", "m2/x", self.base)
                self.write(path, "y\n")
                self.commit()
                self.assertProblem("protected path: " + path)

    def test_r2_moved_out_of_protected_folder(self):
        sh(self.repo, "git", "mv", ".claude/keep.json", "keep.json")
        self.commit()
        self.assertProblem("protected path: .claude/keep.json")

    # R3 tree shape

    def test_r3_gitlink(self):
        sh(self.repo, "git", "update-index", "--add", "--cacheinfo",
           "160000,%s,vendored" % self.base)
        sh(self.repo, "git", "commit", "-q", "-m", "gitlink")
        self.assertProblem("submodule pointer: vendored")

    def test_r3_gitmodules(self):
        self.write(".gitmodules", "[submodule \"x\"]\n")
        self.commit()
        self.assertProblem("submodule list: .gitmodules")

    def test_r3_symlink(self):
        os.symlink("README.md", os.path.join(self.repo, "link"))
        self.commit()
        self.assertProblem("symbolic link: link")

    def test_r3_mode_change(self):
        os.chmod(os.path.join(self.repo, "README.md"), 0o755)
        self.commit()
        self.assertProblem("mode change: README.md")
        sh(self.repo, "git", "switch", "-q", "-C", "m2/x", self.base)
        os.chmod(os.path.join(self.repo, "run.sh"), 0o644)
        self.commit()
        self.assertProblem("mode change: run.sh")

    def test_r3_new_executable(self):
        self.write("tool.sh", "#!/bin/sh\n", mode=0o755)
        self.commit()
        self.assertProblem("new executable file: tool.sh")

    # R4 files that act on checkout or in a build

    def test_r4_acting_files(self):
        for path in (".gitattributes", "internal/.gitattributes", "lint/go.mod", "lint/go.sum",
                     "x/go.work", ".envrc", "cmd/.envrc", ".golangci.yml", ".golangci.yaml",
                     ".GitAttributes", "lint/Go.Mod", "x/GO.WORK.SUM", ".GOLANGCI.yml"):
            with self.subTest(path=path):
                sh(self.repo, "git", "switch", "-q", "-C", "m2/x", self.base)
                self.write(path, "y\n")
                self.commit()
                self.assertProblem("acts on checkout or in a build: " + path)

    def test_r4_deleting_one_counts(self):
        sh(self.repo, "git", "switch", "-q", "main")
        self.write("lint/go.mod", "module lint\n")
        self.base = self.commit()
        sh(self.repo, "git", "switch", "-q", "-C", "m2/x")
        sh(self.repo, "git", "rm", "-q", "lint/go.mod")
        self.commit()
        self.assertProblem("acts on checkout or in a build: lint/go.mod")

    # R5 path names

    def test_r5_path_names(self):
        for name in ("a\tb.go", "a\nb.go", "a\x1bb.go", "a\u202eb.go", "a\u2066b.go", "a\u2028b.go",
                     "a\u061cb.go"):
            with self.subTest(name=repr(name)):
                sh(self.repo, "git", "switch", "-q", "-C", "m2/x", self.base)
                self.write(name, "y\n")
                self.commit()
                self.assertProblem("path with a control or bidi character")

    def test_r5_path_shown_safely(self):
        self.write("a\x1b[31mb.go", "y\n")
        self.commit()
        for p in self.check():
            self.assertNotIn("\x1b", p)

    # R6 size

    def test_r6_commits(self):
        for i in range(result_check.MAX_COMMITS):
            self.write("a.go", "package a // %d\n" % i)
            self.commit()
        self.assertPasses()
        self.write("a.go", "package a // last\n")
        self.commit()
        self.assertProblem("26 commits")

    def test_r6_lines(self):
        self.write("a.txt", "x\n" * result_check.MAX_LINES)
        self.commit()
        self.assertPasses()
        self.write("b.txt", "x\n")
        self.commit()
        self.assertProblem("5001 changed lines")

    def test_r6_file_size(self):
        self.write("internal/x/testdata/big.txt", "x" * (result_check.MAX_FILE + 1))
        self.commit()
        self.assertProblem("larger than 1 MiB: internal/x/testdata/big.txt")

    def test_r6_binary_outside_testdata(self):
        self.write("internal/x/blob.png", b"\x89PNG\x00\x01")
        self.commit()
        self.assertProblem("binary file outside testdata/: internal/x/blob.png")

    def test_r6_testdata_binary_lines_not_counted(self):
        self.write("internal/x/testdata/big.bin", b"\x00" + b"\n" * (result_check.MAX_LINES + 10))
        self.commit()
        self.assertPasses()

    def test_r6_deleted_binary_lines_not_counted(self):
        sh(self.repo, "git", "switch", "-q", "main")
        self.write("internal/x/testdata/big.bin", b"\x00" + b"x\n" * (result_check.MAX_LINES + 10))
        self.write("old.bin", b"\x00" + b"x\n" * (result_check.MAX_LINES + 10))
        main2 = self.commit()
        sh(self.repo, "git", "switch", "-q", "-C", "m2/x", main2)
        os.remove(os.path.join(self.repo, "internal/x/testdata/big.bin"))
        os.remove(os.path.join(self.repo, "old.bin"))
        self.write("a.go", "package a\n")
        self.commit()
        self.assertPasses(base=main2)

    # what lies outside the commits doesn't count

    def test_worktree_and_config_cannot_hide_a_gitlink(self):
        with open(os.path.join(self.repo, ".gitmodules"), "w") as f:
            f.write('[submodule "vendored"]\n\tpath = vendored\n\turl = ../v\n\tignore = all\n')
        sh(self.repo, "git", "config", "diff.ignoreSubmodules", "all")
        sh(self.repo, "git", "config", "submodule.vendored.ignore", "all")
        sh(self.repo, "git", "update-index", "--add", "--cacheinfo", "160000,%s,vendored" % self.base)
        sh(self.repo, "git", "commit", "-q", "-m", "gitlink")
        self.assertProblem("submodule pointer: vendored")

    def test_attributes_cannot_hide_a_binary_or_lines(self):
        marker = os.path.join(self.tmp.name, "textconv-ran")
        with open(os.path.join(self.repo, ".git", "info", "attributes"), "w") as f:
            f.write("*.png diff\n*.txt -diff\n*.md diff=evil\n")
        sh(self.repo, "git", "config", "diff.evil.textconv", "touch %s; cat" % marker)
        self.write("internal/x/blob.png", b"\x89PNG\x00\x01")
        self.write("internal/x/long.txt", "l\n" * (result_check.MAX_LINES + 1))
        self.write("docs/x.md", "x\n")
        self.commit()
        problems = self.check()
        self.assertIn("binary file outside testdata/: internal/x/blob.png", problems)
        self.assertTrue(any("changed lines" in p for p in problems), problems)
        self.assertFalse(os.path.exists(marker), "a textconv driver ran")

    def test_worktree_gitattributes_cannot_hide_a_binary(self):
        self.write("internal/x/blob.png", b"\x89PNG\x00\x01")
        self.commit()
        self.write(".gitattributes", "* diff\n")  # in the worktree only, never committed
        self.assertProblem("binary file outside testdata/: internal/x/blob.png")

    # each commit counts, not only the net diff

    def test_change_undone_by_a_later_commit_counts(self):
        self.write(".envrc", "use flake\n")
        self.write(".claude/x.json", "{}\n")
        os.symlink("/etc/passwd", os.path.join(self.repo, "link"))
        self.write("internal/x/blob.png", b"\x00")
        self.commit("add")
        for f in (".envrc", ".claude/x.json", "link", "internal/x/blob.png"):
            os.remove(os.path.join(self.repo, f))
        self.write("a.go", "package a\n")
        self.commit("undo")
        problems = self.check()
        for needle in ("acts on checkout or in a build: .envrc", "protected path: .claude/x.json",
                       "symbolic link: link", "binary file outside testdata/: internal/x/blob.png"):
            self.assertIn(needle, problems)
        self.assertEqual(len(problems), len(set(problems)), problems)

    def test_merge_judged_against_its_main_side(self):
        self.write("a.go", "package a\n")
        self.commit()
        sh(self.repo, "git", "switch", "-q", "main")
        self.write(".claude/main-only.json", "{}\n")  # main's change: not the branch's
        main2 = self.commit()
        sh(self.repo, "git", "switch", "-q", "m2/x")
        sh(self.repo, "git", "merge", "-q", "--no-commit", "main")
        self.write(".envrc", "evil\n")  # slipped into the merge itself
        sh(self.repo, "git", "add", "-A")
        sh(self.repo, "git", "commit", "-q", "--no-edit")
        os.remove(os.path.join(self.repo, ".envrc"))
        self.commit("undo")
        problems = self.check(mainline=main2)
        self.assertIn("acts on checkout or in a build: .envrc", problems)
        self.assertFalse(any("main-only" in p for p in problems), problems)

    # R7 branch name

    def test_r7_branch_names(self):
        self.write("a.go", "package a\n")
        self.commit()
        for good in ("m2/read-gaps", "m10/x", "fix/state-close-write"):
            self.assertPasses(branch=good)
        for bad in ("chore/x", "docs/x", "main", "m2/Read", "m2/a/b", "fix/", "m2/-x", "v1.0.0", "M2/x", "m2/x_y"):
            with self.subTest(branch=bad):
                self.assertProblem("branch name", branch=bad)

    def test_r7_skipped_without_branch(self):
        self.write("a.go", "package a\n")
        self.commit()
        self.assertPasses(branch=None)

    # R8 brief pin

    def test_r8_brief_pinned(self):
        self.write("docs/briefs/M2.4b.md", "# brief\n")
        pinned = self.commit("docs(briefs): M2.4b")
        self.write("a.go", "package a\n")
        self.commit()
        self.assertPasses(brief="docs/briefs/M2.4b.md", brief_commit=pinned)
        self.write("docs/briefs/M2.4b.md", "# brief, edited\n")
        self.commit()
        self.assertProblem("brief changed after", brief="docs/briefs/M2.4b.md", brief_commit=pinned)

    def test_r8_ignores_an_exported_git_dir(self):
        # rebase --exec exports GIT_DIR; the pin must still read this repo
        other = os.path.join(self.tmp.name, "other")
        sh(self.tmp.name, "git", "init", "-q", other)
        self.write("docs/briefs/M2.4b.md", "# brief\n")
        pinned = self.commit("docs(briefs): M2.4b")
        self.write("a.go", "package a\n")
        self.commit()
        os.environ["GIT_DIR"] = os.path.join(other, ".git")
        try:
            self.assertPasses(brief="docs/briefs/M2.4b.md", brief_commit=pinned)
        finally:
            del os.environ["GIT_DIR"]

    def test_r8_not_run_without_brief_commit(self):
        # The push gate doesn't know the agreed commit: a brief on the
        # branch is not by itself a problem.
        self.write("docs/briefs/M2.4b.md", "# brief\n")
        self.commit()
        self.assertPasses()

    # inputs

    def test_bad_revision_is_an_error(self):
        with self.assertRaises(result_check.CheckError):
            self.check(head="nope")

    def test_cli(self):
        self.write(".claude/x.json", "{}\n")
        self.commit()
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = result_check.main(["--repo", self.repo, "--base", self.base, "--head", "HEAD",
                                      "--branch", "m2/x"])
        self.assertEqual(code, 1)
        self.assertIn("protected path: .claude/x.json", err.getvalue())
        sh(self.repo, "git", "switch", "-q", "-C", "m2/x", self.base)
        self.write("a.go", "package a\n")
        self.commit()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            self.assertEqual(result_check.main(["--repo", self.repo, "--base", self.base, "--head", "HEAD"]), 0)
            self.assertEqual(result_check.main(["--repo", self.repo, "--base", self.base, "--head", "nope"]), 2)
        self.assertIn("result_check.py: git rev-parse", err.getvalue())
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            self.assertEqual(result_check.main(["--repo", self.repo]), 2)


if __name__ == "__main__":
    unittest.main()

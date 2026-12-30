"""Tests for rebase.py. Run by `make check` (make hooktest)."""

import contextlib
import io
import json
import os
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

# git here runs on the tests' own scratch repositories: a GIT_DIR inherited
# from the caller (git rebase --exec in a worktree) would point it elsewhere.
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import rebase  # noqa: E402

REPO = os.path.dirname(os.path.dirname(HERE))

TWO_TEST = "package pkg\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal()\n\t}\n}\n"
# The tests a docs-only commit still gets: internal/archtest for any doc,
# tools/pages-index for docs/PLAN.md (.github/scripts/docs-coupled.txt).
DOC_TEST = """package %s

import (
	"os"
	"strings"
	"testing"
)

func TestDoc(t *testing.T) {
	if b, _ := os.ReadFile("../../%s"); strings.Contains(string(b), "BAD") {
		t.Fatal("a bad doc")
	}
}
"""


def sh(cwd, *args, **kw):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True, **kw).stdout


class RebaseTest(unittest.TestCase):
    """main: go.mod, pkg/a.go (Two returns 1), README, the two packages that
    test docs, docs-only.sh and its list; the branch m2/x: a brief commit, then what a test adds."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = os.path.realpath(self.tmp.name)
        self.wt = os.path.join(root, "wt")
        self.scratch = os.path.join(root, "out", "scratch", "rebase")
        os.makedirs(self.wt)
        sh(self.wt, "git", "init", "-q", "-b", "main")
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(self.wt, "git", "config", k, v)
        self.write("go.mod", "module example.com/x\n\ngo 1.21\n")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 1 }\n")
        self.write("README", "one\ntwo\nthree\n")
        self.write("internal/archtest/doc_test.go", DOC_TEST % ("archtest", "docs/NOTE.md"))
        self.write("tools/pages-index/doc_test.go", DOC_TEST % ("main", "docs/PLAN.md"))
        for name in ("docs-only.sh", "docs-coupled.txt"):
            os.makedirs(os.path.join(self.wt, ".github/scripts"), exist_ok=True)
            shutil.copy(os.path.join(REPO, ".github/scripts", name), os.path.join(self.wt, ".github/scripts", name))
        self.commit("base")
        sh(self.wt, "git", "switch", "-q", "-c", "m2/x")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        self.brief = self.commit("docs(briefs): M2.9a")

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

    def on_main(self, rel, text, msg="main moves"):
        head = self.rev("HEAD")
        sh(self.wt, "git", "switch", "-q", "main")
        self.write(rel, text)
        m = self.commit(msg)
        sh(self.wt, "git", "switch", "-q", "m2/x")
        self.assertEqual(self.rev("HEAD"), head)
        return m

    def run_it(self, *extra, fetch=False):
        argv = ["rebase.py", "--worktree", self.wt, "--scratch", self.scratch, "--onto", "main"] + ([] if fetch else ["--no-fetch", "yes"]) + list(extra)
        so, se = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(so), contextlib.redirect_stderr(se):
            code = rebase.main(argv)
        return code, (json.loads(so.getvalue()) if so.getvalue() else None), se.getvalue()

    def subjects(self, rng):
        return sh(self.wt, "git", "log", "--reverse", "--format=%s", rng).splitlines()

    def assertClean(self):
        self.assertFalse(os.path.exists(self.scratch))
        self.assertEqual(len(sh(self.wt, "git", "worktree", "list").splitlines()), 1)
        self.assertEqual(sh(self.wt, "git", "status", "--porcelain"), "")

    def branch_with_a_fixup(self):
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 3 }\n")
        a = self.commit("feat(pkg): two")
        self.write("pkg/b.go", "package pkg\n\nfunc Three() int { return 3 }\n")
        self.commit("feat(pkg): three")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.write("pkg/a_test.go", TWO_TEST)
        self.commit("", fixup=a)
        return a

    def test_folds_rebases_tests_and_moves_the_branch(self):
        self.branch_with_a_fixup()
        old = self.rev("HEAD")
        m = self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["applied"]), (0, "ok", True), err)
        self.assertEqual((got["old_head"], got["onto"], got["changed"], got["range_diff"]), (old, m, [], "same"))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["pass", "pass", "pass"])
        self.assertEqual(self.rev("HEAD"), got["new_head"])
        self.assertEqual(self.subjects("main..HEAD"), ["docs(briefs): M2.9a", "feat(pkg): two", "feat(pkg): three"])
        self.assertEqual(sh(self.wt, "git", "diff", old, "HEAD", "--name-only").split(), ["README"])
        self.assertEqual(got["mark"], "none")
        self.assertClean()

    def test_dry_run_moves_nothing(self):
        self.branch_with_a_fixup()
        old = self.rev("HEAD")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--dry-run", "yes")
        self.assertEqual((code, got["verdict"], got["applied"]), (0, "ok", False), err)
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_a_conflict_with_main_stops_and_moves_nothing(self):
        self.branch_with_a_fixup()
        old = self.rev("HEAD")
        self.on_main("pkg/a.go", "package pkg\n\nfunc Two() int { return 5 }\n")
        code, got, _ = self.run_it()
        self.assertEqual((code, got["verdict"], got["step"], got["files"], got["applied"]), (1, "conflict", "rebase", ["pkg/a.go"], False))
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_a_fixup_that_conflicts_in_the_fold_stops(self):
        # M2.4a2 run 3: a fixup aimed at the right commit edits the spot a
        # later commit also edited.
        self.write("pkg/a_test.go", "package pkg\n")
        a = self.commit("feat(pkg): tests")
        self.write("pkg/a_test.go", "package pkg\n\n// later\n")
        self.commit("test(pkg): later")
        self.write("pkg/a_test.go", "package pkg\n\n// fixup\n")
        self.commit("", fixup=a)
        old = self.rev("HEAD")
        code, got, _ = self.run_it()
        self.assertEqual((code, got["verdict"], got["step"]), (1, "conflict", "fold"))
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_rerere_replays_a_resolution_and_the_change_needs_accepting(self):
        self.write("README", "one\nTWO\nthree\n")
        self.commit("docs: two")
        old = self.rev("HEAD")
        self.on_main("README", "one\n2\nthree\n")
        # The planner resolves it once by hand, with rerere on.
        r = subprocess.run(["git", "-c", "rerere.enabled=true", "rebase", "main"], cwd=self.wt, capture_output=True, text=True)
        self.assertNotEqual(r.returncode, 0)
        self.write("README", "one\nTWO (2)\nthree\n")
        sh(self.wt, "git", "-c", "rerere.enabled=true", "add", "README")
        sh(self.wt, "git", "-c", "rerere.enabled=true", "-c", "core.editor=true", "rebase", "--continue")
        sh(self.wt, "git", "reset", "-q", "--hard", old)
        code, got, _ = self.run_it()
        self.assertEqual((code, got["verdict"], got["rerere"], got["changed"], got["applied"]), (1, "changed", ["README"], ["README"], False))
        self.assertEqual(self.rev("HEAD"), old)
        code, got, err = self.run_it("--accept-changed", "yes")
        self.assertEqual((code, got["verdict"], got["applied"], got["range_diff"]), (0, "ok", True, "differs"), err)
        with open(os.path.join(self.wt, "README")) as f:
            self.assertEqual(f.read(), "one\nTWO (2)\nthree\n")
        self.assertClean()

    def resolve_by_hand(self, by_hand, resolutions):
        """Runs the by_hand commands as a planner does: at each stop, write
        the next resolution ((file, text)), add it, continue. Returns the
        resolutions left over."""
        left = list(resolutions)
        for cmd in by_hand["rebase"]:
            r = subprocess.run(cmd, shell=True, capture_output=True, text=True)
            while r.returncode != 0:
                self.assertTrue(left, r.stdout + r.stderr)
                name, text = left.pop(0)
                self.assertIn(name, sh(self.wt, "git", "diff", "--name-only", "--diff-filter=U").split())
                self.write(name, text)
                sh(self.wt, "git", "add", name)
                r = subprocess.run(by_hand["continue"], shell=True, capture_output=True, text=True)
        subprocess.run(by_hand["set_back"], shell=True, check=True, capture_output=True)
        return left

    def test_the_by_hand_commands_record_what_the_next_run_replays(self):
        # #508, #521: with a fixup on the conflicting lines, an autosquash
        # onto main meets other conflicts than the fold and then the rebase.
        self.write("README", "one\nTWO\nthree\n")
        a = self.commit("docs: two")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.write("README", "one\nTWO!\nthree\n")
        self.commit("", fixup=a)
        old = self.rev("HEAD")
        self.on_main("README", "one\n2\nthree\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["step"], got["files"]), (1, "conflict", "rebase", ["README"]), err)
        self.assertEqual(self.resolve_by_hand(got["by_hand"], [("README", "one\nTWO! (2)\nthree\n")]), [])
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["rerere"], got["changed"]), (1, "changed", ["README"], ["README"]), err)
        code, got, err = self.run_it("--accept-changed", "yes")
        self.assertEqual((code, got["verdict"], got["applied"]), (0, "ok", True), err)
        self.assertNotIn("by_hand", got)
        with open(os.path.join(self.wt, "README")) as f:
            self.assertEqual(f.read(), "one\nTWO! (2)\nthree\n")
        self.assertClean()

    def test_the_by_hand_commands_cover_a_conflict_in_each_step(self):
        self.write("pkg/a_test.go", "package pkg\n")
        a = self.commit("feat(pkg): tests")
        self.write("pkg/a_test.go", "package pkg\n\n// later\n")
        self.commit("test(pkg): later")
        self.write("pkg/a_test.go", "package pkg\n\n// fixup\n")
        self.commit("", fixup=a)
        self.write("README", "one\nTWO\nthree\n")
        self.commit("docs: two")
        old = self.rev("HEAD")
        self.on_main("README", "one\n2\nthree\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["step"]), (1, "conflict", "fold"), err)
        self.assertEqual(self.resolve_by_hand(got["by_hand"], [
            ("pkg/a_test.go", "package pkg\n\n// fixup\n"),
            ("pkg/a_test.go", "package pkg\n\n// later\n// fixup\n"),
            ("README", "one\nTWO (2)\nthree\n")]), [])
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["rerere"]), (1, "changed", ["README", "pkg/a_test.go"]), err)
        self.assertClean()

    def test_a_dry_run_conflict_gives_no_by_hand_commands(self):
        # The workflow's agents run --dry-run yes, and an agent never rebases.
        self.branch_with_a_fixup()
        self.on_main("pkg/a.go", "package pkg\n\nfunc Two() int { return 5 }\n")
        code, got, err = self.run_it("--dry-run", "yes")
        self.assertEqual((code, got["verdict"]), (1, "conflict"), err)
        self.assertNotIn("by_hand", got)

    def by_hand_sh(self, cmd):
        return subprocess.run(cmd, shell=True, capture_output=True, text=True)

    def test_the_by_hand_commands_record_a_resolution_that_empties_the_commit(self):
        # git drops the emptied commit at --continue, which records nothing.
        self.write("README", "one\nTWO\nthree\n")
        self.commit("docs: two")
        self.on_main("README", "one\n2\nthree\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (1, "conflict"), err)
        self.assertEqual(self.resolve_by_hand(got["by_hand"], [("README", "one\n2\nthree\n")]), [])
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["rerere"]), (1, "changed", ["README"]), err)

    def test_the_by_hand_forget_command_replaces_a_wrong_resolution(self):
        self.write("README", "one\nTWO\nthree\n")
        self.commit("docs: two")
        self.on_main("README", "one\n2\nthree\n")
        _, got, _ = self.run_it()
        by_hand = got["by_hand"]
        self.resolve_by_hand(by_hand, [("README", "one\nWRONG\nthree\n")])
        self.assertEqual(self.by_hand_sh(by_hand["rebase"][0]).returncode, 0)
        self.assertNotEqual(self.by_hand_sh(by_hand["rebase"][1]).returncode, 0)
        r = self.by_hand_sh(by_hand["forget"] + " README")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.write("README", "one\nRIGHT\nthree\n")
        sh(self.wt, "git", "add", "README")
        r = self.by_hand_sh(by_hand["continue"])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.by_hand_sh(by_hand["set_back"]).returncode, 0)
        code, got, err = self.run_it("--accept-changed", "yes")
        self.assertEqual((code, got["verdict"], got["rerere"]), (0, "ok", ["README"]), err)
        with open(os.path.join(self.wt, "README")) as f:
            self.assertEqual(f.read(), "one\nRIGHT\nthree\n")

    def test_the_by_hand_abort_command_then_set_back_gives_up_partway(self):
        self.write("README", "one\nTWO\nthree\n")
        a = self.commit("docs: two")
        self.write("README", "one\nTWO!\nthree\n")
        self.commit("", fixup=a)
        old = self.rev("HEAD")
        self.on_main("README", "one\n2\nthree\n")
        _, got, _ = self.run_it()
        self.assertEqual(self.by_hand_sh(got["by_hand"]["rebase"][0]).returncode, 0)
        self.assertNotEqual(self.by_hand_sh(got["by_hand"]["rebase"][1]).returncode, 0)
        for name in ("abort", "set_back"):
            r = self.by_hand_sh(got["by_hand"][name])
            self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.rev("HEAD"), old)
        self.assertEqual(sh(self.wt, "git", "branch", "--show-current").strip(), "m2/x")
        self.assertClean()

    def test_the_by_hand_commands_name_a_relative_worktree_in_full(self):
        # Pasted in another folder, `git -C .` would rebase that checkout.
        got = rebase.by_hand(".", "1" * 40, "2" * 40, "3" * 40)
        for cmd in got["rebase"] + [got[k] for k in ("continue", "forget", "abort", "set_back")]:
            self.assertIn("git -C %s " % shlex.quote(os.getcwd()), cmd)
            self.assertNotIn("git -C . ", cmd)

    def test_the_by_hand_commands_quote_the_worktree(self):
        got = rebase.by_hand("/a b/wt", "1" * 40, "2" * 40, "3" * 40)
        for cmd in got["rebase"] + [got[k] for k in ("continue", "forget", "abort", "set_back")]:
            self.assertEqual(shlex.split(cmd)[:3], ["git", "-C", "/a b/wt"])

    def test_a_commit_red_after_the_rebase_stops(self):
        # No textual conflict, but main renamed what the branch calls.
        self.write("pkg/c.go", "package pkg\n\nfunc Four() int { return Two() + 2 }\n")
        self.commit("feat(pkg): four")
        old = self.rev("HEAD")
        self.on_main("pkg/a.go", "package pkg\n\nfunc One() int { return 1 }\n")
        code, got, _ = self.run_it()
        self.assertEqual((code, got["verdict"], got["applied"]), (1, "fail", False))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["pass", "fail"])
        self.assertIn("Two", got["go_test"])
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def ran(self, got):
        return [(c["go_test"], c.get("tests")) for c in got["commits"]]

    def test_a_docs_only_commit_runs_only_the_tests_of_docs(self):
        # #754: each docs-only commit ran every test. TestTwo, red on main
        # until the second commit, shows which commits ran it.
        self.on_main("pkg/a_test.go", TWO_TEST)
        self.write("docs/PLAN.md", "| a |\n")
        self.commit("docs(plan): a")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.commit("feat(pkg): two")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), (err, got))
        self.assertEqual(self.ran(got), [("pass", "docs"), ("pass", "docs"), ("pass", "all")])

    def test_a_docs_only_commit_that_fails_a_doc_test_stops(self):
        # One doc that only internal/archtest reads, one whose line in
        # docs-coupled.txt names its tests.
        for doc in ("docs/NOTE.md", "docs/PLAN.md"):
            with self.subTest(doc):
                sh(self.wt, "git", "reset", "-q", "--hard", self.brief)
                self.write(doc, "BAD\n")
                self.commit("docs: a bad one")
                self.write(doc, "good\n")
                self.write("pkg/b.go", "package pkg\n")
                self.commit("feat(pkg): b")
                code, got, err = self.run_it()
                self.assertEqual((code, got["verdict"]), (1, "fail"), err)
                self.assertEqual(self.ran(got), [("pass", "docs"), ("fail", "docs"), ("not run", None)])
                self.assertIn("a bad doc", got["go_test"])

    def test_the_tests_of_docs_are_those_of_the_rebased_tree(self):
        # main couples a doc to a test after the branch forked: the branch's
        # own list, from before the rebase, does not have it.
        with open(os.path.join(self.wt, ".github/scripts/docs-coupled.txt")) as f:
            listed = f.read()
        self.on_main("pkg/doc_test.go", (DOC_TEST % ("pkg", "docs/KEYS.md")).replace("../../", "../"))
        self.on_main(".github/scripts/docs-coupled.txt", listed + "docs/KEYS.md go test ./pkg\n")
        self.write("docs/KEYS.md", "BAD\n")
        self.commit("docs: a bad one")
        self.write("docs/KEYS.md", "good\n")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (1, "fail"), err)
        self.assertEqual(self.ran(got), [("pass", "docs"), ("fail", "docs"), ("not run", None)])

    def test_the_last_commit_runs_every_test_when_docs_only(self):
        self.on_main("pkg/a_test.go", TWO_TEST)
        self.write("docs/NOTE.md", "a note\n")
        self.commit("docs: a note")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (1, "fail"), err)
        self.assertEqual(self.ran(got), [("pass", "docs"), ("fail", "all")])

    def test_a_docs_only_commit_on_a_red_one_runs_every_test(self):
        # Between a fix's red brief commit and the fix: the commit before
        # it did not pass, so the tests of docs alone would hide that.
        self.fix_branch()
        fix = self.rev("HEAD")
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~1")
        self.write("docs/NOTE.md", "a note\n")
        self.commit("docs: a note")
        sh(self.wt, "git", "cherry-pick", fix)
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (1, "fail"), err)
        self.assertEqual(self.ran(got), [("fail", "all"), ("not run", None)])

    def test_every_test_runs_when_docs_only_cannot_say(self):
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        for script in ("/nope/docs-only.sh", "/usr/bin/false"):
            with self.subTest(script), mock.patch.object(rebase, "DOCS_ONLY", script):
                code, got, err = self.run_it("--dry-run", "yes")
                self.assertEqual((code, got["verdict"]), (0, "ok"), err)
                self.assertEqual(self.ran(got), [("pass", "all"), ("pass", "all")])

    def test_the_review_mark_carries_over_a_clean_rebase(self):
        a = self.branch_with_a_fixup()
        reviewed = self.rev("HEAD~1")  # the reviews saw the branch before its fixup
        sh(self.wt, "git", "update-ref", "refs/chain/reviewed/m2/x", reviewed)
        old = self.rev("HEAD")
        m = self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        mark = self.rev("refs/chain/reviewed/m2/x")
        self.assertEqual(got["mark"], "carried " + mark[:12])
        # What the preflight checks: base below the mark, and the same first commit.
        sh(self.wt, "git", "merge-base", "--is-ancestor", m, mark)
        self.assertEqual(sh(self.wt, "git", "rev-list", "--reverse", m + ".." + mark).split()[0],
                         sh(self.wt, "git", "rev-list", "--reverse", m + "..HEAD").split()[0])
        # The next review sees what it would have seen without the rebase: the fixup.
        self.assertEqual(sh(self.wt, "git", "diff", mark, "HEAD"), sh(self.wt, "git", "diff", reviewed, old))
        self.assertIn(a, sh(self.wt, "git", "rev-list", reviewed))

    def test_the_mark_stays_when_the_patches_differ(self):
        self.write("README", "one\nTWO\nthree\n")
        self.commit("docs: two")
        sh(self.wt, "git", "update-ref", "refs/chain/reviewed/m2/x", self.rev("HEAD"))
        reviewed = self.rev("HEAD")
        self.on_main("README", "zero\none\ntwo\nthree\n")  # the context changes, the branch's lines don't
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["changed"], got["range_diff"]), (0, "ok", [], "differs"), err)
        self.assertEqual(got["mark"], "kept: range-diff differs")
        self.assertEqual(self.rev("refs/chain/reviewed/m2/x"), reviewed)

    def fix_branch(self):
        """A fix branch: its brief commit holds the red reproducing test, the next commit fixes it."""
        sh(self.wt, "git", "reset", "-q", "--hard", "main")  # no slice brief: a fix brief instead
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n`TestTwo` (`pkg/a_test.go`) fails at the brief commit.\n")
        self.write("pkg/a_test.go", TWO_TEST)
        pin = self.commit("docs(briefs): fix-two, with its red test")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.commit("fix(pkg): two is two")
        return pin

    def test_a_fix_stays_red_at_its_rebased_brief_commit(self):
        # R59: the rebase moves the brief commit; its test must still be red there.
        pin = self.fix_branch()
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["red"]), (0, "ok", {"TestTwo": "fails"}), err)
        self.assertEqual([c["go_test"] for c in got["commits"]], ["red", "pass"])
        self.assertNotEqual(got["brief_commit"], pin)
        self.assertEqual(got["brief_commit"], self.rev("HEAD~1"))

    def batch_branch(self, entries=True, first_fixes=True):
        """A batch of two bugs: the brief commit holds both red tests, each
        fix commit removes its own BACKLOG entry (entries False: none do;
        first_fixes False: the first removes it and leaves its bug)."""
        def code(two, three):
            return "package pkg\n\nfunc Two() int { return %d }\n\n// between\n\nfunc Three() int { return %d }\n" % (two, three)
        two, three, other = "### Two is one\n\n- a\n\n", "### Three is one\n\n- b\n\n", "### Other\n\n- c\n"
        self.write("pkg/a.go", code(1, 1))
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        sh(self.wt, "git", "switch", "-q", "main")
        self.write("pkg/a.go", code(1, 1))
        self.write("docs/BACKLOG.md", "## Bugs\n\n" + two + three + other)
        self.commit("two bugs")
        sh(self.wt, "git", "switch", "-q", "-C", "m2/x")
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n### Bug 1: \"Two is one\"\n\n`TestTwo`\n\n"
                   "### Bug 2: \"Three is one\"\n\n`TestThree`\n")
        self.write("pkg/a_test.go", TWO_TEST)
        self.write("pkg/three_test.go", TWO_TEST.replace("Two", "Three").replace("2", "3"))
        self.commit("docs(briefs): fix-two, with its red tests")
        self.write("pkg/a.go", code(2 if first_fixes else 1, 1))
        if entries:
            self.write("docs/BACKLOG.md", "## Bugs\n\n" + three + other)
        self.commit("fix(pkg): two is two")
        self.write("pkg/a.go", code(2, 3))
        if entries:
            self.write("docs/BACKLOG.md", "## Bugs\n\n" + other)
        self.commit("fix(pkg): three is three")

    def test_a_batch_tests_each_fix_commit_with_its_own_bugs_tests(self):
        # #600: the first fix commit failed go test on the second bug's
        # red test, and the run ended red at its final check.
        self.batch_branch()
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["red"]), (0, "ok", {"TestTwo": "fails", "TestThree": "fails"}), (err, got))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["red", "pass", "pass"])
        # The branch keeps its red tests in the brief commit: move is what
        # moves them. The rows name the branch's own commits.
        self.assertEqual([c["sha"] for c in got["commits"]], [self.rev("HEAD~%d" % n)[:12] for n in (2, 1, 0)])
        self.assertIn("pkg/three_test.go", sh(self.wt, "git", "ls-tree", "-r", "--name-only", got["brief_commit"]))
        self.assertClean()

    def test_a_batch_commit_that_does_not_fix_its_bug_fails(self):
        self.batch_branch(first_fixes=False)
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (1, "fail"), err)
        self.assertEqual([c["go_test"] for c in got["commits"]], ["fail", "not run"])
        self.assertIn("TestTwo", got["go_test"])
        self.assertNotIn("TestThree", got["go_test"])

    def test_a_git_failure_in_a_batch_is_a_refusal(self):
        # The machine's fault, not the commits': exit 2, no verdict.
        self.batch_branch()
        with mock.patch.object(rebase.fix_lane, "split", side_effect=rebase.fix_lane.Refused("git write-tree: no space")):
            code, _, err = self.run_it()
        self.assertEqual(code, 2, err)
        self.assertIn("no space", err)

    def test_a_batch_check_signs_nothing(self):
        self.batch_branch()
        split = rebase.fix_lane.split
        with mock.patch.object(rebase.fix_lane, "split", side_effect=split) as s:
            code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertIs(s.call_args.kwargs["sign"], False)

    def test_a_batch_whose_commits_remove_no_entry_is_a_fail_to_fix(self):
        # A verdict, not a refusal: the fix round can mend it.
        self.batch_branch(entries=False)
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (1, "fail"), err)
        self.assertIn("bug 1", got["go_test"])
        self.assertFalse(got["applied"])

    def test_a_batch_with_nothing_built_yet_rebases(self):
        self.batch_branch()
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), (err, got))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["red"])

    def test_brief_commit_ends_the_leading_run_of_brief_changes(self):
        # A PLAN row edit goes in a commit of its own before the brief's,
        # and a brief change after it is the pin (M2.4a3): brief_commit is
        # the rebased commit of the last brief change of the unbroken run,
        # not the first commit.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/PLAN.md", "| a3 |\n")
        self.commit("docs(plan): a2b becomes a3")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        self.commit("docs: brief for M2.9a")
        self.write("docs/briefs/M2.9a.md", "# brief\n\nB16\n")
        self.commit("docs: M2.9a brief, B16")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(got["brief_commit"], self.rev("HEAD~1"))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["pass"] * 4)

    def test_a_fix_with_a_brief_change_is_red_at_the_pin(self):
        # Re-check: a fix brief changed after its red-test commit. Both
        # carry the red test (no go test on them), and the red check runs
        # at the pin, with the tests the brief names there.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n`TestTwo` (`pkg/a_test.go`) fails at the brief commit.\n")
        self.write("pkg/a_test.go", TWO_TEST)
        self.commit("docs(briefs): fix-two, with its red test")
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n`TestTwo` and `TestTwoAgain` (`pkg/a_test.go`) fail at the brief commit.\n")
        self.write("pkg/a_test.go", TWO_TEST + "\nfunc TestTwoAgain(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal()\n\t}\n}\n")
        pin = self.commit("docs(briefs): fix-two, a second test")
        self.write("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n")
        self.commit("fix(pkg): two is two")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(got["red"], {"TestTwo": "fails", "TestTwoAgain": "fails"})
        self.assertEqual(got["brief_commit"], self.rev("HEAD~1"))
        self.assertNotEqual(got["brief_commit"], pin)
        self.assertEqual([c["go_test"] for c in got["commits"]], ["red", "red", "pass"])

    def test_a_fix_brief_corrected_after_the_fix_keeps_its_brief_commit(self):
        # #430: the brief corrected in a commit of its own after the fix.
        # The pin stays the brief commit (the run of brief commits ends at
        # the fix), red there; the correction runs go test like any commit.
        self.fix_branch()
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n`TestTwo` (`pkg/a_test.go`) fails at the brief commit.\n\nCorrected.\n")
        self.commit("docs(briefs): fix-two, corrected")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["red"]), (0, "ok", {"TestTwo": "fails"}), err)
        self.assertEqual(got["brief_commit"], self.rev("HEAD~2"))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["red", "pass", "pass"])

    def test_a_slice_brief_changed_after_the_build_keeps_its_brief_commit(self):
        # The same rule for a slice: a brief change after the first built
        # commit is not the brief commit.
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.write("docs/briefs/M2.9a.md", "# brief\n\nB16\n")
        self.commit("docs: M2.9a brief, B16")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(got["brief_commit"], self.rev("HEAD~2"))
        self.assertEqual([c["go_test"] for c in got["commits"]], ["pass"] * 3)

    def test_a_brief_run_ends_at_a_commit_that_changes_no_brief(self):
        # Not only a built commit ends the run: a docs-only one does too,
        # and a brief change after it is not the brief commit.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        self.commit("docs: brief for M2.9a")
        self.write("docs/BACKLOG.md", "# backlog\n")
        self.commit("docs(backlog): an entry")
        self.write("docs/briefs/M2.9a.md", "# brief\n\nB16\n")
        self.commit("docs: M2.9a brief, B16")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(got["brief_commit"], self.rev("HEAD~3"))

    def test_a_fix_brief_corrected_after_the_fix_that_renames_its_test_is_refused(self):
        # A correction after the fix that names another reproducing test:
        # the red check would never see that test red, so it is refused.
        self.fix_branch()
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n`TestTwoStrict` (`pkg/a_test.go`) fails at the brief commit.\n")
        self.commit("docs(briefs): fix-two, another test")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, _, err = self.run_it()
        self.assertEqual(code, 2, err)
        self.assertIn("changes the reproducing test after the build", err)
        self.assertClean()

    def test_a_fix_test_changed_with_a_late_brief_correction_is_refused(self):
        # The same for a correction that changes the test file itself.
        self.fix_branch()
        self.write("docs/briefs/fix-two.md", "# fix-two\n\n## Reproducing test\n\n`TestTwo` (`pkg/a_test.go`) fails at the brief commit.\n\nCorrected.\n")
        self.write("pkg/a_test.go", TWO_TEST + "\n// stricter\n")
        self.commit("docs(briefs): fix-two, corrected with its test")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, _, err = self.run_it()
        self.assertEqual(code, 2, err)
        self.assertIn("changes the reproducing test after the build", err)
        self.assertClean()

    def test_a_fix_main_already_made_is_not_red(self):
        self.fix_branch()
        old = self.rev("HEAD")
        self.on_main("pkg/a.go", "package pkg\n\nfunc Two() int { return 2 }\n", "main makes the same fix")
        code, got, _ = self.run_it()
        self.assertEqual((code, got["verdict"], got["red"], got["applied"]), (1, "not_red", {"TestTwo": "PASSES"}, False))
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_a_fold_conflict_rerere_resolves_is_changed(self):
        # Code review: a resolution rerere replays inside the fold is in
        # both the folded and the rebased tree; it must still show.
        self.write("pkg/a_test.go", "package pkg\n")
        a = self.commit("feat(pkg): tests")
        self.write("pkg/a_test.go", "package pkg\n\n// later\n")
        self.commit("test(pkg): later")
        self.write("pkg/a_test.go", "package pkg\n\n// fixup\n")
        self.commit("", fixup=a)
        old = self.rev("HEAD")
        r = subprocess.run(["git", "-c", "rerere.enabled=true", "-c", "core.editor=true", "rebase", "--autosquash", "main"],
                           cwd=self.wt, capture_output=True, text=True)
        self.assertNotEqual(r.returncode, 0)
        self.write("pkg/a_test.go", "package pkg\n\n// fixup\n")
        sh(self.wt, "git", "-c", "rerere.enabled=true", "add", "pkg/a_test.go")
        r = subprocess.run(["git", "-c", "rerere.enabled=true", "-c", "core.editor=true", "rebase", "--continue"], cwd=self.wt, capture_output=True)
        self.assertNotEqual(r.returncode, 0)  # the later commit conflicts with the folded fixup too
        self.write("pkg/a_test.go", "package pkg\n\n// later\n// fixup\n")
        sh(self.wt, "git", "-c", "rerere.enabled=true", "add", "pkg/a_test.go")
        sh(self.wt, "git", "-c", "rerere.enabled=true", "-c", "core.editor=true", "rebase", "--continue")
        sh(self.wt, "git", "reset", "-q", "--hard", old)
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["applied"]), (1, "changed", False), err)
        self.assertIn("pkg/a_test.go", got["rerere"])
        self.assertIn("pkg/a_test.go", got["changed"])
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_a_commit_left_empty_by_rerere_is_skipped(self):
        # Code review: --continue refuses an empty commit; it looped.
        self.write("README", "one\nTWO\nthree\n")
        self.commit("docs: two")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        old = self.rev("HEAD")
        self.on_main("README", "one\n2\nthree\n")
        r = subprocess.run(["git", "-c", "rerere.enabled=true", "rebase", "main"], cwd=self.wt, capture_output=True, text=True)
        self.assertNotEqual(r.returncode, 0)
        self.write("README", "one\n2\nthree\n")  # main's version: the commit becomes empty
        sh(self.wt, "git", "-c", "rerere.enabled=true", "add", "README")
        subprocess.run(["git", "-c", "rerere.enabled=true", "-c", "core.editor=true", "commit", "-q", "--allow-empty", "-m", "x"], cwd=self.wt, capture_output=True)
        subprocess.run(["git", "rebase", "--abort"], cwd=self.wt, capture_output=True)
        sh(self.wt, "git", "reset", "-q", "--hard", old)
        code, got, err = self.run_it("--dry-run", "yes")
        self.assertEqual((code, got["verdict"], got["changed"]), (1, "changed", ["README"]), err)
        self.assertEqual([c["subject"] for c in got["commits"]], ["docs(briefs): M2.9a", "feat(pkg): b"])
        self.assertClean()

    def test_the_mark_carries_over_after_a_fold(self):
        # Code review: the fold writes the mark before its autosquash, so
        # the mark is off the branch afterwards; it must still carry.
        self.branch_with_a_fixup()
        reviewed = self.rev("HEAD")
        sh(self.wt, "git", "update-ref", "refs/chain/reviewed/m2/x", reviewed)
        sh(self.wt, "git", "-c", "core.editor=true", "rebase", "-q", "--autosquash", "main")
        folded = self.rev("HEAD")
        m = self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        mark = self.rev("refs/chain/reviewed/m2/x")
        self.assertEqual(got["mark"], "carried " + mark[:12])
        sh(self.wt, "git", "merge-base", "--is-ancestor", m, mark)
        self.assertEqual(sh(self.wt, "git", "diff", mark, "HEAD"), sh(self.wt, "git", "diff", reviewed, folded))

    def test_an_upstream_of_main_is_not_pushed(self):
        # A worktree added from origin/main without --no-track tracks main.
        self.branch_with_a_fixup()
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        sh(self.wt, "git", "branch", "-q", "--set-upstream-to=main")
        code, got, err = self.run_it("--dry-run", "yes")
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)

    def test_a_pushed_branch_without_its_upstream_is_refused(self):
        # Code review: the preflight asks for --unset-upstream; the branch is still pushed.
        sh(self.wt, "git", "update-ref", "refs/remotes/origin/m2/x", self.rev("HEAD"))
        code, _, err = self.run_it()
        self.assertEqual(code, 2)
        self.assertIn("merge main in", err)
        # CONTRIBUTING.md: an open PR takes main in only when it is its turn.
        self.assertIn("only when it is its turn (next_pr.py), or it conflicts and its draft is about to be made ready", err)

    def test_a_stale_remote_ref_does_not_refuse_after_a_fetch(self):
        # Re-check: a branch GitHub deleted (merged) and made again under its
        # name; the clone kept its remote-tracking ref. ls-remote decides.
        bare = os.path.join(os.path.dirname(self.wt), "origin.git")
        sh(os.path.dirname(self.wt), "git", "init", "-q", "--bare", bare)
        sh(self.wt, "git", "remote", "add", "origin", bare)
        sh(self.wt, "git", "push", "-q", "origin", "main", "m2/x")
        sh(self.wt, "git", "fetch", "-q", "origin")
        code, _, err = self.run_it(fetch=True)
        self.assertEqual(code, 2)
        self.assertIn("merge main in", err)
        sh(bare, "git", "update-ref", "-d", "refs/heads/m2/x")  # deleted on origin; the clone's ref stays
        self.assertTrue(self.rev("refs/remotes/origin/m2/x"))
        code, got, err = self.run_it("--dry-run", "yes", fetch=True)
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        code, _, err = self.run_it()  # without a fetch, the stale ref is all it knows
        self.assertIn("git fetch --prune", err)

    def push_to_origin(self, rev):
        """A bare origin holding main and m2/x at rev (the draft PR's claim,
        pushed without -u); returns the bare repository's path."""
        bare = os.path.join(os.path.dirname(self.wt), "origin.git")
        if not os.path.isdir(bare):
            sh(os.path.dirname(self.wt), "git", "init", "-q", "--bare", bare)
            sh(self.wt, "git", "remote", "add", "origin", bare)
        sh(self.wt, "git", "push", "-q", "-f", "origin", "main", rev + ":refs/heads/m2/x")
        return bare

    def built_on_a_pushed_brief(self):
        """The M2.4e3 shape: a PLAN row edit and the brief pushed as the
        claim, then built commits kept local; main moves."""
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/PLAN.md", "| e3 |\n")
        plan = self.commit("docs(plan): e3 row")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        brief = self.commit("docs(briefs): M2.9a")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        return plan, brief

    def test_a_pushed_brief_is_refused_without_the_flag(self):
        _, brief = self.built_on_a_pushed_brief()
        self.push_to_origin(brief)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, _, err = self.run_it(fetch=True)
        self.assertEqual(code, 2)
        self.assertIn("merge main in", err)
        self.assertIn("--pushed-brief yes", err)

    def test_a_pushed_brief_rebases_and_prints_its_push(self):
        # M2.4e3 run 2: the claim held the PLAN edit and the brief; only
        # those are pushed again, the built commit stays local.
        _, brief = self.built_on_a_pushed_brief()
        bare = self.push_to_origin(brief)
        old = self.rev("HEAD")
        m = self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"], got["applied"]), (0, "ok", True), err)
        self.assertEqual((got["old_head"], got["onto"]), (old, m))
        self.assertEqual(got["brief_commit"], self.rev("HEAD~1"))
        self.assertEqual(got["remote_head"], brief)
        self.assertEqual(got["push"], "git push --force-with-lease=refs/heads/m2/x:%s origin %s:refs/heads/m2/x"
                         % (brief, got["brief_commit"]))
        self.assertEqual(sh(bare, "git", "rev-parse", "refs/heads/m2/x").strip(), brief)  # it never pushes
        self.assertClean()

    def test_a_pushed_plan_edit_alone_pushes_its_rebased_commit(self):
        # A claim pushed before the brief: the push names the rebased PLAN
        # commit, not the brief that origin never had.
        plan, _ = self.built_on_a_pushed_brief()
        self.push_to_origin(plan)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(got["push"], "git push --force-with-lease=refs/heads/m2/x:%s origin %s:refs/heads/m2/x"
                         % (plan, self.rev("HEAD~2")))

    def test_a_pushed_plan_edit_with_a_backlog_change_rebases(self):
        # M3.1d3, #399: the claim's PLAN commit also renamed a BACKLOG
        # entry; it is still the claim, not a built commit.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/PLAN.md", "| e3 |\n")
        self.write("docs/BACKLOG.md", "## Bugs\n")
        plan = self.commit("docs(plan): e3 row")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        brief = self.commit("docs(briefs): M2.9a")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.push_to_origin(brief)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 0, err)
        self.assertEqual((got["verdict"], got["applied"], got["remote_head"]), ("ok", True, brief))
        self.assertEqual(got["push"], "git push --force-with-lease=refs/heads/m2/x:%s origin %s:refs/heads/m2/x"
                         % (brief, self.rev("HEAD~1")))
        self.assertClean()

    def test_a_claim_that_updates_the_tech_tree_data_rebases(self):
        # A claim that adds a plan's first slice rows changes the tech
        # tree's data in the same commit, or its go test is red (#619).
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/PLAN.md", "| e3 |\n")
        self.write("tools/pages-index/techtree.json", "{}\n")
        plan = self.commit("docs(plan): e3 row")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.push_to_origin(plan)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 0, err)
        self.assertEqual((got["verdict"], got["remote_head"]), ("ok", plan))
        self.assertClean()

    def test_a_dropped_unpushed_backlog_commit_after_the_claim_rebases(self):
        # A builder's docs(backlog) commit after the pushed claim, which
        # main also made: the rebase drops it, but origin's commits and
        # their places are intact.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/PLAN.md", "| e3 |\n")
        self.commit("docs(plan): e3 row")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        brief = self.commit("docs(briefs): M2.9a")
        self.write("docs/BACKLOG.md", "## Bugs\n\n### X\n")
        self.commit("docs(backlog): X")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.push_to_origin(brief)
        self.on_main("docs/BACKLOG.md", "## Bugs\n\n### X\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"], got["changed"]), (1, "changed", ["docs/BACKLOG.md"]), err)
        code, got, err = self.run_it("--pushed-brief", "yes", "--accept-changed", "yes", fetch=True)
        self.assertEqual(code, 0, err)
        self.assertEqual((got["verdict"], got["applied"]), ("ok", True), got)
        self.assertEqual(got["push"], "git push --force-with-lease=refs/heads/m2/x:%s origin %s:refs/heads/m2/x"
                         % (brief, self.rev("HEAD~1")))

    def test_a_claim_that_renames_a_backlog_entry_while_main_adds_one(self):
        # M3.1d3, #399: the claim renames an entry while main changes the
        # backlog. Each entry is a file, so git merges them on its own.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        sh(self.wt, "git", "switch", "-q", "main")
        self.write("docs/BACKLOG.md", "## Bugs\n\nEntries: [backlog/bugs/](backlog/bugs/)\n")
        for name in "abc":
            self.write("docs/backlog/bugs/%s.md" % name, "# %s\n\n%s\n" % (name.upper(), name))
        self.commit("backlog")
        sh(self.wt, "git", "switch", "-q", "m2/x")
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/PLAN.md", "| e3 |\n")
        self.write("docs/backlog/bugs/b.md", "# B (taken by e3)\n\nb\n")
        self.commit("docs(plan): e3 row")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        brief = self.commit("docs(briefs): M2.9a")
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        self.push_to_origin(brief)
        self.on_main("docs/backlog/bugs/d.md", "# D\n\nd\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"], got["changed"], got["applied"]), (0, "ok", [], True), err)
        self.assertEqual(sh(self.wt, "git", "ls-tree", "-r", "--name-only", "HEAD", "docs/backlog/").split(),
                         ["docs/backlog/bugs/%s.md" % n for n in "abcd"])
        self.assertEqual(sh(self.wt, "git", "show", "HEAD:docs/backlog/bugs/b.md"), "# B (taken by e3)\n\nb\n")

    def test_a_pushed_backlog_change_with_code_is_built(self):
        _, brief = self.built_on_a_pushed_brief()
        sh(self.wt, "git", "reset", "-q", "--hard", brief)
        self.write("docs/BACKLOG.md", "## Bugs\n")
        self.write("pkg/c.go", "package pkg\n")
        built = self.commit("feat(pkg): c")
        self.push_to_origin(built)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("built commit", err)

    def test_a_pushed_fix_branch_is_refused(self):
        # A fix branch stays unpushed until its fold (fix-brief): the flag
        # is for slices, and a fix brief's commit carries code (its test).
        pin = self.fix_branch()
        self.push_to_origin(pin)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("fix branch", err)
        self.assertClean()

    def test_a_dry_run_has_no_push_and_moves_nothing(self):
        # Code review: a run that doesn't move the branch prints no push,
        # since its rebased commits are not the ones an applied run makes.
        _, brief = self.built_on_a_pushed_brief()
        self.push_to_origin(brief)
        old = self.rev("HEAD")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", "--dry-run", "yes", fetch=True)
        self.assertEqual((code, got["verdict"], got["applied"]), (0, "ok", False), err)
        self.assertEqual((got["remote_head"], got["push"]), (brief, None))
        self.assertEqual(self.rev("HEAD"), old)

    def test_a_changed_verdict_has_no_push(self):
        # A PLAN conflict with main that rerere resolves makes "changed":
        # the branch stays, so there is no push to run.
        plan, brief = self.built_on_a_pushed_brief()
        self.push_to_origin(brief)
        sh(self.wt, "git", "config", "rerere.enabled", "true")
        m = self.on_main("docs/PLAN.md", "| d |\n", "main adds a row")
        # Teach rerere the resolution with a throwaway merge.
        sh(self.wt, "git", "switch", "-q", "--detach", plan)
        r = subprocess.run(["git", "merge", "-q", "--no-edit", m], cwd=self.wt, capture_output=True, text=True)
        self.assertNotEqual(r.returncode, 0)
        self.write("docs/PLAN.md", "| d |\n| e3 |\n")
        sh(self.wt, "git", "add", "docs/PLAN.md")
        sh(self.wt, "git", "rerere")
        sh(self.wt, "git", "merge", "--abort")
        sh(self.wt, "git", "switch", "-q", "m2/x")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"], got["applied"]), (1, "changed", False), err)
        self.assertIsNone(got["push"])

    def test_an_unpushed_branch_with_the_flag_has_no_push(self):
        self.built_on_a_pushed_brief()
        self.push_to_origin("main")
        sh(os.path.join(os.path.dirname(self.wt), "origin.git"), "git", "update-ref", "-d", "refs/heads/m2/x")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"], got["push"]), (0, "ok", None), err)

    def test_a_pushed_brief_refusals(self):
        _, brief = self.built_on_a_pushed_brief()
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        old = self.rev("HEAD")
        cases = [
            ("a built commit pushed", "HEAD", "built commit"),
            ("origin past the branch", None, "not on this branch"),
        ]
        for name, rev, want in cases:
            with self.subTest(name):
                if rev is None:  # origin holds a commit the branch doesn't have
                    sh(self.wt, "git", "switch", "-q", "--detach", brief)
                    self.write("docs/briefs/M2.9a.md", "# brief, changed on origin\n")
                    other = self.commit("docs(briefs): changed elsewhere")
                    sh(self.wt, "git", "switch", "-q", "m2/x")
                    self.push_to_origin(other)
                else:
                    self.push_to_origin(rev)
                code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
                self.assertEqual(code, 2, err)
                self.assertIn(want, err)
                self.assertEqual(self.rev("HEAD"), old)
                self.assertClean()
        with self.subTest("without a fetch"):
            self.push_to_origin(brief)
            code, _, err = self.run_it("--pushed-brief", "yes")
            self.assertEqual(code, 2, err)
            self.assertIn("--no-fetch", err)
        with self.subTest("an upstream still refuses"):
            sh(self.wt, "git", "fetch", "-q", "origin")
            sh(self.wt, "git", "branch", "-q", "--set-upstream-to=origin/m2/x")
            code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
            self.assertEqual(code, 2, err)
            self.assertIn("upstream", err)
            self.assertIn("git branch --unset-upstream", err)  # not a hint that loops back here
            sh(self.wt, "git", "branch", "-q", "--unset-upstream")
        with self.subTest("--pushed-brief takes yes"):
            with contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(rebase.main(["rebase.py", "--worktree", self.wt, "--scratch", self.scratch,
                                              "--pushed-brief", "no"]), 2)

    def test_a_pushed_merge_is_refused(self):
        # Main merged in after the claim: the branch follows the merge rule.
        sh(self.wt, "git", "reset", "-q", "--hard", "main")
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        self.commit("docs(briefs): M2.9a")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        sh(self.wt, "git", "merge", "-q", "--no-edit", "main")
        self.push_to_origin("HEAD")
        self.on_main("go.mod", "module example.com/x\n\ngo 1.22\n")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("holds a merge", err)

    def test_a_pushed_commit_the_rebase_drops_is_refused(self):
        # Main made the same PLAN edit: the rebase drops the pushed commit,
        # and which rebased commit stands for origin's head is unclear.
        plan, brief = self.built_on_a_pushed_brief()
        self.push_to_origin(brief)
        self.on_main("docs/PLAN.md", "| e3 |\n", "main makes the same PLAN edit")
        old = self.rev("HEAD")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("dropped or merged a pushed pre-build commit", err)
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_a_fixup_of_the_pushed_plan_edit_folds_into_it(self):
        # The fold squashes a fixup aimed at the pushed PLAN commit: still
        # one pushed commit, its rebased counterpart now carries the fixup.
        plan, brief = self.built_on_a_pushed_brief()
        self.push_to_origin(brief)
        sh(self.wt, "git", "reset", "-q", "--hard", brief)
        self.write("docs/PLAN.md", "| e3 | b |\n")
        self.commit("", fixup=plan)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(self.subjects("main..HEAD"), ["docs(plan): e3 row", "docs(briefs): M2.9a"])
        self.assertIn(" origin %s:refs/heads/m2/x" % self.rev("HEAD"), got["push"])

    def test_a_pushed_fixup_is_refused(self):
        # Code review: origin holds the PLAN edit, the brief and a fixup of
        # the PLAN edit; the fold squashes it, so origin's third commit has
        # no counterpart and the built commit would take its place.
        plan, brief = self.built_on_a_pushed_brief()
        sh(self.wt, "git", "reset", "-q", "--hard", brief)
        self.write("docs/PLAN.md", "| e3 | b |\n")
        fx = self.commit("", fixup=plan)
        self.write("pkg/b.go", "package pkg\n")
        self.commit("feat(pkg): b")
        bare = self.push_to_origin(fx)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        old = self.rev("HEAD")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("fixup", err)
        self.assertEqual(self.rev("HEAD"), old)
        self.assertEqual(sh(bare, "git", "rev-parse", "refs/heads/m2/x").strip(), fx)
        self.assertClean()

    def test_a_fixup_that_brings_code_into_a_pushed_commit_is_refused(self):
        # Code review: a local fixup of the pushed PLAN edit that adds code
        # folds the code into a commit the push would send.
        plan, brief = self.built_on_a_pushed_brief()
        self.push_to_origin(brief)
        self.write("pkg/c.go", "package pkg\n")
        self.commit("", fixup=plan)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        old = self.rev("HEAD")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("not only the claim (PLAN, BACKLOG, techtree.json and brief edits)", err)
        self.assertEqual(self.rev("HEAD"), old)
        self.assertClean()

    def test_a_pushed_empty_commit_is_built(self):
        _, brief = self.built_on_a_pushed_brief()
        sh(self.wt, "git", "reset", "-q", "--hard", brief)
        empty = self.commit("chore: empty")
        self.push_to_origin(empty)
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, _, err = self.run_it("--pushed-brief", "yes", fetch=True)
        self.assertEqual(code, 2, err)
        self.assertIn("built commit", err)

    def test_update_refs_in_the_users_config_moves_no_other_branch(self):
        self.branch_with_a_fixup()
        sh(self.wt, "git", "branch", "m2/x-backup", "HEAD~1")
        backup = self.rev("m2/x-backup")
        sh(self.wt, "git", "config", "rebase.updateRefs", "true")
        self.on_main("README", "one\ntwo\nthree\nfour\n")
        code, got, err = self.run_it("--dry-run", "yes")
        self.assertEqual((code, got["verdict"]), (0, "ok"), err)
        self.assertEqual(self.rev("m2/x-backup"), backup)

    def moved_submodule(self, copy_has_it):
        """main moves the submodule `protocol` after the branch's worktree
        checked it out. The clone's origin and .gitmodules name a URL that
        fails; the repository's own copy holds the new commit or not, and
        the shared config's URL (self.fork) does. Returns the new commit."""
        root = os.path.dirname(self.wt)
        sub, self.fork, self.gone = (os.path.join(root, x) for x in ("sub", "fork", "gone"))
        top, allow = self.wt, ("-c", "protocol.file.allow=always")
        c = ("-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false")
        os.makedirs(sub)
        sh(sub, "git", "init", "-q", "-b", "main")
        sh(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "a")
        sh(top, "git", "switch", "-q", "main")
        sh(top, "git", *allow, "submodule", "add", "-q", sub, "protocol")
        sh(top, "git", "config", "-f", ".gitmodules", "submodule.protocol.url", self.gone)
        self.commit("the spec")
        sh(top, "git", "branch", "-D", "m2/x")
        self.wt = os.path.join(root, "branch")
        sh(top, "git", "worktree", "add", "-q", "-b", "m2/x", self.wt, "main")
        rebase.fix_lane.submodules(self.wt)
        sh(os.path.join(self.wt, "protocol"), "git", "remote", "set-url", "origin", self.gone)
        self.write("docs/briefs/M2.9a.md", "# brief\n")
        self.commit("docs(briefs): M2.9a")
        sh(sub, "git", *c, "commit", "-q", "--allow-empty", "-m", "b")
        new = sh(sub, "git", "rev-parse", "HEAD").strip()
        if copy_has_it:
            sh(os.path.join(top, "protocol"), "git", "fetch", "-q", "origin")
        os.rename(sub, self.fork)
        sh(top, "git", "config", "submodule.protocol.url", self.fork)
        sh(top, "git", "update-index", "--cacheinfo", "160000,%s,protocol" % new)
        sh(top, "git", "commit", "-q", "-m", "bump")
        return new

    def assertSubmoduleAt(self, sha):
        clone = os.path.join(self.wt, "protocol")
        self.assertEqual(sh(clone, "git", "rev-parse", "HEAD").strip(), sha)
        self.assertEqual(sh(clone, "git", "remote", "get-url", "origin").strip(), self.gone)
        self.assertEqual(sh(self.wt, "git", "status", "--porcelain"), "")

    def go_test_then(self, after):
        """rebase.go_test, then `after`: what the worktree's own step meets."""
        real = rebase.go_test

        def f(*a):
            r = real(*a)
            after()
            return r
        return mock.patch.object(rebase, "go_test", f)

    def test_a_submodule_main_moved_comes_from_the_local_copy(self):
        new = self.moved_submodule(copy_has_it=True)
        old = sh(os.path.join(self.wt, "protocol"), "git", "rev-parse", "HEAD").strip()
        os.rename(self.fork, self.fork + "-away")  # no URL answers
        code, got, err = self.run_it()
        self.assertEqual((code, err), (0, ""))
        self.assertEqual((got["verdict"], got["applied"], got["submodules"]), ("ok", True, "updated"))
        self.assertSubmoduleAt(new)
        # The documented undo.
        sh(self.wt, "git", "reset", "-q", "--keep", got["old_head"])
        self.assertIn("protocol", sh(self.wt, "git", "status", "--porcelain"))
        sh(self.wt, "git", "submodule", "update", "-q", "--init")
        self.assertSubmoduleAt(old)

    def test_a_submodule_commit_only_the_scratch_worktree_fetched_is_taken_from_it(self):
        new = self.moved_submodule(copy_has_it=False)
        with self.go_test_then(lambda: os.rename(self.fork, self.fork + "-away")):
            code, got, err = self.run_it()
        self.assertEqual((code, err), (0, ""))
        self.assertEqual((got["applied"], got["submodules"]), (True, "updated"))
        self.assertSubmoduleAt(new)

    def test_a_failed_submodule_update_still_prints_the_json(self):
        self.moved_submodule(copy_has_it=False)
        real = rebase.fix_lane.submodules

        def fails(checkout, *a, **kw):
            if checkout == self.wt:
                raise rebase.fix_lane.Refused("git submodule: no key")
            return real(checkout, *a, **kw)
        with mock.patch.object(rebase.fix_lane, "submodules", fails):
            code, got, err = self.run_it()
        self.assertEqual((code, got["verdict"], got["applied"]), (0, "ok", True), err)
        self.assertEqual(got["submodules"], "failed: git submodule: no key")
        self.assertEqual(self.rev("HEAD"), got["new_head"])
        self.assertIn("the branch was moved", err)
        self.assertIn("git -C %s submodule update --init" % self.wt, err)
        self.assertFalse(os.path.exists(self.scratch))

    def test_a_submodule_update_that_hangs_still_prints_the_json(self):
        self.moved_submodule(copy_has_it=False)
        real = rebase.fix_lane.submodules

        def hangs(checkout, *a, **kw):
            if checkout == self.wt:
                self.assertEqual(kw.get("timeout"), rebase.SUBMODULE_TIMEOUT)
                raise rebase.fix_lane.TimedOut("git submodule: past the deadline, killed")
            return real(checkout, *a, **kw)
        with mock.patch.object(rebase.fix_lane, "submodules", hangs):
            code, got, err = self.run_it()
        self.assertEqual((code, got["applied"]), (0, True), err)
        self.assertEqual(got["submodules"], "failed: git submodule: past the deadline, killed")

    def test_a_submodule_not_checked_out_yet_gets_the_gitmodules_origin(self):
        # Its clone is made from a local copy, which must not stay its
        # origin: the scratch worktree's is deleted at the end.
        new = self.moved_submodule(copy_has_it=False)
        gitdir = sh(self.wt, "git", "rev-parse", "--absolute-git-dir").strip()
        sh(self.wt, "git", "submodule", "deinit", "-q", "-f", "protocol")
        shutil.rmtree(os.path.join(gitdir, "modules"))
        sh(self.wt, "git", "config", "submodule.protocol.url", self.fork)  # deinit dropped it from the shared config
        code, got, err = self.run_it()
        self.assertEqual((code, got["submodules"]), (0, "updated"), err)
        self.assertSubmoduleAt(new)

    def test_a_submodule_the_branch_moved_comes_from_its_own_worktree(self):
        # `git submodule update --remote` there leaves the commit in that
        # worktree's own copy only.
        self.moved_submodule(copy_has_it=True)
        sh(self.wt, "git", "rebase", "-q", "main")
        rebase.fix_lane.submodules(self.wt)
        clone = os.path.join(self.wt, "protocol")
        sh(clone, "git", "remote", "set-url", "origin", self.gone)
        sh(clone, "git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
           "commit", "-q", "--allow-empty", "-m", "c")
        new = sh(clone, "git", "rev-parse", "HEAD").strip()
        self.commit("chore: bump the spec")
        os.rename(self.fork, self.fork + "-away")
        code, got, err = self.run_it()
        self.assertEqual((code, got and got["submodules"]), (0, "updated"), err)
        self.assertSubmoduleAt(new)

    def test_a_dry_run_leaves_the_submodule_alone(self):
        self.moved_submodule(copy_has_it=True)
        old = sh(os.path.join(self.wt, "protocol"), "git", "rev-parse", "HEAD").strip()
        code, got, err = self.run_it("--dry-run", "yes")
        self.assertEqual((code, got["applied"], got["submodules"]), (0, False, None), err)
        self.assertSubmoduleAt(old)

    def test_refusals(self):
        self.write("x", "dirty\n")
        self.assertEqual(self.run_it()[0], 2)
        os.remove(os.path.join(self.wt, "x"))
        sh(self.wt, "git", "config", "branch.m2/x.remote", ".")
        sh(self.wt, "git", "branch", "pub")  # the branch as pushed
        sh(self.wt, "git", "config", "branch.m2/x.merge", "refs/heads/pub")
        code, _, err = self.run_it()
        self.assertEqual(code, 2)
        self.assertIn("merge main in", err)
        sh(self.wt, "git", "branch", "--unset-upstream")
        sh(self.wt, "git", "switch", "-q", "main")
        self.assertEqual(self.run_it()[0], 2)
        sh(self.wt, "git", "switch", "-q", "m2/x")
        os.makedirs(self.scratch)
        self.assertEqual(self.run_it()[0], 2)
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(rebase.main(["rebase.py", "--worktree", self.wt]), 2)
            self.assertEqual(rebase.main(["rebase.py", "--worktree", self.wt, "--scratch", "/nope", "--dry-run", "no"]), 2)
            self.assertEqual(rebase.main(["rebase.py", "--bogus", "x"]), 2)


class ChangesTest(unittest.TestCase):
    def test_paths_with_spaces(self):
        with tempfile.TemporaryDirectory() as d:
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sh(d, "git", "init", "-q")
            sh(d, "git", *c, "commit", "-q", "--allow-empty", "-m", "0")
            os.makedirs(os.path.join(d, "a b"))
            for n, t in (("c", "x\n"), ("d", "y\n")):
                with open(os.path.join(d, "a b", n), "w") as f:
                    f.write(t)
            with open(os.path.join(d, "a b", "e.bin"), "wb") as f:
                f.write(b"\0\1")
            sh(d, "git", "add", ".")
            sh(d, "git", *c, "commit", "-q", "-m", "1")
            got = rebase.changes(d, "HEAD~1", "HEAD")
            self.assertEqual(sorted(got), ["a b/c", "a b/d", "a b/e.bin"])
            self.assertEqual(got["a b/c"], ["new file mode 100644", "+x"])

    def test_binary_and_mode_changes_count(self):
        with tempfile.TemporaryDirectory() as d:
            c = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
            sh(d, "git", "init", "-q")
            sh(d, "git", *c, "commit", "-q", "--allow-empty", "-m", "0")
            with open(os.path.join(d, "g.bin"), "wb") as f:
                f.write(b"\0\1\2")
            with open(os.path.join(d, "s.sh"), "w") as f:
                f.write("x\n")
            sh(d, "git", "add", ".")
            sh(d, "git", *c, "commit", "-q", "-m", "1")
            os.chmod(os.path.join(d, "s.sh"), 0o755)
            sh(d, "git", *c, "commit", "-q", "-am", "2")
            got = rebase.changes(d, "HEAD~2", "HEAD~1")
            self.assertEqual(sorted(got), ["g.bin", "s.sh"])
            self.assertTrue(any(x.startswith("blob ") for x in got["g.bin"]))
            self.assertIn("new mode 100755", rebase.changes(d, "HEAD~1", "HEAD")["s.sh"])

    def test_a_removed_line_that_looks_like_a_header(self):
        with tempfile.TemporaryDirectory() as d:
            sh(d, "git", "init", "-q")
            sh(d, "git", "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "--allow-empty", "-m", "0")
            with open(os.path.join(d, "f.md"), "w") as f:
                f.write("a\n-- x\n++ y\n")
            sh(d, "git", "add", "f.md")
            sh(d, "git", "-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "1")
            with open(os.path.join(d, "f.md"), "w") as f:
                f.write("a\n")
            sh(d, "git", "-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false", "commit", "-q", "-am", "2")
            self.assertEqual(rebase.changes(d, "HEAD~1", "HEAD"), {"f.md": ["--- x", "-++ y"]})


if __name__ == "__main__":
    unittest.main()

"""Tests of worktree.py: a branch worktree from origin/main and a scratch
checkout, each with its submodule from the repository's own copy."""

import contextlib
import fcntl
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest
import unittest.mock

# git here runs on the tests' own scratch repositories: rebase --exec in a
# worktree exports GIT_DIR, which would point them at the real one.
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import worktree  # noqa: E402

C = ["-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"]
UNREACHABLE = "/nonexistent/apron.git"  # stands in for GitHub with no network


def run(cwd, *a, env=None):
    return subprocess.run(a, cwd=cwd, check=True, capture_output=True, text=True, env=env).stdout


class Repo:
    """A main checkout with a submodule `protocol` and an origin to fetch
    from. The submodule's own repository is moved away afterwards, so only
    the main checkout's copy (.git/modules/protocol) still has its commits,
    and .gitmodules names a URL nothing answers at: the network cut off."""

    def __init__(self, d):
        self.d = d
        self.sub, self.top, self.origin = (os.path.join(d, x) for x in ("sub", "top", "origin.git"))
        for r in (self.sub, self.top):
            os.makedirs(r)
            run(r, "git", "init", "-q", "-b", "main")
        with open(os.path.join(self.sub, "PROTOCOL.md"), "w") as f:
            f.write("spec\n")
        run(self.sub, "git", "add", "PROTOCOL.md")
        run(self.sub, "git", *C, "commit", "-q", "-m", "a")
        self.pinned = run(self.sub, "git", "rev-parse", "HEAD").strip()
        run(self.top, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", self.sub, "protocol")
        run(self.top, "git", "config", "-f", ".gitmodules", "submodule.protocol.url", UNREACHABLE)
        run(self.top, "git", "add", ".gitmodules")
        run(self.top, "git", *C, "commit", "-q", "-m", "1")
        run(self.top, "git", "config", "submodule.protocol.url", UNREACHABLE)
        run(d, "git", "init", "-q", "--bare", self.origin)
        run(self.top, "git", "remote", "add", "origin", self.origin)
        run(self.top, "git", "push", "-q", "origin", "main")
        run(self.top, "git", "fetch", "-q", "origin")
        self.moved = os.path.join(d, "sub-moved")
        os.rename(self.sub, self.moved)

    def config(self):
        return run(self.top, "git", "config", "--list", "--local")

    def main(self, *args, env=None):
        out, err = io.StringIO(), io.StringIO()
        cwd = os.getcwd()
        old = dict(os.environ)
        os.chdir(self.top)
        try:
            os.environ.update(env or {})
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = worktree.main(list(args))
        finally:
            os.chdir(cwd)
            os.environ.clear()
            os.environ.update(old)
        return code, out.getvalue(), err.getvalue()


class TestAdd(unittest.TestCase):
    def test_add_makes_a_branch_from_origin_main_with_no_upstream(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            run(r.top, "git", *C, "commit", "-q", "--allow-empty", "-m", "local only")  # not on origin/main
            wt = os.path.join(r.d, "wt")
            code, out, err = r.main("add", "chore/x", wt)
            self.assertEqual(code, 0, err)
            self.assertEqual(run(wt, "git", "rev-parse", "HEAD"), run(r.top, "git", "rev-parse", "origin/main"))
            self.assertEqual(run(wt, "git", "branch", "--show-current").strip(), "chore/x")
            self.assertEqual(subprocess.run(["git", "-C", wt, "rev-parse", "--abbrev-ref", "@{upstream}"],
                                            capture_output=True).returncode, 128)
            self.assertIn(wt, out)

    def test_add_takes_the_submodule_from_the_local_copy_with_no_network(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            wt = os.path.join(r.d, "wt")
            code, _, err = r.main("add", "chore/x", wt)
            self.assertEqual(code, 0, err)
            p = os.path.join(wt, "protocol")
            self.assertEqual(run(p, "git", "rev-parse", "HEAD").strip(), r.pinned)
            self.assertTrue(os.path.exists(os.path.join(p, "PROTOCOL.md")))

    def test_add_sets_the_clone_origin_to_the_gitmodules_url(self):
        # So `git submodule update --remote protocol` in the new worktree
        # reaches GitHub, not the main checkout's copy.
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            wt = os.path.join(r.d, "wt")
            self.assertEqual(r.main("add", "chore/x", wt)[0], 0)
            self.assertEqual(run(os.path.join(wt, "protocol"), "git", "remote", "get-url", "origin").strip(), UNREACHABLE)

    def test_add_never_writes_the_shared_config(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            before = r.config()
            self.assertEqual(r.main("add", "chore/x", os.path.join(r.d, "wt"))[0], 0)
            after = [x for x in r.config().splitlines() if not x.startswith("extensions.worktreeconfig")]
            self.assertEqual("\n".join(after) + "\n", before)

    def test_add_ignores_git_dir_from_the_environment(self):
        # rebase --exec exports GIT_DIR (memory: rebase-exec-gitdir).
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            other = os.path.join(r.d, "other")
            run(r.d, "git", "init", "-q", other)
            wt = os.path.join(r.d, "wt")
            code, _, err = r.main("add", "chore/x", wt, env={"GIT_DIR": os.path.join(other, ".git")})
            self.assertEqual(code, 0, err)
            self.assertEqual(run(r.top, "git", "rev-parse", "chore/x"), run(r.top, "git", "rev-parse", "origin/main"))

    def test_add_refuses_an_existing_branch_or_directory(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            run(r.top, "git", "branch", "chore/taken")
            code, _, err = r.main("add", "chore/taken", os.path.join(r.d, "wt"))
            self.assertEqual(code, 1)
            self.assertIn("chore/taken", err)
            os.makedirs(os.path.join(r.d, "there"))
            code, _, err = r.main("add", "chore/y", os.path.join(r.d, "there"))
            self.assertEqual(code, 1)
            self.assertIn("exists", err)
            self.assertEqual(run(r.top, "git", "branch", "--list", "chore/y"), "")

    def test_add_refuses_a_branch_that_exists_on_origin(self):
        # Claimed from another machine (CONTRIBUTING, "Saying you're on it"):
        # a new branch of that name from origin/main would diverge from it.
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            run(r.top, "git", "push", "-q", "origin", "main:fix/claimed")
            run(r.top, "git", "fetch", "-q", "origin")
            code, _, err = r.main("add", "fix/claimed", os.path.join(r.d, "wt"))
            self.assertEqual(code, 1)
            self.assertIn("origin", err)
            # a merged branch GitHub deleted stays as origin/<branch> until a prune
            self.assertIn("git fetch --prune origin", err)
            self.assertFalse(os.path.exists(os.path.join(r.d, "wt")))
            self.assertEqual(run(r.top, "git", "branch", "--list", "fix/claimed"), "")

    def test_add_refuses_a_bad_branch_name(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            for bad in ("-b", "a..b", "x y", ""):
                code, _, err = r.main("add", bad, os.path.join(r.d, "wt"))
                self.assertEqual(code, 2, bad)
                self.assertFalse(os.path.exists(os.path.join(r.d, "wt")), bad)


class TestScratch(unittest.TestCase):
    def test_scratch_checks_out_the_rev_detached_with_its_submodule(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            first = run(r.top, "git", "rev-parse", "HEAD").strip()
            run(r.top, "git", *C, "commit", "-q", "--allow-empty", "-m", "2")
            wt = os.path.join(r.d, "old")
            code, _, err = r.main("scratch", wt, first)
            self.assertEqual(code, 0, err)
            self.assertEqual(run(wt, "git", "rev-parse", "HEAD").strip(), first)
            self.assertEqual(run(wt, "git", "branch", "--show-current").strip(), "")
            p = os.path.join(wt, "protocol")
            self.assertEqual(run(p, "git", "rev-parse", "HEAD").strip(), r.pinned)
            self.assertEqual(run(p, "git", "remote", "get-url", "origin").strip(), UNREACHABLE)

    def test_scratch_refuses_a_rev_that_is_not_a_commit(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            for bad in ("nosuchrev", "--orphan", "HEAD:protocol"):
                code, _, err = r.main("scratch", os.path.join(r.d, "old"), bad)
                self.assertIn(code, (1, 2), bad)
                self.assertFalse(os.path.exists(os.path.join(r.d, "old")), bad)


class TestFallback(unittest.TestCase):
    def test_a_commit_the_local_copy_lacks_comes_from_the_configured_url_and_origin_is_reset(self):
        # The fallback path, unchanged in fix_lane but newly reached here:
        # a submodule bumped elsewhere is fetched from the shared config's
        # URL, and the clone's origin still ends at .gitmodules' URL.
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            fork = os.path.join(r.d, "fork")
            run(r.d, "git", "clone", "-q", r.moved, fork)
            with open(os.path.join(fork, "f"), "w") as f:
                f.write("new\n")
            run(fork, "git", "add", "f")
            run(fork, "git", *C, "commit", "-q", "-m", "b")
            new = run(fork, "git", "rev-parse", "HEAD").strip()
            run(r.top, "git", "update-index", "--cacheinfo", "160000,%s,protocol" % new)
            run(r.top, "git", *C, "commit", "-q", "-m", "bump")
            run(r.top, "git", "config", "submodule.protocol.url", fork)
            before = r.config()
            wt = os.path.join(r.d, "wt")
            code, _, err = r.main("scratch", wt, "HEAD")
            self.assertEqual(code, 0, err)
            p = os.path.join(wt, "protocol")
            self.assertEqual(run(p, "git", "rev-parse", "HEAD").strip(), new)
            self.assertEqual(run(p, "git", "remote", "get-url", "origin").strip(), UNREACHABLE)
            after = [x for x in r.config().splitlines() if not x.startswith("extensions.worktreeconfig")]
            self.assertEqual("\n".join(after) + "\n", before)


    def test_a_submodule_no_source_has_leaves_no_worktree_or_branch(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            run(r.top, "git", "update-index", "--cacheinfo", "160000,%s,protocol" % ("1" * 40))
            run(r.top, "git", *C, "commit", "-q", "-m", "bump to a commit nobody has")
            run(r.top, "git", "push", "-q", "origin", "main")
            run(r.top, "git", "fetch", "-q", "origin")
            wt = os.path.join(r.d, "wt")
            code, _, err = r.main("add", "chore/x", wt)
            self.assertEqual(code, 1)
            self.assertIn("worktree.py:", err)
            self.assertFalse(os.path.exists(wt))
            self.assertEqual(run(r.top, "git", "branch", "--list", "chore/x"), "")
            self.assertNotIn(wt, run(r.top, "git", "worktree", "list"))

    def test_a_cleanup_that_fails_names_what_it_left(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            run(r.top, "git", "update-index", "--cacheinfo", "160000,%s,protocol" % ("1" * 40))
            run(r.top, "git", *C, "commit", "-q", "-m", "bump to a commit nobody has")
            run(r.top, "git", "push", "-q", "origin", "main")
            run(r.top, "git", "fetch", "-q", "origin")
            wt = os.path.join(r.d, "wt")
            real = worktree.git

            def no_remove(cwd, *args, check=True):
                if args[:2] == ("worktree", "remove"):
                    return subprocess.CompletedProcess(args, 1, "", "refused")
                return real(cwd, *args, check=check)
            with unittest.mock.patch.object(worktree, "git", no_remove):
                code, _, err = r.main("add", "chore/x", wt)
            self.assertEqual(code, 1)
            self.assertIn("could not remove %s and branch chore/x" % wt, err)


def gh_says(prs=None, error=None, compare=None):
    """A stand-in for worktree.gh: the PR list as GitHub would give it, or
    gh failing with `error`. prs: branch -> [(number, state, head sha)];
    compare: the status GitHub gives for <tip>...<head>, None for a tip
    it doesn't have."""
    calls = []

    def fake(here, *args):
        calls.append(args)
        if error:
            raise worktree.Refused("gh %s: %s" % (args[0], error))
        if args[0] == "api":
            if compare is None:
                raise worktree.Refused("gh api: Not Found (HTTP 404)")
            return compare + "\n"
        head = [a for a in args if a.startswith("--head=")][0][len("--head="):]
        return json.dumps([{"number": n, "state": st, "headRefOid": sha, "isCrossRepository": False}
                           for n, st, sha in (prs or {}).get(head, [])])
    fake.calls = calls
    return fake


class Done(unittest.TestCase):
    """worktree.py done <branch>: the checks before a remove, and the remove."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.r = Repo(os.path.realpath(self.tmp.name))

    def tearDown(self):
        self.tmp.cleanup()

    def branch(self, name="chore/x", pushed=True, unlock=True):
        """A worktree made by add, with one commit, pushed; unlocked as
        handoff does before done."""
        wt = os.path.join(self.r.d, name.replace("/", "-"))
        code, _, err = self.r.main("add", name, wt)
        self.assertEqual(code, 0, err)
        with open(os.path.join(wt, "file with space"), "w") as f:
            f.write("x\n")
        run(wt, "git", "add", "file with space")
        run(wt, "git", *C, "commit", "-q", "-m", "work")
        if pushed:
            run(wt, "git", "push", "-q", "origin", name)
        if unlock:
            run(self.r.top, "git", "worktree", "unlock", wt)
        return wt, run(wt, "git", "rev-parse", "HEAD").strip()

    def done(self, branch, gh, cwd=None):
        with unittest.mock.patch.object(worktree, "gh", gh):
            if cwd is None:
                return self.r.main("done", branch)
            out, err = io.StringIO(), io.StringIO()
            old = os.getcwd()
            os.chdir(cwd)
            try:
                with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                    code = worktree.main(["done", branch])
            finally:
                os.chdir(old)
            return code, out.getvalue(), err.getvalue()

    def assertKept(self, wt, branch="chore/x"):
        self.assertTrue(os.path.isdir(wt))
        self.assertNotEqual(run(self.r.top, "git", "branch", "--list", branch), "")

    def test_a_merged_clean_branch_is_removed_with_its_branch_and_a_pull_line(self):
        wt, tip = self.branch()
        code, out, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 0, err)
        self.assertFalse(os.path.exists(wt))
        self.assertEqual(run(self.r.top, "git", "branch", "--list", "chore/x"), "")
        self.assertNotIn(wt, run(self.r.top, "git", "worktree", "list"))
        self.assertIn("git -C %s pull --ff-only" % self.r.top, out)

    def test_the_newest_pr_decides(self):
        # a dropped claim's closed PR, then a merged one; and the other way round
        wt, tip = self.branch()
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(9, "CLOSED", tip), (3, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("#9 is closed", err)
        self.assertKept(wt)
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(3, "CLOSED", tip), (9, "MERGED", tip)]}))
        self.assertEqual(code, 0, err)

    def test_an_open_closed_or_missing_pr_is_refused(self):
        wt, tip = self.branch()
        for prs, want in (([(7, "OPEN", tip)], "#7 is open"), ([(7, "CLOSED", tip)], "#7 is closed"),
                          ([], "no pull request")):
            code, _, err = self.done("chore/x", gh_says({"chore/x": prs}))
            self.assertEqual(code, 1, prs)
            self.assertIn(want, err)
            self.assertKept(wt)

    def test_a_pr_from_a_fork_with_the_same_branch_name_does_not_count(self):
        wt, tip = self.branch()

        def fork(here, *args):
            return json.dumps([{"number": 7, "state": "MERGED", "headRefOid": tip, "isCrossRepository": True}])
        code, _, err = self.done("chore/x", fork)
        self.assertEqual(code, 1)
        self.assertIn("no pull request", err)
        self.assertKept(wt)

    def test_gh_failing_is_refused_and_named(self):
        wt, _ = self.branch()
        code, _, err = self.done("chore/x", gh_says(error="HTTP 401: Bad credentials"))
        self.assertEqual(code, 1)
        self.assertIn("HTTP 401: Bad credentials", err)
        self.assertKept(wt)

    def test_an_unpushed_commit_is_refused(self):
        wt, tip = self.branch()
        run(wt, "git", *C, "commit", "-q", "--allow-empty", "-m", "after the merge")
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("not in #7", err)
        self.assertKept(wt)

    def test_a_branch_only_behind_its_merged_pr_is_removed(self):
        # `gh pr update-branch` added a merge of main on GitHub.
        wt, tip = self.branch()
        gh = gh_says({"chore/x": [(7, "MERGED", "f" * 40)]}, compare="ahead")
        code, _, err = self.done("chore/x", gh)
        self.assertEqual(code, 0, err)
        self.assertFalse(os.path.exists(wt))
        self.assertIn("compare/%s...%s" % (tip, "f" * 40), " ".join(gh.calls[-1]))

    def test_a_tip_the_merged_pr_does_not_hold_is_refused(self):
        wt, _ = self.branch()
        for status in ("diverged", "behind", "", None):
            code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", "f" * 40)]}, compare=status))
            self.assertEqual(code, 1, status)
            self.assertIn("not in #7", err)
            self.assertKept(wt)

    def test_a_dirty_tree_is_refused(self):
        wt, tip = self.branch()
        with open(os.path.join(wt, "file with space"), "a") as f:
            f.write("more\n")
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("file with space", err)
        self.assertKept(wt)

    def test_an_untracked_file_is_refused(self):
        wt, tip = self.branch()
        with open(os.path.join(wt, "new.txt"), "w") as f:
            f.write("x\n")
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("new.txt", err)
        self.assertKept(wt)

    def test_a_dirty_submodule_is_refused(self):
        wt, tip = self.branch()
        with open(os.path.join(wt, "protocol", "draft.md"), "w") as f:
            f.write("x\n")
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn(os.path.join("protocol", "draft.md"), err)
        self.assertKept(wt)

    def test_a_submodule_commit_is_refused(self):
        wt, tip = self.branch()
        run(os.path.join(wt, "protocol"), "git", *C, "commit", "-q", "--allow-empty", "-m", "local spec edit")
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("protocol", err)
        self.assertKept(wt)

    def test_a_locked_worktree_is_refused(self):
        wt, tip = self.branch(unlock=False)
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("locked", err)
        self.assertKept(wt)

    def test_a_run_from_inside_the_target_is_refused(self):
        wt, tip = self.branch()
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}), cwd=wt)
        self.assertEqual(code, 1)
        self.assertIn("main checkout", err)
        self.assertKept(wt)
        sub = os.path.join(wt, "protocol")
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}), cwd=sub)
        self.assertEqual(code, 1)
        self.assertIn("main checkout", err)
        self.assertKept(wt)

    def test_a_run_from_the_main_checkouts_submodule_is_refused(self):
        wt, tip = self.branch()
        code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}),
                                 cwd=os.path.join(self.r.top, "protocol"))
        self.assertEqual(code, 1)
        self.assertIn("main checkout", err)
        self.assertKept(wt)

    def test_a_rename_in_the_work_tree_column_names_both_paths_whole(self):
        wt, _ = self.branch()
        real = worktree.git

        def git(cwd, *args, check=True):
            if "status" in args and cwd == wt:  # porcelain v1 may put R in the work-tree column (an intent-to-add file)
                return subprocess.CompletedProcess(args, 0, " R new name\0old name\0?? other\0", "")
            return real(cwd, *args, check=check)
        with unittest.mock.patch.object(worktree, "git", git):
            changed, _ = worktree.changes(wt)
        self.assertEqual(changed, ["new name", "other"])

    def test_the_script_inside_the_target_is_refused(self):
        wt, tip = self.branch()
        with unittest.mock.patch.object(worktree, "__file__", os.path.join(wt, ".claude", "scripts", "worktree.py")):
            code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertIn("own copy", err)
        self.assertKept(wt)

    def test_the_main_checkout_or_no_worktree_is_refused(self):
        code, _, err = self.done("main", gh_says({"main": [(1, "MERGED", "0" * 40)]}))
        self.assertEqual(code, 1)
        self.assertTrue(os.path.isdir(self.r.top))
        run(self.r.top, "git", "branch", "chore/bare")
        code, _, err = self.done("chore/bare", gh_says())
        self.assertEqual(code, 1)
        self.assertIn("no worktree", err)

    def test_ignored_files_are_listed_before_the_remove(self):
        wt, tip = self.branch()
        common = run(self.r.top, "git", "rev-parse", "--path-format=absolute", "--git-common-dir").strip()
        with open(os.path.join(common, "info", "exclude"), "a") as f:
            f.write("*.log\n")
        with open(os.path.join(wt, "build out.log"), "w") as f:
            f.write("x\n")
        code, out, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 0, err)
        self.assertIn("build out.log", out)
        self.assertFalse(os.path.exists(wt))

    def test_main_checkout_off_main_or_dirty_still_removes_without_a_pull_line(self):
        for setup, why in ((lambda: run(self.r.top, "git", "switch", "-q", "-c", "elsewhere"), "on elsewhere"),
                           (lambda: open(os.path.join(self.r.top, "scratch.txt"), "w").close(), "has changes")):
            with tempfile.TemporaryDirectory() as d:
                self.r = Repo(os.path.realpath(d))
                wt, tip = self.branch()
                setup()
                code, out, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
                self.assertEqual(code, 0, err)
                self.assertFalse(os.path.exists(wt))
                self.assertNotIn("pull --ff-only", out)
                self.assertIn(why, out)

    def test_a_failure_after_the_remove_names_what_is_left(self):
        wt, tip = self.branch()
        real = worktree.git

        def no_delete(cwd, *args, check=True):
            if args[:2] == ("branch", "-D"):
                if check:
                    raise worktree.Refused("git branch: refused")
                return subprocess.CompletedProcess(args, 1, "", "refused")
            return real(cwd, *args, check=check)
        with unittest.mock.patch.object(worktree, "git", no_delete):
            code, _, err = self.done("chore/x", gh_says({"chore/x": [(7, "MERGED", tip)]}))
        self.assertEqual(code, 1)
        self.assertFalse(os.path.exists(wt))
        self.assertIn("removed %s" % wt, err)
        self.assertIn("branch chore/x is left", err)


class Lock(unittest.TestCase):
    def test_add_locks_the_new_worktree_and_scratch_does_not(self):
        with tempfile.TemporaryDirectory() as d:
            r = Repo(os.path.realpath(d))
            wt = os.path.join(r.d, "wt")
            self.assertEqual(r.main("add", "chore/x", wt, env={"CLAUDE_CODE_SESSION_ID": "abc-123"})[0], 0)
            old = os.path.join(r.d, "old")
            self.assertEqual(r.main("scratch", old, "HEAD")[0], 0)
            listing = run(r.top, "git", "worktree", "list", "--porcelain")
            entries = {e.splitlines()[0][len("worktree "):]: e for e in listing.strip().split("\n\n")}
            self.assertIn("locked", entries[wt])
            self.assertIn("abc-123", entries[wt])
            self.assertNotIn("locked", entries[old])


class Claims(unittest.TestCase):
    """worktree.py claim, release and locks: a session that resumes a
    worktree holds its lock, judged against Claude Code's session records."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        d = os.path.realpath(self.tmp.name)
        self.r = Repo(os.path.join(d, "repo dir"))
        self.conf = os.path.join(d, "conf")
        self.wt = os.path.join(self.r.d, "wt a")
        self.record("me", os.getpid())
        self.assertEqual(self.main("add", "chore/x", self.wt, sid="maker")[0], 0)

    def tearDown(self):
        self.tmp.cleanup()

    def record(self, sid, pid, name="tools-x", text=None):
        """Claude Code's record of a session: sessions/<pid>.json."""
        os.makedirs(os.path.join(self.conf, "sessions"), exist_ok=True)
        with open(os.path.join(self.conf, "sessions", "%s.json" % sid), "w") as f:
            f.write(text if text is not None else json.dumps({"sessionId": sid, "pid": pid, "name": name}))

    def dead_pid(self):
        p = subprocess.Popen([sys.executable, "-c", ""])
        p.wait()
        return p.pid

    def main(self, *args, sid="me"):
        return self.r.main(*args, env={"CLAUDE_CODE_SESSION_ID": sid, "CLAUDE_CONFIG_DIR": self.conf})

    def reason(self):
        return next(e["locked"] for e in worktree.worktrees(self.r.top) if e["path"] == self.wt)

    def unlock(self):
        run(self.r.top, "git", "worktree", "unlock", self.wt)

    def test_claim_locks_an_unlocked_worktree_with_the_session(self):
        self.unlock()
        code, out, err = self.main("claim", self.wt)
        self.assertEqual(code, 0, err)
        self.assertIn(self.wt, out)
        self.assertIn("Claude Code session me since", self.reason())
        self.assertIn("(worktree.py claim)", self.reason())

    def test_claim_again_by_the_same_session_changes_nothing(self):
        self.record("maker", os.getpid())
        before = self.reason()
        self.assertEqual(self.main("claim", self.wt, sid="maker")[0], 0)
        self.assertEqual(self.reason(), before)

    def test_claim_and_release_refuse_a_running_sessions_lock_and_name_it(self):
        self.record("maker", os.getpid(), name="fix-tab\x1b[31m")
        before = self.reason()
        for cmd in ("claim", "release"):
            code, _, err = self.main(cmd, self.wt)
            self.assertEqual(code, 1, cmd)
            self.assertIn("session maker", err)
            self.assertIn("fix-tab", err)
            self.assertNotIn("\x1b", err)
            self.assertEqual(self.reason(), before)

    def test_claim_takes_over_the_lock_of_a_session_that_is_gone(self):
        # no record (after /clear the record has the new id), and a record whose process ended
        for setup in (lambda: None, lambda: self.record("maker", self.dead_pid())):
            setup()
            code, out, err = self.main("claim", self.wt)
            self.assertEqual(code, 0, err)
            self.assertIn("maker", out)
            self.assertIn("session me since", self.reason())
            self.unlock()
            run(self.r.top, "git", "worktree", "lock", "--reason", worktree.lock_reason("add", "maker"), self.wt)

    def test_a_holder_that_cannot_be_judged_is_not_taken_over(self):
        def no_records():
            os.remove(os.path.join(self.conf, "sessions", "me.json"))

        def unreadable():
            self.record("me", 0, text="[]")
            self.record("other", 0, text="not json")
        for setup in (no_records, unreadable):  # this session's own record is missing: the records say nothing
            setup()
            for cmd in ("claim", "release"):
                code, _, err = self.main(cmd, self.wt)
                self.assertEqual(code, 1)
                self.assertIn("git worktree unlock", err)
                self.assertIn("session maker", self.reason())

    def test_an_unreadable_record_of_a_running_process_leaves_the_holder_unknown(self):
        path = os.path.join(self.conf, "sessions", "%d.json")
        for pid, text, code in ((os.getpid(), "", 1), (os.getpid(), json.dumps({"id": "maker"}), 1), (self.dead_pid(), "", 0)):
            with open(path % pid, "w") as f:
                f.write(text)
            self.assertEqual(self.main("claim", self.wt)[0], code, text)
            os.remove(path % pid)

    def test_a_claim_waits_for_another_and_reads_the_lock_after_it(self):
        self.record("other", os.getpid())
        got = []
        with open(os.path.join(self.r.top, ".git", "worktree-claim.lock"), "w") as f:
            fcntl.flock(f, fcntl.LOCK_EX)
            t = threading.Thread(target=lambda: got.append(self.main("claim", self.wt)))
            t.start()
            t.join(1)
            waited = t.is_alive()
            self.unlock()
            run(self.r.top, "git", "worktree", "lock", "--reason", worktree.lock_reason("claim", "other"), self.wt)
        t.join(30)
        self.assertTrue(waited)
        self.assertEqual(got[0][0], 1)
        self.assertIn("session other", self.reason())

    def test_claim_says_when_this_session_has_no_record(self):
        self.unlock()
        self.assertNotIn("records don't show", self.main("claim", self.wt)[1])
        self.unlock()
        code, out, _ = self.main("claim", self.wt, sid="ghost")
        self.assertEqual(code, 0)
        self.assertIn("records don't show this session", out)

    def test_claim_refuses_a_worktree_whose_folder_is_gone(self):
        shutil.rmtree(self.wt)
        code, _, err = self.main("claim", self.wt)
        self.assertEqual(code, 1)
        self.assertIn("git worktree prune", err)
        self.assertIn("session maker", self.reason())
        self.assertEqual(self.main("release", self.wt)[0], 0)

    def test_paths_and_branches_are_printed_clean(self):
        bad = os.path.join(self.r.d, "wt\u202eb")
        run(self.r.top, "git", "worktree", "add", "-q", "-b", "x\u202ey", bad)
        out = "".join(self.main(*args)[1] for args in (("locks",), ("claim", bad), ("locks",), ("release", bad)))
        run(self.r.top, "git", "worktree", "lock", bad)
        out += self.main("claim", bad)[2]
        self.assertIn("x?y", out)
        self.assertIn("wt?b", out)
        self.assertNotIn("\u202e", out)

    def test_a_lock_made_by_hand_is_not_taken_over(self):
        for args in ((), ("--reason", "on a USB disk")):
            self.unlock()
            run(self.r.top, "git", "worktree", "lock", *args, self.wt)
            for cmd in ("claim", "release"):
                self.assertEqual(self.main(cmd, self.wt)[0], 1)
            self.assertNotIn("session me", self.reason())

    def test_claim_needs_a_session_id_and_a_linked_worktree(self):
        self.unlock()
        self.assertEqual(self.main("claim", self.wt, sid="")[0], 1)
        self.assertIsNone(self.reason())
        for d in (self.r.top, self.r.d, os.path.join(self.r.d, "none")):
            code, _, err = self.main("claim", d)
            self.assertEqual(code, 1, d)
            self.assertIn(d, err)

    def test_release_unlocks_its_own_a_gone_sessions_and_no_lock(self):
        self.assertEqual(self.main("release", self.wt)[0], 0)  # maker is gone
        self.assertIsNone(self.reason())
        self.assertEqual(self.main("release", self.wt)[0], 0)  # not locked
        self.assertEqual(self.main("claim", self.wt)[0], 0)
        self.assertEqual(self.main("release", self.wt)[0], 0)  # its own
        self.assertIsNone(self.reason())

    def test_locks_says_who_holds_each_worktree(self):
        def line():
            code, out, err = self.main("locks")
            self.assertEqual(code, 0, err)
            self.assertNotIn(self.r.top + " ", out)
            return next(ln for ln in out.splitlines() if ln.startswith(self.wt + " (chore/x): "))
        self.assertIn("gone", line())
        self.record("maker", os.getpid(), name="slice-m1")
        self.assertIn("held by a running session", line())
        self.assertIn("slice-m1", line())
        self.record("maker", self.dead_pid())
        self.main("claim", self.wt)
        self.assertIn("held by this session", line())
        self.unlock()
        self.assertIn("not locked", line())
        run(self.r.top, "git", "worktree", "lock", self.wt)
        self.assertIn("not known", line())

    def test_done_refuses_a_gone_sessions_lock_since_it_never_asks(self):
        tip = run(self.wt, "git", "rev-parse", "HEAD").strip()
        with unittest.mock.patch.object(worktree, "gh", gh_says({"chore/x": [(7, "MERGED", tip)]})):
            code, _, err = self.main("done", "chore/x")
        self.assertEqual(code, 1)
        self.assertIn("git worktree unlock '%s'" % self.wt, err)
        self.assertIn("session maker", self.reason())

    @unittest.mock.patch.object(worktree, "gh", gh_says())
    def test_prune_and_survey_name_a_lock_whose_session_is_gone(self):
        code, out, err = self.main("prune", "--list")
        self.assertEqual(code, 0, err)
        self.assertIn("gone", out)
        self.assertIn("git worktree unlock '%s'" % self.wt, out)
        with unittest.mock.patch.dict(os.environ, {"CLAUDE_CONFIG_DIR": self.conf, "CLAUDE_CODE_SESSION_ID": "me"}):
            self.assertEqual([w["lock"] for w in worktree.survey(self.r.top)], ["gone"])
            self.record("maker", os.getpid())
            self.assertEqual([w["lock"] for w in worktree.survey(self.r.top)], ["live"])
        self.assertNotIn("gone", self.main("prune", "--list")[1].replace("once it is gone", ""))

    @unittest.mock.patch.object(worktree, "gh", gh_says())
    def test_prune_says_how_to_clear_a_folder_that_is_gone(self):
        unlock = "git worktree unlock '%s'" % self.wt
        shutil.rmtree(self.wt)
        self.assertIn("folder is gone; to clear the entry: %s and then git worktree prune" % unlock,
                      self.main("prune", "--list")[1])
        self.unlock()
        self.assertIn("folder is gone; to clear the entry: git worktree prune", self.main("prune", "--list")[1])

    def test_prune_says_how_to_clear_a_lock_it_cannot_judge(self):
        unlock = "git worktree unlock '%s'" % self.wt
        shutil.rmtree(os.path.join(self.conf, "sessions"))
        out = self.main("prune", "--list", sid="")[1]  # a plain terminal, no session running
        self.assertIn("takes a running Claude Code session to tell", out)
        self.assertIn(unlock, out)
        self.unlock()
        run(self.r.top, "git", "worktree", "lock", "--reason", "on a USB disk", self.wt)
        out = self.main("prune", "--list")[1]
        self.assertNotIn("running Claude Code session", out)
        self.assertIn(unlock, out)


class Prune(unittest.TestCase):
    """worktree.py prune: offers the worktrees done would remove, one by one."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.r = Repo(os.path.realpath(self.tmp.name))
        mk = Done.branch.__get__(self)
        self.assertEqual = unittest.TestCase.assertEqual.__get__(self)
        self.merged, self.mtip = mk("chore/merged")
        self.open, self.otip = mk("chore/open")
        self.locked, self.ltip = mk("chore/locked", unlock=False)
        self.scratch = os.path.join(self.r.d, "scratch")
        self.assertEqual(self.r.main("scratch", self.scratch, "HEAD")[0], 0)
        self.gh = gh_says({"chore/merged": [(1, "MERGED", self.mtip)], "chore/open": [(2, "OPEN", self.otip)],
                           "chore/locked": [(3, "MERGED", self.ltip)]})

    def tearDown(self):
        self.tmp.cleanup()

    def prune(self, answers, *args):
        asked = []

        def ask(q):
            asked.append(q)
            if isinstance(answers, str):  # the one worktree to say yes to
                return "y" if answers in q else "n"
            return answers.pop(0) if answers else None
        with unittest.mock.patch.object(worktree, "gh", self.gh), unittest.mock.patch.object(worktree, "ask", ask):
            code, out, err = self.r.main("prune", *args)
        return code, out, err, asked

    def test_only_merged_clean_unlocked_branches_are_offered_and_each_is_confirmed(self):
        code, out, err, asked = self.prune(["y"])
        self.assertEqual(code, 0, err)
        self.assertEqual(len(asked), 1)
        self.assertIn(self.merged, asked[0])
        self.assertFalse(os.path.exists(self.merged))
        self.assertEqual(run(self.r.top, "git", "branch", "--list", "chore/merged"), "")
        for wt in (self.open, self.locked, self.scratch):
            self.assertTrue(os.path.isdir(wt))
        self.assertIn("kept %s" % self.open, out)
        self.assertIn("#2 is open", out)
        self.assertIn("kept %s" % self.locked, out)
        self.assertIn("locked", out)
        self.assertNotIn(self.scratch, out + "".join(asked))
        self.assertNotIn("kept %s:" % self.r.top, out)

    def test_no_or_no_terminal_removes_nothing(self):
        for answers in (["n"], []):
            code, out, err, asked = self.prune(list(answers))
            self.assertEqual(code, 0, err)
            self.assertEqual(len(asked), 1)
            self.assertTrue(os.path.isdir(self.merged))

    def test_list_only_asks_nothing_and_removes_nothing(self):
        code, out, err, asked = self.prune([], "--list")
        self.assertEqual(code, 0, err)
        self.assertEqual(asked, [])
        self.assertIn("would offer %s" % self.merged, out)
        self.assertTrue(os.path.isdir(self.merged))

    def test_the_question_names_the_ignored_files_it_deletes(self):
        common = run(self.r.top, "git", "rev-parse", "--path-format=absolute", "--git-common-dir").strip()
        with open(os.path.join(common, "info", "exclude"), "a") as f:
            f.write("*.log\n")
        with open(os.path.join(self.merged, "build out.log"), "w") as f:
            f.write("x\n")
        code, out, err, asked = self.prune(["n"])
        self.assertEqual(code, 0, err)
        self.assertIn("build out.log", asked[0])
        self.assertTrue(os.path.isdir(self.merged))

    def test_a_change_made_while_asking_is_checked_again_and_kept(self):
        def ask(q):
            with open(os.path.join(self.merged, "new work"), "w") as f:
                f.write("x\n")
            return "y"
        with unittest.mock.patch.object(worktree, "gh", self.gh), unittest.mock.patch.object(worktree, "ask", ask):
            code, out, err = self.r.main("prune")
        self.assertTrue(os.path.isdir(self.merged))
        self.assertIn("new work", out + err)
        self.assertNotEqual(run(self.r.top, "git", "branch", "--list", "chore/merged"), "")

    def test_an_ignored_file_made_while_asking_is_not_deleted_unnamed(self):
        common = run(self.r.top, "git", "rev-parse", "--path-format=absolute", "--git-common-dir").strip()
        with open(os.path.join(common, "info", "exclude"), "a") as f:
            f.write("*.log\n")

        def ask(q):
            with open(os.path.join(self.merged, "late.log"), "w") as f:
                f.write("x\n")
            return "y"
        with unittest.mock.patch.object(worktree, "gh", self.gh), unittest.mock.patch.object(worktree, "ask", ask):
            code, out, err = self.r.main("prune")
        self.assertTrue(os.path.exists(os.path.join(self.merged, "late.log")))
        self.assertIn("late.log", out + err)

    def test_status_takes_no_optional_locks_and_a_locked_worktree_is_not_probed(self):
        calls = []
        real = worktree.git

        def git(cwd, *args, check=True):
            calls.append(args)
            return real(cwd, *args, check=check)
        with unittest.mock.patch.object(worktree, "gh", self.gh), unittest.mock.patch.object(worktree, "git", git):
            got = {w["path"]: w for w in worktree.survey(self.r.top)}
            worktree.pull_line(self.r.top)
        status = [a for a in calls if "status" in a]
        self.assertTrue(status)
        for a in status:
            self.assertEqual(a[0], "--no-optional-locks", a)
        self.assertFalse([a for a in self.gh.calls if "--head=chore/locked" in a])
        self.assertEqual(len(got[self.locked]["reasons"]), 1)
        self.assertIn("locked", got[self.locked]["reasons"][0])

    def test_survey_gives_each_branch_worktree_with_its_reasons(self):
        with unittest.mock.patch.object(worktree, "gh", self.gh):
            got = {w["path"]: w for w in worktree.survey(self.r.top)}
        self.assertEqual(set(got), {self.merged, self.open, self.locked})
        self.assertEqual(got[self.merged]["reasons"], [])
        self.assertEqual(got[self.merged]["pr"], 1)
        self.assertTrue(got[self.open]["reasons"])
        self.assertTrue(got[self.locked]["reasons"])

    @contextlib.contextmanager
    def sessions(self, lock="maker", running=("me",)):
        """chore/locked locked by session `lock` (a reason of its own when it
        has a space), this session "me", and `running` in Claude Code's
        records; yields a function that adds a running one."""
        run(self.r.top, "git", "worktree", "unlock", self.locked)
        run(self.r.top, "git", "worktree", "lock", "--reason",
            lock if " " in lock else worktree.lock_reason("add", lock), self.locked)
        conf = os.path.join(self.r.d, "conf")
        os.makedirs(os.path.join(conf, "sessions"), exist_ok=True)

        def start(sid):
            with open(os.path.join(conf, "sessions", sid + ".json"), "w") as f:
                json.dump({"sessionId": sid, "pid": os.getpid(), "name": "tools-x"}, f)
        for sid in running:
            start(sid)
        with unittest.mock.patch.dict(os.environ, {"CLAUDE_CONFIG_DIR": conf, "CLAUDE_CODE_SESSION_ID": "me"}):
            yield start

    def lock_of(self, wt):
        return next(e["locked"] for e in worktree.worktrees(self.r.top) if e["path"] == wt)

    def test_a_merged_worktree_locked_by_a_gone_session_is_offered_and_removed(self):
        with self.sessions():
            _, out, _, asked = self.prune([], "--list")
            self.assertEqual(asked, [])
            self.assertIn("would offer %s" % self.locked, out)
            self.assertIn("session maker, which is gone", out)
            code, out, err, asked = self.prune("nothing")
            self.assertEqual(code, 0, err)
            self.assertIn("session maker", self.lock_of(self.locked))
            code, out, err, asked = self.prune(self.locked)
        self.assertEqual(code, 0, err)
        question = next(q for q in asked if self.locked in q)
        self.assertIn("#3 merged", question)
        self.assertIn("session maker, which is gone", question)
        self.assertNotIn("gone", next(q for q in asked if self.merged in q))
        self.assertFalse(os.path.exists(self.locked))
        self.assertEqual(run(self.r.top, "git", "branch", "--list", "chore/locked"), "")
        self.assertTrue(os.path.isdir(self.merged))

    def test_a_gone_sessions_worktree_gets_the_same_checks(self):
        def change():
            with open(os.path.join(self.locked, "left over"), "w") as f:
                f.write("x\n")
        opened = gh_says({"chore/locked": [(3, "OPEN", self.ltip)]})
        for setup, gh, why in ((lambda: None, opened, "#3 is open"), (change, self.gh, "left over")):
            setup()
            with self.sessions(), unittest.mock.patch.object(self, "gh", gh):
                _, out, _, asked = self.prune(self.locked)
            self.assertFalse([q for q in asked if self.locked in q])
            line = next(ln for ln in out.splitlines() if ln.startswith("kept %s " % self.locked))
            self.assertIn(why, line)
            self.assertIn("session maker, which is gone", line)
            self.assertIn("git worktree unlock", line)
            self.assertTrue(os.path.isdir(self.locked))

    def test_any_other_lock_is_neither_offered_nor_probed(self):
        for lock, running in (("me", ("me",)), ("other", ("me", "other")), ("on a USB disk", ("me",))):
            with self.sessions(lock, running):
                _, out, _, asked = self.prune(self.locked)
            self.assertFalse([q for q in asked if self.locked in q], lock)
            self.assertIn("kept %s" % self.locked, out)
        shutil.rmtree(os.path.join(self.r.d, "conf"))
        with self.sessions("maker", ()):  # no records: whether it still runs is not known
            self.assertFalse([q for q in self.prune(self.locked)[3] if self.locked in q])
        self.assertFalse([a for a in self.gh.calls if "--head=chore/locked" in a])

    def test_a_lock_that_changed_while_asking_keeps_the_worktree(self):
        def claimed(start):
            start("other")
            run(self.r.top, "git", "worktree", "unlock", self.locked)
            run(self.r.top, "git", "worktree", "lock", "--reason", worktree.lock_reason("claim", "other"), self.locked)

        def claimed_and_gone(start):
            run(self.r.top, "git", "worktree", "unlock", self.locked)
            run(self.r.top, "git", "worktree", "lock", "--reason", worktree.lock_reason("claim", "late"), self.locked)
        for change in (claimed, lambda start: start("maker"), claimed_and_gone):  # the second: resumed
            shutil.rmtree(os.path.join(self.r.d, "conf"), ignore_errors=True)
            asked = []
            with self.sessions() as start:
                def ask(q):
                    if self.locked not in q:
                        return "n"
                    asked.append(q)
                    change(start)
                    return "y"
                with unittest.mock.patch.object(worktree, "gh", self.gh), unittest.mock.patch.object(worktree, "ask", ask):
                    code, out, err = self.r.main("prune")
            self.assertEqual(code, 0, err)
            self.assertEqual(len(asked), 1)
            self.assertIn("kept %s" % self.locked, out)
            self.assertTrue(os.path.isdir(self.locked))

    def test_what_happens_while_github_answers_after_a_yes_keeps_the_worktree(self):
        common = run(self.r.top, "git", "rev-parse", "--path-format=absolute", "--git-common-dir").strip()
        with open(os.path.join(common, "info", "exclude"), "a") as f:
            f.write("*.log\n")

        def write(name):
            with open(os.path.join(self.locked, name), "w") as f:
                f.write("x\n")

        def commit():
            run(self.locked, "git", *C, "commit", "-q", "--allow-empty", "-m", "late")
        for change, why in ((lambda start: start("maker"), "held by a running session"),
                            (lambda start: write("late.log"), "late.log"),
                            (lambda start: write("new work"), "new work"),
                            (lambda start: commit(), "its commit changed")):
            shutil.rmtree(os.path.join(self.r.d, "conf"), ignore_errors=True)
            for name in ("late.log", "new work"):  # of the case before
                with contextlib.suppress(FileNotFoundError):
                    os.remove(os.path.join(self.locked, name))
            said_yes, gh = [], self.gh
            with self.sessions() as start:
                def ask(q):
                    if self.locked in q:
                        said_yes.append(q)
                        return "y"
                    return "n"

                def slow(here, *args):
                    if said_yes:
                        change(start)
                    return gh(here, *args)
                with unittest.mock.patch.object(worktree, "gh", slow), unittest.mock.patch.object(worktree, "ask", ask):
                    code, out, err = self.r.main("prune")
            self.assertEqual(code, 0, err)
            self.assertEqual(len(said_yes), 1)
            line = next(ln for ln in out.splitlines() if ln.startswith("kept %s " % self.locked))
            self.assertIn(why, line)
            self.assertTrue(os.path.isdir(self.locked))

    def test_names_are_printed_clean(self):
        common = run(self.r.top, "git", "rev-parse", "--path-format=absolute", "--git-common-dir").strip()
        with open(os.path.join(common, "info", "exclude"), "a") as f:
            f.write("*.log\n")
        with open(os.path.join(self.merged, "a\x1b[2K\rb.log"), "w") as f:
            f.write("x\n")
        bad = os.path.join(self.r.d, "wt\u202eb")
        run(self.r.top, "git", "worktree", "add", "-q", "-b", "x\u202ey", bad)
        said = []
        for answer in ("n", "y"):
            _, out, err, asked = self.prune([answer])
            said += [out, err] + asked
        said = "".join(said)
        self.assertFalse(os.path.exists(self.merged))
        for want in ("a?[2K?b.log", "wt?b", "x?y"):
            self.assertIn(want, said)
        for raw in ("\x1b", "\r", "\u202e"):
            self.assertNotIn(raw, said)

    def test_no_claim_comes_between_the_last_look_and_the_remove(self):
        free = []
        check, differs, remove = worktree.check, worktree.differs, worktree.remove

        def try_claim_lock():
            with open(os.path.join(self.r.top, ".git", "worktree-claim.lock"), "w") as f:
                try:
                    fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    return True
                except BlockingIOError:
                    return False

        def spy(real):
            def fn(*a, **kw):
                free.append((real.__name__, try_claim_lock()))
                return real(*a, **kw)
            return fn
        with self.sessions(), unittest.mock.patch.object(worktree, "check", spy(check)), \
                unittest.mock.patch.object(worktree, "differs", spy(differs)), \
                unittest.mock.patch.object(worktree, "remove", spy(remove)):
            self.prune(self.locked)
        # GitHub's answer, in check, holds no other session's claim up
        self.assertEqual(free[-3:], [("check", True), ("differs", False), ("remove", False)])
        self.assertFalse(os.path.exists(self.locked))

    def test_prune_from_a_linked_worktree_is_refused(self):
        with unittest.mock.patch.object(worktree, "gh", self.gh):
            out, err = io.StringIO(), io.StringIO()
            old = os.getcwd()
            os.chdir(self.open)
            try:
                with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                    code = worktree.main(["prune"])
            finally:
                os.chdir(old)
        self.assertEqual(code, 1)
        self.assertIn("main checkout", err.getvalue())
        self.assertTrue(os.path.isdir(self.merged))


class Gh(unittest.TestCase):
    def test_gh_runs_without_gh_token(self):
        seen = {}

        def fake_run(argv, **kw):
            seen.update(kw.get("env") or {})
            return subprocess.CompletedProcess(argv, 0, "[]", "")
        with unittest.mock.patch.dict(os.environ, {"GH_TOKEN": "t"}), \
                unittest.mock.patch.object(worktree.subprocess, "run", fake_run):
            worktree.gh(".", "pr", "list")
        self.assertNotIn("GH_TOKEN", seen)
        self.assertIn("PATH", seen)


class TestUsage(unittest.TestCase):
    def test_usage_errors_exit_2(self):
        for args in ([], ["add", "x"], ["scratch"], ["remove", "a", "b"], ["add", "a", "b", "c"],
                     ["done"], ["done", "a", "b"], ["done", "-x"], ["prune", "x"],
                     ["claim"], ["claim", "a", "b"], ["release"], ["release", "-x"], ["locks", "x"]):
            err = io.StringIO()
            with contextlib.redirect_stderr(err):
                self.assertEqual(worktree.main(args), 2, args)
            self.assertIn("usage", err.getvalue().lower(), args)


if __name__ == "__main__":
    unittest.main()

"""Tests of worktree.py: a branch worktree from origin/main and a scratch
checkout, each with its submodule from the repository's own copy."""

import contextlib
import io
import os
import subprocess
import sys
import tempfile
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


class TestUsage(unittest.TestCase):
    def test_usage_errors_exit_2(self):
        for args in ([], ["add", "x"], ["scratch"], ["remove", "a", "b"], ["add", "a", "b", "c"]):
            err = io.StringIO()
            with contextlib.redirect_stderr(err):
                self.assertEqual(worktree.main(args), 2, args)
            self.assertIn("usage", err.getvalue().lower(), args)


if __name__ == "__main__":
    unittest.main()

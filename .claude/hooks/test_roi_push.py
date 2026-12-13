"""Tests for .github/scripts/roi-push.sh.

Run by `make check` (make hooktest). Each case builds a scratch bare
repository as the remote, with a gh-pages branch, and a clone of it to
run the real script in, then reads what reached the remote's gh-pages.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
SCRIPT = os.path.join(REPO, ".github", "scripts", "roi-push.sh")


def day(date, **numbers):
    d = {"date": date, "prs": {"product": 1, "tooling": 2, "docs": 0}, "tooling_fix_prs": 0}
    d.update(numbers)
    return json.dumps(d)


@unittest.skipUnless(shutil.which("jq"), "roi-push.sh needs jq")
class RoiPush(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp)
        # A git hook or rebase --exec exports GIT_DIR and friends; without
        # clearing them the scratch repositories' commands would hit the
        # real one.
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        config = os.path.join(self.tmp, "gitconfig")
        with open(config, "w") as f:
            f.write("[user]\n\tname = t\n\temail = t@example.com\n[commit]\n\tgpgsign = false\n"
                    "[init]\n\tdefaultBranch = main\n")
        self.env["GIT_CONFIG_GLOBAL"] = config
        self.env["GIT_CONFIG_NOSYSTEM"] = "1"
        self.remote = os.path.join(self.tmp, "remote.git")
        self.git(self.tmp, "init", "-q", "--bare", self.remote)
        seed = os.path.join(self.tmp, "seed")
        self.git(self.tmp, "init", "-q", seed)
        self.write(seed, {"index.html": "site\n", "data/health/2026-12-01.json": "{}\n"})
        self.git(seed, "add", "-A")
        self.git(seed, "commit", "-q", "-m", "site")
        self.git(seed, "push", "-q", self.remote, "HEAD:refs/heads/gh-pages")
        self.git(seed, "push", "-q", self.remote, "HEAD:refs/heads/main")
        self.checkout = os.path.join(self.tmp, "checkout")
        self.git(self.tmp, "clone", "-q", self.remote, self.checkout)
        self.src = os.path.join(self.tmp, "out")
        os.mkdir(self.src)

    def git(self, cwd, *args):
        return subprocess.run(["git", *args], cwd=cwd, env=self.env, check=True,
                              capture_output=True, text=True).stdout

    def write(self, root, files):
        for path, body in files.items():
            full = os.path.join(root, path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w") as f:
                f.write(body)

    def push(self, *args):
        return subprocess.run(["bash", SCRIPT, *(args or (self.src,))], cwd=self.checkout,
                              env=self.env, capture_output=True, text=True)

    def remote_files(self):
        out = self.git(self.remote, "ls-tree", "-r", "--name-only", "gh-pages")
        return sorted(out.split())

    def remote_log(self):
        return self.git(self.remote, "log", "--format=%s", "gh-pages").splitlines()

    def test_pushes_the_days(self):
        self.write(self.src, {"2026-12-02.json": day("2026-12-02"), "2026-12-01.json": day("2026-12-01")})
        r = self.push()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.remote_files(), ["data/health/2026-12-01.json", "data/roi/2026-12-01.json",
                                               "data/roi/2026-12-02.json", "index.html"])
        self.assertEqual(self.remote_log()[0], "roi data 2026-12-01..2026-12-02")
        got = self.git(self.remote, "show", "gh-pages:data/roi/2026-12-02.json")
        self.assertEqual(json.loads(got), json.loads(day("2026-12-02")))
        # The checkout is left as it was: no worktree, no change.
        self.assertEqual(self.git(self.checkout, "status", "--porcelain"), "")
        self.assertEqual(len(self.git(self.checkout, "worktree", "list").splitlines()), 1)

    def test_again_is_nothing_to_push(self):
        self.write(self.src, {"2026-12-01.json": day("2026-12-01")})
        self.assertEqual(self.push().returncode, 0)
        r = self.push()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("nothing to push", r.stdout)
        self.assertEqual(len(self.remote_log()), 2)

    def test_a_day_is_replaced_and_others_stay(self):
        self.write(self.src, {"2026-12-01.json": day("2026-12-01"), "2026-12-02.json": day("2026-12-02")})
        self.assertEqual(self.push().returncode, 0)
        shutil.rmtree(self.src)
        os.mkdir(self.src)
        self.write(self.src, {"2026-12-02.json": day("2026-12-02", tooling_fix_prs=3)})
        r = self.push()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("data/roi/2026-12-01.json", self.remote_files())
        got = json.loads(self.git(self.remote, "show", "gh-pages:data/roi/2026-12-02.json"))
        self.assertEqual(got["tooling_fix_prs"], 3)
        self.assertEqual(self.remote_log()[0], "roi data 2026-12-02..2026-12-02")

    def refused(self, files=None, setup=None):
        if files:
            self.write(self.src, files)
        if setup:
            setup()
        r = self.push()
        self.assertEqual(r.returncode, 1, r.stdout + r.stderr)
        self.assertEqual(self.remote_log(), ["site"])
        return r.stderr

    def test_refuses_a_bad_name(self):
        for name in ["2026-12-1.json", "x2026-12-01.json", "2026-12-01.json.bak", ".2026-12-01.json", "notes.txt"]:
            with self.subTest(name=name):
                shutil.rmtree(self.src)
                os.mkdir(self.src)
                err = self.refused({"2026-12-01.json": day("2026-12-01"), name: day("2026-12-01")})
                self.assertIn("not a regular file named", err)

    def test_refuses_a_symlink(self):
        target = os.path.join(self.tmp, "secret.json")
        self.write(self.tmp, {"secret.json": day("2026-12-01")})
        err = self.refused(setup=lambda: os.symlink(target, os.path.join(self.src, "2026-12-01.json")))
        self.assertIn("not a regular file", err)

    def test_refuses_a_directory(self):
        err = self.refused(setup=lambda: os.mkdir(os.path.join(self.src, "2026-12-01.json")))
        self.assertIn("not a regular file", err)
        shutil.rmtree(os.path.join(self.src, "2026-12-01.json"))
        err = self.refused({"sub/2026-12-01.json": day("2026-12-01")})
        self.assertIn("not a regular file", err)

    def test_refuses_text(self):
        for name, body in {
            "a title": day("2026-12-01", title="feat(ui): x"),
            "a nested branch": day("2026-12-01", prs={"product": "m2/sidebar"}),
            "in a list": day("2026-12-01", list=[1, "x"]),
            "another day": day("2026-12-02"),
            "no date": json.dumps({"prs": {}}),
            "an array": json.dumps(["2026-12-01"]),
            "not json": "{",
            "a text key": day("2026-12-01", **{"feat(ui): secret title": 1}),
            "a nested text key": day("2026-12-01", prs={"m2/sidebar": 1}),
            "a duplicate date": '{"date": "a prompt", "date": "2026-12-01"}',
            "two values": '"a prompt" ' + day("2026-12-01"),
        }.items():
            with self.subTest(name):
                self.write(self.src, {"2026-12-01.json": body})
                err = self.refused()
                self.assertIn("holds text", err)

    def test_the_tools_own_days_pass(self):
        # The key list in roi-push.sh must hold every key tools/roi writes.
        if not shutil.which("go"):
            self.skipTest("needs go")
        data = os.path.join(REPO, "tools", "roi", "testdata")
        subprocess.run(["go", "run", "./tools/roi", "-projects", os.path.join(data, "projects"),
                        "-match", "apron-tui", "-runs", os.path.join(data, "runs"),
                        "-prs", os.path.join(data, "prs.json"),
                        "-kinds", os.path.join(data, "kinds.json"), "-since", "2026-12-09",
                        "-until", "2026-12-12", "-zone", "America/Los_Angeles", "-out", self.src],
                       cwd=REPO, check=True, capture_output=True, text=True)
        r = self.push()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("data/roi/2026-12-10.json", self.remote_files())

    def test_publishes_what_it_checked(self):
        # jq's own output goes up, not the file's bytes: the file's own
        # spacing doesn't reach the site.
        self.write(self.src, {"2026-12-01.json": '{"tooling_fix_prs":0,  "date":"2026-12-01"}'})
        r = self.push()
        self.assertEqual(r.returncode, 0, r.stderr)
        body = self.git(self.remote, "show", "gh-pages:data/roi/2026-12-01.json")
        self.assertEqual(body, '{\n  "tooling_fix_prs": 0,\n  "date": "2026-12-01"\n}\n')

    def test_refuses_nothing(self):
        err = self.refused()
        self.assertIn("nothing in", err)

    def test_no_branch(self):
        self.git(self.remote, "update-ref", "-d", "refs/heads/gh-pages")
        self.write(self.src, {"2026-12-01.json": day("2026-12-01")})
        r = self.push()
        self.assertEqual(r.returncode, 1)
        self.assertIn("no gh-pages branch", r.stderr)

    def test_usage(self):
        r = subprocess.run(["bash", SCRIPT], cwd=self.checkout, env=self.env, capture_output=True, text=True)
        self.assertEqual(r.returncode, 2)
        r = self.push(os.path.join(self.tmp, "none"))
        self.assertEqual(r.returncode, 1)
        self.assertIn("not a directory", r.stderr)


if __name__ == "__main__":
    unittest.main()

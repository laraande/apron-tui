"""Tests for .github/scripts/roi-files.sh.

Run by `make check` (make hooktest). Each case runs the real script with
a fake gh first on PATH, which records its arguments and answers from a
table, then reads the files written.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
SCRIPT = os.path.join(REPO, ".github", "scripts", "roi-files.sh")

# The fake gh: logs its arguments and GH_TOKEN, then prints
# answers/<number> for `gh api ... pulls/<number>/files...`, or fails (half
# a page first, as a dropped connection would) when there is none.
FAKE_GH = r"""#!/usr/bin/env bash
echo "${GH_TOKEN-unset} $*" >> "$FAKE_LOG"
n=${3#*pulls/}; n=${n%%/*}
if [ -f "$FAKE_ANSWERS/$n" ]; then cat "$FAKE_ANSWERS/$n"; exit 0; fi
printf '[{"filename":'; echo "gh: HTTP 422: diff too large" >&2; exit 1
"""


def pr(number, changed, listed):
    return {"number": number, "changedFiles": changed,
            "files": [{"path": "f%d" % i, "additions": 1, "deletions": 0} for i in range(listed)]}


class RoiFiles(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp)
        bin_dir = os.path.join(self.tmp, "bin")
        self.answers = os.path.join(self.tmp, "answers")
        os.mkdir(bin_dir)
        os.mkdir(self.answers)
        with open(os.path.join(bin_dir, "gh"), "w") as f:
            f.write(FAKE_GH)
        os.chmod(os.path.join(bin_dir, "gh"), 0o755)
        self.log = os.path.join(self.tmp, "log")
        self.env = dict(os.environ, PATH=bin_dir + os.pathsep + os.environ["PATH"],
                        FAKE_LOG=self.log, FAKE_ANSWERS=self.answers, GH_TOKEN="secret")
        self.out = os.path.join(self.tmp, "files")

    def run_script(self, prs):
        path = os.path.join(self.tmp, "prs.json")
        with open(path, "w") as f:
            json.dump(prs, f)
        return subprocess.run(["bash", SCRIPT, path, self.out], env=self.env,
                              capture_output=True, text=True, timeout=60)

    def answer(self, number, body):
        with open(os.path.join(self.answers, str(number)), "w") as f:
            f.write(body)

    def calls(self):
        if not os.path.exists(self.log):
            return []
        with open(self.log) as f:
            return f.read().splitlines()

    def test_fetches_only_cut_lists(self):
        self.answer(7, '[{"filename":"a"}]\n[{"filename":"b"}]\n')
        r = self.run_script([pr(7, 150, 100), pr(8, 3, 3), {"number": 9, "files": []}])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(sorted(os.listdir(self.out)), ["7.json"])
        with open(os.path.join(self.out, "7.json")) as f:
            self.assertEqual(f.read(), '[{"filename":"a"}]\n[{"filename":"b"}]\n')
        # Without GH_TOKEN, 100 a page.
        self.assertEqual(self.calls(), ["unset api --paginate repos/{owner}/{repo}/pulls/7/files?per_page=100"])
        self.assertEqual(r.stderr, "")

    def test_failed_fetch_leaves_no_file_and_goes_on(self):
        # #7 fails (GitHub can't list a diff that big); #8 is still
        # fetched, and #7 counts on gh's 100 in tools/roi.
        self.answer(8, '[{"filename":"a"}]\n')
        r = self.run_script([pr(7, 2500, 100), pr(8, 150, 100)])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(sorted(os.listdir(self.out)), ["8.json"])
        self.assertIn("pull request #7", r.stderr)
        self.assertEqual(len(self.calls()), 2)

    def test_nothing_cut_makes_an_empty_dir(self):
        r = self.run_script([pr(8, 3, 3)])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(os.listdir(self.out), [])
        self.assertEqual(self.calls(), [])

    def test_refuses_bad_input(self):
        for prs in ([{"number": "7; rm -rf /", "changedFiles": 2, "files": []}], {"not": "a list"}):
            r = self.run_script(prs)
            self.assertNotEqual(r.returncode, 0, prs)
            self.assertEqual(self.calls(), [])


if __name__ == "__main__":
    unittest.main()

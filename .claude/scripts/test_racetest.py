"""Tests for racetest.py. Run by `make hooktest`."""

import glob
import json
import os
import re
import signal
import subprocess
import sys
import tempfile
import time
import unittest
import unittest.mock

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import racetest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))

# A go that writes down each call, one file each, and answers as the
# environment says: LIST_FAILS, FAIL (a word of the arguments of the call that
# fails), HANG (every go test waits, once its call is written down).
FAKE_GO = """#!%s
import json, os, sys, time
args = sys.argv[1:]
if args[0] == "list":
    if os.environ.get("LIST_FAILS"):
        sys.exit("go: no such module")
    print("\\n".join(os.environ["PACKAGES"].split()))
    sys.exit()
calls = os.environ["CALLS"]
name = os.path.join(calls, str(os.getpid()))
with open(name + ".tmp", "w") as f:
    json.dump({"args": args, "tz": os.environ.get("TZ"), "pid": os.getpid()}, f)
os.rename(name + ".tmp", name + ".json")
if os.environ.get("HANG"):
    time.sleep(60)
if os.environ.get("FAIL") and os.environ["FAIL"] in args:
    print("--- FAIL: TestBroken (0.00s)")
    sys.exit(1)
print("ok  \\tran " + args[-1])
""" % sys.executable


def ui_tests():
    """The names of internal/ui's tests, fuzz tests and examples."""
    names = []
    for path in glob.glob(os.path.join(REPO, "internal", "ui", "*_test.go")):
        with open(path, encoding="utf-8") as f:
            names += re.findall(r"(?m)^func ((?:Test|Fuzz|Example)\w*)\(", f.read())
    return [n for n in names if n != "TestMain"]


class PartsTest(unittest.TestCase):
    def test_each_ui_test_is_in_one_part(self):
        names = ui_tests()
        self.assertGreater(len(names), 1000)
        for name in names:
            hits = [p for p in racetest.UI_PARTS if re.search(p, name)]
            self.assertLessEqual(len(hits), 1, "%s runs twice: %s" % (name, hits))

    def test_no_part_is_empty(self):
        names = ui_tests()
        for p in racetest.UI_PARTS:
            self.assertTrue(any(re.search(p, n) for n in names), "%r matches no test: balance the parts again" % p)

    def test_the_last_part_runs_what_the_others_leave(self):
        flags = racetest.ui_flags()
        self.assertEqual(flags[:-1], [["-run", p] for p in racetest.UI_PARTS])
        self.assertEqual(flags[-1], ["-skip", "|".join(racetest.UI_PARTS)])


class RunTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.calls_dir = os.path.join(tmp.name, "calls")
        os.makedirs(self.calls_dir)
        go = os.path.join(tmp.name, "bin", "go")
        os.makedirs(os.path.dirname(go))
        with open(go, "w") as f:
            f.write(FAKE_GO)
        os.chmod(go, 0o755)
        self.env = dict(os.environ, PATH=os.path.dirname(go) + os.pathsep + os.environ["PATH"], CALLS=self.calls_dir,
                        PACKAGES="m/cmd/a m/internal/ui m/internal/uix", TZ="America/New_York")

    def calls(self):
        out = []
        for path in glob.glob(os.path.join(self.calls_dir, "*.json")):
            with open(path) as f:
                out.append(json.load(f))
        return out

    def run_it(self, *args, **env):
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "racetest.py"), *args],
                           env=dict(self.env, **env), stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60)
        return r.returncode, r.stdout.decode()

    def test_every_package_runs_with_race_in_utc(self):
        code, out = self.run_it()
        self.assertEqual(code, 0, out)
        calls = self.calls()
        for c in calls:
            self.assertEqual(c["args"][:3], ["test", "-race", "-timeout=11m"])
            self.assertEqual(c["tz"], "UTC")
        rest = sorted(c["args"][3:] for c in calls)
        self.assertEqual(rest, sorted([["m/cmd/a", "m/internal/uix"]] + [f + ["m/internal/ui"] for f in racetest.ui_flags()]))
        self.assertIn("all passed", out)

    def test_a_failed_part_fails_the_run_and_shows_why(self):
        for word in ("m/cmd/a", "-skip", racetest.UI_PARTS[0]):
            with self.subTest(word):
                code, out = self.run_it(FAIL=word)
                self.assertEqual(code, 1, out)
                self.assertRegex(out, r"(?m)^--- FAIL: TestBroken")  # as mark-ready.sh finds it
                self.assertRegex(out, r"(?m)^race tests: .*failed: ")
                self.assertIn("ok  \tran", out)  # the others still ran

    def test_a_failed_go_list_is_a_line(self):
        code, out = self.run_it(LIST_FAILS="1")
        self.assertEqual(code, 1, out)
        self.assertIn("race tests: go list failed: go: no such module", out)
        self.assertNotIn("Traceback", out)
        self.assertEqual(self.calls(), [])

    def test_no_ui_package_is_an_error(self):
        code, out = self.run_it(PACKAGES="m/cmd/a")
        self.assertEqual(code, 1, out)
        self.assertIn("no internal/ui", out)
        self.assertEqual(self.calls(), [])

    def test_no_go_is_a_line(self):
        code, out = self.run_it(PATH=self.calls_dir)
        self.assertEqual(code, 1, out)
        self.assertIn("race tests: cannot run go", out)
        self.assertNotIn("Traceback", out)

    def test_arguments_are_refused(self):
        code, out = self.run_it("./internal/ui")
        self.assertEqual(code, 2, out)
        self.assertIn("usage:", out)
        self.assertEqual(self.calls(), [])

    def test_a_stopped_run_stops_its_tests(self):
        p = subprocess.Popen([sys.executable, "-I", "-B", os.path.join(HERE, "racetest.py")],
                             env=dict(self.env, HANG="1"), stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        self.addCleanup(p.stdout.close)
        end = time.monotonic() + 30
        while not self.calls() and time.monotonic() < end:
            time.sleep(0.02)
        p.send_signal(signal.SIGTERM)
        out = p.communicate(timeout=30)[0].decode()
        self.assertEqual(p.returncode, 130, out)
        self.assertIn("race tests: stopped", out)
        self.assertTrue(self.calls())
        for c in self.calls():
            with self.assertRaises(ProcessLookupError):
                os.kill(c["pid"], 0)


class JobsTest(unittest.TestCase):
    def test_a_small_machine_runs_fewer_at_once(self):
        for cpus, want in ((None, 1), (1, 1), (4, 1), (8, 2), (18, 6), (64, 6)):
            with unittest.mock.patch("os.cpu_count", return_value=cpus):
                self.assertEqual(racetest.jobs(), want, cpus)


if __name__ == "__main__":
    unittest.main()

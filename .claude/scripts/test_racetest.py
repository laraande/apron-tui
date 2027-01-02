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
# environment says: LIST_FAILS, GO_GONE (it removes itself after go list), FAIL
# (a word of the arguments of the call that fails), KILLED (of the one that
# dies without a word), HANG (every go test waits, once its call is written
# down, but the one with the word ENDS).
FAKE_GO = """#!%s
import json, os, sys, time
args = sys.argv[1:]
if args[0] == "list":
    if os.environ.get("LIST_FAILS"):
        sys.exit("go: no such module")
    print("\\n".join(os.environ["PACKAGES"].split()))
    if os.environ.get("GO_GONE"):
        os.remove(__file__)
    sys.exit()
calls = os.environ["CALLS"]
name = os.path.join(calls, str(os.getpid()))
with open(name + ".tmp", "w") as f:
    json.dump({"args": args, "tz": os.environ.get("TZ"), "pid": os.getpid()}, f)
os.rename(name + ".tmp", name + ".json")
if os.environ.get("HANG") and os.environ.get("ENDS") not in args:
    time.sleep(60)
if os.environ.get("KILLED") and os.environ["KILLED"] in args:
    os.kill(os.getpid(), 9)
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

    def test_one_more_part_runs_what_the_others_leave(self):
        flags = racetest.ui_flags()
        self.assertEqual(flags[0], ["-skip", "|".join(racetest.UI_PARTS)])
        self.assertEqual(flags[1:], [["-run", p] for p in racetest.UI_PARTS])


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
            self.assertEqual(c["args"][:3], ["test", "-race", "-timeout=20m"])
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

    def test_a_killed_part_is_named(self):
        code, out = self.run_it(KILLED="-skip")
        self.assertEqual(code, 1, out)
        self.assertRegex(out, r"(?m)^FAIL: race tests: internal/ui -skip .*\(exit -9\)")  # as mark-ready.sh finds it

    def test_a_go_test_that_cannot_start_is_a_failed_part(self):
        # go goes away once it has listed the packages.
        code, out = self.run_it(GO_GONE="1", PATH=self.env["PATH"].split(os.pathsep)[0])
        self.assertEqual(code, 1, out)
        self.assertRegex(out, r"(?m)^FAIL: race tests: the other packages .*\n.*cannot run go: ")
        self.assertRegex(out, r"(?m)^race tests: .*failed: ")
        self.assertNotIn("Traceback", out)

    def test_a_failed_go_list_is_a_line(self):
        code, out = self.run_it(LIST_FAILS="1")
        self.assertEqual(code, 1, out)
        self.assertRegex(out, r"(?m)^FAIL: race tests: go list failed: go: no such module")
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

    def test_named_parts_run_alone(self):
        flags = racetest.ui_flags()
        for args, want in ((["0"], [["m/cmd/a", "m/internal/uix"]]),
                           (["1", "3"], [flags[0] + ["m/internal/ui"], flags[2] + ["m/internal/ui"]])):
            with self.subTest(args):
                for path in glob.glob(os.path.join(self.calls_dir, "*.json")):
                    os.remove(path)
                code, out = self.run_it(*args)
                self.assertEqual(code, 0, out)
                self.assertEqual(sorted(c["args"][3:] for c in self.calls()), sorted(want))

    def test_a_failed_named_part_fails_the_run(self):
        code, out = self.run_it("1", "2", FAIL="-skip")
        self.assertEqual(code, 1, out)
        self.assertRegex(out, r"(?m)^--- FAIL: TestBroken")

    def test_part_0_without_other_packages_is_an_error(self):
        # A part with nothing to run must not pass.
        code, out = self.run_it("0", PACKAGES="m/internal/ui")
        self.assertEqual(code, 1, out)
        self.assertRegex(out, r"(?m)^FAIL: race tests: no package but internal/ui")
        self.assertEqual(self.calls(), [])

    def test_other_arguments_are_refused(self):
        last = len(racetest.UI_PARTS) + 1
        for args in (["./internal/ui"], ["-1"], [str(last + 1)], ["1", "1"], ["1 2"], [""], ["\u0661"]):
            with self.subTest(args):
                code, out = self.run_it(*args)
                self.assertEqual(code, 2, out)
                self.assertIn("usage:", out)
                self.assertEqual(self.calls(), [])

    def start_hanging(self, *argv):
        """A run whose go tests wait, once at least one has started."""
        p = subprocess.Popen([sys.executable, "-I", "-B", *argv], env=dict(self.env, HANG="1"),
                             stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        self.addCleanup(p.stdout.close)
        self.addCleanup(p.kill)
        end = time.monotonic() + 30
        while not self.calls() and time.monotonic() < end:
            time.sleep(0.02)
        self.assertTrue(self.calls())
        return p

    def assertAllGone(self):
        for c in self.calls():
            with self.assertRaises(ProcessLookupError):
                os.kill(c["pid"], 0)

    def test_a_stopped_run_stops_its_tests(self):
        p = self.start_hanging(os.path.join(HERE, "racetest.py"))
        p.send_signal(signal.SIGTERM)
        out = p.communicate(timeout=30)[0].decode()
        self.assertEqual(p.returncode, 130, out)
        self.assertIn("race tests: stopped", out)
        self.assertAllGone()

    def test_a_second_signal_does_not_break_the_stop(self):
        # It comes as the stop begins: make passes on a SIGTERM that the whole
        # process group got too.
        p = self.start_hanging("-c", "import os, signal, sys; sys.path.insert(0, %r); import hooktest, racetest\n"
                               "stop = hooktest.Files.stop\n"
                               "def twice(files):\n"
                               "    for s in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):\n"
                               "        os.kill(os.getpid(), s)\n"
                               "    stop(files)\n"
                               "hooktest.Files.stop = twice\n"
                               "hooktest.run_main(['racetest.py'], racetest.main)" % HERE)
        p.send_signal(signal.SIGTERM)
        out = p.communicate(timeout=30)[0].decode()
        self.assertEqual(p.returncode, 130, out)
        self.assertAllGone()

    def test_a_closed_output_stops_the_tests(self):
        # make check | head: the first part to end can't print its line.
        p = subprocess.Popen([sys.executable, "-I", "-B", os.path.join(HERE, "racetest.py")],
                             env=dict(self.env, HANG="1", ENDS="-skip"), stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.addCleanup(p.kill)
        p.stdout.close()
        self.assertNotEqual(p.wait(timeout=30), 0)
        self.assertAllGone()


class WorkflowTest(unittest.TestCase):
    """ci.yml's test job names the parts each of its jobs runs."""

    def setUp(self):
        with open(os.path.join(REPO, ".github", "workflows", "ci.yml"), encoding="utf-8") as f:
            text = f.read()
        self.job = text[text.index("\n  test:\n"):text.index("\n  lint:\n")]
        self.every = [str(n) for n in range(len(racetest.UI_PARTS) + 2)]

    def test_the_linux_jobs_run_each_part_once(self):
        m = re.search(r"^        parts: \$\{\{ github\.event_name == 'pull_request' && fromJSON\('\[\"\"\]'\) "
                      r"\|\| fromJSON\('(\[.*\])'\) \}\}$", self.job, re.M)
        self.assertIsNotNone(m)
        self.assertEqual(sorted(" ".join(json.loads(m.group(1))).split()), self.every)

    def test_the_macos_job_runs_every_part(self):
        m = re.search(r"^        include: .*fromJSON\('(\[\{.*\}\])'\)", self.job, re.M)
        self.assertIsNotNone(m)
        self.assertEqual([(j["os"], j["parts"].split()) for j in json.loads(m.group(1))], [("macos-latest", self.every)])

    def test_one_job_for_each_system_runs_gofmt_tidy_and_vet(self):
        # Those steps run where the parts start with 0.
        steps = re.findall(r"^        if: (matrix\.parts == ''.*)$", self.job, re.M)
        self.assertEqual(steps, ["matrix.parts == '' || startsWith(matrix.parts, '0')"] * 3 + ["matrix.parts == ''"])
        linux = re.search(r"^        parts: .* \|\| fromJSON\('(\[.*\])'\) \}\}$", self.job, re.M)
        macos = re.search(r"^        include: .*fromJSON\('(\[\{.*\}\])'\)", self.job, re.M)
        self.assertEqual(sum(p.startswith("0") for p in json.loads(linux.group(1))), 1)
        self.assertTrue(all(j["parts"].startswith("0") for j in json.loads(macos.group(1))))

    def test_the_parts_reach_the_script(self):
        self.assertIn("run: python3 -I -B .claude/scripts/racetest.py ${{ matrix.parts }}\n", self.job)


class JobsTest(unittest.TestCase):
    def test_a_small_machine_runs_fewer_at_once_but_two(self):
        for cpus, want in ((None, 2), (1, 2), (4, 2), (8, 2), (12, 4), (18, 6), (64, 6)):
            with unittest.mock.patch("os.cpu_count", return_value=cpus):
                self.assertEqual(racetest.jobs(), want, cpus)


if __name__ == "__main__":
    unittest.main()

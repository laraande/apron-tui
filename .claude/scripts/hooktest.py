#!/usr/bin/env python3
"""Runs the tests of the Claude Code hooks and skill scripts, the test
files side by side.

    hooktest.py                 every test file (make hooktest, and CI)
    hooktest.py --since BASE    the same, unless nothing changed since BASE
                                can affect them (make check)

Each test_*.py in DIRS runs in a python3 of its own, at most MAX_JOBS at a
time. A file that passes gets one line; the output of those that fail comes
after all of them, and the last line names them and counts the skipped
tests. A run that is stopped (Ctrl+C, SIGTERM, SIGHUP) prints the failures it
has seen and stops the files still running.

--since skips the tests when every path changed from the merge base of BASE
and HEAD to the working tree (commits, uncommitted edits, untracked files,
both sides of a rename) is one of

  - under cmd/ or internal/, but not internal/archtest/ (a test here reads
    it). For a test file of internal/ui, test_racetest.py runs instead: it
    checks that racetest.py's parts fit the tests' names;
  - handcheck/*.hc;
  - an .md file that .github/scripts/docs-coupled.txt does not list as
    `full`. The commands it gives for such files run instead, each once,
    except a plain `go test ./<dir>`, which make check's own go test covers;

and none is a CLAUDE.md or CLAUDE.local.md, or in a .claude/ directory.
In doubt they run: when nothing changed, and when git or the list cannot be
read. BASE is read as it is locally, without a fetch: `git fetch origin main`
first refreshes origin/main. A stale one adds main's own changes, and hides a
change of main's that the branch merged and then undid. CI never passes --since: it runs the tests on every pull
request that is not docs-only.

Exit 0 when all passed or were skipped, 1 when a test or a command failed, 2
on a usage error or a directory without tests, 130 when stopped. Standard library only.
"""

import concurrent.futures
import fnmatch
import glob
import os
import re
import signal
import subprocess
import sys
import threading
import time

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
DIRS = (".claude/hooks", ".claude/skills/slice-brief", ".claude/scripts", ".claude/workflows")
MAX_JOBS = 6  # measured 2026-12-29: 87 s instead of 242; test_rebase.py alone takes 70
COUPLED = ".github/scripts/docs-coupled.txt"
STOPS = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)
STOP_WAIT = 5  # seconds a stopped test file gets to clean up
UI_TEST = re.compile(r"internal/ui/[^/]+_test\.go")
RACETEST = "python3 -I -B -m unittest discover -s .claude/scripts -p test_racetest.py"
GO_TEST = re.compile(r"go test \./[A-Za-z0-9_./-]+")


def jobs():
    return min(MAX_JOBS, os.cpu_count() or 1)


def coupled(text):
    """docs-coupled.txt's lines as (pattern, command), as docs-only.sh reads them."""
    out = []
    for line in text.splitlines():
        fields = line.strip().split(None, 1)
        if fields and not fields[0].startswith("#"):
            out.append((fields[0], fields[1] if len(fields) > 1 else "full"))
    return out


def doc_command(path, lines):
    """The command of the first line that matches an .md path, "" when none does."""
    return next((cmd for pat, cmd in lines if fnmatch.fnmatchcase(path, pat)), "")


def command(path, lines):
    """What a changed path needs: "" nothing, "full" every test, else the command to run instead."""
    parts = path.lower().split("/")  # a Mac's file system ignores case
    if ".claude" in parts or parts[-1] in ("claude.md", "claude.local.md") or parts[:2] == ["internal", "archtest"]:
        return "full"
    if UI_TEST.fullmatch(path):
        return RACETEST
    if len(parts) > 1 and parts[0] in ("cmd", "internal") or re.fullmatch(r"handcheck/[^/]+\.hc", path):
        return ""
    return doc_command(path, lines) if path.endswith(".md") else "full"


def git(*args):
    return subprocess.run(["git", *args], cwd=REPO, check=True, capture_output=True).stdout


def changed(base):
    """Every path changed from the merge base of base and HEAD to the working tree."""
    fork = git("merge-base", base, "HEAD").decode().strip()
    out = git("diff", "-z", "--name-only", "--no-renames", fork, "--")
    out += git("ls-files", "-z", "--others", "--exclude-standard")
    return sorted({os.fsdecode(p) for p in out.split(b"\0") if p})


def skip(base):
    """(whether to skip the tests, why or why not, the commands to run instead)."""
    try:
        paths = changed(base)
        with open(os.path.join(REPO, COUPLED), encoding="utf-8") as f:
            lines = coupled(f.read())
    except subprocess.CalledProcessError as e:
        return False, "git %s failed: %s" % (" ".join(e.cmd[1:]), os.fsdecode(e.stderr).strip()), []
    except (OSError, UnicodeDecodeError) as e:
        return False, "cannot read the changes: %s" % e, []
    if not paths:
        return False, "nothing changed since %s" % base, []
    commands = []
    for p in paths:
        cmd = command(p, lines)
        if cmd == "full":
            return False, "%r changed since %s" % (p, base), []
        if cmd and cmd not in commands and not GO_TEST.fullmatch(cmd):
            commands.append(cmd)
    return True, "only product code, scenarios and docs changed since %s" % base, commands


def run_instead(commands):
    """Runs the changed files' own test commands; the exit code."""
    code = 0
    for cmd in commands:
        print("hook tests: %s" % cmd, flush=True)
        r = subprocess.run(["sh", "-c", cmd], cwd=REPO, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                           stderr=subprocess.STDOUT)
        print(r.stdout.decode(errors="replace"), end="", flush=True)
        if r.returncode:
            print("hook tests: failed (exit %d): %s" % (r.returncode, cmd), flush=True)
            code = 1
    return code


class Files:
    """The test files (racetest.py: the go test commands) running now, each in a
    process group of its own, so that stop reaches what a test started too."""

    def __init__(self):
        self.lock = threading.Lock()
        self.running = set()
        self.stopped = False

    def start(self, argv):
        """The started process, or None after stop."""
        with self.lock:
            if self.stopped:
                return None
            p = subprocess.Popen(argv, cwd=REPO, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                 stderr=subprocess.STDOUT, start_new_session=True)
            self.running.add(p)
            return p

    def ended(self, p):
        with self.lock:
            self.running.discard(p)

    def stop(self):
        """Ctrl+C for every running file; SIGKILL for one still there after STOP_WAIT."""
        with self.lock:
            self.stopped = True
        self.signal(signal.SIGINT)
        end = time.monotonic() + STOP_WAIT
        while self.running and time.monotonic() < end:
            time.sleep(0.02)
        self.signal(signal.SIGKILL)

    def signal(self, sig):
        with self.lock:
            for p in self.running:
                try:
                    os.killpg(p.pid, sig)
                except (ProcessLookupError, PermissionError):  # it just ended (a Mac says the second)
                    pass


def run_file(path, files):
    """Runs one test file; (path, exit code, output, seconds), or None after files.stop."""
    start = time.monotonic()
    p = files.start([sys.executable, "-I", "-B", "-m", "unittest", "discover", "-s", os.path.dirname(path),
                     "-p", os.path.basename(path)])
    if p is None:
        return None
    try:
        out = p.communicate()[0]
    finally:
        files.ended(p)
    return path, p.returncode, out.decode(errors="replace"), time.monotonic() - start


def tests(n):
    return "%d test%s" % (n, "" if n == 1 else "s")


def print_failed(failed):
    for path, code, out in sorted(failed):
        # mark-ready.sh finds "FAIL: " at a line's start, also when unittest printed none.
        print("\nFAIL: %s (exit %d)\n%s" % (path, code, out.rstrip()), flush=True)


def run_all():
    """Runs every test file; the exit code."""
    files = []
    for d in DIRS:
        found = [os.path.basename(f) for f in glob.glob(os.path.join(glob.escape(os.path.join(REPO, d)), "test_*.py"))]
        if not found:
            print("hook tests: no test_*.py in %s" % d, file=sys.stderr)
            return 2
        files += [d + "/" + f for f in found]
    # The biggest first: a long one started last would run on alone.
    files.sort(key=lambda f: (-os.path.getsize(os.path.join(REPO, f)), f))
    start = time.monotonic()
    failed = []
    skipped = 0
    running = Files()
    pool = concurrent.futures.ThreadPoolExecutor(jobs())
    try:
        for done in concurrent.futures.as_completed([pool.submit(run_file, f, running) for f in files]):
            path, code, out, took = done.result()
            if code:
                failed.append((path, code, out))
            ran = re.findall(r"(?m)^Ran (\d+ tests?) in ", out)
            missed = re.findall(r"(?m)^(?:OK|FAILED) \(.*\bskipped=(\d+)", out)
            missed = int(missed[-1]) if missed else 0
            skipped += missed
            print("%-4s %5.1fs  %s: Ran %s%s" % ("FAIL" if code else "ok", took, path, ran[-1] if ran else "no tests",
                                                 ", %d skipped" % missed if missed else ""), flush=True)
    except KeyboardInterrupt:
        pool.shutdown(wait=False, cancel_futures=True)
        running.stop()
        print_failed(failed)
        print("\nhook tests: stopped", flush=True)
        raise
    pool.shutdown()
    print_failed(failed)
    print("hook tests: %d files in %.0f s%s%s"
          % (len(files), time.monotonic() - start, ", %s skipped" % tests(skipped) if skipped else "",
             "; failed: " + ", ".join(sorted(f[0] for f in failed)) if failed else ", all passed"), flush=True)
    return 1 if failed else 0


def main(argv):
    args = argv[1:]
    if args and (len(args) != 2 or args[0] != "--since" or args[1].startswith("-")):
        print("usage: hooktest.py [--since BASE]", file=sys.stderr)
        return 2
    if args:
        skipped, why, commands = skip(args[1])
        print("hook tests %s: %s" % ("skipped (make hooktest runs them)" if skipped else "run", why), flush=True)
        if skipped:
            return run_instead(commands)
    return run_all()


def interrupt(signum, frame):
    # A second signal would break off the stop, and leave the processes running.
    for s in STOPS:
        signal.signal(s, signal.SIG_IGN)
    raise KeyboardInterrupt


def run_main(argv, main=main):
    """main (racetest.py passes its own), for a process of its own: SIGTERM and
    SIGHUP stop it as Ctrl+C does."""
    for s in STOPS:
        signal.signal(s, interrupt)
    try:
        sys.exit(main(argv))
    except KeyboardInterrupt:
        sys.exit(130)


if __name__ == "__main__":
    run_main(sys.argv)

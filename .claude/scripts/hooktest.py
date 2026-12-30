#!/usr/bin/env python3
"""Runs the tests of the Claude Code hooks and skill scripts, the test
files side by side.

    hooktest.py                 every test file (make hooktest, and CI)
    hooktest.py --since BASE    the same, unless nothing changed since BASE
                                can affect them (make check)

Each test_*.py in DIRS runs in a python3 of its own, at most MAX_JOBS at a
time. A file that passes gets one line; the output of those that fail comes
after all of them, and the last line names them.

--since skips the tests when every path changed from the merge base of BASE
and HEAD to the working tree (commits, uncommitted edits, untracked files,
both sides of a rename) is one of

  - under cmd/ or internal/, but not internal/archtest/ (a test here reads
    it);
  - handcheck/*.hc;
  - an .md file that .github/scripts/docs-coupled.txt does not list as
    `full`. The commands it gives for such files run instead, each once,
    except a plain `go test ./<dir>`, which make check's own go test covers;

and none is a CLAUDE.md or CLAUDE.local.md, or in a .claude/ directory.
In doubt they run: when nothing changed, and when git or the list cannot be
read. BASE is read as it is locally, without a fetch: a stale one can only
add changed paths. CI never passes --since: it runs the tests on every pull
request that is not docs-only.

Exit 0 when all passed or were skipped, 1 when a test or a command failed, 2
on a usage error or a directory without tests. Standard library only.
"""

import concurrent.futures
import fnmatch
import glob
import os
import re
import subprocess
import sys
import time

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
DIRS = (".claude/hooks", ".claude/skills/slice-brief", ".claude/scripts", ".claude/workflows")
MAX_JOBS = 6  # measured 2026-12-29: 87 s instead of 242; test_rebase.py alone takes 70
COUPLED = ".github/scripts/docs-coupled.txt"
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
    """What a changed path needs: "" nothing, "full" every test, else its docs-coupled.txt command."""
    parts = path.lower().split("/")  # a Mac's file system ignores case
    if ".claude" in parts or parts[-1] in ("claude.md", "claude.local.md") or parts[:2] == ["internal", "archtest"]:
        return "full"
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
    """(whether to skip the tests, why or why not, the docs' commands to run instead)."""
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


def run_docs(commands):
    """Runs the changed docs' own test commands; the exit code."""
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


def run_file(path):
    """Runs one test file; (path, exit code, output, seconds)."""
    start = time.monotonic()
    r = subprocess.run([sys.executable, "-I", "-B", "-m", "unittest", "discover", "-s", os.path.dirname(path),
                        "-p", os.path.basename(path)],
                       cwd=REPO, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return path, r.returncode, r.stdout.decode(errors="replace"), time.monotonic() - start


def run_all():
    """Runs every test file; the exit code."""
    files = []
    for d in DIRS:
        found = glob.glob("test_*.py", root_dir=os.path.join(REPO, d))
        if not found:
            print("hook tests: no test_*.py in %s" % d, file=sys.stderr)
            return 2
        files += [d + "/" + f for f in found]
    # The biggest first: a long one started last would run on alone.
    files.sort(key=lambda f: (-os.path.getsize(os.path.join(REPO, f)), f))
    start = time.monotonic()
    failed = []
    pool = concurrent.futures.ThreadPoolExecutor(jobs())
    try:
        for done in concurrent.futures.as_completed([pool.submit(run_file, f) for f in files]):
            path, code, out, took = done.result()
            if code:
                failed.append((path, out))
            ran = re.findall(r"(?m)^Ran (\d+ tests?) in ", out)
            print("%-4s %5.1fs  %s: Ran %s" % ("FAIL" if code else "ok", took, path, ran[-1] if ran else "no tests"),
                  flush=True)
    finally:
        # Ctrl+C: start none of the files still waiting.
        pool.shutdown(cancel_futures=True)
    failed.sort()
    for path, out in failed:
        print("\n%s:\n%s" % (path, out.rstrip()), flush=True)
    print("hook tests: %d files in %.0f s%s"
          % (len(files), time.monotonic() - start,
             "; failed: " + ", ".join(p for p, _ in failed) if failed else ", all passed"), flush=True)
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
            return run_docs(commands)
    return run_all()


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv))
    except KeyboardInterrupt:
        sys.exit(130)

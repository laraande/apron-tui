#!/usr/bin/env python3
"""Runs every Go test with the race detector, internal/ui's in parts side by
side (make check).

internal/ui's tests run one after another, and with -race they took about 400 s
where no other package took 180 (2026-12-30). So go test runs once for the other
packages, and once for each part of internal/ui: a part of UI_PARTS runs the
tests whose names its pattern matches, and one more part skips all those
patterns. So every test runs, a new one too, whatever its name. No test may
match two patterns (test_racetest.py, which make check runs when a test file of
internal/ui changed): it would run twice.

The tests run in UTC, as on CI's runners: a golden drawn with local times would
pass here and fail there. The test cache doesn't track TZ, so -timeout (the
default is 10m) keeps this run from reusing a local-time pass of a plain
go test -race ./... (seen with Go 1.27.5; go help test says -timeout doesn't
matter to the cache). Each part is cached on its own.

At most MAX_JOBS go test commands run at a time, one for each three cores of a
smaller machine, but at least two. The output of each comes when it ends, and
the last line names those that failed. A run that is stopped (Ctrl+C, SIGTERM,
SIGHUP), or that can't print, stops them.

Exit 0 when all passed, 1 when a test failed or go could not list the
packages, 2 on a usage error, 130 when stopped. Standard library only.
"""

import concurrent.futures
import os
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import hooktest

GO_TEST = ["go", "test", "-race", "-timeout=11m"]
UI = "/internal/ui"
# Endings of test names, balanced by time: measured 2026-12-30 with -race,
# TestViewPiecesBound took 103 s and TestCommandLogAnswerBounded 49, the names
# in s 88, in e or y 88, and the rest 87. The longest first, after the rest
# (ui_flags).
UI_PARTS = ("Bound$", "s$", "[ey]$", "Bounded$")
MAX_JOBS = 6


def jobs():
    """How many go test commands at once: each uses more than one core."""
    return max(2, min(MAX_JOBS, (os.cpu_count() or 1) // 3))


def ui_flags():
    """Each part's flags: first what no pattern matches, then each pattern's tests."""
    return [["-skip", "|".join(UI_PARTS)]] + [["-run", p] for p in UI_PARTS]


def packages():
    """(every package's import path, "" or why they can't be listed)."""
    try:
        r = subprocess.run(["go", "list", "./..."], cwd=hooktest.REPO, stdin=subprocess.DEVNULL, capture_output=True)
    except OSError as e:
        return [], "cannot run go: %s" % e
    if r.returncode:
        return [], "go list failed: %s" % r.stderr.decode(errors="replace").strip()
    return r.stdout.decode().split(), ""


def commands(pkgs):
    """(name, argv) of each go test to run."""
    ui = [p for p in pkgs if p.endswith(UI)]
    others = [p for p in pkgs if p not in ui]
    out = [("the other packages", GO_TEST + others)] if others else []
    return out + [("internal/ui %s '%s'" % tuple(f), GO_TEST + f + ui) for f in ui_flags()]


def run_one(name, argv, running):
    """(name, exit code, output, seconds), or None after running.stop."""
    start = time.monotonic()
    try:
        p = running.start(argv)
    except OSError as e:
        return name, 1, "cannot run go: %s" % e, 0
    if p is None:
        return None
    try:
        out = p.communicate()[0]
    finally:
        running.ended(p)
    return name, p.returncode, out.decode(errors="replace"), time.monotonic() - start


def main(argv):
    if len(argv) > 1:
        print("usage: racetest.py", file=sys.stderr)
        return 2
    os.environ["TZ"] = "UTC"
    pkgs, why = packages()
    if not why and not any(p.endswith(UI) for p in pkgs):
        why = "no internal/ui among the packages"
    if why:
        print("FAIL: race tests: %s" % why, flush=True)
        return 1
    start = time.monotonic()
    failed = []
    running = hooktest.Files()
    pool = concurrent.futures.ThreadPoolExecutor(jobs())
    try:
        for done in concurrent.futures.as_completed([pool.submit(run_one, n, a, running) for n, a in commands(pkgs)]):
            name, code, out, took = done.result()
            if code:
                failed.append(name)
            # mark-ready.sh finds "FAIL: " at a line's start, also when go test printed none.
            line = "FAIL: race tests: %s (exit %d)" % (name, code) if code else "race tests: %s: ok" % name
            print("%s in %.0f s\n%s" % (line, took, out.rstrip()), flush=True)
    except BaseException as e:  # a closed output too (make check | head)
        pool.shutdown(wait=False, cancel_futures=True)
        running.stop()
        if isinstance(e, KeyboardInterrupt):
            print("\nrace tests: stopped", flush=True)
        raise
    pool.shutdown()
    print("race tests: %.0f s%s" % (time.monotonic() - start,
                                    "; failed: " + ", ".join(sorted(failed)) if failed else ", all passed"), flush=True)
    return 1 if failed else 0


if __name__ == "__main__":
    hooktest.run_main(sys.argv, main)

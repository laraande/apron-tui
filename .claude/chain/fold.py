#!/usr/bin/env python3
"""The fold's rehearsal (docs/CHAIN.md, "Inside the workflow").

Usage:
  fold.py rehearse --worktree DIR --base REV --scratch DIR --report FILE
                   [--brief-commit REV --brief docs/briefs/fix-<slug>.md] [--deadline SECONDS]
                   [--conflicts-only yes]

Before the workflow folds the branch's fixups for real, it folds them in
a scratch worktree at --scratch (under the run's out), on a branch of its
own made from HEAD: `git rebase --autosquash <base>`, then for a fix
(--brief-commit and --brief) fix_lane.py's move of the reproducing test
into the fix commit. It checks that the folded head's tree is HEAD's, and
runs `go test ./...` on every folded commit, oldest first, stopping at
the first that fails: a fixup aimed at the wrong commit leaves an earlier
commit red, which only the fold shows (M2.4a1). Then it removes the
scratch worktree and its branch; the slice's branch is never touched.

--conflicts-only yes: the preflight's rehearsal onto origin/main (docs/CHAIN.md,
"Rebasing a branch"). Only whether the autosquash onto --base conflicts:
no test move, no tree check (main may have moved), no go test (each commit
"not run"). A conflict is verdict conflict; anything else is ok.

--deadline (default 540) stops it in time, before its runner's own
timeout would kill it before the cleanup: verdict timeout. It covers the
submodule update before each commit's go test too (a stalled clone is
killed): that commit's go test is not run and it says submodule: timeout.

Prints one JSON object: verdict (ok, conflict, fail, timeout), commits
(each short SHA of the folded commit, its original's, and pass, fail,
timeout or not run; submodule: timeout when its submodule update ran out
of time), and
the report path. Never prints what a commit or go test printed, which the
runner would relay: the report file holds the failing commit's subject and
the tail of its go test output, for the planner. Go runs with GOWORK=off
and GOFLAGS=-mod=readonly, as gates.py does.

Exit 0 ok, 1 conflict, a commit that fails, or the deadline, 2 a usage error or a
command that could not run. Standard library only.
"""

import contextlib
import io
import json
import os
import re
import shutil
import signal
import time
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import fix_lane  # noqa: E402

REV = fix_lane.REV
TAIL = 40  # lines of a failing go test's output kept in the report


class UsageError(Exception):
    pass


def go_env():
    return dict(fix_lane.env(), GOWORK="off", GOFLAGS="-mod=readonly")


def rehearse(wt, base, scratch, report, pin=None, brief=None, deadline=540.0, conflicts_only=False):
    end = time.monotonic() + deadline
    if not REV.match(base) or (pin is not None and not REV.match(pin)):
        raise UsageError("not a revision")
    if (pin is None) != (brief is None):
        raise UsageError("--brief-commit and --brief go together")
    if conflicts_only and pin is not None:
        raise UsageError("--conflicts-only takes no --brief-commit")
    if os.path.lexists(scratch):
        raise UsageError("%s exists" % scratch)
    git = fix_lane.git
    base = git(wt, "rev-parse", "--verify", base + "^{commit}").strip()
    head = git(wt, "rev-parse", "HEAD").strip()
    # What each folded commit came from: autosquash keeps the order of the
    # commits that aren't fixups, and their subjects.
    before = [c for c in git(wt, "rev-list", "--reverse", "%s..%s" % (base, head)).split()
              if not re.match(r"(fixup|squash|amend)! ", git(wt, "log", "-1", "--no-show-signature", "--format=%s", c))]
    branch = "chain-fold-rehearsal-%s-%s" % (head[:12], os.urandom(3).hex())
    os.makedirs(os.path.dirname(scratch), exist_ok=True)
    git(wt, "worktree", "add", "-q", "-b", branch, scratch, head)
    out = {"verdict": "ok", "commits": [], "report": report}
    detail = {}
    try:
        # rebase.updateRefs off: the user's config must not move other branches.
        r = subprocess.run(["git", "-C", scratch, "-c", "rebase.updateRefs=false", "rebase", "-q", "--autosquash", base],
                           capture_output=True, text=True,
                           env=fix_lane.env())
        if r.returncode != 0:
            subprocess.run(["git", "-C", scratch, "rebase", "--abort"], capture_output=True, env=fix_lane.env())
            out["verdict"] = "conflict"
            detail["conflict"] = "\n".join((r.stdout + r.stderr).strip().splitlines()[-TAIL:])
            return out, detail
        if conflicts_only:
            commits = git(scratch, "rev-list", "--reverse", "%s..HEAD" % base).split()
            out["commits"] = [{"sha": c[:12], "go_test": "not run"} for c in commits]
            return out, detail
        if pin is not None:
            with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
                fix_lane.move(scratch, base, pin, brief)  # it prints the new pin
        folded = git(scratch, "rev-parse", "HEAD").strip()
        if git(scratch, "rev-parse", folded + "^{tree}").strip() != git(wt, "rev-parse", head + "^{tree}").strip():
            raise fix_lane.Refused("the folded head's tree differs from HEAD's")
        commits = git(scratch, "rev-list", "--reverse", "%s..%s" % (base, folded)).split()
        if len(commits) != len(before):
            raise fix_lane.Refused("%d commits after the fold, %d before it" % (len(commits), len(before)))
        for c, was in zip(commits, before):
            out["commits"].append({"sha": c[:12], "was": was[:12], "go_test": "not run"})
        for i, c in enumerate(commits):
            git(scratch, "checkout", "-q", "--detach", c)
            try:
                fix_lane.submodules(scratch, timeout=max(0.1, end - time.monotonic()))
            except fix_lane.TimedOut:
                out["verdict"] = out["commits"][i]["submodule"] = "timeout"
                detail["timeout"] = {"sha": c, "was": before[i], "deadline": deadline, "step": "submodule"}
                break
            # Its own process group: at the deadline the test binaries go
            # too, not only go.
            p = subprocess.Popen(["go", "test", "./..."], cwd=scratch, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                 text=True, env=go_env(), start_new_session=True)
            try:
                output, _ = p.communicate(timeout=max(0.1, end - time.monotonic()))
            except subprocess.TimeoutExpired:
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except (ProcessLookupError, PermissionError):
                    pass  # it ended between the timeout and the kill (macOS may say EPERM for a group of zombies)
                p.communicate()
                out["verdict"] = out["commits"][i]["go_test"] = "timeout"
                detail["timeout"] = {"sha": c, "was": before[i], "deadline": deadline}
                break
            out["commits"][i]["go_test"] = "pass" if p.returncode == 0 else "fail"
            if p.returncode != 0:
                out["verdict"] = "fail"
                detail["failed"] = {"sha": c, "was": before[i],
                                    "subject": git(scratch, "log", "-1", "--no-show-signature", "--format=%s", c).strip(),
                                    "go_test": "\n".join(output.strip().splitlines()[-TAIL:])}
                break
        return out, detail
    finally:
        git(wt, "worktree", "remove", "--force", scratch, check=False)
        shutil.rmtree(scratch, ignore_errors=True)
        git(wt, "branch", "-q", "-D", branch, check=False)


def main(argv):
    args = argv[1:]
    if not args or args[0] != "rehearse":
        print(__doc__, file=sys.stderr)
        return 2
    opts = {}
    it = iter(args[1:])
    for k in it:
        if k not in ("--worktree", "--base", "--scratch", "--report", "--brief-commit", "--brief", "--deadline",
                     "--conflicts-only") or k in opts:
            print("fold.py: unknown or repeated option %s" % k, file=sys.stderr)
            return 2
        v = next(it, None)
        if v is None:
            print("fold.py: %s needs a value" % k, file=sys.stderr)
            return 2
        opts[k] = v
    if any(k not in opts for k in ("--worktree", "--base", "--scratch", "--report")):
        print("fold.py: --worktree, --base, --scratch and --report are required", file=sys.stderr)
        return 2
    try:
        deadline = float(opts.get("--deadline", "540"))
    except ValueError:
        deadline = -1
    if not 0 < deadline <= 3600:
        print("fold.py: --deadline: seconds, at most 3600", file=sys.stderr)
        return 2
    if opts.get("--conflicts-only", "yes") != "yes":
        print("fold.py: --conflicts-only takes yes", file=sys.stderr)
        return 2
    try:
        out, detail = rehearse(opts["--worktree"], opts["--base"], opts["--scratch"], opts["--report"],
                               opts.get("--brief-commit"), opts.get("--brief"), deadline, "--conflicts-only" in opts)
    except (UsageError, fix_lane.UsageError, fix_lane.Refused) as e:
        print("fold.py: %s" % e, file=sys.stderr)
        return 2
    with open(opts["--report"], "w", encoding="utf-8") as f:
        json.dump(dict(out, **detail), f, indent=1)
    print(json.dumps(out))
    return 0 if out["verdict"] == "ok" else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))

#!/usr/bin/env python3
"""The fold's rehearsal, and its check of what origin holds, as the
archived slice-build workflow ran them (docs/chain/CHAIN-2026-12-14.md,
"Inside the workflow"). rebase.py imports its helpers, and the brief-to-pr
workflow's final check runs rehearse, from origin's head of the branch, on
a slice's claim rebase.py refuses (docs/PROCESS.md, "The workflow"), as
pr-ready, step 4, does before it folds one.

Usage:
  fold.py rehearse --worktree DIR --base REV --scratch DIR --report FILE
                   [--brief-commit REV --brief docs/briefs/fix-<slug>.md] [--deadline SECONDS]
                   [--conflicts-only yes]
  fold.py pushed --worktree DIR --base REV

Before the workflow folds the branch's fixups for real, it folds them in
a scratch worktree at --scratch (a path that doesn't exist yet, in a new
folder: mkdir -p -m 700 ~/.local/state/apron-tui-tools, then mktemp -d
~/.local/state/apron-tui-tools/fold-XXXXXX), on a branch of its own made
from HEAD: `git rebase --autosquash <base>`, then for a fix
(--brief-commit and --brief) fix_lane.py's move of the reproducing test
into the fix commit. It checks that the folded head's tree is HEAD's, and
runs `go test ./...` on every folded commit, oldest first, stopping at
the first that fails: a fixup aimed at the wrong commit leaves an earlier
commit red, which only the fold shows (M2.4a1). Another tree, or another
number of commits than the branch has without its fixups (one whose target
is not after --base stays a commit), is verdict fail with no go test run,
its why in the report. Then it removes the
scratch worktree and its branch; the slice's branch is never touched.

--conflicts-only yes: the preflight's rehearsal onto origin/main
(docs/chain/CHAIN-2026-12-14.md, "Rebasing a branch"). Only whether the autosquash onto --base conflicts:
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
the report path (commits is empty when the fold itself is wrong). Never prints what a commit or go test printed, which the
runner would relay: the report file holds the failing commit's subject and
the tail of its go test output, or why the fold is wrong, for the planner. Go runs with GOWORK=off
and GOFLAGS=-mod=readonly.

Exit 0 ok, 1 conflict, a commit that fails, or the deadline, 2 a usage error or a
command that could not run.

pushed: run by the fold before its rebase. A slice claimed as a draft PR
pushes its claim (PLAN, BACKLOG and brief edits) without -u, so the
branch has no upstream and origin's branch is asked for fresh (git
ls-remote). Origin's branch is the line for refs/heads/<branch> itself
(ls-remote's pattern matches the end of a name), read with no prompt and a 30-second bound. Refused (exit
1, one line saying why and what to do):
- origin's head is not on HEAD (origin holds commits HEAD doesn't:
  rebase by hand);
- origin holds a fixup!, squash! or amend! commit (a fold would squash
  it away: rebase by hand);
- a fixup!, squash! or amend! not on origin folds into a commit origin
  holds (fold with rebase.py --pushed-brief yes, which prints the push
  for the planner, who asks the user first: docs/PROCESS.md). The
  target is found as git's autosquash finds it: the commit with the
  whole subject, else an earlier commit the name resolves to, else the
  first earlier commit whose subject starts with it; a fixup of a fixup
  folds where that one does. An amend! that keeps the message is
  refused too, though git would keep the commit;
- origin holds a merge, or origin's commits after --base aren't on
  --base's line (the rebase drops merges and would give them a new
  parent: rebase by hand).
Exit 0 when origin has no such branch or nothing is refused, 2 on a
usage error or a git command that failed or timed out (a detached HEAD,
the ls-remote, a --base that names no commit).

Standard library only.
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
            out["verdict"] = "fail"
            detail["fold"] = "the folded head's tree differs from HEAD's"
            return out, detail
        commits = git(scratch, "rev-list", "--reverse", "%s..%s" % (base, folded)).split()
        if len(commits) != len(before):
            out["verdict"] = "fail"
            detail["fold"] = ("%d commits after the fold, %d expected: a fixup whose target is not after --base "
                              "stays a commit" % (len(commits), len(before)))
            return out, detail
        for c, was in zip(commits, before):
            out["commits"].append({"sha": c[:12], "was": was[:12], "go_test": "not run"})
        own = git(wt, "rev-parse", "--absolute-git-dir").strip()  # may alone hold a submodule commit the branch moved to
        for i, c in enumerate(commits):
            git(scratch, "checkout", "-q", "--detach", c)
            try:
                fix_lane.submodules(scratch, also=[own], timeout=max(0.1, end - time.monotonic()))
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


FIXUPISH = ("fixup! ", "squash! ", "amend! ")
LS_REMOTE_TIMEOUT = 30


def stripped(subject):
    """The subject a fixup names, its fixup!, squash! and amend! prefixes
    removed (git's skip_fixupish, spaces between them skipped too); None
    for a commit that is no fixup."""
    if not subject.startswith(FIXUPISH):
        return None
    p = subject
    while True:
        p = p.lstrip(" \t\n\r")  # git's isspace, not Unicode's
        for f in FIXUPISH:
            if p.startswith(f):
                p = p[len(f):]
                break
        else:
            return p


def roots(wt, commits, subjects):
    """For each fixup in commits (oldest first), the commit it ends up
    folded into, as git's autosquash (todo_list_rearrange_squash) picks it:
    {fixup: root}. A fixup with no target folds nowhere and is left out."""
    index = {c: i for i, c in enumerate(commits)}
    whole = {}  # the first commit with each subject, fixups that found a target left out
    root = {}
    for i, c in enumerate(commits):
        p = stripped(subjects[i])
        t = None
        if p is not None:
            if p in whole:
                t = whole[p]
            elif " " not in p:
                # git resolves the name whole (a :/<regex> takes the rest
                # as its regex), preferring a commit when a short id is
                # ambiguous, then peels it to a commit.
                r = subprocess.run(["git", "-C", wt, "-c", "core.disambiguate=committish", "rev-parse", "-q", "--verify",
                                    "--end-of-options", p],
                                   capture_output=True, text=True, env=fix_lane.env())
                if r.returncode == 0:
                    r = subprocess.run(["git", "-C", wt, "rev-parse", "-q", "--verify", r.stdout.strip() + "^{commit}"],
                                       capture_output=True, text=True, env=fix_lane.env())
                # git's todo list knows a commit by name only once it has
                # passed it: an earlier commit, never a later one.
                if r.returncode == 0 and index.get(r.stdout.strip(), i) < i:
                    t = index[r.stdout.strip()]
            if t is None:
                t = next((j for j in range(i) if subjects[j].startswith(p)), None)
        if t is not None and t != i:
            root[c] = root.get(commits[t], commits[t])
        elif subjects[i] not in whole:
            whole[subjects[i]] = i
    return root


def pushed(wt, base):
    """The fold's check of what origin holds (the module doc): None when
    the fold may go on, else why not."""
    if not REV.match(base):
        raise UsageError("not a revision")
    git = fix_lane.git
    branch = git(wt, "branch", "--show-current").strip()
    if not branch:
        raise UsageError("HEAD is detached")
    base = git(wt, "rev-parse", "--verify", "--end-of-options", base + "^{commit}").strip()
    # As push-gate.py reads origin: no terminal prompt, no SSH question,
    # not the worktree's remote.origin.uploadpack, and a bound on the wait.
    env = dict(fix_lane.env(), GIT_TERMINAL_PROMPT="0", GIT_SSH_COMMAND="ssh -o BatchMode=yes")
    ref = "refs/heads/" + branch
    try:
        r = subprocess.run(["git", "-C", wt, "ls-remote", "--upload-pack=git-upload-pack", "origin", ref],
                           capture_output=True, text=True, env=env, timeout=LS_REMOTE_TIMEOUT)
    except subprocess.TimeoutExpired:
        raise UsageError("git ls-remote origin: no answer in %d seconds" % LS_REMOTE_TIMEOUT)
    if r.returncode != 0:
        raise UsageError("git ls-remote origin: %s" % (r.stderr.strip() or r.stdout.strip()))
    # ls-remote's pattern matches the end of a name (a/refs/heads/<branch>
    # too): take the line for the branch's own ref.
    remote = next((p[0] for p in (line.split("\t") for line in r.stdout.splitlines()) if len(p) == 2 and p[1] == ref), None)
    if remote is None:
        return None
    head = git(wt, "rev-parse", "HEAD").strip()

    def ancestor(a, b):
        return subprocess.run(["git", "-C", wt, "merge-base", "--is-ancestor", a, b],
                              capture_output=True, env=fix_lane.env()).returncode == 0

    if not ancestor(remote, head):
        return ("origin's %s (%s) is not on this branch: it holds commits HEAD doesn't; rebase by hand"
                % (branch, remote[:12]))
    held = set(git(wt, "rev-list", "%s..%s" % (base, remote)).split())
    if not held:
        return None
    # The fold's rebase replays base..HEAD onto base without merges: a
    # merge origin holds is dropped, and pushed commits off base's line
    # get a new parent. Neither needs a fixup to rewrite origin's branch.
    if git(wt, "rev-list", "--merges", "%s..%s" % (base, remote)).strip():
        return ("origin's %s has a merge after --base %s: the fold's rebase would drop it; rebase by hand"
                % (branch, base[:12]))
    if not ancestor(base, remote):
        return ("origin's %s is not on origin's line from --base %s: the fold's rebase would give its commits a new "
                "parent; rebase by hand" % (branch, base[:12]))
    commits = git(wt, "rev-list", "--reverse", "%s..%s" % (base, head)).split()
    subjects = [git(wt, "log", "-1", "--no-show-signature", "--format=%s", c).rstrip("\n") for c in commits]
    held_fixups = [c for c, s in zip(commits, subjects) if c in held and stripped(s) is not None]
    if held_fixups:
        return ("origin's %s holds a fixup (%s): a fold would squash a pushed commit away; rebase by hand"
                % (branch, ", ".join(c[:12] for c in held_fixups)))
    why = ["%s folds into %s" % (f[:12], t[:12]) for f, t in roots(wt, commits, subjects).items()
           if t in held and f not in held]
    if not why:
        return None
    # rebase.py --pushed-brief yes folds them and prints the push that
    # replaces origin's claim; a fold into origin's commits makes the
    # planner ask the user before it (docs/PROCESS.md).
    return ("origin's %s holds commits a fold would rewrite (a slice's draft PR claim, pushed without -u): %s, "
            "which origin holds; when origin holds only the claim (PLAN, BACKLOG and brief edits), fold them with rebase.py "
            "--pushed-brief yes (docs/PROCESS.md, \"Rebasing a branch\"), else rebase by hand" % (branch, "; ".join(why)))


def main(argv):
    args = argv[1:]
    if args[:1] == ["pushed"]:
        it = iter(args[1:])
        opts = {}
        for k in it:
            v = next(it, None)
            if k not in ("--worktree", "--base") or k in opts or v is None:
                print("fold.py: pushed takes --worktree DIR --base REV", file=sys.stderr)
                return 2
            opts[k] = v
        if len(opts) != 2:
            print("fold.py: pushed takes --worktree DIR --base REV", file=sys.stderr)
            return 2
        try:
            why = pushed(opts["--worktree"], opts["--base"])
        except (UsageError, fix_lane.Refused) as e:
            print("fold.py: %s" % e, file=sys.stderr)
            return 2
        if why:
            print("fold.py: %s" % why, file=sys.stderr)
            return 1
        return 0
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

"""The arguments of a slice-build run, approved by the user for one run.

docs/CHAIN.md, "Starting the workflow": the planner shows the workflow's
arguments and starts the run only on the user's go; after a rebase the
arguments change and need a new go. This script makes that go a file the
preflight checks, written by the user and not by the planner:

  pending --worktree W --args FILE
      The planner, before asking for the go: writes the arguments object
      (JSON in FILE) as the worktree's pending arguments, and removes an
      approval given earlier, which a new object replaces. Prints them.
  approve [--worktree W]
      The user, as `! make approve` (a command typed with `!` runs no
      PreToolUse hook; .claude/hooks/approve-gate.py refuses it from
      Claude's own tools): prints the pending arguments and makes them the
      approved ones. Without --worktree, the one worktree of this
      repository that has pending arguments.
  check --worktree W --args JSON --out O [--again yes]
      The preflight: the run's arguments must be the approved ones. On a
      match it moves the approval into O (approved-args.json), so it serves
      one run, and prints APPROVED=<sha256>, which the workflow compares
      with the sha256 of its own arguments (a runner that retyped the
      command can't pass). A difference is exit 3, naming each argument
      that differs. --again yes (the workflow's "preflight again", after a
      relay that lost part of the first preflight's output, which exited 0
      and so took the approval): with no approval left, the newest
      approval an earlier out directory under the same prefix took, once.

The files live in the worktree's own git directory (`git rev-parse
--absolute-git-dir`): outside the tree, so the worktree stays clean, and
one per worktree. The arguments are compared in one form: JSON with the
keys sorted and no spaces (slice-build.js canonical()); `script` (trials
only, never a real run's) is left out of it.

Exit codes: 0 done, 2 usage or an unreadable file, 3 refused.
"""

import argparse
import glob
import hashlib
import json
import os
import subprocess
import sys

PENDING = "chain-args-pending.json"
APPROVED = "chain-args-approved.json"
TAKEN = "approved-args.json"  # in the run's out directory
AGAIN = "approved-args.again"  # marks a taken approval the rerun used


class Refused(Exception):
    pass


def git_dir(worktree):
    r = subprocess.run(["git", "-C", worktree, "rev-parse", "--absolute-git-dir"],
                       capture_output=True, text=True, timeout=20)
    if r.returncode != 0:
        raise OSError("not a git worktree: %s (%s)" % (worktree, r.stderr.strip()))
    return r.stdout.strip()


def worktrees(cwd):
    """The paths of every worktree of the repository at cwd (git worktree list -z)."""
    r = subprocess.run(["git", "-C", cwd, "worktree", "list", "--porcelain", "-z"],
                       capture_output=True, text=True, timeout=20)
    if r.returncode != 0:
        raise OSError("git worktree list failed: " + r.stderr.strip())
    return [f[len("worktree "):] for f in r.stdout.split("\0") if f.startswith("worktree ")]


def canonical(args):
    """The one form arguments are compared in: slice-build.js canonical()."""
    if not isinstance(args, dict):
        raise ValueError("the arguments are not a JSON object")
    out = {}
    for k, v in args.items():
        if k == "script":
            continue
        if not (v is None or isinstance(v, (str, bool, int, float))):
            raise ValueError("argument %s is not a string, number or boolean" % k)
        out[k] = v
    return json.dumps(out, sort_keys=True, separators=(",", ":"), ensure_ascii=False)


def sha256(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def read_json(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def write(path, text):
    tmp = path + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        f.write(text + "\n")
    os.replace(tmp, path)


def show(args):
    return "\n".join("  %s: %s" % (k, json.dumps(args[k], ensure_ascii=False)) for k in sorted(args))


def differences(approved, given):
    """One line per argument that differs, missing on either side included."""
    out = []
    for k in sorted(set(approved) | set(given)):
        if k == "script":
            continue
        a, g = approved.get(k, "(none)"), given.get(k, "(none)")
        if a != g:
            out.append("%s: approved %s, given %s" % (k, json.dumps(a, ensure_ascii=False), json.dumps(g, ensure_ascii=False)))
    return out


def pending(worktree, args_file):
    args = read_json(args_file)
    text = canonical(args)
    wt = args.get("worktree")
    if not isinstance(wt, str) or os.path.realpath(wt) != os.path.realpath(worktree):
        raise Refused("the arguments name worktree %s, not %s" % (json.dumps(wt), worktree))
    d = git_dir(worktree)
    write(os.path.join(d, PENDING), text)
    if os.path.exists(os.path.join(d, APPROVED)):
        os.remove(os.path.join(d, APPROVED))
    print("pending slice-build arguments for %s:\n%s" % (worktree, show(json.loads(text))))
    print("to approve them for one run, the user types: ! make approve")


def approve(worktree, cwd):
    if worktree:
        found = [worktree]
    else:
        found = []
        for wt in worktrees(cwd):
            try:
                if os.path.exists(os.path.join(git_dir(wt), PENDING)):
                    found.append(wt)
            except OSError:
                continue  # a worktree whose directory is gone
        if not found:
            raise Refused("no worktree has pending slice-build arguments (the planner writes them: approve.py pending)")
        if len(found) > 1:
            raise Refused("more than one worktree has pending arguments; name one: make approve WT=<path>\n" +
                          "\n".join("  " + w for w in found))
    d = git_dir(found[0])
    p = os.path.join(d, PENDING)
    if not os.path.exists(p):
        raise Refused("%s has no pending slice-build arguments" % found[0])
    args = read_json(p)
    text = canonical(args)
    os.replace(p, os.path.join(d, APPROVED))
    print("approved for one slice-build run, in %s:\n%s\nsha256 %s" % (found[0], show(json.loads(text)), sha256(text)[:12]))


def check(worktree, args_json, out, again):
    given = json.loads(args_json)
    text = canonical(given)
    if not os.path.isdir(out):
        raise OSError("no out directory: " + out)
    a = os.path.join(git_dir(worktree), APPROVED)
    if os.path.exists(a):
        approved = read_json(a)
        diff = differences(approved, given)
        if diff:
            raise Refused("the run's arguments are not the approved ones (the planner shows the new ones, writes them " +
                          "with approve.py pending, and the user approves them with ! make approve):\n  " + "\n  ".join(diff))
        os.replace(a, os.path.join(out, TAKEN))
        print("APPROVED=" + sha256(canonical(approved)))
        return
    if again:
        prefix = given.get("out")
        if not isinstance(prefix, str) or not prefix:
            raise Refused("no approved arguments for %s, and no out prefix to look under" % worktree)
        here = os.path.realpath(out)
        taken = sorted(p for p in glob.glob(glob.escape(prefix) + "-*/" + TAKEN)
                       if os.path.realpath(os.path.dirname(p)) != here)
        if taken:
            last = taken[-1]  # the names sort by their UTC time
            mark = os.path.join(os.path.dirname(last), AGAIN)
            if not os.path.exists(mark) and canonical(read_json(last)) == text:
                write(mark, out)
                print("APPROVED=" + sha256(text))
                return
    raise Refused("no approved arguments for %s: the planner writes them (approve.py pending) and the user " % worktree +
                  "approves them with ! make approve; an approval serves one run")


def main(argv=None):
    p = argparse.ArgumentParser(description="slice-build arguments approved by the user (docs/CHAIN.md)")
    sub = p.add_subparsers(dest="cmd", required=True)
    s = sub.add_parser("pending")
    s.add_argument("--worktree", required=True)
    s.add_argument("--args", required=True, help="a file holding the arguments object")
    s = sub.add_parser("approve")
    s.add_argument("--worktree", default="")
    s = sub.add_parser("check")
    s.add_argument("--worktree", required=True)
    s.add_argument("--args", required=True, help="the arguments object, as JSON")
    s.add_argument("--out", required=True)
    s.add_argument("--again", choices=["yes", "no"], default="no")
    a = p.parse_args(argv)
    try:
        if a.cmd == "pending":
            pending(a.worktree, a.args)
        elif a.cmd == "approve":
            approve(a.worktree, os.getcwd())
        else:
            check(a.worktree, a.args, a.out, a.again == "yes")
    except Refused as e:
        print("approve: " + str(e), file=sys.stderr)
        return 3
    except (OSError, ValueError, subprocess.SubprocessError) as e:
        print("approve: " + str(e), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())

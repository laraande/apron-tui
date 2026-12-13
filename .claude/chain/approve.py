"""The arguments of a slice-build run, approved by the user for one run.

docs/CHAIN.md, "Starting the workflow": the planner shows the workflow's
arguments and starts the run only on the user's go; after a rebase the
arguments change and need a new go. This script makes that go a file the
preflight checks, written by the user and not by the planner:

  pending --worktree W --args FILE
      The planner, before asking for the go: writes the arguments object
      (JSON in FILE) as the worktree's pending arguments, and removes an
      approval given earlier, which a new object replaces. Prints them
      and their short sha256, which `approve` prints too.
  approve [--worktree W]
      The user, as `! make approve` (a command typed with `!` runs no
      PreToolUse hook; .claude/hooks/approve-gate.py refuses it from
      Claude's own tools): prints the pending arguments and makes them the
      approved ones. Without --worktree, the one worktree of this
      repository that has pending arguments. Typed in the main checkout:
      it refuses to run in a linked worktree, whose Makefile and scripts
      are a branch's (a builder may have changed them).
  check --worktree W --args JSON --out O [--again DIR]
      The preflight, last of its checks: the run's arguments must be the
      approved ones. On a match it moves the approval into O
      (approved-args.json), so it serves one run, and prints
      APPROVED=<sha256>, which the workflow compares with the sha256 of
      its own arguments. A difference is exit 3, naming each argument that
      differs. --again DIR (the workflow's "preflight again", after a
      relay that lost part of the first preflight's output; DIR is the out
      directory that first preflight printed): with no approval left, the
      one DIR took, if it holds these arguments, once.

The files live in the worktree's own git directory (`git rev-parse
--absolute-git-dir`): outside the tree, so the worktree stays clean, and
one per worktree. The arguments are compared in one form: JSON with the
keys sorted and no spaces (slice-build.js canonical()); `script` (trials
only, never a real run's) is left out of it.

Exit codes: 0 done, 2 usage or an unreadable file, 3 refused.
"""

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys

PENDING = "chain-args-pending.json"
APPROVED = "chain-args-approved.json"
CLAIMED = "chain-args-claimed.json"  # an approval check is taking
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


def linked(cwd):
    """Whether cwd is in a linked worktree (its git dir is not the common one)."""
    r = subprocess.run(["git", "-C", cwd, "rev-parse", "--path-format=absolute", "--absolute-git-dir", "--git-common-dir"],
                       capture_output=True, text=True, timeout=20)
    if r.returncode != 0:
        raise OSError("not in a git checkout: %s (%s)" % (cwd, r.stderr.strip()))
    own, common = (os.path.realpath(x) for x in r.stdout.split("\n")[:2])
    return own != common


def read_plain(path):
    """A file's JSON, refusing a link: approve and check read a file only
    this script wrote, never one a link points at that Claude can edit."""
    st = os.lstat(path)
    if os.path.islink(path) or st.st_nlink > 1:
        raise Refused("%s is a link; approve.py writes it itself" % path)
    return read_json(path)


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
    print("pending slice-build arguments for %s:\n%s\nsha256 %s" % (worktree, show(json.loads(text)), sha256(text)[:12]))
    print("to approve them for one run, the user types: ! make approve")


def approve(worktree, cwd):
    if linked(cwd):
        raise Refused("run make approve in the main checkout, not in a linked worktree (its Makefile and approve.py are a branch's)")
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
    text = canonical(read_plain(p))
    write(os.path.join(d, APPROVED), text)
    os.remove(p)
    print("approved for one slice-build run, in %s:\n%s\nsha256 %s" % (found[0], show(json.loads(text)), sha256(text)[:12]))


RUN_DIR = re.compile(r"-[0-9]{8}T[0-9]{6}Z-[A-Za-z0-9]{6}")  # slice-build.js's shape of an out directory


def take(d, out, given, text):
    """Moves the approval in git dir d into out when it holds the given
    arguments: claimed by a rename inside d first (one check takes it),
    then written to out (which may be on another file system) and removed."""
    a, c = os.path.join(d, APPROVED), os.path.join(d, CLAIMED)
    os.replace(a, c)
    try:
        approved = read_plain(c)
        if canonical(approved) != text:
            diff = differences(approved, given) or ["a value differs in type (true and 1, 1.0 and 1)"]
            raise Refused("the run's arguments are not the approved ones (the planner shows the new ones, writes them " +
                          "with approve.py pending, and the user approves them with ! make approve):\n  " + "\n  ".join(diff))
        write(os.path.join(out, TAKEN), text)
    except BaseException:
        os.replace(c, a)
        raise
    os.remove(c)


def check(worktree, args_json, out, again):
    given = json.loads(args_json)
    text = canonical(given)
    if not os.path.isdir(out):
        raise OSError("no out directory: " + out)
    d = git_dir(worktree)
    if os.path.lexists(os.path.join(d, APPROVED)):
        take(d, out, given, text)
        print("APPROVED=" + sha256(text))
        return
    if again:
        prefix = given.get("out")
        first = os.path.realpath(again)
        ok = (isinstance(prefix, str) and prefix and os.path.isdir(again) and first != os.path.realpath(out) and
              os.path.dirname(first) == os.path.realpath(os.path.dirname(prefix)) and
              os.path.basename(first).startswith(os.path.basename(prefix)) and
              RUN_DIR.fullmatch(os.path.basename(first)[len(os.path.basename(prefix)):]))
        last, mark = os.path.join(first, TAKEN), os.path.join(first, AGAIN)
        if ok and os.path.exists(last) and not os.path.lexists(mark) and canonical(read_plain(last)) == text:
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
    s.add_argument("--again", default="", help="the out directory the first preflight printed")
    a = p.parse_args(argv)
    try:
        if a.cmd == "pending":
            pending(a.worktree, a.args)
        elif a.cmd == "approve":
            approve(a.worktree, os.getcwd())
        else:
            check(a.worktree, a.args, a.out, a.again)
    except Refused as e:
        print("approve: " + str(e), file=sys.stderr)
        return 3
    except (OSError, ValueError, subprocess.SubprocessError) as e:
        print("approve: " + str(e), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())

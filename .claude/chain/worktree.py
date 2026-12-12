#!/usr/bin/env python3
"""Make a worktree of this repository, with its submodules, without the network.

Usage:
  worktree.py add <branch> <dir>       a new branch from origin/main, no upstream
  worktree.py scratch <dir> <rev>      a detached checkout of <rev>

Run it from any checkout of the repository (the main one or a worktree);
a relative <dir> is taken from the current directory. Fetch first
(`git fetch origin`): `add` starts from origin/main as this checkout has it.

Each submodule is cloned from the repository's own copy
(<common git dir>/modules/<name>), so no credentials or URL rules are
needed; only a commit that copy lacks comes from the configured URL
(fix_lane.submodules). Then each clone's `origin` is set to the URL in
.gitmodules, so `git submodule update --remote` in the new worktree
still reaches GitHub. The shared config is never written.

Prints the new worktree's path. On a failure after the worktree was made
it is removed again (and, for add, its branch); what can't be removed is
named on stderr. Exit 1 when git refuses (a branch or directory that
exists, a branch already on origin, a rev that is no commit), 2 on a
usage error. Standard library only.
"""

import os
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import fix_lane  # noqa: E402

USAGE = "usage: worktree.py add <branch> <dir> | worktree.py scratch <dir> <rev>"


class UsageError(Exception):
    pass


class Refused(Exception):
    pass


def git(cwd, *args, check=True):
    r = subprocess.run(["git", "-C", cwd, *args], capture_output=True, text=True, env=fix_lane.env())
    if check and r.returncode != 0:
        raise Refused("git %s: %s" % (args[0], (r.stderr or r.stdout).strip()))
    return r


def reset_origins(wt):
    """Point each submodule clone's origin at its .gitmodules URL, in the
    clone only (git submodule sync would write the shared config)."""
    out = git(wt, "config", "-z", "-f", ".gitmodules", "--get-regexp", r"^submodule\..*\.path$", check=False).stdout
    for entry in out.split("\0"):  # -z: "submodule.<name>.path\n<path>\0"
        key, _, path = entry.partition("\n")
        if not key:
            continue
        name = key[len("submodule."):-len(".path")]
        url = git(wt, "config", "-f", ".gitmodules", "--get", "submodule.%s.url" % name, check=False).stdout.strip()
        clone = os.path.join(wt, path)
        if url and os.path.exists(os.path.join(clone, ".git")):
            git(clone, "remote", "set-url", "origin", url)


def make(here, form, a, b):
    """Make the worktree, fill its submodules, and return its path."""
    if form == "add":
        branch, wt = a, b
        if not branch or branch.startswith("-") or \
                git(here, "check-ref-format", "--branch", branch, check=False).returncode != 0:
            raise UsageError("not a branch name: %r" % branch)
        if git(here, "show-ref", "--verify", "--quiet", "refs/heads/" + branch, check=False).returncode == 0:
            raise Refused("branch %s exists" % branch)
        if git(here, "show-ref", "--verify", "--quiet", "refs/remotes/origin/" + branch, check=False).returncode == 0:
            # claimed elsewhere: a new branch from origin/main would diverge from it.
            # A branch deleted on GitHub (merged) stays here until a prune.
            raise Refused("branch %s exists on origin; if it was deleted there, "
                          "run git fetch --prune origin and try again" % branch)
        start = ["--no-track", "-b", branch]
        rev = "origin/main"
    else:
        wt, rev = a, b
        if not rev or rev.startswith("-"):
            raise UsageError("not a rev: %r" % rev)
        sha = git(here, "rev-parse", "--verify", "--quiet", rev + "^{commit}", check=False).stdout.strip()
        if not sha:
            raise Refused("not a commit: %s" % rev)
        start, rev = ["--detach"], sha
    wt = os.path.abspath(wt)
    if os.path.lexists(wt):
        raise Refused("%s exists" % wt)
    git(here, "worktree", "add", "-q", *start, "--", wt, rev)
    try:
        fix_lane.submodules(wt)
        reset_origins(wt)
    except BaseException:
        left = []
        if git(here, "worktree", "remove", "--force", wt, check=False).returncode != 0:
            left.append(wt)
        if form == "add" and git(here, "branch", "-D", branch, check=False).returncode != 0:
            left.append("branch " + branch)
        if left:
            print("worktree.py: could not remove %s; remove it by hand" % " and ".join(left), file=sys.stderr)
        raise
    return wt


def main(argv):
    try:
        if len(argv) != 3 or argv[0] not in ("add", "scratch"):
            raise UsageError("expected add <branch> <dir> or scratch <dir> <rev>")
        print(make(os.getcwd(), *argv))
        return 0
    except UsageError as e:
        print("worktree.py: %s\n%s" % (e, USAGE), file=sys.stderr)
        return 2
    except (Refused, fix_lane.Refused) as e:  # fix_lane.submodules' git
        print("worktree.py: %s" % e, file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

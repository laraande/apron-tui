#!/usr/bin/env python3
"""The numbers of NOTES.md's entries, across main and the open branches.

Usage (in the branch's worktree):
  notes_numbers.py next
  notes_numbers.py check

Two branches that each take "the next free number" of their own NOTES.md
take the same one, and the later to merge renames its entry, tests and
comments. Both commands first run `git fetch` for origin's main and the
open pull requests' heads (`gh pr list`), drafts included.

next: prints the first number (`N181`) above every one in NOTES.md on
main, in the open pull requests and in this machine's worktrees, with
what is not committed there; numbers may be skipped. It reserves nothing:
write the entry at once, so that the next caller sees it. What could not
be read is named on stderr, and the number is then from the rest; exit 2
when not even a local origin/main can be read.

check: HEAD's numbers, run by .claude/hooks/mark-ready.sh. Exit 1 when
two entries (or two Tracker rows) of HEAD's NOTES.md have one number, or
when a number the branch adds is also new on main, or in an open pull
request that is not a draft (asked once the first is clear). A clash with a draft is named and passes:
the draft meets this check before it is marked ready. Exit 2 when git or
gh fails. A branch that adds no number asks neither origin nor gh.

"Adds" and "new" are against the merge base with main. A number is read
from an entry's heading (`### N12. `) or its Tracker row (`| N12 |`),
never from prose. Tests: test_notes_numbers.py (make hooktest). Standard
library only.
"""

import json
import os
import re
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from printsafe import clean  # noqa: E402

ENTRY = re.compile(r"^### N(\d+)\. ", re.MULTILINE)
ROW = re.compile(r"^\| N(\d+) \|", re.MULTILINE)
MAIN = "refs/remotes/origin/main"
OPEN_LIMIT = 200

FIX = ("notes_numbers.py: the branch's author (the planner, for a branch the workflow built) takes a new "
       "number from `python3 -I -B .claude/scripts/notes_numbers.py next` and renames the branch's own "
       "entry, Tracker row, tests and comments; `git grep -n 'N<number>'` lists them.")


class Problem(Exception):
    """A git or gh call that failed, as the line to print."""


def numbers(text):
    """The numbers NOTES.md's text gives to an entry or a Tracker row."""
    return {int(n) for n in ENTRY.findall(text) + ROW.findall(text)}


def duplicates(text):
    """The numbers on more than one entry, or on more than one row."""
    return {int(n) for found in (ENTRY.findall(text), ROW.findall(text)) for n in found if found.count(n) > 1}


def run(*argv):
    name = " ".join(argv[:3] if argv[0] == "gh" else argv[:2])
    try:
        r = subprocess.run(argv, capture_output=True, encoding="utf-8", errors="replace", timeout=120)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise Problem("%s failed: %s" % (name, clean(e, 200))) from None
    if r.returncode != 0:
        raise Problem("%s failed: %s" % (name, clean(" ".join(r.stderr.split()), 200)))
    return r.stdout


def notes_at(rev):
    """NOTES.md at rev, "" when rev has none."""
    if not run("git", "ls-tree", "-z", "--full-tree", rev, "--", "NOTES.md"):
        return ""
    return run("git", "show", rev + ":NOTES.md")


def added(rev):
    """The numbers rev's NOTES.md has and its merge base with main lacks."""
    base = run("git", "merge-base", MAIN, rev).strip()
    return numbers(notes_at(rev)) - numbers(notes_at(base))


def fetch_main():
    run("git", "fetch", "--quiet", "origin", "+refs/heads/main:" + MAIN)


def open_prs():
    """The open pull requests, each one's head commit fetched."""
    out = run("gh", "pr", "list", "--state", "open", "--limit", str(OPEN_LIMIT),
              "--json", "number,isDraft,headRefName,headRefOid")
    try:
        prs = [{"number": int(p["number"]), "draft": bool(p["isDraft"]), "branch": p["headRefName"],
                "head": p["headRefOid"]} for p in json.loads(out)]
    except (ValueError, KeyError, TypeError):
        raise Problem("gh pr list failed: its answer can't be read") from None
    if len(prs) >= OPEN_LIMIT:
        raise Problem("gh pr list failed: %d or more open pull requests" % OPEN_LIMIT)
    if prs:
        run("git", "fetch", "--quiet", "origin", *("refs/pull/%d/head" % p["number"] for p in prs))
    return prs


def worktree_notes():
    """NOTES.md as it is on disk in each worktree that has one."""
    for field in run("git", "worktree", "list", "--porcelain", "-z").split("\0"):
        if field.startswith("worktree "):
            try:
                with open(os.path.join(field[len("worktree "):], "NOTES.md"), encoding="utf-8", errors="replace") as f:
                    yield f.read()
            except OSError:
                continue  # a folder that is gone, or a branch without NOTES.md


def next_number():
    missed = []
    try:
        fetch_main()
    except Problem as e:
        missed.append("main read as last fetched: %s" % e)
    taken = numbers(notes_at(MAIN))
    try:
        for pr in open_prs():
            taken |= numbers(notes_at(pr["head"]))
    except Problem as e:
        missed.append("open pull requests not read: %s" % e)
    for text in worktree_notes():
        taken |= numbers(text)
    for line in missed:
        print("notes_numbers.py: " + line, file=sys.stderr)
    print("N%d" % (max(taken, default=0) + 1))
    return 0


def check():
    # Before anything is asked: a failed fetch must not hide them.
    clashes = ["N%d is on two entries or two Tracker rows of NOTES.md" % n for n in sorted(duplicates(notes_at("HEAD")))]
    drafts = []
    if not clashes and added("HEAD"):
        fetch_main()
        mine = added("HEAD")
        base = run("git", "merge-base", MAIN, "HEAD").strip()
        on_main = numbers(notes_at(MAIN)) - numbers(notes_at(base))
        clashes += ["N%d is also a new entry on main" % n for n in sorted(mine & on_main)]
        branch = run("git", "branch", "--show-current").strip()
        for pr in open_prs():
            if pr["branch"] == branch:
                continue
            for n in sorted(mine & added(pr["head"])):
                if pr["draft"]:
                    drafts.append("N%d is also a new entry in draft #%d, which renames its own if this branch "
                                  "is ready first" % (n, pr["number"]))
                else:
                    clashes.append("N%d is also a new entry in #%d" % (n, pr["number"]))
    for line in drafts + clashes:
        print("notes_numbers.py: " + line, file=sys.stderr)
    if clashes:
        print(FIX, file=sys.stderr)
        return 1
    return 0


def main(argv):
    if argv not in (["next"], ["check"]):
        print("usage: notes_numbers.py next|check", file=sys.stderr)
        return 2
    try:
        return next_number() if argv == ["next"] else check()
    except Problem as e:
        print("notes_numbers.py: %s" % e, file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

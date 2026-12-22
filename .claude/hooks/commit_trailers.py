#!/usr/bin/env python3
"""commit_trailers.py BASE: the branch's commit messages that carry a session link or a Claude co-author line.

The user's instructions forbid a Claude-Session trailer, a claude.ai
session link and a Co-Authored-By line naming Claude in a commit,
whatever an agent's attribution note says
(docs/PROCESS.md, "The builder agent and its limits"). Reads the
message of each commit from the merge base of BASE and HEAD to HEAD
(a merge of main into the branch brings none of main's commits in).
BASE is read as it is locally, without a fetch: `git fetch origin main`
first, or a stale origin/main lets main's own commits into the range
after a merge of main. Prints
`<sha> <subject>: <line>` for each line found and exits 1; exits 0
when there are none, 2 on a usage or git error.

Found: a line whose trailer key is Claude-Session (any case); a
Co-Authored-By line (any case) whose name starts with the word Claude,
with any model name or none, or whose address is at anthropic.com; and
a claude.ai/code/session link anywhere. A co-author line naming a
person passes, except a person whose name starts with the word Claude
(accepted: rare here, and such a commit can name the person another
way); so does prose that names a trailer mid-line, but a prose line
wrapped so that it starts with `Co-Authored-By: Claude` is found.

Run by .claude/hooks/mark-ready.sh on both of its paths; push-gate.py
calls found() on what a `git push` adds and on what a `gh pr create`
opens, and session_links() on a `git commit`'s message. Tests: test_commit_trailers.py and test_push_gate.py (make
hooktest). Standard library only.
"""

import re
import subprocess
import sys

TRAILER = re.compile(r"^\s*claude-session\s*:", re.IGNORECASE)
LINK = re.compile(r"claude\.ai/code/session", re.IGNORECASE)
CO_AUTHOR = re.compile(r"^\s*co-authored-by\s*:\s*(claude\b|.*@anthropic\.com\b)", re.IGNORECASE)


def session_links(message):
    """The lines of message that carry a session trailer or link, or a
    Claude co-author line, stripped."""
    return [line.strip() for line in message.split("\n")
            if TRAILER.match(line) or LINK.search(line) or CO_AUTHOR.match(line)]


FIX = ("The user's instructions forbid them: reword each commit without them, as an amend! commit "
       "that needs no editor (`git commit --allow-empty -m 'amend! <subject>' -m '<new message>'`), "
       "folded by rebase.py, or on a pushed branch whose named commits are not pushed yet "
       "by `git rebase --autosquash origin/<branch>`; a pushed one: ask the user.")


def git(*args, cwd=None):
    return subprocess.run(["git", *args], check=True, capture_output=True, cwd=cwd).stdout


def commits(revs, cwd=None):
    """(sha, message) of each commit `git log revs` lists, from `git log -z`."""
    out = git("log", "-z", "--format=%H%n%B", *revs, "--", cwd=cwd).decode(errors="replace")
    pairs = []
    for entry in out.split("\0"):
        if entry:
            sha, _, message = entry.partition("\n")
            pairs.append((sha, message))
    return pairs


def found(revs, cwd=None):
    """`<sha> <subject>: <line>` for each session link or Claude co-author
    line (session_links) in the messages of the commits `git log revs`
    lists, in cwd. Raises
    subprocess.CalledProcessError when git fails."""
    report = []
    for sha, message in commits(revs, cwd):
        subject = message.split("\n", 1)[0]
        report += ["%s %s: %s" % (sha[:12], subject, line) for line in session_links(message)]
    return report


def main(argv):
    if len(argv) != 2:
        print("usage: commit_trailers.py BASE", file=sys.stderr)
        return 2
    base = argv[1]
    try:
        merge_base = git("merge-base", base, "HEAD").decode().strip()
        report = found([merge_base + "..HEAD"])
    except subprocess.CalledProcessError as e:
        print("commit_trailers.py: git %s failed (is %s a ref?): %s"
              % (e.cmd[1], base, e.stderr.decode(errors="replace").strip()), file=sys.stderr)
        return 2
    for r in report:
        print(r)
    if report:
        print("commit_trailers.py: %d session link(s) or Claude co-author line(s) in the branch's commit messages. %s"
              % (len(report), FIX), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

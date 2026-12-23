#!/usr/bin/env python3
"""history_weeks.py BASE: HISTORY.md entries under a week their change did not land in.

HISTORY.md's rules put an entry in the week its commit landed on main,
weeks starting Monday in Pacific time. The nightly job once got every
date right and still inserted four entries a section too low (#593), so
this compares the file with git instead of trusting the edit.

Does nothing when the branch leaves HISTORY.md as it is at the merge
base of BASE and HEAD. Otherwise every entry of the working tree's file
is checked, not only the added ones: each pull request or commit an
entry links must have landed on BASE from its week's Monday to the
Sunday after. An entry before the first week heading, or one that links
nothing, is reported too.

When a change landed is its commit's committer date on BASE's
first-parent line; the pull request's number comes from the subject,
GitHub's `Merge pull request #N` or a squash merge's ending `(#N)`.
BASE is read as it is locally, without a fetch, so a pull request merged
since the last `git fetch origin main` is reported as not on it. So is
one older than a shallow clone's history.

Prints `HISTORY.md:line: what is wrong` for each and exits 1; exits 0
when there are none, 2 on a usage or git error.

Run by .claude/hooks/mark-ready.sh on both of its paths; tests:
test_history_weeks.py (make hooktest). Standard library only.
"""

import datetime
import os
import re
import subprocess
import sys

HISTORY = "HISTORY.md"
WEEK = re.compile(r"^## Week of (\d{4}-\d{2}-\d{2})\s*$")
ENTRY = re.compile(r"^- \*\*")
# The links that end an entry; one to another repository is no evidence.
LINK = re.compile(r"\]\(https://github\.com/laraande/apron-tui/(?:pull/(\d+)|commit/([0-9a-f]{7,40}))\)")
MERGED = re.compile(r"^Merge pull request #(\d+) |\(#(\d+)\)$")


def git(*args):
    # Weeks are in Pacific time, whatever the machine's zone.
    env = {**os.environ, "TZ": "America/Los_Angeles"}
    return subprocess.run(["git", *args], check=True, capture_output=True, env=env).stdout.decode(errors="replace")


def landed(base):
    """(pull request number -> date, commit hash -> date) of base's first-parent line."""
    prs, commits = {}, {}
    log = git("log", "-z", "--first-parent", "--format=%H %cd %s", "--date=short-local", base)
    for record in log.split("\0"):
        if not record:
            continue
        commit, day, subject = record.split(" ", 2)
        date = datetime.date.fromisoformat(day)
        commits[commit] = date
        m = MERGED.search(subject)
        if m:
            # The log is newest first: keep the newest landing.
            prs.setdefault(int(m.group(1) or m.group(2)), date)
    return prs, commits


def problems(text, prs, commits):
    """The (line number, message) of each entry of text that is not in its changes' week."""
    out = []
    week = None
    in_comment = False  # the rules at the top, whose examples look like entries
    for i, line in enumerate(text.split("\n"), 1):
        if in_comment or line.startswith("<!--"):
            in_comment = "-->" not in line
            continue
        m = WEEK.match(line)
        if m:
            try:
                week = datetime.date.fromisoformat(m.group(1))
            except ValueError:
                week = None
            if week is None or week.weekday() != 0:
                out.append((i, "the week of %s does not start on a Monday" % m.group(1)))
            continue
        if not ENTRY.match(line):
            continue
        if week is None:
            out.append((i, "an entry under no week"))
            continue
        links = LINK.findall(line)
        if not links:
            out.append((i, "an entry that links no pull request or commit"))
        for pr, commit in links:
            if pr:
                name, date = "#" + pr, prs.get(int(pr))
            else:
                name = commit
                date = next((d for c, d in commits.items() if c.startswith(commit)), None)
            if date is None:
                out.append((i, "%s is not on the base's first-parent line (fetch it?)" % name))
                continue
            right = date - datetime.timedelta(days=date.weekday())
            if right != week:
                out.append((i, "%s landed on %s: it belongs in the week of %s, not %s" % (name, date, right, week)))
    return out


def main(argv):
    if len(argv) != 2:
        print("usage: history_weeks.py BASE", file=sys.stderr)
        return 2
    base = argv[1]
    try:
        os.chdir(git("rev-parse", "--show-toplevel").strip())
        merge_base = git("merge-base", base, "HEAD").strip()
        if not git("diff", "--name-only", merge_base, "--", HISTORY) or not os.path.exists(HISTORY):
            return 0
        prs, commits = landed(base)
    except subprocess.CalledProcessError as e:
        print("history_weeks.py: git %s failed (is %s a ref?): %s"
              % (e.cmd[1], base, e.stderr.decode(errors="replace").strip()), file=sys.stderr)
        return 2
    with open(HISTORY, encoding="utf-8", errors="replace", newline="") as f:
        report = problems(f.read(), prs, commits)
    for n, what in report:
        print("%s:%d: %s" % (HISTORY, n, what))
    if report:
        print("history_weeks.py: %d problem(s): an entry goes in the week its change landed on main "
              "(HISTORY.md's rules, step 4)" % len(report), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

#!/usr/bin/env python3
"""Which pull request merges next, and what the session watching #n does now
(CONTRIBUTING.md, "Pull requests and CI", holds the rule).

    next_pr.py <n>

The ruleset on main refuses a branch behind it, so each merge leaves every
other open PR behind. Only one is updated at a time: the maintainer accepts
a PR by turning on its auto-merge, and the queue is the accepted PRs into
main, the first accepted first, without drafts and those with a failed
check. Prints one line, a word and a PR's number (- for none):

    gone n     #n is not open
    red n      #n has a failed check: its session fixes it
    fix n      #n conflicts with main and it is its turn: its session merges
               main in. An accepted one's turn is when it is the first of
               the queue; another's, when the queue is empty
    update m   #m is next and behind main, or has no checks (none ran: it
               was pushed in conflict; GitHub then doesn't say behind): any
               session updates it (`gh pr update-branch m`, which does
               nothing to one that is up to date)
    unknown m  GitHub has not worked out yet whether #m conflicts: ask again
               in some seconds
    wait m     nothing to do for now; #m is next

Next is the first of the queue that does not conflict: one in conflict is
passed over, so it holds up no PR that could merge. A PR not accepted is
left behind main.

Read only: one `gh pr list`. Exit 0 with a line, 1 when the list could not
be read (no line: wait and ask again), 2 on a usage error. Used by the
merge watch (the pr-ready skill, step 5) and by maintain.py.
"""

import json
import subprocess
import sys

FIELDS = "number,isDraft,mergeable,mergeStateStatus,statusCheckRollup,autoMergeRequest,baseRefName"
LIMIT = 200
RED = {"FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "ERROR"}


def ci_state(rollup):
    """A PR's checks as one word: no checks, red, running or green. Of a
    check that ran more than once on the commit only the newest run counts,
    as in `gh pr checks`; one not finished is the newest."""
    if not rollup:
        return "no checks"
    newest = {}
    for c in rollup:
        key = c.get("workflowName"), c.get("name") or c.get("context")
        waits = c.get("__typename") != "StatusContext" and c.get("status") != "COMPLETED"
        rank = waits, c.get("startedAt") or ""
        if key not in newest or rank >= newest[key][0]:
            newest[key] = rank, c
    running = False
    for _, c in newest.values():
        if c.get("__typename") == "StatusContext":
            state = c.get("state") or ""
            if state in RED:
                return "red"
            running = running or state in ("PENDING", "EXPECTED")
        else:
            if (c.get("conclusion") or "") in RED:
                return "red"
            running = running or c.get("status") != "COMPLETED"
    return "running" if running else "green"


def accepted(p):
    """The maintainer turned on auto-merge."""
    return bool(p.get("autoMergeRequest"))


def conflicts(p):
    return p.get("mergeable") == "CONFLICTING"


def unknown(p):
    return p.get("mergeable") not in ("MERGEABLE", "CONFLICTING")


def queue(prs):
    """The accepted PRs that can take a turn, the first accepted first."""
    live = [p for p in prs if accepted(p) and not p.get("isDraft") and p.get("baseRefName", "main") == "main"
            and ci_state(p.get("statusCheckRollup")) != "red"]
    return sorted(live, key=lambda p: (p["autoMergeRequest"].get("enabledAt") or "", p["number"]))


def decide(prs, n):
    """(word, number or None) for the session watching #n, from the open PRs."""
    mine = next((p for p in prs if p["number"] == n), None)
    if mine is None:
        return "gone", n
    if ci_state(mine.get("statusCheckRollup")) == "red":
        return "red", n
    q = queue(prs)
    if conflicts(mine) and (q[0] is mine if q else True):
        return "fix", n
    nxt = next((p for p in q if not conflicts(p)), None)
    if nxt is None:
        if not q and unknown(mine):
            return "unknown", n
        return "wait", q[0]["number"] if q else None
    if unknown(nxt):
        return "unknown", nxt["number"]
    state = nxt.get("mergeStateStatus")
    behind = state == "BEHIND" or state == "BLOCKED" and ci_state(nxt.get("statusCheckRollup")) == "no checks"
    return "update" if behind else "wait", nxt["number"]


def open_prs():
    """The open PRs, or None when gh could not list them."""
    try:
        r = subprocess.run(["gh", "pr", "list", "--state", "open", "--limit", str(LIMIT), "--json", FIELDS],
                           capture_output=True, text=True, timeout=60)
        prs = json.loads(r.stdout) if r.returncode == 0 else None
    except (OSError, ValueError, subprocess.TimeoutExpired):
        return None
    return prs if isinstance(prs, list) else None


def main(argv):
    if len(argv) != 1 or not (argv[0].isascii() and argv[0].isdigit()):
        print("usage: next_pr.py <number of a pull request>", file=sys.stderr)
        return 2
    prs = open_prs()
    if prs is None:
        print("next_pr.py: could not read the open pull requests", file=sys.stderr)
        return 1
    word, number = decide(prs, int(argv[0]))
    print(word, "-" if number is None else number)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

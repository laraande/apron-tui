#!/usr/bin/env python3
"""What waits on the maintainer, in one view (MAINTAINING.md): the
`maintain` skill's report. Read only: it runs `gh pr list`, `gh api` GETs,
`gh pr view`, `git for-each-ref`, `git grep`, `git archive`, through
worktree.survey, `git worktree list`, `git status` and `git config`, and
`go run ./tools/handcheck stale` (`rex window list` and `gh pr list`),
and changes nothing, here, in rex or on GitHub.

    maintain.py report [--stale-days N] [--rev R]
    maintain.py plan [--rev R]      list 7 alone, for a slice's start

Eight lists:

1. Pull requests ready to merge, in a suggested order: docs-only first
   (only Markdown no line of docs-coupled.txt lists), then by lines changed. Each
   with its CI state, whether it conflicts with main or is behind it
   (the ruleset refuses both; GitHub says behind only once the checks
   passed, so until then the line says it isn't known), its turn among
   the accepted PRs (auto-merge on; next_pr.py), and its Deferred
   section's items, each with the entry it names (a BACKLOG entry, found
   at origin/main or on the PR's branch, a Now entry of the tooling
   backlog, or a known gap: a row of docs/DESIGN.md §9.10) or "no entry
   found".
2. Backlog PRs waiting to be accepted: a `docs(backlog)` title, or
   only docs/BACKLOG.md and its entries (docs/backlog/) changed. One that is no draft has the merge
   state of list 1.
3. Entries waiting on a decision: "(the user decides)" in the title, or
   a **Fix** that starts "the user decides", each with its section and
   **Kind** (bug, feature, enhancement, chore), and the question: that
   Fix, else the entry's What, and any field named for a decision
   ("Also decide").
4. The tooling backlog (docs/TOOLING.md): each Now entry with its size
   and hit count, how many of its at most 5 places Now holds, and the
   number of Parked entries.
5. Stale work: pushed branches with no push for --stale-days (3) days,
   that have no PR, a draft PR, or only a closed or merged one (a
   dropped claim's branch stays until someone deletes it; an open PR
   counts before any other). The last push is GitHub's repository
   activity, asked per branch for the branches old by their last
   commit (a push is never older than the commit it pushed); a branch
   it doesn't show falls back to its last commit's date.
6. Worktrees `make worktree-prune` would offer (worktree.survey): this
   machine's branch worktrees whose PR has merged with nothing left in
   them, a lock left by a session that is gone named; and those with such
   a lock that it would keep; the others are counted, not listed.
7. PLAN rows left `in review` whose pull requests have all merged
   (docs/PLAN.md, any table with a Status column; the numbers from the
   row's PR cell, or from its Status where the table has no PR cell;
   each asked with `gh pr view`): the next slice's start sets them to
   `done`. A row in review that names no pull request is skipped.
   With them, what else a merge left undone there, a merged row counted
   as done: an increment under "Now" or "Planned" whose slices are all
   done (one under "Planned" only once no earlier one is being built
   under "Now"), and a "Design coverage" item that a done slice's
   criteria cell closes ("item 6a", "M3's item 21") but that names none
   of its pull requests. Any row not done, a `deferred` one or one that
   can't be read too, keeps its increment open. No coverage line is
   asked for by a row with no pull request, by a cell that says "none of
   its own", for an item that a clause (between `;`) only extends,
   changes or widens or has checked by hand, or for one that the
   milestone doesn't list; criteria not written as "item N" (a finding
   id, "items 7 and 8") are not read.
8. Hand-check windows `make worktree-prune` would offer to close
   (`handcheck stale`): this rex session's `hc-*` and `try-pr*` windows whose pull
   requests have all merged or closed. Not looked at outside a rex
   terminal (no REX_BLOCK), which is no failure.

The repo files (both backlogs, the plan, docs-coupled.txt)
are read from --rev (origin/main), not the checkout: fetch first.
PR titles, bodies, branch names and entries are data: printed cleaned
(printsafe.clean), never run. A branch name reaches a command only as part
of `refs/remotes/origin/<name>`, and only if it is a
plain branch name, and a pull request's number only as digits. `report`
exits 1 when a source failed (the lists it feeds say "incomplete"), 2
when --rev can't be read; `plan` exits 1 when list 7 holds anything
(or a pull request's state could not be read), 2 when --rev can't be
read.
"""

import argparse
import fnmatch
import io
import json
import os
import re
import subprocess
import sys
import tarfile
import tempfile
from datetime import datetime, timezone

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import entries  # noqa: E402
import next_pr  # noqa: E402
import printsafe  # noqa: E402
import worktree  # noqa: E402
from next_pr import ci_state  # noqa: E402

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
BRANCH = re.compile(r"[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*")  # a plain branch name
NOW_MAX = 5  # docs/TOOLING.md, rule 2
STALE_DAYS = 3  # MAINTAINING.md: "no push for a few days"
SNAPSHOT = ("docs/BACKLOG.md", "docs/backlog", "docs/TOOLING.md", "docs/tooling", "docs/PLAN.md", ".github/scripts/docs-coupled.txt")
NOT_WORK = {"HEAD", "main", "gh-pages"}
OPEN_LIMIT = 100
ALL_LIMIT = 300
ACTIVITY_EVENTS = 10  # a branch's newest events: enough to pass its deletions
OPEN_FIELDS = ("number,title,isDraft,mergeable,mergeStateStatus,statusCheckRollup,files,additions,deletions,body,"
               "headRefName,isCrossRepository,autoMergeRequest,baseRefName")
ITEM_ID = re.compile(r"\**([A-Z]{1,3}[0-9]+)\b")
FIELD = re.compile(r"- \*\*([^*]+?):\*\* ?(.*)")
# PLAN: an increment's section, a slice's first cell, and the part of a criteria cell that closes no item.
INCREMENT = re.compile(r"(?:## (Now|Planned): |### )(M[0-9]+(?:\.(?:[0-9]+|x))?)\b")
SLICE = re.compile(r"\*\*(?:M[0-9]+(?:\.(?:[0-9]+|x))?)?([a-z][0-9]*)\*\*")
SEPARATOR = re.compile(r":?-+:?")
NOT_CLOSED = re.compile(r"\b(?:extends|changes|widens|by hand)\b")


def coupled_patterns(text):
    """docs-coupled.txt's patterns: the first field of a line, # comments and blanks skipped."""
    out = []
    for line in text.splitlines():
        line = line.strip()
        if line and not line.startswith("#"):
            out.append(line.split(None, 1)[0])
    return out


def docs_only(paths, patterns):
    """Archtest alone: some file, every one .md and matching no coupled pattern.

    docs-only.sh also takes a planning file whose line names its tests;
    this ranks such a PR with code, as it runs more than archtest.
    """
    if not paths:
        return False
    for p in paths:
        if not p.endswith(".md") or any(fnmatch.fnmatchcase(p, pat) for pat in patterns):
            return False
    return True


def _paths(pr):
    return [f.get("path", "") for f in pr.get("files") or []]


def is_backlog_pr(pr):
    return (pr.get("title") or "").startswith("docs(backlog)") or (
        bool(_paths(pr)) and all(entries.owns("docs/BACKLOG.md", p) for p in _paths(pr)))


def merge_order(prs, patterns):
    """Open, ready, not-backlog PRs: docs-only first, then smallest, then oldest."""
    ready = [p for p in prs if not p.get("isDraft") and not is_backlog_pr(p)]
    return sorted(ready, key=lambda p: (not docs_only(_paths(p), patterns),
                                        p.get("additions", 0) + p.get("deletions", 0), p["number"]))


ITEM_START = re.compile(r"(?:[-*]|[0-9]+[.)])\s+")


def deferred_items(body):
    """The items of the body's `## Deferred` section: each bullet, numbered item or
    paragraph; [] when it is only "None."; None with no section."""
    lines = (body or "").splitlines()
    start = next((i for i, l in enumerate(lines) if re.match(r"#{2,3}\s+Deferred\b", l)), None)
    if start is None:
        return None
    items, blank = [], True
    for line in lines[start + 1:]:
        if line.startswith("#") or line.startswith("\U0001f916"):
            break
        m = ITEM_START.match(line)
        if m:
            items.append(line[m.end():].strip())
        elif line.strip() and (blank or not items):
            items.append(line.strip())  # a paragraph
        elif line.strip():
            items[-1] += " " + line.strip()
        blank = not line.strip()
    return [] if len(items) == 1 and re.fullmatch(r"None\.?", items[0]) else items


# A Deferred item filed as a known gap names its table (pr-ready step 3).
KNOWN_GAP = re.compile(r"DESIGN(?:\.md)?,?\s+(?:D?§\s*|section\s+)?9\.10\b", re.I)


def backlog_titles(text):
    return [l[4:].strip() for l in text.splitlines() if l.startswith("### ")]


def branch_titles(run, head):
    """The titles of the BACKLOG entries on origin's branch head, a plain branch name."""
    out = run(["git", "grep", "-h", "--max-count=1", "-e", "^# ", "refs/remotes/origin/" + head, "--", "docs/backlog/"])
    return [l[2:].strip() for l in (out or "").splitlines()]


def entry_for(item, titles):
    """The longest BACKLOG title the item names (backticks ignored), or None."""
    plain = item.replace("`", "")
    found = [t for t in titles if t.replace("`", "") in plain]
    return max(found, key=len) if found else None


def _entries(text):
    """(section, title, {field: text}) for each ### entry."""
    section, out = None, []
    field = None
    for line in text.splitlines():
        if line.startswith("## "):
            section, field = line[3:].strip(), None
        elif line.startswith("### "):
            out.append((section, line[4:].strip(), {}))
            field = None
        elif out:
            m = FIELD.match(line)
            if m:
                field = m.group(1)
                out[-1][2][field] = m.group(2).strip()
            elif field and line.startswith("  ") and line.strip():
                out[-1][2][field] += " " + line.strip()
            elif not line.strip() or line.startswith("- "):
                field = None
    return out


def decides(text):
    """(section, title, kind, [(field, text)]) of each entry waiting on the user's decision:
    its Kind (None without one), and its Fix when that starts "the user decides", else
    its What, then each field whose name says decide or decision ("Also decide")."""
    out = []
    for section, title, fields in _entries(text):
        fix = fields.get("Fix", "")
        by_fix = fix.lower().startswith("the user decides")
        if "(the user decides)" not in title and not by_fix:
            continue
        if by_fix:
            q = [("Fix", fix)]
        else:
            what = "What" if "What" in fields else "What goes wrong"
            q = [(what, fields[what])] if what in fields else []
        q += [(k, v) for k, v in fields.items() if k != "Fix" and re.search(r"\bdecid|\bdecision", k, re.I)]
        out.append((section, title, fields.get("Kind") or None, q))
    return out


def tooling(text):
    """([(title, size, hits)] of the Now entries, the number of Parked entries) of the
    tooling backlog's whole text (entries.py). size: S, M or L after the entry's `Size:`, else None; hits:
    the text after its `Hits:` up to a `;` or the sentence's end, else None."""
    now, parked, section = [], 0, None
    for line in text.splitlines():
        if line.startswith("## "):
            section = line[3:].strip()
        elif section == "Now" and line.startswith("### "):
            now.append([line[4:].strip(), []])
        elif section == "Now" and now:
            now[-1][1].append(line.strip())
        elif section == "Parked" and line.startswith("#### "):
            parked += 1
    out = []
    for title, body in now:
        body = " ".join(body)
        size = re.search(r"\bSize: ([SML])\b", body)
        m = re.search(r"\bhits: (.*?)(?:;|\.(?:\s|$)|$)", body, re.I)
        out.append((title, size.group(1) if size else None, m.group(1).strip() if m and m.group(1).strip() else None))
    return out, parked


def _cells(line):
    """A table row's cells; a pipe after a backslash stays in its cell."""
    return [c.strip() for c in re.split(r"(?<!\\)\|", line.strip())[1:-1]]


def in_review(text):
    """(heading, row name, [PR numbers]) of each PLAN table row whose Status starts
    `in review` and that names a pull request: in its PR cell, or in its Status when
    the table has no PR column."""
    out, heading, status, prcol = [], "", None, None
    for line in text.splitlines():
        if not line.startswith("|"):
            status = prcol = None
            if re.match(r"#{2,3} ", line):
                heading = line.lstrip("#").strip()
            continue
        cells = _cells(line)
        if status is None:
            if "Status" in cells:
                status, prcol = cells.index("Status"), cells.index("PR") if "PR" in cells else None
            continue
        if len(cells) <= status or not cells[status].startswith("in review"):
            continue
        where = cells[prcol] if prcol is not None and prcol < len(cells) else "" if prcol is not None else cells[status]
        numbers = re.findall(r"#([0-9]+)", where)
        if numbers:
            out.append((heading, cells[0].replace("**", ""), numbers))
    return out


def slice_rows(text):
    """Each row of the slice tables in PLAN's increment sections: {where: "Now", "Planned" or
    None (under "Done"), heading, inc, id, criteria, status, prs}. A row that is no slice
    ("**(fix)**") has no criteria, and one whose cells don't fit the header no status either."""
    out, section, cols = [], None, None
    for line in text.splitlines():
        if not line.startswith("|"):
            cols = None
            if re.match(r"#{2,3} ", line):
                m = INCREMENT.match(line)
                section = (m.group(1), line.lstrip("#").strip(), m.group(2)) if m else None
            continue
        cells = _cells(line)
        if cols is None:
            cols = cells
            continue
        if section is None or not {"Status", "PR"} <= set(cols) or all(SEPARATOR.fullmatch(x) for x in cells):
            continue
        where, heading, inc = section
        m = SLICE.match(cells[0]) if len(cells) == len(cols) else None
        if not m:
            fits = len(cells) == len(cols)
            out.append({"where": where, "heading": heading, "inc": inc, "id": "", "criteria": "",
                        "status": cells[cols.index("Status")] if fits else "",
                        "prs": re.findall(r"#([0-9]+)", cells[cols.index("PR")]) if fits else []})
            continue
        criteria = next((cells[i] for i, name in enumerate(cols) if name.endswith("criteria")), "")
        out.append({"where": where, "heading": heading, "inc": inc, "id": inc + m.group(1), "criteria": criteria,
                    "status": cells[cols.index("Status")], "prs": re.findall(r"#([0-9]+)", cells[cols.index("PR")])})
    return out


def coverage(text):
    """{(milestone, item): its text} of PLAN's "Design coverage" lists: ("M4", "6a")."""
    out, inside, milestone, key = {}, False, None, None
    for line in text.splitlines():
        if line.startswith("## "):
            inside, key = line.strip() == "## Design coverage", None
        elif inside and line.startswith("### "):
            milestone, key = line[4:].strip(), None
        elif inside:
            m = re.match(r"([0-9]+[a-z]?)\. ", line)
            if m:
                key = (milestone, m.group(1))
                out[key] = line
            elif key and line.startswith(" "):
                out[key] += " " + line.strip()
            else:
                key = None
    return out


def _order(inc):
    """An increment's place: M4.3 before M4.10, M4.x last of M4, then M5."""
    major, _, minor = inc[1:].partition(".")
    return int(major), float("inf") if minor == "x" else int(minor or 0)


def finished(rows, done):
    """The headings of the increments under "Now" and "Planned" whose slices are all
    done(row). One under "Planned" waits for an earlier one under "Now" (docs/PLAN.md, "Two lanes")."""
    left, heads = set(), {}
    for r in rows:
        if r["where"]:
            heads.setdefault(r["heading"], r)
            if not done(r):
                left.add(r["heading"])
    building = [_order(r["inc"]) for h, r in heads.items() if r["where"] == "Now" and h in left]
    return [h for h, r in heads.items()
            if h not in left and not (r["where"] == "Planned" and any(b < _order(r["inc"]) for b in building))]


def open_lines(rows, items, done):
    """(slice id, its PR numbers, item, milestone) where a done(row) slice closes an item whose
    "Design coverage" line names none of its PRs. Skipped: a row with no PR, a cell that says "none of its own", and an
    item only extended, changed, widened or checked by hand, or that the milestone doesn't list."""
    out = []
    for r in rows:
        if not r["prs"] or not done(r) or r["criteria"].startswith("none of its own"):
            continue
        for clause in r["criteria"].split(";"):
            if NOT_CLOSED.search(clause):
                continue
            for m in re.finditer(r"(?:\b(M[0-9]+)'s )?\bitem ([0-9]+[a-z]?)\b", clause):
                milestone = m.group(1) or r["inc"].split(".")[0]
                line = items.get((milestone, m.group(2)))
                if line is not None and not set(r["prs"]) & set(re.findall(r"#([0-9]+)", line)):
                    out.append((r["id"], r["prs"], m.group(2), milestone))
    return out


def plan_rows(run, text):
    """Print what PLAN was not told after a merge: each row left `in review` whose pull
    requests have all merged, each increment whose slices are all done and that is not
    under "Done", and each "Design coverage" line that open_lines finds.
    Returns (1 with any of them else 0, whether a pull request's state could not be read)."""
    c = printsafe.clean
    states, found, failed = {}, 0, False
    for heading, name, numbers in in_review(text):
        for n in numbers:
            if n not in states:
                got = _json(run(["gh", "pr", "view", n, "--json", "state"]))
                states[n] = got.get("state") if isinstance(got, dict) else None
        unread = [n for n in numbers if states[n] is None]
        if unread:
            failed = True
            print("   incomplete: gh pr view failed for %s" % ", ".join("#" + n for n in unread))
        elif all(states[n] == "MERGED" for n in numbers):
            found += 1
            print("   %s, %s: %s merged: set it to `done` (to `in progress` if a part of it is not built yet)" % (
                c(heading, 60), c(name, 60), ", ".join("#" + n for n in numbers)))

    def done(row):
        state = re.split(r"[;,( ]", row["status"], maxsplit=1)[0]
        return state == "done" or (row["status"].startswith("in review") and bool(row["prs"])
                                   and all(states.get(n) == "MERGED" for n in row["prs"]))

    rows = slice_rows(text)
    for heading in finished(rows, done):
        found += 1
        waits = any(r["heading"] == heading and r["status"].startswith("in review") for r in rows)
        print('   %s: every slice is done%s move it to "Done" (docs/PLAN.md, "Keeping it current")' % (
            c(heading, 60), " once the rows above are: then" if waits else ":"))
    for slice_id, prs, item, milestone in open_lines(rows, coverage(text), done):
        found += 1
        print('   %s: no %s at item %s of %s in "Design coverage": mark there what it closed' % (
            slice_id, " or ".join("#" + n for n in prs), item, milestone))
    if not found and not failed:
        print("   none")
    return (1 if found else 0), failed


def _time(s):
    t = printsafe.parse_time(s)
    return t if t is None or t.tzinfo else t.replace(tzinfo=timezone.utc)


def last_push(events):
    """Each branch's newest activity but a deletion, from GitHub's repository activity."""
    out = {}
    for e in events:
        ref = e.get("ref") or ""
        if not ref.startswith("refs/heads/") or e.get("activity_type") == "branch_deletion":
            continue
        t = _time(e.get("timestamp") or "")
        b = ref[len("refs/heads/"):]
        if t and (b not in out or t > out[b]):
            out[b] = t
    return out


def stale(branches, prs, pushes, now, days):
    """(branch, days, what, source) of each branch with no push for `days`, oldest first.
    `what`: no PR, draft #n, closed #n or merged #n; a branch whose newest PR is open
    and ready is list 1's. `source`: push (the activity) or commit (its last commit)."""
    newest = {}
    for p in prs:  # an open PR first (a live claim), then the newest
        if p.get("isCrossRepository"):
            continue  # a fork's branch is not ours, whatever its name
        b = p.get("headRefName")
        rank = (p.get("state") == "OPEN", p["number"])
        if b not in newest or rank > (newest[b].get("state") == "OPEN", newest[b]["number"]):
            newest[b] = p
    out = []
    for b, commit in branches:
        if b in NOT_WORK:
            continue
        p = newest.get(b)
        if p is None:
            what = "no PR"
        elif p.get("state") == "OPEN":
            if not p.get("isDraft"):
                continue
            what = "draft #%d" % p["number"]
        else:
            what = "%s #%d" % ((p.get("state") or "closed").lower(), p["number"])
        if b in pushes:
            when, src = pushes[b], "push"
        else:
            when, src = datetime.fromtimestamp(commit, timezone.utc), "commit"
        age = int((now - when).total_seconds() // 86400)
        if age >= days:
            out.append((b, age, what, src))
    return sorted(out, key=lambda r: (-r[1], r[0]))


def _json(text):
    if text is None:
        return None
    try:
        return json.loads(text)
    except ValueError:
        return None


def _plain_branch(name):
    return bool(name) and not name.startswith("-") and BRANCH.fullmatch(name) is not None


def _read(snap, rel):
    """A file of the snapshot, a backlog with its entries; None without it."""
    try:
        if rel in entries.FOLDERS:
            return entries.tree_text(os.path.join(snap, rel))
        with open(os.path.join(snap, rel), encoding="utf-8") as f:
            return f.read()
    except OSError:
        return None


def merge_state(p, queue):
    """How an open PR stands to main, from GitHub's two fields, and its turn
    in next_pr's `queue` of accepted PRs (CONTRIBUTING.md, "Pull requests and CI")."""
    conflict = next_pr.conflicts(p)
    behind = p.get("mergeStateStatus") == "BEHIND"
    if conflict:
        state = "conflicts with main"
    elif behind:
        state = "behind main"
    elif p.get("mergeable") != "MERGEABLE":
        state = "conflicts unknown (GitHub still checking)"
    elif p.get("mergeStateStatus") in ("CLEAN", "UNSTABLE", "HAS_HOOKS"):
        state = "merges cleanly"
    else:
        state = "no conflict; behind main or not: known once ci is green"  # BLOCKED hides it
    if not next_pr.accepted(p):
        if conflict:
            return state + ": its session fixes it once no accepted PR waits"
        return state + (": updated once you accept it (auto-merge)" if behind else "")
    if p not in queue:
        red = ci_state(p.get("statusCheckRollup")) == "red"
        return state + ", accepted, but not in the queue: " + ("ci is red" if red else "a draft, or not into main")
    if conflict:
        return state + (", accepted: its session's turn to fix it (none watching: it needs you)" if p is queue[0]
                        else ", accepted: waits its turn")
    first = next(q for q in queue if not next_pr.conflicts(q))
    return state + (", accepted: next to merge" if p is first else ", accepted: waits its turn")


def report(run, snap, now, days, worktrees=None, windows=None):
    """Print the lists (7, and 8 when `windows` is given). `run(argv)` returns a command's stdout, or None on failure;
    `snap` holds the repo files (SNAPSHOT) as --rev has them; `worktrees()`
    returns worktree.survey's list, or None on failure (no list 6 when not given);
    `windows()` returns _windows' pair (no list 8 when not given)."""
    failed = False
    c = printsafe.clean
    backlog = _read(snap, "docs/BACKLOG.md") or ""
    tools_text = _read(snap, "docs/TOOLING.md")
    tools_now, tools_parked = tooling(tools_text or "")
    titles = backlog_titles(backlog) + [t for t, _, _ in tools_now]
    patterns = coupled_patterns(_read(snap, ".github/scripts/docs-coupled.txt") or "")
    open_prs = _json(run(["gh", "pr", "list", "--state", "open", "--limit", str(OPEN_LIMIT), "--json", OPEN_FIELDS]))
    if not isinstance(open_prs, list):
        failed, open_prs = True, None
    queue = next_pr.queue(open_prs or [])
    at_limit = "   (the first %d open PRs: there may be more)" % OPEN_LIMIT
    # An entry may be drafted in an open backlog PR (MAINTAINING.md): its titles count.
    pending = []
    for p in open_prs or []:
        head = p.get("headRefName") or ""
        if is_backlog_pr(p) and not p.get("isCrossRepository") and _plain_branch(head):
            pending += branch_titles(run, head)

    print("1. Ready to merge, in a suggested order (docs-only, then smallest)")
    if open_prs is None:
        print("   incomplete: gh pr list failed")
    else:
        ready = merge_order(open_prs, patterns)
        if not ready:
            print("   none")
        if len(open_prs) >= OPEN_LIMIT:
            print(at_limit)
        for p in ready:
            kind = "docs-only" if docs_only(_paths(p), patterns) else "code or tooling"
            print("   #%d %s" % (p["number"], c(p.get("title", ""), 90)))
            print("      %s, +%d/-%d, ci %s, %s" % (kind, p.get("additions", 0), p.get("deletions", 0),
                                                   ci_state(p.get("statusCheckRollup")), merge_state(p, queue)))
            items = deferred_items(p.get("body"))
            if items is None:
                print("      no Deferred section")
                continue
            if not items:
                print("      deferred: none")
                continue
            head = p.get("headRefName") or ""
            more = []
            if _plain_branch(head) and not p.get("isCrossRepository"):  # a fork's name may match ours
                more = branch_titles(run, head)
            for n, item in enumerate(items, 1):
                m = ITEM_ID.match(item)
                label = m.group(1) if m else "item %d" % n
                t = entry_for(item, titles + more + pending)
                if re.match(r"None\b", item):  # "None. Out of scope: ..." is a note, not a bug
                    print("      note: %s" % c(item, 90))
                elif t:
                    print('      %s: entry "%s"' % (label, c(t, 90)))
                elif KNOWN_GAP.search(item):
                    print("      %s: known gap, DESIGN §9.10" % label)
                else:
                    print("      %s: no entry found (%s)" % (label, c(item, 90)))

    print()
    print("2. Backlog PRs waiting to be accepted")
    if open_prs is None:
        print("   incomplete: gh pr list failed")
    else:
        bl = [p for p in open_prs if is_backlog_pr(p)]
        if not bl:
            print("   none")
        if len(open_prs) >= OPEN_LIMIT:
            print(at_limit)
        for p in sorted(bl, key=lambda p: p["number"]):
            print("   #%d %s (+%d/-%d, ci %s%s)" % (p["number"], c(p.get("title", ""), 90), p.get("additions", 0),
                                                  p.get("deletions", 0), ci_state(p.get("statusCheckRollup")),
                                                  ", draft" if p.get("isDraft") else ", " + merge_state(p, queue)))

    print()
    print("3. Waiting on your decision (BACKLOG)")
    d = decides(backlog)
    if not d:
        print("   none")
    for section, title, kind, q in d:
        print("   %s (%s, %s)" % (c(title, 90), c(section or "-", 40), c(kind or "no kind", 20)))
        for k, v in q:
            print("      %s: %s" % (c(k, 30), c(v, 160)))

    print()
    print("4. Tooling backlog (docs/TOOLING.md)")
    if tools_text is None:
        failed = True
        print("   incomplete: no docs/TOOLING.md")
    else:
        for title, size, hits in tools_now:
            print("   %s [%s; hits: %s]" % (c(title, 90), size or "no size", c(hits or "none recorded", 60)))
        print("   Now: %d of at most %d%s" % (len(tools_now), NOW_MAX,
                                             ": over its limit" if len(tools_now) > NOW_MAX else ""))
        print("   Parked: %d" % tools_parked)

    print()
    print("5. Stale: no push for %d days or more" % days)
    refs = run(["git", "for-each-ref", "--format=%(refname:lstrip=3)%00%(committerdate:unix)", "refs/remotes/origin"])
    all_prs = _json(run(["gh", "pr", "list", "--state", "all", "--limit", str(ALL_LIMIT),
                         "--json", "number,headRefName,state,isDraft,isCrossRepository"]))
    if refs is None or not isinstance(all_prs, list):
        failed = True
        print("   incomplete: %s failed" % ("git for-each-ref" if refs is None else "gh pr list"))
    else:
        branches = []
        for line in refs.splitlines():
            name, _, t = line.partition("\x00")
            if t.isdigit():
                branches.append((name, int(t)))
        # The activity pages by cursor and 100 events cover hours, so ask per branch, and
        # only for those old by their last commit: a push is never older than its commit.
        events, no_activity = [], False
        for name, t in branches:
            if name in NOT_WORK or (now.timestamp() - t) < days * 86400 or not _plain_branch(name):
                continue
            got = _json(run(["gh", "api", "repos/{owner}/{repo}/activity?ref=refs/heads/%s&per_page=%d"
                             % (name, ACTIVITY_EVENTS)]))
            if not isinstance(got, list):
                no_activity = True
                break  # one failure makes the list incomplete; don't wait on the rest
            events.extend(got)
        rows5 = stale(branches, all_prs, last_push(events), now, days)
        if no_activity:
            failed = True
            print("   incomplete: gh api activity failed; ages from last commits")
        if len(all_prs) >= ALL_LIMIT:
            print("   (PRs read: the newest %d; an older branch may show no PR)" % ALL_LIMIT)
        if not rows5:
            print("   none")
        for b, age, what, src in rows5:
            print("   %s: %dd since its last %s, %s" % (c(b, 60), age, src, what))
    if worktrees is not None:
        print()
        print("6. Worktrees make worktree-prune would offer (PR merged, nothing left), and others locked by a session that is gone")
        got = worktrees()
        if got is None:
            failed = True
            print("   incomplete: git worktree list failed")
        else:
            offer = [w for w in got if not w["reasons"]]
            gone = ", locked by a session that is gone"
            left = [w for w in got if w["reasons"] and w.get("lock") == "gone"]
            if not offer and not left:
                print("   none")
            for w in offer:
                print("   %s: %s, #%d merged%s" % (c(w["path"], 80), c(w["branch"], 60), w["pr"],
                                                   gone if w.get("lock") == "gone" else ""))
            gh_failed = [w for w in got if any(r.startswith("gh ") for r in w["reasons"])]
            if gh_failed:
                failed = True
                print("   incomplete: gh failed for %d worktree(s)" % len(gh_failed))
            for w in left:
                print("   %s: %s%s, kept (make worktree-prune says why)" % (c(w["path"], 80), c(w["branch"], 60), gone))
            kept = len([w for w in got if w["reasons"] and w not in gh_failed and w not in left])
            if kept:
                print("   (%d other branch worktree(s) kept: make worktree-prune says why)" % kept)
    print()
    print("7. PLAN rows left `in review` whose PR merged, and what else a merge left undone there (the next slice's start does it)")
    plan = _read(snap, "docs/PLAN.md")
    if plan is None:
        failed = True
        print("   incomplete: no docs/PLAN.md")
    elif plan_rows(run, plan)[1]:
        failed = True
    if windows is not None:
        print()
        print("8. Hand-check windows of merged or closed PRs (make worktree-prune offers to close them)")
        kind, got = windows()
        if kind == "lines":
            for line in got:
                print("   %s" % c(line, 100))
        elif kind == "skipped":
            print("   not looked at: %s" % c(got, 100))
        else:
            failed = True
            print("   incomplete: %s" % c(got, 100))
    if failed:
        print()
        print("Some sources failed: the lists marked incomplete are partial.")
    return 1 if failed else 0


def _run(argv):
    try:
        r = subprocess.run(argv, cwd=REPO, capture_output=True, encoding="utf-8", errors="replace", timeout=120)
    except (OSError, subprocess.TimeoutExpired):
        return None
    return r.stdout if r.returncode == 0 else None


def _worktrees():
    try:
        return worktree.survey(REPO)
    except worktree.Refused:
        return None


def _windows():
    """`handcheck stale`'s lines, as ("lines", [...]); ("skipped", why)
    outside a rex terminal; ("failed", its error) when it fails. gh runs
    without GH_TOKEN, as in make worktree-prune."""
    if not os.environ.get("REX_BLOCK"):
        return "skipped", "not in a rex terminal"
    env = {k: v for k, v in os.environ.items() if k != "GH_TOKEN"}
    try:
        r = subprocess.run(["go", "run", "./tools/handcheck", "stale"], cwd=REPO, capture_output=True,
                           encoding="utf-8", errors="replace", timeout=300, env=env)
    except (OSError, subprocess.TimeoutExpired) as e:
        return "failed", "handcheck stale: %s" % e
    if r.returncode != 0:
        # go run adds its own "exit status N" line after the program's error.
        lines = [line for line in (r.stderr or r.stdout).splitlines()
                 if line.strip() and not re.fullmatch(r"exit status \d+", line.strip())]
        return "failed", "; ".join(lines) or "handcheck stale: exit %d" % r.returncode
    return "lines", [line for line in r.stdout.splitlines() if line.strip()]


def snapshot(rev, into):
    """Extract those of SNAPSHOT's paths that `rev` has (one from before the backlogs'
    entries were files lacks their folders) into `into`; False when git can't."""
    try:
        r = subprocess.run(["git", "ls-tree", "-z", "--name-only", "--full-tree", rev, "--"] + list(SNAPSHOT),
                           cwd=REPO, capture_output=True, timeout=120)
        paths = [p for p in os.fsdecode(r.stdout).split("\0") if p]
        if r.returncode != 0 or not paths:
            return False
        r = subprocess.run(["git", "archive", "--format=tar", rev, "--"] + paths,
                           cwd=REPO, capture_output=True, timeout=120)
    except (OSError, subprocess.TimeoutExpired):
        return False
    if r.returncode != 0:
        return False
    with tarfile.open(fileobj=io.BytesIO(r.stdout)) as tar:
        tar.extractall(into, filter="data")
    return True


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    sub = p.add_subparsers(dest="cmd", required=True)
    s = sub.add_parser("report")
    s.add_argument("--stale-days", type=int, default=STALE_DAYS)
    s.add_argument("--rev", default="origin/main")
    s = sub.add_parser("plan")
    s.add_argument("--rev", default="origin/main")
    a = p.parse_args(argv)
    if a.rev.startswith("-"):
        print("--rev must be a revision, not an option")
        return 2
    with tempfile.TemporaryDirectory() as snap:
        if not snapshot(a.rev, snap):
            print("can't read %s's files: run `git fetch origin` first" % printsafe.clean(a.rev, 60))
            return 2
        if a.cmd == "plan":
            plan = _read(snap, "docs/PLAN.md")
            if plan is None:
                print("no docs/PLAN.md at %s" % printsafe.clean(a.rev, 60))
                return 2
            found, failed = plan_rows(_run, plan)
            return 1 if found or failed else 0
        return report(_run, snap, datetime.now(timezone.utc), a.stale_days, _worktrees, _windows)


if __name__ == "__main__":
    sys.exit(main())

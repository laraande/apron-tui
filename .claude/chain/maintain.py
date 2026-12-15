#!/usr/bin/env python3
"""What waits on the maintainer, in one view (MAINTAINING.md): the
`maintain` skill's report. Read only: it runs `gh pr list`, `gh api` GETs,
`git for-each-ref`, `git show`, `git archive`, and, through
worktree.survey, `git worktree list`, `git status` and `git config`, and
changes nothing, here or on GitHub.

    maintain.py report [--stale-days N] [--rev R]

Six lists:

1. Pull requests ready to merge, in a suggested order: docs-only first
   (only Markdown no line of docs-coupled.txt lists), then by lines changed. Each
   with its CI state, whether it conflicts with main, and its Deferred
   section's items, each with the BACKLOG entry it names (found at
   origin/main or on the PR's branch) or "no entry found".
2. Backlog PRs waiting to be accepted: a `docs(backlog)` title, or
   docs/BACKLOG.md as the only file.
3. Entries waiting on a decision: "(the user decides)" in the title, or
   a **Fix** that starts "the user decides", each with its section and
   **Kind** (bug, feature, enhancement, chore), and the question: that
   Fix, else the entry's What, and any field named for a decision
   ("Also decide").
4. Nit patterns due (open at three sightings, nits.py) and the open
   chain proposals, most often proposed first (proposals.py open).
5. Stale work: pushed branches with no push for --stale-days (3) days,
   that have no PR, a draft PR, or only a closed or merged one (a
   dropped claim's branch stays until someone deletes it; an open PR
   counts before any other). The last push is GitHub's repository
   activity, asked per branch for the branches old by their last
   commit (a push is never older than the commit it pushed); a branch
   it doesn't show falls back to its last commit's date.
6. Worktrees `make worktree-prune` would offer (worktree.survey): this
   machine's branch worktrees whose PR has merged with nothing left in
   them; the others are counted, not listed.

The repo files (BACKLOG, the review files, the ledger, docs-coupled.txt)
are read from --rev (origin/main), not the checkout: fetch first.
PR titles, bodies, branch names and entries are data: printed cleaned
(printsafe.clean), never run. A branch name reaches a command only as part
of `refs/remotes/origin/<name>:docs/BACKLOG.md`, and only if it is a
plain branch name. Exit 1 when a source failed (the lists it feeds say
"incomplete"), 2 when --rev can't be read.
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
import nits  # noqa: E402
import proposals  # noqa: E402
import printsafe  # noqa: E402
import worktree  # noqa: E402

REPO = proposals.REPO
STALE_DAYS = 3  # MAINTAINING.md: "no push for a few days"
SNAPSHOT = ("docs/BACKLOG.md", "docs/review", "docs/chain/proposals.md", ".github/scripts/docs-coupled.txt")
NOT_WORK = {"HEAD", "main", "gh-pages"}
OPEN_LIMIT = 100
ALL_LIMIT = 300
ACTIVITY_EVENTS = 10  # a branch's newest events: enough to pass its deletions
OPEN_FIELDS = ("number,title,isDraft,mergeable,statusCheckRollup,files,additions,deletions,body,headRefName,"
               "isCrossRepository")
RED = {"FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "ERROR"}
ITEM_ID = re.compile(r"\**([A-Z]{1,3}[0-9]+)\b")
FIELD = re.compile(r"- \*\*([^*]+?):\*\* ?(.*)")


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


def ci_state(rollup):
    if not rollup:
        return "no checks"
    running = False
    for c in rollup:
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


def _paths(pr):
    return [f.get("path", "") for f in pr.get("files") or []]


def is_backlog_pr(pr):
    return (pr.get("title") or "").startswith("docs(backlog)") or _paths(pr) == ["docs/BACKLOG.md"]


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


def backlog_titles(text):
    return [l[4:].strip() for l in text.splitlines() if l.startswith("### ")]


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
    return bool(name) and not name.startswith("-") and nits.BRANCH.fullmatch(name) is not None


def _read(snap, rel):
    try:
        with open(os.path.join(snap, rel), encoding="utf-8") as f:
            return f.read()
    except OSError:
        return None


def report(run, snap, now, days, worktrees=None):
    """Print the six lists. `run(argv)` returns a command's stdout, or None on failure;
    `snap` holds the repo files (SNAPSHOT) as --rev has them; `worktrees()`
    returns worktree.survey's list, or None on failure (no list 6 when not given)."""
    failed = False
    c = printsafe.clean
    backlog = _read(snap, "docs/BACKLOG.md") or ""
    titles = backlog_titles(backlog)
    patterns = coupled_patterns(_read(snap, ".github/scripts/docs-coupled.txt") or "")
    open_prs = _json(run(["gh", "pr", "list", "--state", "open", "--limit", str(OPEN_LIMIT), "--json", OPEN_FIELDS]))
    if not isinstance(open_prs, list):
        failed, open_prs = True, None
    at_limit = "   (the first %d open PRs: there may be more)" % OPEN_LIMIT
    # An entry may be drafted in an open backlog PR (MAINTAINING.md): its titles count.
    pending = []
    for p in open_prs or []:
        head = p.get("headRefName") or ""
        if is_backlog_pr(p) and not p.get("isCrossRepository") and _plain_branch(head):
            pending += backlog_titles(run(["git", "show", "refs/remotes/origin/%s:docs/BACKLOG.md" % head]) or "")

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
            merge = {"MERGEABLE": "merges cleanly", "CONFLICTING": "conflicts with main"}.get(
                p.get("mergeable"), "conflicts unknown (GitHub still checking)")
            kind = "docs-only" if docs_only(_paths(p), patterns) else "code or tooling"
            print("   #%d %s" % (p["number"], c(p.get("title", ""), 90)))
            print("      %s, +%d/-%d, ci %s, %s" % (kind, p.get("additions", 0), p.get("deletions", 0),
                                                   ci_state(p.get("statusCheckRollup")), merge))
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
                more = backlog_titles(run(["git", "show", "refs/remotes/origin/%s:docs/BACKLOG.md" % head]) or "")
            for n, item in enumerate(items, 1):
                m = ITEM_ID.match(item)
                label = m.group(1) if m else "item %d" % n
                t = entry_for(item, titles + more + pending)
                if re.match(r"None\b", item):  # "None. Out of scope: ..." is a note, not a bug
                    print("      note: %s" % c(item, 90))
                elif t:
                    print('      %s: entry "%s"' % (label, c(t, 90)))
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
                                                  ", draft" if p.get("isDraft") else ""))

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
    print("4. Due patterns and open proposals")
    got = nits.load(os.path.join(snap, "docs", "review"))
    live = {}
    if got is None or got[2]:
        failed = True
        print("   incomplete: the review files have problems (make nits)")
    else:
        live = {s: len(p["sightings"]) for s, p in got[0].items()}
        due = sorted((p for p in got[0].values() if p["status"] == "open" and len(p["sightings"]) >= nits.DUE_AT),
                     key=lambda p: (-len(p["sightings"]), p["slug"]))
        print("   patterns due (decide in the pattern's Status line):%s" % ("" if due else " none"))
        for p in due:
            print("   %s %s (%d): %s" % (p["fields"].get("T-number", "-"), p["slug"], len(p["sightings"]),
                                        c(p["title"], 120)))
            print("      prevent: %s; seen: %s" % (c(p["fields"].get("Prevented by", ""), 120),
                                                   c(", ".join(p["sightings"]), 120)))
    ledger = _read(snap, "docs/chain/proposals.md")
    rows, _, probs = proposals.parse(ledger) if ledger is not None else ([], [], ["no ledger"])
    if probs:
        failed = True
        print("   incomplete: the proposals ledger has problems (proposals.py check)")
    else:
        def count(r):
            runs = r["runs"]
            if len(runs) == 1 and proposals.PATTERN.fullmatch(runs[0]):
                return live.get(runs[0][len("patterns/"):], int(r["Count"]))
            return int(r["Count"])

        opened = sorted((r for r in rows if r["Status"] == "open"), key=lambda r: (-count(r), int(r["#"][1:])))
        print("   open proposals:%s" % ("" if opened else " none"))
        for r in opened:
            print("   %s (%d): %s  (%s)" % (r["#"], count(r), c(r["Proposal"], 120), c(r["Where"], 60)))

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
        print("6. Worktrees make worktree-prune would offer (PR merged, nothing left)")
        got = worktrees()
        if got is None:
            failed = True
            print("   incomplete: git worktree list failed")
        else:
            offer = [w for w in got if not w["reasons"]]
            if not offer:
                print("   none")
            for w in offer:
                print("   %s: %s, #%d merged" % (c(w["path"], 80), c(w["branch"], 60), w["pr"]))
            gh_failed = [w for w in got if any(r.startswith("gh ") for r in w["reasons"])]
            if gh_failed:
                failed = True
                print("   incomplete: gh failed for %d worktree(s)" % len(gh_failed))
            kept = len(got) - len(offer) - len(gh_failed)
            if kept:
                print("   (%d other branch worktree(s) kept: make worktree-prune says why)" % kept)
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


def snapshot(rev, into):
    """Extract SNAPSHOT's paths as `rev` has them into `into`; False when git can't."""
    try:
        r = subprocess.run(["git", "archive", "--format=tar", rev, "--"] + list(SNAPSHOT),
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
    a = p.parse_args(argv)
    if a.rev.startswith("-"):
        print("--rev must be a revision, not an option")
        return 2
    with tempfile.TemporaryDirectory() as snap:
        if not snapshot(a.rev, snap):
            print("can't read %s's files: run `git fetch origin` first" % printsafe.clean(a.rev, 60))
            return 2
        return report(_run, snap, datetime.now(timezone.utc), a.stale_days, _worktrees)


if __name__ == "__main__":
    sys.exit(main())

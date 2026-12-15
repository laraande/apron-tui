#!/usr/bin/env python3
"""Nit patterns and their sightings (CONTRIBUTING.md, "Review standards
and nits"): every nit a review finds, fixed, dropped or deferred, is
tagged with a pattern, so a nit that keeps coming back is proposed for
STANDARDS.md or as a chain proposal. Read only: pr-ready and the removed
chain-sweep skill wrote the files until 2026-12-14 (an archive since);
this checks, counts and finds them.

    nits.py check [--review D] [--proposals F]   the files' format; exit 1 on a problem
    nits.py count [--review D] [--min N]         every pattern's sightings (`make nits`)
    nits.py watch [--review D]                   the open patterns at 2 sightings or more
    nits.py find T<n> [--review D]               the pattern file of an old T-number

The files are under docs/review/ (by default the one in the checkout this
script is in, whatever the cwd). One file per pattern,
patterns/<slug>.md, made by the first PR that sees it and edited only
when its status changes:

    # A comment cites the wrong § for a spec rule

    - T-number: T1
    - Prevented by: an archtest that checks a cited § exists
    - Status: open
    - Seen before the move: #162, #170

T-number: the pattern's row in the old docs/chain/nits.md, kept so the
numbers merged PRs cite still lead somewhere; new patterns have none.
Seen before the move: the PRs counted in that table; new patterns have
none. Status: open, R<n> (the proposals ledger's row it became),
adopted <YYYY-MM-DD>: <where> (a line in STANDARDS.md, and a check if
one can catch it), or declined <YYYY-MM-DD>[: why].

One file per branch, nits/<branch>.md (a branch's `/` makes a folder),
written by that branch's PR and by no other:

    # Nits: fix/thread-edit-unread

    - 1 fixed [comment-cites-wrong-spec-rule]: the § cite on applyEdit
    - 2 dropped [log-field-unreadable-alone]: the flags field in the resume log

A nit's id is <branch>-<n>. A pattern's sightings are its Seen before the
move PRs and the branches whose nits file names it (a branch with two
such nits counts once). An open pattern at 3 or more is due: `count`
marks it, and the maintainer accepts it (adopted, or a proposals row
R<n> whose Runs is `patterns/<slug>`) or declines it. Nothing fails
while it waits (the user, 2026-12-11).

docs/review/nits/ and docs/review/patterns/ are an archive (docs/PROCESS.md,
"Nit patterns"): no file is written there, and no pattern waits for a
decision. This script reads and checks what is there.
"""

import argparse
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import proposals  # noqa: E402
import printsafe  # noqa: E402

REVIEW = os.path.join(proposals.REPO, "docs", "review")
DUE_AT = 3  # the user, 2026-12-10
WATCH_AT = 2
SLUG = re.compile(r"[a-z0-9]+(-[a-z0-9]+)*")
T_NUMBER = re.compile(r"T[1-9][0-9]*")
PR = re.compile(r"#[1-9][0-9]*")
STATUS = re.compile(r"open|R[1-9][0-9]*|adopted \d{4}-\d{2}-\d{2}: .+|declined \d{4}-\d{2}-\d{2}(: .+)?")
FIELDS = ("T-number", "Prevented by", "Status", "Seen before the move")
FIELD = re.compile(r"- ([A-Za-z -]+): ?(.*)")
NIT = re.compile(r"- ([1-9][0-9]*) (fixed|dropped|deferred) \[([^\]]*)\]: (.+)")
BRANCH = re.compile(r"[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*")


def _read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def _files(top):
    """The .md files under top, as paths relative to it without .md, sorted."""
    out = []
    for root, dirs, names in os.walk(top):
        dirs.sort()
        for n in names:
            if n.endswith(".md"):
                out.append(os.path.relpath(os.path.join(root, n), top)[:-3].replace(os.sep, "/"))
    return sorted(out)


def parse_pattern(slug, text):
    """(pattern, problems) for one pattern file."""
    name = "patterns/%s.md" % slug
    problems = []
    if not SLUG.fullmatch(slug):
        problems.append("%s: %r is not a slug ([a-z0-9-])" % (name, slug))
    p = {"slug": slug, "title": "", "fields": {}}
    lines = text.splitlines()
    if lines and lines[0].startswith("# "):
        p["title"] = lines[0][2:].strip()
    if not p["title"]:
        problems.append("%s: no title (`# <the pattern in one line>` first)" % name)
    for line in lines[1:]:
        if not line.strip():
            continue
        m = FIELD.fullmatch(line.rstrip())
        if not m:
            problems.append("%s: not a `- <field>: <value>` line: %r" % (name, line[:60]))
            continue
        key, value = m.group(1), m.group(2).strip()
        if key not in FIELDS:
            problems.append("%s: unknown field %r" % (name, key))
        elif key in p["fields"]:
            problems.append("%s: %s twice" % (name, key))
        else:
            p["fields"][key] = value
    f = p["fields"]
    if not f.get("Prevented by"):
        problems.append("%s: nothing that could prevent it (Prevented by)" % name)
    if "Status" not in f:
        problems.append("%s: no Status" % name)
    elif not STATUS.fullmatch(f["Status"]):
        problems.append("%s: status %r is not open, R<n>, adopted <YYYY-MM-DD>: <where> or "
                        "declined <YYYY-MM-DD>[: why]" % (name, f["Status"]))
    if "T-number" in f and not T_NUMBER.fullmatch(f["T-number"]):
        problems.append("%s: T-number %r is not T<n>" % (name, f["T-number"]))
    seen = [s.strip() for s in f.get("Seen before the move", "").split(",") if s.strip()]
    if "Seen before the move" in f and (not seen or not all(PR.fullmatch(s) for s in seen)
                                        or len(set(seen)) != len(seen)):
        problems.append("%s: Seen before the move must be #<n>, comma-separated, each once" % name)
    p["seen"] = seen
    p["status"] = f.get("Status", "")
    return p, problems


def parse_nits(branch, text):
    """(nits, problems) for one branch's nits file: nits as (n, outcome, slug, what)."""
    name = "nits/%s.md" % branch
    problems, out, ids = [], [], set()
    if not BRANCH.fullmatch(branch):
        problems.append("%s: %r is not a branch name" % (name, branch))
    lines = text.splitlines()
    if not lines or lines[0].strip() != "# Nits: " + branch:
        problems.append("%s: the title is not `# Nits: %s`" % (name, branch))
    bad = False
    for n, line in enumerate(lines[1:], 2):
        if not line.strip():
            continue
        m = NIT.fullmatch(line.rstrip())
        if not m:
            problems.append("%s line %d: not `- <n> <fixed|dropped|deferred> [<pattern>]: <what>`" % (name, n))
            bad = True
            continue
        if m.group(1) in ids:
            problems.append("%s: nit %s is used twice" % (name, m.group(1)))
        ids.add(m.group(1))
        out.append((m.group(1), m.group(2), m.group(3), m.group(4)))
    if not out and not bad:
        problems.append("%s: no nits (a PR without any writes no file)" % name)
    return out, problems


def load(review):
    """(patterns by slug, nits by branch, problems), or None with no patterns folder."""
    pdir = os.path.join(review, "patterns")
    if not os.path.isdir(pdir):
        return None
    patterns, branches, problems = {}, {}, []
    for slug in _files(pdir):
        p, probs = parse_pattern(slug, _read(os.path.join(pdir, slug + ".md")))
        patterns[slug] = p
        problems.extend(probs)
    if not patterns:
        problems.append("no patterns in " + pdir)
    by_t = {}
    for p in patterns.values():
        t = p["fields"].get("T-number")
        if t:
            by_t.setdefault(t, []).append(p["slug"])
    for t, slugs in sorted(by_t.items()):
        if len(slugs) > 1:
            problems.append("T-number %s is used by %s" % (t, ", ".join(sorted(slugs))))
    ndir = os.path.join(review, "nits")
    for branch in _files(ndir) if os.path.isdir(ndir) else []:
        found, probs = parse_nits(branch, _read(os.path.join(ndir, branch + ".md")))
        problems.extend(probs)
        for n, _, slug, _ in found:
            if slug not in patterns:
                problems.append("nits/%s.md: nit %s names no pattern %r" % (branch, n, slug))
        branches[branch] = found
    for p in patterns.values():
        p["sightings"] = list(p["seen"]) + sorted(b for b, found in branches.items()
                                                  if any(s == p["slug"] for _, _, s, _ in found))
    return patterns, branches, problems


def counts(review):
    """Each pattern's sightings by slug, or None with no patterns folder (proposals.py open)."""
    got = load(review)
    return None if got is None else {s: len(p["sightings"]) for s, p in got[0].items()}


def cross(patterns, prows):
    """Problems between the patterns and the proposals ledger's rows."""
    problems = []
    by_id = {r["#"]: r for r in prows}
    for p in patterns.values():
        if not re.fullmatch(r"R[1-9][0-9]*", p["status"]):
            continue
        r = by_id.get(p["status"])
        want = "patterns/" + p["slug"]
        if r is None:
            problems.append("patterns/%s.md: status %s is no proposals row" % (p["slug"], p["status"]))
        elif r["runs"] != [want]:
            problems.append("patterns/%s.md: proposals row %s's Runs are not %s" % (p["slug"], p["status"], want))
    for r in prows:
        for run in r["runs"]:
            if not run.startswith("patterns/"):
                continue
            p = patterns.get(run[len("patterns/"):])
            if p is None:
                problems.append("proposals row %s names %s, which is no pattern" % (r["#"], run))
            elif p["status"] != r["#"]:
                problems.append("proposals row %s names %s, whose status is not %s" % (r["#"], run, r["#"]))
    return problems


def _loaded(a):
    got = load(a.review)
    if got is None:
        print("no patterns at " + os.path.join(a.review, "patterns"))
    return got


def cmd_check(a):
    got = _loaded(a)
    if got is None:
        return 1
    patterns, _, problems = got
    ptext = proposals.read(a.proposals)
    if ptext is None:
        problems.append("no proposals ledger at " + a.proposals)
    else:
        prows, _, pproblems = proposals.parse(ptext)
        if pproblems:
            problems.append("the proposals ledger has problems: run proposals.py check")
        problems.extend(cross(patterns, prows))
    for p in problems:
        print(printsafe.clean(p, 200))
    return 1 if problems else 0


def _list(a, keep):
    got = _loaded(a)
    if got is None:
        return 1
    patterns, _, problems = got
    if problems:
        print("the review files have problems: run nits.py check")
        return 1
    rows = sorted((p for p in patterns.values() if keep(p)), key=lambda p: (-len(p["sightings"]), p["slug"]))
    for p in rows:
        n = len(p["sightings"])
        due = "due" if p["status"] == "open" and n >= DUE_AT else "-"
        t = p["fields"].get("T-number", "-")
        print("%s %d %s %s %s  %s  (prevent: %s; seen: %s)" % (
            p["slug"], n, due, t, printsafe.clean(p["status"], 40), printsafe.clean(p["title"], 160),
            printsafe.clean(p["fields"].get("Prevented by", ""), 120), printsafe.clean(", ".join(p["sightings"]), 200)))
    return 0


def cmd_count(a):
    return _list(a, lambda p: len(p["sightings"]) >= a.min)


def cmd_watch(a):
    return _list(a, lambda p: p["status"] == "open" and len(p["sightings"]) >= WATCH_AT)


def cmd_find(a):
    got = _loaded(a)
    if got is None:
        return 1
    for p in got[0].values():
        if p["fields"].get("T-number") == a.t:
            print(os.path.join(a.review, "patterns", p["slug"] + ".md"))
            return 0
    print("no pattern has T-number " + printsafe.clean(a.t, 20))
    return 1


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    sub = p.add_subparsers(dest="cmd", required=True)
    for name in ("check", "count", "watch", "find"):
        s = sub.add_parser(name)
        if name == "find":
            s.add_argument("t")
        s.add_argument("--review", default=REVIEW)
        if name == "check":
            s.add_argument("--proposals", default=proposals.LEDGER)
        if name == "count":
            s.add_argument("--min", type=int, default=1)
    a = p.parse_args(argv)
    return {"check": cmd_check, "count": cmd_count, "watch": cmd_watch, "find": cmd_find}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())

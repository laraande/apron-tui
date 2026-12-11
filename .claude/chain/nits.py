#!/usr/bin/env python3
"""The ledger of nit patterns (docs/CHAIN.md, "Triage, questions and the
review mark"): every nit a review finds, fixed, dropped or deferred,
counts toward a pattern, so a nit that keeps coming back becomes a
proposed change that prevents it. Read only: pr-ready writes the ledger, this checks
and reads it.

    nits.py check [--ledger F] [--proposals F]   the ledger's format; exit 1 on a problem
    nits.py watch [--ledger F]                   the open patterns at count 2 or more

The ledger is a repo file, docs/chain/nits.md (by default the one in the
checkout this script is in, whatever the cwd):

    # Nit patterns

    | # | Pattern | Could be prevented by | PRs | Count | Status |
    |---|---|---|---|---|---|
    | T1 | A comment cites the wrong § | an archtest that checks a cited § exists | #162, #170 | 2 | open |

PRs: the pull requests whose reviews found a nit of the pattern, Count:
how many (a PR with two such nits counts once). A `|` inside a cell is
written `\\|`. Status: open, R<n> (the proposals ledger's row the
pattern became), or declined <YYYY-MM-DD>[: why].

At count 3 a pattern becomes a proposals row (docs/chain/proposals.md):
`R<next>`, the prevention as its proposal, Runs `T<n>`, Count the T
row's count, kept equal as it grows; the T row's status is then `R<n>`.
`check` refuses an open row at count 3 or more, and an `R<n>` the
proposals ledger doesn't have, or has without Runs `T<n>`.

The ledger changes only on a branch, in a docs(chain) commit, from a
session not running the chain (docs/chain/ is protected): pr-ready
writes the rows for each PR's nits.
"""

import argparse
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import proposals  # noqa: E402
import runlog  # noqa: E402

LEDGER = os.path.join(proposals.REPO, "docs", "chain", "nits.md")
PROMOTE_AT = 3  # the user, 2026-12-10
WATCH_AT = 2
HEADER = ["#", "Pattern", "Could be prevented by", "PRs", "Count", "Status"]
ROW_ID = re.compile(r"T[1-9][0-9]*")
PR = re.compile(r"#[1-9][0-9]*")
STATUS = re.compile(r"open|R[1-9][0-9]*|declined \d{4}-\d{2}-\d{2}(: .+)?")


def parse(text):
    """(rows, problems): rows as dicts with their line number."""
    rows, problems = [], []
    header = False
    for n, line in enumerate(text.splitlines(), 1):
        if line.startswith("## "):
            break
        if not line.startswith("|"):
            continue
        cells = proposals._cells(line)
        if not header:
            if cells != HEADER:
                problems.append("line %d: the table's header is not %s" % (n, " | ".join(HEADER)))
            header = True
            continue
        if all(set(c) <= set("-: ") for c in cells):
            continue
        if len(cells) != len(HEADER):
            problems.append("line %d: %d cells, not %d" % (n, len(cells), len(HEADER)))
            continue
        row = dict(zip(HEADER, cells), line=n)
        prs = [p.strip() for p in row["PRs"].split(",") if p.strip()]
        row["prs"] = prs
        if not ROW_ID.fullmatch(row["#"]):
            problems.append("line %d: id %r is not T<n>" % (n, row["#"]))
        if not row["Pattern"]:
            problems.append("line %d: no pattern" % n)
        if not row["Could be prevented by"]:
            problems.append("line %d: nothing that could prevent it" % n)
        if not prs or not all(PR.fullmatch(p) for p in prs):
            problems.append("line %d: PRs must be #<n>, comma-separated" % n)
        elif len(set(prs)) != len(prs):
            problems.append("line %d: a PR is named twice" % n)
        if row["Count"] != str(len(set(prs))):
            problems.append("line %d: Count %s, but %d PRs" % (n, row["Count"], len(set(prs))))
        if not STATUS.fullmatch(row["Status"]):
            problems.append("line %d: status %r is not open, R<n> or declined <YYYY-MM-DD>[: why]"
                            % (n, row["Status"]))
        elif row["Status"] == "open" and len(set(prs)) >= PROMOTE_AT:
            problems.append("line %d: %s is at count %d: make it a proposals row (status R<n>)"
                            % (n, row["#"], len(set(prs))))
        rows.append(row)
    ids = [r["#"] for r in rows]
    for i in sorted(set(x for x in ids if ids.count(x) > 1)):
        problems.append("id %s is used twice" % i)
    if not header:
        problems.append("no nit patterns table")
    return rows, problems


def cross(rows, prows):
    """Problems between the nit ledger and the proposals ledger's rows: each
    R<n> status names a row with Runs T<n> and the same count, and each
    proposals row from a pattern is named back."""
    problems = []
    by_id = {r["#"]: r for r in prows}
    for r in rows:
        if not re.fullmatch(r"R[1-9][0-9]*", r["Status"]):
            continue
        p = by_id.get(r["Status"])
        if p is None:
            problems.append("line %d: %s's status %s is no proposals row" % (r["line"], r["#"], r["Status"]))
        elif p["runs"] != [r["#"]]:
            problems.append("line %d: proposals row %s's Runs are not %s" % (r["line"], r["Status"], r["#"]))
        elif p["Count"] != r["Count"]:
            problems.append("line %d: proposals row %s's Count %s, but %s is at %s"
                            % (r["line"], r["Status"], p["Count"], r["#"], r["Count"]))
    ours = {r["#"]: r for r in rows}
    for p in prows:
        for t in p["runs"]:
            if ROW_ID.fullmatch(t) and (t not in ours or ours[t]["Status"] != p["#"]):
                problems.append("proposals row %s names %s, whose status is not %s" % (p["#"], t, p["#"]))
    return problems


def cmd_check(a):
    text = proposals.read(a.ledger)
    if text is None:
        print("no ledger at " + a.ledger)
        return 1
    rows, problems = parse(text)
    ptext = proposals.read(a.proposals)
    if ptext is None:
        problems.append("no proposals ledger at " + a.proposals)
    else:
        prows, _, pproblems = proposals.parse(ptext)
        if pproblems:
            problems.append("the proposals ledger has problems: run proposals.py check")
        problems.extend(cross(rows, prows))
    for p in problems:
        print(runlog.clean(p, 200))
    return 1 if problems else 0


def cmd_watch(a):
    text = proposals.read(a.ledger)
    if text is None:
        print("no ledger at " + a.ledger)
        return 1
    rows, problems = parse(text)
    if problems:
        print("the ledger has problems: run nits.py check")
        return 1
    rows = sorted((r for r in rows if r["Status"] == "open" and len(r["prs"]) >= WATCH_AT),
                  key=lambda r: (-len(r["prs"]), int(r["#"][1:])))
    for r in rows:
        print("%-4s %d  %s  (prevent: %s; %s)" % (r["#"], len(r["prs"]), runlog.clean(r["Pattern"], 160),
                                                  runlog.clean(r["Could be prevented by"], 120), ", ".join(r["prs"])))
    return 0


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    sub = p.add_subparsers(dest="cmd", required=True)
    for name in ("check", "watch"):
        s = sub.add_parser(name)
        s.add_argument("--ledger", default=LEDGER)
        if name == "check":
            s.add_argument("--proposals", default=proposals.LEDGER)
    a = p.parse_args(argv)
    return {"check": cmd_check, "watch": cmd_watch}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())

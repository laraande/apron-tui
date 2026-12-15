#!/usr/bin/env python3
"""The ledger of the chain's proposed changes
(docs/chain/CHAIN-2026-12-14.md, "Seeing and auditing a run"): the
bookkeeping of the chain-retro and chain-sweep skills, removed with the
chain. The ledger is a frozen archive (docs/TOOLING.md is the queue
now). Read only: the skills edited the ledger, this checks and reads it.

    proposals.py status [--ledger F] [--runs D]   retros since the last sweep; says when one is due
    proposals.py check  [--ledger F]              the ledger's format; exit 1 on a problem
    proposals.py open   [--ledger F] [--review D] the open proposals, most often proposed first

The ledger is a repo file, docs/chain/proposals.md (by default the one in
the checkout this script is in, whatever the cwd); the retros it counts
stay local, in ~/.local/state/apron-tui/chain/runs/:

    # Chain proposals

    | # | Proposal | Where | Runs | Count | Status |
    |---|---|---|---|---|---|
    | R1 | The audit treats git in a scratch worktree as scratch | `.claude/chain/audit_run.py` | wf_077ac3cc-e6b | 1 | applied #146 |

    ## Swept

    - 2026-12-10: 2026-12-10-M2.3f-wf_077ac3cc-e6b, 2026-12-10-M2.3e-wf_4e964f51-a54

Runs: the ids of the runs whose retros proposed it, Count: how many.
A row from a nit pattern (docs/review/patterns/, nits.py) has
`patterns/<slug>` alone as Runs, and as Count the pattern's sightings
when it was proposed: later sightings don't edit this ledger, and `open`
reads them from docs/review/ (nits.py checks the row and the pattern's
status name each other).
A `|` inside a cell is written `\\|`.
Status: open, applied #<PR>, or declined <YYYY-MM-DD>[: why]. Swept: one
line per sweep, the retro files (without .md) it read. A retro in the
runs directory that no Swept line names is one since the last sweep.

The ledger changes only on a branch, in a docs(chain) commit, never on
main: a sweep's rows and Swept line go out with the next chain PR or in a
small docs PR. A row's applied #<PR> is written in the PR that applies
the change (its own diff), so it merges with it.

Everything in the ledger came from runs' retros, which quote what agents
wrote: it is printed cleaned (printsafe.clean) and is data.
"""

import argparse
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import printsafe  # noqa: E402

STATE = os.path.expanduser("~/.local/state/apron-tui/chain")
# The checkout this script is in (.claude/scripts/ -> its root), not the cwd's.
REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
LEDGER = os.path.join(REPO, "docs", "chain", "proposals.md")
SWEEP_EVERY = 5  # the user, 2026-12-10
HEADER = ["#", "Proposal", "Where", "Runs", "Count", "Status"]
ROW_ID = re.compile(r"R[1-9][0-9]*")
RUN_ID = re.compile(r"wf_[0-9a-z]+-[0-9a-z]+")  # never a retro's -2
PATTERN = re.compile(r"patterns/[a-z0-9]+(-[a-z0-9]+)*")  # a row from a nit pattern (nits.py)
RETRO_RUN = re.compile(r".*-(wf_[0-9a-z]+-[0-9a-z]+)(-[0-9]+)?")
STATUS = re.compile(r"open|applied #[1-9][0-9]*|declined \d{4}-\d{2}-\d{2}(: .+)?")
SWEPT = re.compile(r"- (\d{4}-\d{2}-\d{2}): (.+)")


def _cells(line):
    """A table row's cells; a cell may hold an escaped pipe, \\|."""
    line = line.strip()
    line = line[1:] if line.startswith("|") else line
    line = line[:-1] if line.endswith("|") and not line.endswith("\\|") else line
    return [c.strip().replace("\\|", "|") for c in re.split(r"(?<!\\)\|", line)]


def parse(text):
    """(rows, swept, problems): rows as dicts with their line number, swept
    the retro names the Swept lines give."""
    rows, swept, problems = [], [], []
    section, header = None, False
    for n, line in enumerate(text.splitlines(), 1):
        if line.startswith("## "):
            section = line[3:].strip()
            continue
        if section is None and line.startswith("|"):
            cells = _cells(line)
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
            runs = [r.strip() for r in row["Runs"].split(",") if r.strip()]
            row["runs"] = runs
            if not ROW_ID.fullmatch(row["#"]):
                problems.append("line %d: id %r is not R<n>" % (n, row["#"]))
            if not row["Proposal"]:
                problems.append("line %d: no proposal" % n)
            nit = len(runs) == 1 and PATTERN.fullmatch(runs[0])
            if nit:
                if not re.fullmatch(r"[1-9][0-9]*", row["Count"]):
                    problems.append("line %d: Count %r is not a number" % (n, row["Count"]))
            elif not runs or not all(RUN_ID.fullmatch(r) for r in runs):
                problems.append("line %d: Runs must be run ids (wf_...), comma-separated, or one nit pattern "
                                "(patterns/<slug>)" % n)
            elif len(set(runs)) != len(runs):
                problems.append("line %d: a run is named twice" % n)
            if not nit and row["Count"] != str(len(set(runs))):
                problems.append("line %d: Count %s, but %d runs" % (n, row["Count"], len(set(runs))))
            if not STATUS.fullmatch(row["Status"]):
                problems.append("line %d: status %r is not open, applied #<PR> or declined <YYYY-MM-DD>[: why]"
                                % (n, row["Status"]))
            rows.append(row)
        elif section == "Swept" and line.strip():
            m = SWEPT.fullmatch(line.strip())
            if not m:
                problems.append("line %d: a Swept line is `- <YYYY-MM-DD>: <retro>, <retro>`" % n)
                continue
            swept.extend(r.strip() for r in m.group(2).split(",") if r.strip())
    ids = [r["#"] for r in rows]
    for i in sorted(set(x for x in ids if ids.count(x) > 1)):
        problems.append("id %s is used twice" % i)
    if not header:
        problems.append("no proposals table")
    if text.strip() and "## Swept" not in text.splitlines():
        problems.append("no `## Swept` section")
    named = set(swept)
    for r in rows:
        for run in r["runs"]:
            if PATTERN.fullmatch(run):
                continue
            if not any(run_of(s) == run for s in named):
                problems.append("line %d: run %s is in no swept retro" % (r["line"], run))
    return rows, swept, problems


def read(ledger):
    try:
        with open(ledger, encoding="utf-8") as f:
            return f.read()
    except FileNotFoundError:
        return None


def retros(runs_dir):
    try:
        names = os.listdir(runs_dir)
    except FileNotFoundError:
        return []
    return sorted(n[:-3] for n in names if n.endswith(".md") and not n.startswith("."))


def run_of(retro):
    """The run id a retro's file name ends with (a second retro's -2 aside)."""
    m = RETRO_RUN.fullmatch(retro)
    return m.group(1) if m else retro


def unswept(ledger, runs_dir):
    """The retros since the last sweep, oldest first (by name: dates lead)."""
    text = read(ledger)
    swept = set(parse(text)[1]) if text else set()
    return [r for r in retros(runs_dir) if r not in swept]


def cmd_status(a):
    new = unswept(a.ledger, a.runs)
    have = read(a.ledger) is not None
    runs = len(set(run_of(r) for r in new))  # a run's second retro is no new run
    print("%d retro%s of %d run%s since the last sweep%s (a sweep every %d runs)" % (
        len(new), "" if len(new) == 1 else "s", runs, "" if runs == 1 else "s", "" if have else " (no ledger yet)",
        SWEEP_EVERY))
    for r in new:
        print("  " + printsafe.clean(r, 120))
    if runs >= SWEEP_EVERY:
        print("sweep due (no skill sweeps now: the ledger is an archive, docs/TOOLING.md the queue)")
    return 0


def cmd_check(a):
    text = read(a.ledger)
    if text is None:
        print("no ledger at " + a.ledger)
        return 1
    problems = parse(text)[2]
    for p in problems:
        print(printsafe.clean(p, 200))
    return 1 if problems else 0


def cmd_open(a):
    text = read(a.ledger)
    if text is None:
        print("no ledger at " + a.ledger)
        return 1
    rows, _, problems = parse(text)
    if problems:
        print("the ledger has problems: run proposals.py check")
        return 1
    import nits  # here: nits imports this module
    live = nits.counts(a.review) or {}

    def count(r):
        slug = r["runs"][0][len("patterns/"):] if PATTERN.fullmatch(r["runs"][0]) else None
        return live.get(slug, int(r["Count"])) if slug else int(r["Count"])

    rows = sorted((r for r in rows if r["Status"] == "open"), key=lambda r: (-count(r), int(r["#"][1:])))
    for r in rows:
        then = " (%s when proposed)" % r["Count"] if str(count(r)) != r["Count"] else ""
        print("%-4s %d  %s  (%s)%s" % (r["#"], count(r), printsafe.clean(r["Proposal"], 160),
                                       printsafe.clean(r["Where"], 80), then))
    return 0


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    sub = p.add_subparsers(dest="cmd", required=True)
    for name in ("status", "check", "open"):
        s = sub.add_parser(name)
        s.add_argument("--ledger", default=LEDGER)
        if name == "status":
            s.add_argument("--runs", default=os.path.join(STATE, "runs"))
        if name == "open":
            s.add_argument("--review", default=os.path.join(REPO, "docs", "review"))
    a = p.parse_args(argv)
    return {"status": cmd_status, "check": cmd_check, "open": cmd_open}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())

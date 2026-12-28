#!/usr/bin/env python3
"""Check a slice or fix brief (docs/briefs/<id>.md) before anything builds from it.

Usage: check_brief.py [--draft] [--json] [--staged] [--plan docs/PLAN.md] docs/briefs/<id>.md
       check_brief.py --closed [--backlog docs/BACKLOG.md] docs/briefs/fix-<slug>.md

The format is in .claude/skills/slice-brief/SKILL.md. This checks what a
script can: the title and header lines, the sections in order, the
checklist table (ids C1..Cn in order, a source and a known evidence kind on
every item), that every criterion id in the slice's docs/PLAN.md row and
every decision (B<n>) appears as some item's source (a row that closes "none
of its own" requires no ids), a `plan` item always, an `hc` item when
the code touches the UI, a `by-hand` item when the row asks for one, no
protected path in the code or checklist, no line over 80 columns (the
rule `make check` applies, from .claude/hooks/md_line_length.py, with
the exemptions its docstring lists), and a best-effort scan for private
data (tokens, session links, non-example addresses).
It cannot judge whether an item says the right thing: the user does that
when the planner shows the checklist.

A fix brief (docs/briefs/fix-<slug>.md, `Kind: fix`; its format is in
.claude/skills/fix-brief/SKILL.md) has no PLAN row, so no PLAN check, no
`plan` item and no Mockup; instead each intended behavior (F<n>) is the
Source of some item, the Reproducing test section names its test(s) as
`TestX`, and an item with that Source has `test` evidence. The checklist,
protected-path, line-length and private-data checks are the same.
A batch (one brief for 2 to 5 bugs, one fix commit each) has a heading
`### Bug <n>: "<docs/BACKLOG.md title>"` per bug in that section, numbered
from 1: each names tests of its own, none stands before the first
heading, and the Symptom names each title too, in double quotes.

--staged also checks what git has staged, right before the brief's commit:
the brief alone (a fix brief's with its red test, `*_test.go` and
`testdata/`). A brief commit changes nothing else, so a PLAN row edit
goes in a commit of its own first. It also checks the docs/PLAN.md
lines the branch adds from its merge base with origin/main (as it is
locally, no fetch) to the working tree against the same 80 columns:
once the brief is built, a long line turns the run's checks red, which
stopped one run before its reviews (M3.1b1, #366). Without an
origin/main ref it refuses: it cannot tell which lines the branch adds.
And it runs archtest's TestDocPathsExist at each commit the branch has
not pushed, merges included, that changes docs/PLAN.md,
docs/BACKLOG.md or an entry under docs/backlog/ (what a claim holds
beside the brief), in a scratch worktree, and refuses one where a doc names a repo path the commit
lacks: the brief itself, which the next commit adds (#566), or another
pull request's mockup (#535). The run's final check tests each commit
alone, when that commit is pushed as the claim and can't be mended; one
already pushed is therefore not checked here. What is pushed is read
from the local origin refs, without a fetch: run `git fetch origin`
first when they may be old.
Last, when nothing else is wrong and a fix brief is new (not in HEAD
yet), it runs each `TestX` its Reproducing test section names, on the
tree the commit would hold, in a scratch worktree, and refuses one that
passes, is skipped or doesn't run: rebase.py refuses the same branch
(`not_red`), but only after the build and the reviews (#387, #415). A
package that doesn't build counts as red, as there, and so does a test
that hangs. The tests run under a plain `go test`: one that is red only
with a build tag or -race is refused. For a batch it first refuses what
fix_lane.py move could not split into one commit per bug: a file with
the tests of two bugs, or a title BACKLOG doesn't have. A later change to the brief is
not run: the fix may be in HEAD by then.

--closed checks a built fix branch instead, and nothing else: each
BACKLOG entry the brief's Symptom names, by its whole title in
double quotes (whitespace runs and line breaks count as one
space; curly double quotes count as straight ones), must be gone from
BACKLOG. The brief-to-pr workflow's checks run it: the fixed entry
still listed came up in the reviews of 6 of 9 fix PRs (#476, #481,
#486, #487, #489, #490). A title named without quotes, or outside the
Symptom, is not read; nor is one followed by "(in part)" (a space
before it or none), an entry the fix closes only in part and leaves
listed. --backlog defaults to BACKLOG.md in the docs/ folder the brief
is in, as --plan does; its entries are read beside it (entries.py).

Exit status 0 with no output (or the brief as JSON with --json) when the
brief passes; 1 with one problem per line on stderr when it does not; 2 on
a usage error. `Agreed: pending` passes only with --draft: a brief that
is not agreed (docs/PROCESS.md, "Who decides") is never built from.
Standard library only.
"""

import contextlib
import datetime
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

ROW_ID = re.compile(r"^M([0-9]+\.[0-9]+)([a-z])([0-9]?)$")
SECTIONS = ["Scope", "Decisions", "Out of scope", "Code", "Checklist", "Stop and ask"]
HEADER_FIELDS = ["Agreed", "Mockup"]
# A fix brief: docs/briefs/fix-<slug>.md.
FIX_ID = re.compile(r"^fix-[a-z0-9]+(?:-[a-z0-9]+)*$")
FIX_SECTIONS = ["Symptom", "Reproducing test", "Intended behavior", "Code", "Checklist", "Out of scope", "Stop and ask"]
FIX_HEADER_FIELDS = ["Agreed", "Kind"]
BEHAVIOR = re.compile(r"^- \*\*(F[0-9]+)\*\* ")
ANY_BEHAVIOR = re.compile(r"\bF[0-9]+\b")
# A Go test function named in backticks: `TestUIReportsLostStateOnExit`.
TEST_NAME = re.compile(r"`(Test[A-Z0-9_]\w*)`")
# A batch's heading for one bug, with the title of its BACKLOG entry (which
# may hold double quotes): ### Bug 2: "`tail` suggests `--save`".
BUG = re.compile(r'^### Bug ([0-9]+): "(.+)"\s*$')
BATCH_MAX = 5
EVIDENCE = ["test", "golden", "hc", "notes", "plan", "readme", "design", "by-hand"]
CHECKLIST_HEADER = ["#", "Item", "Source", "Evidence"]

# Criterion ids as docs/DESIGN.md §12 and docs/PLAN.md write them: UX-1,
# V-UX-11, S-M11, P-m8, P-B1, UX-N-c, NOTES rows N79, design decisions D1,
# invariants I2c, "decision 4" and §12 "item 13".
CRITERION = re.compile(
    r"(?<![\w-])(?:V-)?(?:UX|S|P)-[A-Za-z0-9]+(?:-[a-z])?(?![\w-])"
    r"|(?<![\w-])[ND][0-9]{1,3}(?![\w-])"
    r"|(?<![\w-])I[0-9][a-z]?(?![\w-])"
    r"|\b(?:decision|item) [0-9]{1,3}\b"
)
DECISION = re.compile(r"^- \*\*(B[0-9]+)\*\* ")
ANY_DECISION = re.compile(r"\bB[0-9]+\b")


def _load(folder, name, file):
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", folder, file)
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


# The protected paths (docs/PROCESS.md, "Protected paths"): the push gate's list, in
# any case, as a file or folder the brief names in backticks (`go.mod`,
# `.claude/settings.json`, `internal/x/CLAUDE.md`, `tools`). A mention in
# prose is not a file to change, and passes.
is_protected = _load("hooks", "push_gate", "push-gate.py").is_protected

# make check's line-length rule for added .md lines, applied to every
# line of the brief, not only the changed ones: a new brief is all added
# lines, and a revised one is held to the same width.
md_line_length = _load("hooks", "md_line_length", "md_line_length.py")

# A best-effort scan for the common leaks, not a guarantee: a host written
# without a scheme, or a token in an unknown format, passes. The author and
# the PR's security review still check (SKILL.md, "Nothing private").
PRIVATE = [
    (re.compile(r"(?i)claude\.ai/"), "a claude.ai link"),
    (re.compile(r"(?i)\bsession_(?=[0-9A-Za-z]*[0-9])[0-9A-Za-z]{16,}"), "a session id"),
    (re.compile(r"\b(?:ghp|gho|ghu|ghs|ghr|github_pat)_[0-9A-Za-z_]{10,}"), "a GitHub token"),
    (re.compile(r"\bsk-ant-[0-9A-Za-z_-]{8,}"), "an API key"),
    (re.compile(r"(?i)\bbearer\s+[0-9A-Za-z._~+/-]{16,}"), "a bearer token"),
    # A long value after token= / token: / --token, not a Go test name.
    (re.compile(r"(?i)(?:\btoken\s*[=:]|--token[ =])\s*[\"'`]?(?!Test)(?=[0-9A-Za-z._~+/-]*[0-9])[0-9A-Za-z._~+/-]{24,}"), "a token"),
]
URL = re.compile(r"(?i)\b(wss?|https?)://([^/\s`'\"<>)]+)")
EXAMPLE_HOST = re.compile(r"(?i)^(?:localhost|127\.0\.0\.1|\[::1\]|192\.0\.2\.[0-9]+|(?:[\w-]+\.)*example(?:\.(?:com|org|net))?|<[^>]*>)(?::[0-9]+)?$")
# Public sites a brief may link (https only): the repo, its Pages, Go docs.
PUBLIC_HOST = re.compile(r"(?i)^(?:github\.com|[\w-]+\.github\.io|go\.dev|pkg\.go\.dev)$")


def cells(line):
    """The cells of a Markdown table row, with escaped pipes kept."""
    s = line.strip()
    if not (s.startswith("|") and s.endswith("|")):
        return None
    parts = re.split(r"(?<!\\)\|", s[1:-1])
    return [p.strip().replace("\\|", "|") for p in parts]


def is_rule(row):
    return row is not None and all(re.fullmatch(r":?-{3,}:?", c) for c in row)


def plan_criteria(plan_text, row_id):
    """The criteria cell of row_id's row in docs/PLAN.md, or None.

    In order of preference:
    1. a slice table row that starts with **<row-id>** (`| **M2.2d4** ... |`),
       or **<letter><sub>** under a heading that names the increment
       (`| **e** ... |` under `## Now: M2.3`, `| **d4** ... |` under
       `### M2.2: ...` in Done);
    2. a Done table row with the row id as its second cell
       (`| #60 | M2.2d2 | ... |`), criteria in its last cell;
    3. for a sub-slice, its parent's row: **<increment><letter>**, or
       **<letter>** under a heading that names the increment
       (`| **d** sign-in |` under `## Now: M2.3`). When the parent's
       criteria cell marks the parts (**d1**: ... **d2**: ...), the
       sub-slice takes the text before the first mark (shared by the
       parts) and its own part; otherwise the whole cell.
    In a slice table the criteria are the column headed "§12 criteria".
    """
    m = ROW_ID.match(row_id)
    inc, letter, sub = "M" + m.group(1), m.group(2), m.group(3)
    under_inc = False
    col = None
    exact = done = parent = None
    for line in plan_text.splitlines():
        if re.match(r"#+ ", line):
            under_inc = re.search(r"(?<![\w.])" + re.escape(inc) + r"(?![\w.])", line) is not None
            col = None
            continue
        row = cells(line)
        if row is None:
            col = None
            continue
        if is_rule(row):
            continue
        if "§12 criteria" in row:
            col = row.index("§12 criteria")
            continue
        first = row[0]
        if col is not None and col < len(row):
            if exact is None and first.startswith("**%s**" % row_id):
                exact = row[col]
            elif exact is None and under_inc and first.startswith("**%s%s**" % (letter, sub)):
                exact = row[col]
            elif parent is None and sub and (first.startswith("**%s%s**" % (inc, letter)) or (under_inc and first.startswith("**%s**" % letter))):
                parent = row[col]
        if done is None and len(row) >= 3 and row[1] == row_id:
            done = row[-1]
    if exact is not None:
        return exact
    if done is not None:
        return done
    if parent is None:
        return None
    marks = list(re.finditer(r"\*\*%s[0-9]\*\*" % letter, parent))
    own = [i for i, mk in enumerate(marks) if mk.group(0) == "**%s%s**" % (letter, sub)]
    if not own:
        # Parts marked, but not this one: it has no row.
        return parent if not marks else None
    i = own[0]
    end = marks[i + 1].start() if i + 1 < len(marks) else len(parent)
    return (parent[: marks[0].start()] + " " + parent[marks[i].end():end]).strip()


def required_ids(criteria):
    """The criterion ids a brief must cover: none when the cell says the
    slice closes none of its own (`none ...`, `—`), whatever it names."""
    if re.match(r"(?i)\s*(?:none\b|—|-\s*$|$)", criteria):
        return []
    return sorted(set(CRITERION.findall(criteria)))


def parse(text):
    """The brief's parts: title, header fields, sections, checklist, decisions."""
    lines = text.splitlines()
    out = {"title": None, "fields": {}, "sections": [], "body": {}, "items": [], "decisions": [], "behaviors": [],
           "tests": [], "bugs": [], "table_header": None}
    sec = None
    fence = False
    for i, line in enumerate(lines):
        stripped = line.lstrip()
        if stripped.startswith("```") or stripped.startswith("~~~"):
            fence = not fence
            if sec is not None:
                out["body"][sec].append(line)
            continue
        if fence:
            if sec is not None:
                out["body"][sec].append(line)
            continue
        if out["title"] is None and line.startswith("# "):
            out["title"] = line[2:].strip()
            continue
        if line.startswith("## "):
            sec = line[3:].strip()
            out["sections"].append(sec)
            out["body"][sec] = []
            continue
        if sec is None:
            fm = re.match(r"^([A-Z][a-z]+): (.+)$", line)
            if fm and out["title"] is not None:
                if fm.group(1) in out["fields"]:
                    out.setdefault("dup_fields", []).append(fm.group(1))
                out["fields"][fm.group(1)] = fm.group(2).strip()
            elif line.strip():
                out.setdefault("stray", []).append(i + 1)
            continue
        out["body"][sec].append(line)
        if sec == "Decisions":
            dm = DECISION.match(line)
            if dm:
                out["decisions"].append(dm.group(1))
            elif re.match(r"^(?:[-*]|[0-9]+\.)\s", line) and ANY_DECISION.search(line):
                out.setdefault("bad_decisions", []).append(i + 1)
        if sec == "Intended behavior":
            bm = BEHAVIOR.match(line)
            if bm:
                out["behaviors"].append(bm.group(1))
            elif re.match(r"^(?:[-*]|[0-9]+\.)\s", line) and ANY_BEHAVIOR.search(line):
                out.setdefault("bad_behaviors", []).append(i + 1)
        if sec == "Reproducing test":
            if line.startswith("### "):
                hm = BUG.match(line)
                if hm:
                    out["bugs"].append({"n": int(hm.group(1)), "title": " ".join(hm.group(2).split()), "tests": [], "paths": []})
                    continue
                # Any other heading is text in a brief for one bug.
                if out["bugs"] or re.match(r"^### Bug\b", line):
                    out.setdefault("bad_bugs", []).append(i + 1)
                    continue
            bug = out["bugs"][-1] if out["bugs"] else None
            for t in TEST_NAME.findall(line):
                if t not in out["tests"]:
                    out["tests"].append(t)
                if bug is None:
                    out.setdefault("loose_tests", []).append(t)
                elif t not in bug["tests"]:
                    bug["tests"].append(t)
            if bug is not None:
                bug["paths"] += [p.rstrip("/") for p in re.findall(r"`([^`\s]+/[^`\s]*)`", line)]
        if sec == "Checklist":
            row = cells(line)
            if row is None or is_rule(row):
                continue
            if out["table_header"] is None:
                out["table_header"] = row
                continue
            out["items"].append({"line": i + 1, "cells": row})
    return out


def valid_date(s):
    m = re.fullmatch(r"([0-9]{4}-[0-9]{2}-[0-9]{2})(?: .*)?", s)
    if not m:
        return False
    try:
        datetime.date.fromisoformat(m.group(1))
    except ValueError:
        return False
    return True


def evidence_kinds(cell):
    """The evidence kinds of a checklist cell: `test TestX; hc m2.3e.hc` → [test, hc]."""
    kinds = []
    for part in cell.split(";"):
        part = part.strip()
        if part:
            kinds.append(part.split()[0].strip("`"))
    return kinds


def kind_of(name):
    """The brief's kind from its file name: slice, fix, or None."""
    row_id = name[:-3] if name.endswith(".md") else name
    if not name.endswith(".md"):
        return None
    if ROW_ID.match(row_id):
        return "slice"
    if FIX_ID.match(row_id):
        return "fix"
    return None


def check(path, plan_path, draft=False):
    problems = []
    name = os.path.basename(path)
    row_id = name[:-3] if name.endswith(".md") else name
    kind = kind_of(name)
    if kind is None:
        msg = "%s: the file name must be <row-id>.md, the row id like M2.3e or M2.3d2, or fix-<slug>.md for a fix" % path
        if name.endswith(".md") and re.fullmatch(r"M[0-9]+\.[0-9]+[a-z][0-9]?[a-z]+", row_id):
            # A slice id with a letter after its slice's letter: a split
            # part named b2a (#368, #373, #394); slice-brief, step 1
            # names the parts.
            msg += ("; '%s' has a letter after its slice's letter: a part of a split slice takes a digit, never a letter"
                    " (d → d1, d2; b2 → b2 and a new row with the next free digit, b4 when b3 exists),"
                    " and its PLAN row takes the same id, once the user has agreed the split (slice-brief, step 1)" % row_id)
        return [msg], None
    fix = kind == "fix"
    with open(path, encoding="utf-8") as f:
        text = f.read()
    b = parse(text)
    b["row"] = row_id
    b["kind"] = kind
    fields = FIX_HEADER_FIELDS if fix else HEADER_FIELDS
    sections = FIX_SECTIONS if fix else SECTIONS

    if b["title"] is None or not b["title"].startswith(row_id + ": ") or len(b["title"]) <= len(row_id) + 2:
        problems.append("the first line must be '# %s: <what the %s is>'" % (row_id, "fix" if fix else "slice"))
    for k in fields:
        if k not in b["fields"]:
            problems.append("missing the header line '%s: ...' before the first section" % k)
    for k in b["fields"]:
        if k not in fields:
            problems.append("unknown header line '%s:' (only %s; anything else goes in %s)" % (k, ", ".join(fields), "Symptom" if fix else "Scope"))
    if fix and b["fields"].get("Kind", "fix") != "fix":
        problems.append("Kind: must be 'fix' in docs/briefs/fix-<slug>.md")
    for k in b.pop("dup_fields", []):
        problems.append("the header line '%s:' is there more than once" % k)
    for n in b.pop("stray", []):
        problems.append("line %d: text before the first section that is not the title or a header line" % n)
    for n in b.pop("bad_decisions", []):
        problems.append("line %d: a decision must be written '- **B<n>** <what was decided> (<who>, <date>)'" % n)
    for n in b.pop("bad_behaviors", []):
        problems.append("line %d: an intended behavior must be written '- **F<n>** <what the code does>'" % n)
    agreed = b["fields"].get("Agreed")
    if agreed == "pending":
        if not draft:
            problems.append("Agreed: pending: the brief is not agreed yet (check a draft with --draft)")
    elif agreed is not None and not valid_date(agreed):
        problems.append("Agreed: must be 'pending' or start with the date the brief was agreed, YYYY-MM-DD")
    mockup = b["fields"].get("Mockup")
    if mockup is not None and mockup != "none":
        mp = mockup.split()[0].strip("`")
        if not re.fullmatch(r"docs/mockups/m[0-9][\w.-]*\.html", mp):
            problems.append("Mockup: must be 'none' or docs/mockups/<file>.html")
        else:
            # The repo: docs/briefs/<row-id>.md is two levels below it.
            root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(path))))
            if not os.path.exists(os.path.join(root, mp)):
                problems.append("Mockup: %s does not exist" % mp)
    if b["sections"] != sections:
        problems.append("the sections must be, in order: %s (found: %s)" % (", ".join("## " + s for s in sections), ", ".join(b["sections"]) or "none"))

    if b["table_header"] != CHECKLIST_HEADER:
        problems.append("the Checklist must be a table with the columns | # | Item | Source | Evidence |")
    items = []
    for n, it in enumerate(b["items"], 1):
        c = it["cells"]
        where = "checklist line %d" % it["line"]
        if len(c) != 4:
            problems.append("%s: needs 4 cells, has %d" % (where, len(c)))
            continue
        iid, item, source, ev = c
        if iid != "C%d" % n:
            problems.append("%s: the id must be C%d (ids run C1, C2, ... in order)" % (where, n))
        if not item:
            problems.append("%s: the Item is empty" % where)
        if not source:
            problems.append("%s: the Source is empty (a criterion id, a decision B<n>, 'row', or a DESIGN section)" % where)
        kinds = evidence_kinds(ev)
        if not kinds:
            problems.append("%s: the Evidence is empty" % where)
        for k in kinds:
            if k not in EVIDENCE:
                problems.append("%s: unknown evidence kind %r (one of: %s)" % (where, k, ", ".join(EVIDENCE)))
        for part in ev.split(";"):
            words = part.split()
            if words and words[0].strip("`") == "hc" and len(words) < 2:
                problems.append("%s: 'hc' needs the scenario file, as 'hc m2.3e.hc'" % where)
        items.append({"id": iid, "item": item, "source": source, "evidence": ev, "kinds": kinds})
    if not items and b["table_header"] == CHECKLIST_HEADER:
        problems.append("the Checklist has no items")
    b["items"] = items

    sources = " ".join(i["source"] for i in items)
    all_kinds = {k for i in items for k in i["kinds"]}
    for d in b["decisions"]:
        if not re.search(r"(?<![\w-])%s(?![\w-])" % d, sources):
            problems.append("decision %s is the Source of no checklist item" % d)
    for d in b["behaviors"]:
        if not re.search(r"(?<![\w-])%s(?![\w-])" % d, sources):
            problems.append("intended behavior %s is the Source of no checklist item" % d)
    if fix:
        if not b["tests"]:
            problems.append("the Reproducing test section names no test as `TestX`")
        problems += batch_problems(b)
        if items and not any("Reproducing test" in i["source"] and "test" in i["kinds"] for i in items):
            problems.append("no item with Source 'Reproducing test' and 'test' evidence: the test fails at the brief commit and passes at HEAD")
    elif items and "plan" not in all_kinds:
        problems.append("no 'plan' item: every slice updates its docs/PLAN.md row")
    code = "\n".join(b["body"].get("Code", []))
    if items and re.search(r"internal/(?:ui|render)\b", code) and "hc" not in all_kinds:
        problems.append("the Code section names internal/ui or internal/render, but no item has 'hc' evidence (a handcheck/*.hc check)")
    build = code + "\n" + "\n".join(b["body"].get("Checklist", []))
    hits = sorted({t.strip() for t in re.findall(r"`([^`\n]+)`", build) if is_protected(t.strip())})
    if hits:
        problems.append("the Code section or the Checklist names a protected path (%s); a slice never changes one (docs/PROCESS.md, \"Protected paths\"): put the need in Stop and ask" % ", ".join(hits))

    plan = None
    try:
        if not fix:  # a fix has no PLAN row
            with open(plan_path, encoding="utf-8") as f:
                plan = f.read()
    except OSError as e:
        problems.append("cannot read %s: %s" % (plan_path, e.strerror))
    if plan is not None:
        crit = plan_criteria(plan, row_id)
        if crit is None:
            problems.append("no row for %s in %s (a slice table row **%s** or **<letter>** under its increment's heading)" % (row_id, plan_path, row_id))
        else:
            b["plan_criteria"] = crit
            for cid in required_ids(crit):
                if not re.search(r"(?<![\w-])%s(?![\w-])" % re.escape(cid), sources):
                    problems.append("the PLAN row's criterion %s is the Source of no checklist item" % cid)
            if re.search(r"(?i)\bby hand\b", crit) and items and "by-hand" not in all_kinds:
                problems.append("the PLAN row asks for a check by hand, but no item has 'by-hand' evidence")

    every = set(range(1, text.count("\n") + 2))
    for n, w in md_line_length.long_lines(text, every):
        problems.append("line %d: %d columns, over %d; wrap it (make check refuses it: "
                        ".claude/hooks/md_line_length.py)" % (n, w, md_line_length.LIMIT))

    for i, line in enumerate(text.splitlines(), 1):
        for rx, what in PRIVATE:
            if rx.search(line):
                problems.append("line %d: %s; a brief holds nothing private (docs/PROCESS.md, \"Nothing private\")" % (i, what))
        for m in URL.finditer(line):
            scheme, host = m.group(1).lower(), m.group(2).rstrip(".,;:!?")
            if "@" in host:
                problems.append("line %d: a URL with credentials in it; a brief holds nothing private" % i)
                host = host.rsplit("@", 1)[1]
            if EXAMPLE_HOST.match(host) or (scheme == "https" and PUBLIC_HOST.match(host)):
                continue
            problems.append("line %d: a %s:// address that is not an example; use chat.example, 192.0.2.1 or localhost (and only github.com, *.github.io or go.dev over https)" % (i, scheme))
    return problems, b


def named_in(symptom, title):
    """Each place the Symptom's text (its lines) names an entry's whole
    title in double quotes, as matches whose group 1 is the "(in part)"
    after it, or None."""
    text = " ".join(" ".join(symptom).split()).replace("\u201c", '"').replace("\u201d", '"')
    return re.finditer(r'(?="%s"(\s?%s)?)' % (re.escape(title), re.escape(IN_PART)), text)


def batch_problems(b):
    """What is wrong with a fix brief's `### Bug <n>` headings: nothing for
    a brief without one, which is for one fix commit."""
    bugs, loose = b["bugs"], b.pop("loose_tests", [])
    problems = ["line %d: a bug's heading must be '### Bug <n>: \"<its docs/BACKLOG.md title>\"'" % n for n in b.pop("bad_bugs", [])]
    if not bugs:
        return problems
    if [g["n"] for g in bugs] != list(range(1, len(bugs) + 1)):
        problems.append("the bugs under Reproducing test must be numbered 1, 2, ... in order")
    if not 2 <= len(bugs) <= BATCH_MAX:
        problems.append("a batch has 2 to %d bugs, this one %d (a fix for one bug has no '### Bug' heading)" % (BATCH_MAX, len(bugs)))
    if loose:
        problems.append("`%s` is named before the first bug's heading: name it under the bug it reproduces" % "`, `".join(loose))
    owner = {}
    for g in bugs:
        if not g["tests"]:
            problems.append("bug %d names no test as `TestX`" % g["n"])
        if not any(True for _ in named_in(b["body"].get("Symptom", []), g["title"])):
            problems.append("bug %d's entry \"%s\" is not named in the Symptom, in double quotes" % (g["n"], g["title"]))
        for t in g["tests"]:
            if t in owner:
                problems.append("`%s` is named under bugs %d and %d: each bug has its own tests" % (t, owner[t], g["n"]))
            owner.setdefault(t, g["n"])
    if len({g["title"] for g in bugs}) != len(bugs):
        problems.append("two bugs have the same title")
    return problems


RED_TEST = re.compile(r"^(?:[^/]+/)*(?:[^/]+_test\.go|testdata/.+)$")


def red_test_path(p):
    """Whether a fix brief's commit may carry p as its reproducing test: a
    `*_test.go` or `testdata/` file, never in a protected path or folder."""
    return RED_TEST.match(p) is not None and not is_protected(p) and \
        not any(is_protected("/".join(p.split("/")[:i])) for i in range(1, p.count("/") + 1))


def staged_problems(path):
    """--staged: what git has staged must be the brief alone, a fix brief's
    with its red test (`*_test.go`, `testdata/`). The brief commit changes
    nothing else: a PLAN row edit is a commit of its own, before the
    brief's. The PLAN lines the branch adds must fit 80 columns
    (plan_line_problems)."""
    path = os.path.abspath(path)
    # A GIT_DIR inherited from `git rebase --exec` in a worktree would
    # point git at another repository's index.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    top = subprocess.run(["git", "-C", os.path.dirname(path), "rev-parse", "--show-toplevel"],
                         capture_output=True, text=True, env=env)
    if top.returncode != 0:
        return ["--staged: not in a git work tree"]
    root = os.path.realpath(top.stdout.strip())
    rel = os.path.relpath(os.path.realpath(path), root).replace(os.sep, "/")
    diff = subprocess.run(["git", "-C", root, "diff", "--cached", "--name-only", "-z", "--no-renames"],
                          capture_output=True, text=True, env=env)
    if diff.returncode != 0:
        return ["--staged: git diff --cached failed: %s" % diff.stderr.strip()]
    out = diff.stdout
    paths = [p for p in out.split("\0") if p]
    fix = kind_of(rel.rsplit("/", 1)[-1]) == "fix"
    problems = []
    if rel not in paths:
        problems.append("--staged: the brief is not staged (git add %s)" % rel)
    other = sorted(p for p in paths if p != rel and not (fix and red_test_path(p)))
    if other:
        problems.append("--staged: the brief's commit would also change %s; the brief goes in a "
                        "commit of its own%s (a PLAN row edit first, as `docs(plan): ...`)"
                        % (", ".join(other), ", with its red test" if fix else ""))
    return problems + plan_line_problems(root, env)


@contextlib.contextmanager
def scratch_checkout(fix_lane, root, commit):
    """A detached worktree of root at commit, in a temporary folder;
    removed at the end, whatever happened."""
    tmp = tempfile.mkdtemp(prefix="check-brief-")
    scratch = os.path.join(tmp, "tree")
    try:
        fix_lane.git(root, "worktree", "add", "-q", "--detach", scratch, commit)
        yield scratch
    finally:
        fix_lane.git(root, "worktree", "remove", "--force", scratch, check=False)
        shutil.rmtree(tmp, ignore_errors=True)


def red_problems(path):
    """--staged: the tests a new fix brief names that are not red at the
    commit about to be made, as problem lines. Nothing for a slice brief,
    or a brief HEAD already has. The staged tree is committed to no
    branch and checked out in a scratch worktree, so that an unstaged
    test or fix changes nothing, and fix_lane.py's red_at runs the tests
    (a batch's one bug at a time), as it does for rebase.py."""
    path = os.path.realpath(path)
    if kind_of(os.path.basename(path)) != "fix":
        return []
    # Loaded here: only this check needs it.
    fix_lane = _load("scripts", "fix_lane", "fix_lane.py")
    try:
        root = os.path.realpath(fix_lane.git(os.path.dirname(path), "rev-parse", "--show-toplevel").strip())
        rel = os.path.relpath(path, root).replace(os.sep, "/")
        new = fix_lane.git(root, "diff", "--cached", "--name-only", "-z", "--no-renames", "--diff-filter=A").split("\0")
        if rel not in new:
            return []
        brief = parse(fix_lane.git(root, "show", ":" + rel))
        tests = brief["tests"]
        if not tests:
            return ["--staged: the staged brief's Reproducing test section names no test as `TestX`"]
        head = fix_lane.git(root, "rev-parse", "HEAD").strip()
        tree = fix_lane.git(root, "write-tree").strip()
        commit = fix_lane.git(root, "-c", "user.name=check_brief", "-c", "user.email=check_brief@example.com",
                              "commit-tree", tree, "-p", "HEAD", "-m", "check_brief.py --staged").strip()
        if brief["bugs"]:
            try:
                fix_lane.bug_files(root, "HEAD", commit, brief["bugs"])
                fix_lane.bug_entries(root, commit, brief["bugs"])
            except fix_lane.Refused as e:
                return ["--staged: %s" % e]
        with scratch_checkout(fix_lane, root, commit) as scratch:
            verdicts, bad, tail = fix_lane.red_at(scratch, head, commit, tests, brief["bugs"])
    except (fix_lane.Refused, OSError, ValueError) as e:
        return ["--staged: cannot run the reproducing tests: %s" % e]
    problems = ["--staged: `%s` %s%s, and every backticked test in the Reproducing test section must fail at "
                "the brief's commit: fix the test, or name one that is there for context without backticks"
                % (t, fix_lane.HOW[verdicts[t]], " (is its file staged? does it need a build tag?)" if verdicts[t] == "none" else "")
                for t in bad or []]
    if any(verdicts[t] == "none" for t in bad or []):
        problems.append("--staged: the end of go test's output:\n" + tail)
    return problems


PLAN_PATH = "docs/PLAN.md"


def plan_line_problems(root, env, base="origin/main"):
    """The docs/PLAN.md lines added from the merge base of base and HEAD to
    the working tree that are over md_line_length's limit, by its rules
    (tables, fences, headings and URLs pass), as problem lines; a git
    failure is one problem line."""
    def git(*args):
        return subprocess.run(["git", "-C", root, "--literal-pathspecs", *args],
                              capture_output=True, text=True, env=env, errors="replace")
    mb = git("merge-base", base, "HEAD")
    if mb.returncode != 0:
        return ["--staged: cannot check the %s lines the branch adds: git merge-base %s "
                "HEAD failed (git fetch origin main): %s" % (PLAN_PATH, base, mb.stderr.strip())]
    diff = git("diff", "-U0", "--no-color", "--no-ext-diff", "--no-renames",
               mb.stdout.strip(), "--", PLAN_PATH)
    if diff.returncode != 0:
        return ["--staged: git diff of %s failed: %s" % (PLAN_PATH, diff.stderr.strip())]
    added = set()
    for line in diff.stdout.splitlines():
        h = md_line_length.HUNK.match(line)
        if h:
            start, count = int(h.group(1)), int(h.group(2) or "1")
            added.update(range(start, start + count))
    if not added:
        return []
    try:
        with open(os.path.join(root, PLAN_PATH), encoding="utf-8", errors="replace", newline="") as f:
            text = f.read()
    except OSError as e:
        return ["--staged: cannot read %s: %s" % (PLAN_PATH, e)]
    return ["--staged: %s:%d: %d columns, over %d (make check's rule): wrap it before "
            "the brief's commit (in the PLAN commit while the branch is unpushed, else in "
            "a new docs(plan) commit)" % (PLAN_PATH, n, w, md_line_length.LIMIT)
            for n, w in md_line_length.long_lines(text, added)]


PATHS_TEST = "TestDocPathsExist"
# What a claim's commits change beside the brief (slice-brief, step 4).
CLAIM_DOCS = (PLAN_PATH, "docs/BACKLOG.md", "docs/backlog")


def plan_path_problems(path):
    """--staged: archtest's TestDocPathsExist at each commit of HEAD, merges
    included, that changes one of CLAIM_DOCS and is on no branch of origin
    (as they are locally, no fetch: `git fetch origin` refreshes them), as
    problem lines: the test's own, one per path a doc names that the
    commit lacks, or the end of go test's output when the test did not
    pass for another reason. The test itself runs, not a copy of its rule.
    Nothing without an origin/main ref: plan_line_problems refuses that."""
    fix_lane = _load("scripts", "fix_lane", "fix_lane.py")
    problems = []
    try:
        root = fix_lane.git(os.path.dirname(os.path.realpath(path)), "rev-parse", "--show-toplevel").strip()
        if not fix_lane.git(root, "rev-parse", "--verify", "-q", "origin/main", check=False).strip():
            return []
        # --full-history: no commit is left out because a merge dropped its change.
        commits = fix_lane.git(root, "rev-list", "--reverse", "--full-history", "HEAD", "--not",
                               "--remotes=origin", "--", *(":(top)" + p for p in CLAIM_DOCS)).split()
        for commit in commits:
            with scratch_checkout(fix_lane, root, commit) as scratch:
                r = subprocess.run(["go", "test", "-count=1", "-v", "-timeout", fix_lane.RED_TIMEOUT,
                                    "-run", "^%s$" % PATHS_TEST, "./internal/archtest"],
                                   cwd=scratch, capture_output=True, text=True, encoding="utf-8",
                                   errors="replace", env=fix_lane.env())
            output = r.stdout + r.stderr
            if r.returncode == 0 and "--- PASS: %s " % PATHS_TEST in output:
                continue
            at = "--staged: commit %s: " % commit[:9]
            found = re.findall(r"(?m)(?<=\s)(\S+\.md:\d+: .*)$", output)
            problems += [at + line + " (each commit must pass alone: mend this one before the "
                         "brief's commit, unless `git fetch origin` shows it is pushed; the brief's "
                         "own path comes later, with `in review`)" for line in found]
            if not found:
                problems.append(at + "%s did not pass; the end of go test's output:\n%s"
                                % (PATHS_TEST, "\n".join(output.strip().splitlines()[-20:])))
    except (fix_lane.Refused, OSError) as e:
        return problems + ["--staged: cannot check the paths %s name: %s" % (" and ".join(CLAIM_DOCS), e)]
    return problems


def backlog_entries(text):
    """Every `### ` heading of a BACKLOG text outside code fences, its
    whitespace runs one space, with the lines up to the next heading of
    its level or above, but for blank ones at its end (those change with
    the entry after it): (title, lines) pairs in the text's order."""
    entries = []
    fence = open_entry = False
    for line in text.splitlines():
        stripped = line.lstrip()
        if stripped.startswith("```") or stripped.startswith("~~~"):
            fence = not fence
        elif not fence and re.match(r"#{1,3} ", line):
            open_entry = line.startswith("### ")
            if open_entry:
                entries.append((" ".join(line[4:].split()), []))
            continue
        if open_entry:
            entries[-1][1].append(line)
    for _, lines in entries:
        while lines and not lines[-1].strip():
            lines.pop()
    return entries


def backlog_titles(text):
    """The titles of backlog_entries."""
    return [t for t, _ in backlog_entries(text)]


IN_PART = "(in part)"


def closed_problems(path, backlog_path):
    """For --closed: one problem per BACKLOG entry the fix brief's Symptom
    names, in double quotes and whole, that backlog_path still lists. A
    title followed by "(in part)" names an entry the fix closes only in
    part, which stays (updated); the same title named again without it
    still counts."""
    with open(path, encoding="utf-8") as f:
        b = parse(f.read())
    if not FIX_ID.match(os.path.basename(path)[:-3] if path.endswith(".md") else "") or "Symptom" not in b["body"]:
        return ["--closed takes a fix brief (docs/briefs/fix-<slug>.md, with a ## Symptom)"]
    titles = backlog_titles(_load("scripts", "entries", "entries.py").tree_text(backlog_path))
    problems = []
    for t in titles:
        if t and t not in problems and any(m.group(1) is None for m in named_in(b["body"]["Symptom"], t)):
            problems.append(t)
    return ["the Symptom names the BACKLOG entry \"%s\", which is still listed: "
            "the fix deletes the entry's file under docs/backlog/" % t for t in problems]


def main(argv):
    args = argv[1:]
    as_json = False
    draft = False
    staged = False
    closed = False
    plan = None
    backlog = None
    paths = []
    while args:
        a = args.pop(0)
        if a == "--json":
            as_json = True
        elif a == "--draft":
            draft = True
        elif a == "--staged":
            staged = True
        elif a == "--plan" and args:
            plan = args.pop(0)
        elif a == "--closed":
            closed = True
        elif a == "--backlog" and args:
            backlog = args.pop(0)
        elif a.startswith("-"):
            paths = []
            break
        else:
            paths.append(a)
    if len(paths) != 1 or (closed and (draft or staged or as_json or plan is not None)) or (backlog is not None and not closed):
        print("\n".join(__doc__.strip().splitlines()[2:4]), file=sys.stderr)
        return 2
    path = paths[0]
    if closed:
        if backlog is None:
            backlog = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(path))), "BACKLOG.md")
        for p in (path, backlog):
            if not os.path.isfile(p):
                print("%s: no such file" % p, file=sys.stderr)
                return 2
        problems = closed_problems(path, backlog)
        for p in problems:
            print("%s: %s" % (path, p), file=sys.stderr)
        return 1 if problems else 0
    if plan is None:
        plan = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(path))), "PLAN.md")
    if not os.path.isfile(path):
        print("%s: no such file" % path, file=sys.stderr)
        return 2
    problems, b = check(path, plan, draft)
    if staged:
        problems += staged_problems(path) + plan_path_problems(path)
        if not problems:
            problems = red_problems(path)
    if problems:
        for p in problems:
            print("%s: %s" % (path, p), file=sys.stderr)
        return 1
    if as_json:
        b.pop("body", None)
        b.pop("table_header", None)
        json.dump(b, sys.stdout, indent=2, ensure_ascii=False)
        print()
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

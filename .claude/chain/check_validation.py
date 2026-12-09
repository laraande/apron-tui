#!/usr/bin/env python3
"""Prepare the validator's input, and check its report (docs/CHAIN.md, agent 3).

Usage:
  check_validation.py prepare [--draft] --brief B --base REV --head REV --worktree DIR --out DIR
  check_validation.py check --input DIR/input.json REPORT

prepare writes, in --out: checklist.json (check_brief.py --json; --draft
lets `Agreed: pending` through, for a trial), diff.patch (git diff
base...head), files.txt (git diff --name-status --no-renames base...head,
one `status<TAB>path` line each, the path unquoted; a changed path with a
tab or newline is refused) and input.json, the validator's prompt, which it
also prints. The worktree must be at --head: the validator reads the code
there.

check reads the validator's answer (REPORT: its whole text, of which the
last ```json block is the report, or the JSON alone) and checks what a
script can: the shape; base, head, brief and agreed against the input;
every checklist item once, in order; the status of each item against its
evidence kinds; the by-hand list; that every quote is on its line (or
within three lines) in the head commit, and is most of that line; that
each piece of evidence is in its kind of file, and is the test or file
the item names; in_diff against files.txt, and that plan, readme and
design evidence is changed in the diff; the protected paths, computed
again with the push gate's rule; and the verdict. It cannot judge whether a test really pins the behavior:
the reviews and the user do.

Exit status 0 with no output when the report passes; 1 with one problem
per line on stderr; 2 on a usage error. Standard library only.
"""

import importlib.util
import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
CLAUDE = os.path.dirname(HERE)


def _load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


check_brief = _load("check_brief", os.path.join(CLAUDE, "skills", "slice-brief", "check_brief.py"))
push_gate = _load("push_gate", os.path.join(CLAUDE, "hooks", "push-gate.py"))

STATUSES = ("evidenced", "missing", "by-hand")
VERDICTS = ("pass", "missing", "stop")
NEAR = 3  # lines either side of `where` a quote may be on
MIN_QUOTE = 12  # a quote is this long, or the whole of a shorter line
HEX = re.compile(r"^[0-9a-f]{7,40}$")
# The file each kind of evidence must be in.
KIND_FILE = {
    "test": (lambda p: p.endswith("_test.go"), "a _test.go file"),
    "golden": (lambda p: p.endswith(".golden") and ("/testdata/" in p or p.startswith("testdata/")),
               "a testdata/**/*.golden file"),
    "hc": (lambda p: p.startswith("handcheck/") and p.endswith(".hc"), "handcheck/*.hc"),
    "notes": (lambda p: p == "NOTES.md", "NOTES.md"),
    "plan": (lambda p: p == "docs/PLAN.md", "docs/PLAN.md"),
    "readme": (lambda p: p == "README.md", "README.md"),
    "design": (lambda p: p == "docs/DESIGN.md", "docs/DESIGN.md"),
}
IN_DIFF = ("plan", "readme", "design")  # evidence that the PR itself must change
REV = re.compile(r"^[0-9A-Za-z][0-9A-Za-z._/~^-]*$")  # never an option


USAGE = "\n".join(__doc__.strip().splitlines()[2:5])


class UsageError(Exception):
    pass


def git(worktree, *args):
    out = subprocess.run(["git", "-C", worktree] + list(args), check=True, capture_output=True).stdout
    try:
        return out.decode("utf-8")
    except UnicodeDecodeError as e:
        raise UsageError("git %s: output that is not UTF-8 (a path?): %s" % (args[0], e))


def prepare(brief, base, head, worktree, out, draft=False):
    """Write the validator's input files in out; return the input object."""
    for rev in (base, head):
        if not REV.match(rev):
            raise UsageError("not a revision: %r" % rev)
    brief = os.path.abspath(brief)
    worktree = os.path.abspath(worktree)
    # Open question for the workflow (docs/CHAIN.md): the brief comes
    # from where the caller says; nothing here compares it with base.
    plan = os.path.join(os.path.dirname(os.path.dirname(brief)), "PLAN.md")
    problems, b = check_brief.check(brief, plan, draft)
    if problems:
        raise UsageError("\n".join("%s: %s" % (brief, p) for p in problems))
    b.pop("body", None)
    b.pop("table_header", None)
    head_sha = git(worktree, "rev-parse", "--verify", head + "^{commit}").strip()
    at = git(worktree, "rev-parse", "HEAD").strip()
    if at != head_sha:
        raise UsageError("the worktree is at %s, not at %s (%s)" % (at[:12], head, head_sha[:12]))
    base_sha = git(worktree, "rev-parse", "--verify", base + "^{commit}").strip()
    os.makedirs(out, exist_ok=True)
    out = os.path.abspath(out)
    paths = {k: os.path.join(out, f) for k, f in
             (("checklist", "checklist.json"), ("diff", "diff.patch"), ("files", "files.txt"))}
    with open(paths["checklist"], "w", encoding="utf-8") as f:
        json.dump(b, f, indent=2, ensure_ascii=False)
        f.write("\n")
    rng = "%s...%s" % (base_sha, head_sha)
    with open(paths["diff"], "w", encoding="utf-8") as f:
        f.write(git(worktree, "diff", "--no-renames", rng))
    # -z: git quotes a path with a non-ASCII byte otherwise.
    fields = git(worktree, "diff", "-z", "--name-status", "--no-renames", rng).split("\0")
    lines = []
    for status, path in zip(fields[0::2], fields[1::2]):
        if "\t" in path or "\n" in path or "\r" in path:
            raise UsageError("a changed path has a tab or newline in it: %r" % path)
        lines.append("%s\t%s\n" % (status, path))
    with open(paths["files"], "w", encoding="utf-8") as f:
        f.write("".join(lines))
    mockup = mockup_path(worktree, b["fields"].get("Mockup", "none"))
    inp = {
        "brief": brief, "checklist": paths["checklist"], "mockup": mockup,
        "worktree": worktree, "base": base_sha, "head": head_sha,
        "diff": paths["diff"], "files": paths["files"],
    }
    with open(os.path.join(out, "input.json"), "w", encoding="utf-8") as f:
        json.dump(inp, f, indent=2)
        f.write("\n")
    return inp


def mockup_path(worktree, value):
    """The brief's Mockup as an absolute path in the worktree, or none."""
    if value == "none":
        return value
    parts = value.split("/")
    if os.path.isabs(value) or ".." in parts or parts[:2] != ["docs", "mockups"] or len(parts) < 3:
        raise UsageError("Mockup %r is not a file under docs/mockups/" % value)
    path = os.path.join(worktree, value)
    if not os.path.isfile(path):
        raise UsageError("Mockup %r: no such file in the worktree" % value)
    return path


def names_match(name, ref):
    """Whether ref is the named test (or a subtest of it); `X*` is a prefix."""
    if name.endswith("*"):
        return ref.startswith(name[:-1])
    return ref == name or ref.startswith(name + "/")


def named(evidence_text, kind):
    """What the item's evidence text names for a kind (`test TestX` → TestX), or None."""
    for part in evidence_text.split(";"):
        words = part.split()
        if len(words) >= 2 and words[0].strip("`") == kind:
            name = words[1].strip("`.,:")
            if kind == "hc" and name.startswith("handcheck/"):
                name = name[len("handcheck/"):]
            return name
    return None


def extract(text):
    """The report: the last ```json block of the answer, or the text itself."""
    blocks = re.findall(r"^```json[ \t]*\n(.*?)^```[ \t]*$", text, re.S | re.M)
    return json.loads(blocks[-1] if blocks else text)


def changed(files_text):
    """The paths of a --name-status --no-renames listing."""
    paths = []
    for line in files_text.splitlines():
        parts = line.split("\t")
        if len(parts) >= 2:
            paths.append(parts[-1])
    return paths


def at_head(worktree, head, rel):
    """The lines of rel in the head commit, or None if it has no such file.
    Read from git, not the disk: an untracked file or an edit that is not
    committed is not evidence."""
    r = subprocess.run(["git", "-C", worktree, "cat-file", "blob", "%s:%s" % (head, rel)],
                       capture_output=True)
    if r.returncode != 0:
        return None
    return r.stdout.decode("utf-8", "replace").splitlines()


def quote_near(worktree, head, where, quote):
    """A problem with a piece of evidence's where and quote, or None."""
    if not isinstance(where, str):
        return "where %r is not path:line" % (where,)
    m = re.match(r"^(.+):([0-9]+)$", where)
    if not m:
        return "where %r is not path:line" % where
    rel, line = m.group(1), int(m.group(2))
    if os.path.isabs(rel) or ".." in rel.split("/") or rel.startswith("./"):
        return "where %r is not a path relative to the worktree (no /, ./ or ..)" % where
    lines = at_head(worktree, head, rel)
    if lines is None:
        return "where %r: no such file in the head commit" % where
    if not isinstance(quote, str) or not quote.strip():
        return "where %r: no quote" % where
    if not 1 <= line <= len(lines):
        return "where %r: the file has %d lines" % (where, len(lines))
    q = quote.strip()
    lo, hi = max(1, line - NEAR), min(len(lines), line + NEAR)
    if not any(q in lines[i - 1] for i in range(lo, hi + 1)):
        return "where %r: the quote is not on lines %d-%d: %r" % (where, lo, hi, q)
    if not any(q in lines[i - 1] and len(q) >= min(MIN_QUOTE, len(lines[i - 1].strip()))
               for i in range(lo, hi + 1)):
        return "where %r: the quote %r is too short: quote %d characters, or the whole line" % (where, q, MIN_QUOTE)
    return None


def check(inp, report):
    problems = []
    with open(inp["checklist"], encoding="utf-8") as f:
        checklist = json.load(f)
    with open(inp["files"], encoding="utf-8") as f:
        paths = changed(f.read())
    worktree = inp["worktree"]
    if not isinstance(report, dict):
        return ["the report is not a JSON object"]

    for k in ("base", "head"):
        v = report.get(k)
        v = v.lower() if isinstance(v, str) else v
        if not isinstance(v, str) or not HEX.match(v) or not inp[k].startswith(v):
            problems.append("%s %r is not the input's %s (7 or more hex digits)" % (k, v, inp[k][:12]))
    brief = report.get("brief")
    if not isinstance(brief, str) or not brief or not inp.get("brief", "").endswith("/" + brief.lstrip("/")):
        problems.append("brief %r is not the input's %r" % (brief, inp.get("brief")))
    agreed = checklist.get("fields", {}).get("Agreed")
    if report.get("agreed") != agreed:
        problems.append("agreed %r is not the brief's %r" % (report.get("agreed"), agreed))

    protected = sorted(p for p in paths if push_gate.is_protected(p))
    got = report.get("protected")
    if not isinstance(got, list) or not all(isinstance(p, str) for p in got) or sorted(got) != protected:
        problems.append("protected is %r; the changed protected paths are %r" % (got, protected))

    items = report.get("items")
    want_ids = [i["id"] for i in checklist["items"]]
    if not isinstance(items, list) or [i.get("id") if isinstance(i, dict) else None for i in items] != want_ids:
        got_ids = [i.get("id") if isinstance(i, dict) else i for i in items] if isinstance(items, list) else items
        problems.append("items are %r; the checklist's are %r" % (got_ids, want_ids))
        items = [i for i in items if isinstance(i, dict)] if isinstance(items, list) else []

    kinds_of = {i["id"]: i["kinds"] for i in checklist["items"]}
    text_of = {i["id"]: i.get("evidence", "") for i in checklist["items"]}
    missing_any = False
    for it in items:
        iid = it.get("id")
        if not isinstance(iid, str) or iid not in kinds_of:
            continue
        kinds = kinds_of[iid]
        needed = [k for k in kinds if k != "by-hand"]
        status = it.get("status")
        evidence = it.get("evidence", [])
        if status not in STATUSES:
            problems.append("%s: status %r" % (iid, status))
            continue
        if not isinstance(evidence, list):
            problems.append("%s: evidence is not a list" % iid)
            evidence = []
        found = set()
        for n, e in enumerate(evidence, 1):
            if not isinstance(e, dict):
                problems.append("%s: evidence %d is not an object" % (iid, n))
                continue
            if e.get("kind") not in needed:
                problems.append("%s: evidence %d has kind %r; the item's are %r" % (iid, n, e.get("kind"), needed))
                continue
            p = quote_near(worktree, inp["head"], e.get("where"), e.get("quote"))
            if p:
                problems.append("%s: evidence %d: %s" % (iid, n, p))
                continue
            kind = e["kind"]
            rel = e["where"].rsplit(":", 1)[0]
            ok, what = KIND_FILE[kind] if kind in KIND_FILE else (lambda p: True, "")
            if not ok(rel):
                problems.append("%s: evidence %d: %s evidence must be in %s, not the file %s" % (iid, n, kind, what, rel))
                continue
            name = named(text_of[iid], kind)
            if name and kind in ("test", "notes") and not (isinstance(e.get("ref"), str) and names_match(name, e["ref"])):
                problems.append("%s: evidence %d: ref %r is not the item's %s" % (iid, n, e.get("ref"), name))
                continue
            if name and kind == "hc" and rel != "handcheck/" + name:
                problems.append("%s: evidence %d: %s is not the item's handcheck/%s" % (iid, n, rel, name))
                continue
            if e.get("in_diff") is not (rel in paths):
                problems.append("%s: evidence %d: in_diff is %r, but %s is %sin the diff"
                                % (iid, n, e.get("in_diff"), rel, "" if rel in paths else "not "))
                continue
            if kind in IN_DIFF and rel not in paths:
                problems.append("%s: evidence %d: %s evidence must be changed in the diff; %s is not"
                                % (iid, n, kind, rel))
                continue
            found.add(kind)
        lacking = [k for k in needed if k not in found]
        if status == "by-hand" and needed:
            problems.append("%s: by-hand, but the item also needs %r" % (iid, needed))
        elif status == "evidenced" and lacking:
            problems.append("%s: evidenced, but no valid evidence of kind %r" % (iid, lacking))
        elif status == "missing":
            missing_any = True
            mk = it.get("missing_kinds")
            # A kind may be missing and still have evidence that covers
            # part of the item; a kind with none must be in missing_kinds.
            if (not mk or not isinstance(mk, list) or not all(isinstance(k, str) for k in mk)
                    or not set(mk) <= set(needed)):
                problems.append("%s: missing_kinds %r is not a part of %r" % (iid, mk, needed))
            elif set(lacking) - set(mk):
                problems.append("%s: no evidence of %r, but missing_kinds is %r"
                                % (iid, sorted(set(lacking) - set(mk)), mk))
            if not it.get("finding"):
                problems.append("%s: missing, with no finding" % iid)
        elif status == "evidenced" and not needed:
            problems.append("%s: evidenced, but its only kind is by-hand" % iid)

    want_hand = [i["id"] for i in checklist["items"] if "by-hand" in i["kinds"]]
    by_hand = report.get("by_hand")
    got_hand = ([b.get("id") if isinstance(b, dict) else b for b in by_hand]
                if isinstance(by_hand, list) else by_hand)
    if isinstance(by_hand, list):
        for b in by_hand:
            if not isinstance(b, dict) or not isinstance(b.get("what"), str) or not b["what"].strip():
                problems.append("by_hand entry %r is not {\"id\": ..., \"what\": \"...\"}" % (b,))
    if got_hand != want_hand:
        problems.append("by_hand is %r; the by-hand items are %r" % (got_hand, want_hand))

    verdict = "stop" if protected else ("missing" if missing_any else "pass")
    if report.get("verdict") not in VERDICTS or report.get("verdict") != verdict:
        problems.append("verdict is %r; from the items and paths it is %r" % (report.get("verdict"), verdict))
    return problems


def main(argv):
    args = argv[1:]
    try:
        if not args:
            raise UsageError(USAGE)
        cmd = args.pop(0)
        opts, rest, draft = {}, [], False
        while args:
            a = args.pop(0)
            if a == "--draft":
                draft = True
            elif a.startswith("--") and args:
                opts[a[2:]] = args.pop(0)
            elif a.startswith("-"):
                raise UsageError("unknown option %s" % a)
            else:
                rest.append(a)
        if cmd == "prepare":
            need = ("brief", "base", "head", "worktree", "out")
            if rest or set(opts) != set(need):
                raise UsageError(USAGE)
            inp = prepare(opts["brief"], opts["base"], opts["head"], opts["worktree"], opts["out"], draft)
            json.dump(inp, sys.stdout, indent=2)
            print()
            return 0
        if cmd == "check":
            if draft or set(opts) != {"input"} or len(rest) != 1:
                raise UsageError(USAGE)
            with open(opts["input"], encoding="utf-8") as f:
                inp = json.load(f)
            with open(rest[0], encoding="utf-8") as f:
                text = f.read()
            try:
                report = extract(text)
            except ValueError as e:
                print("%s: no JSON report: %s" % (rest[0], e), file=sys.stderr)
                return 1
            problems = check(inp, report)
            for p in problems:
                print("%s: %s" % (rest[0], p), file=sys.stderr)
            return 1 if problems else 0
        raise UsageError(USAGE)
    except UsageError as e:
        print(e, file=sys.stderr)
        return 2
    except (OSError, subprocess.CalledProcessError) as e:
        print("check_validation: %s" % (getattr(e, "stderr", None) or e), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))

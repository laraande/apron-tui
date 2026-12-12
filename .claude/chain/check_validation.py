#!/usr/bin/env python3
"""Prepare the validator's input, and check its report (docs/CHAIN.md, agent 3).

Usage:
  check_validation.py prepare [--draft] --brief B --brief-commit REV --base REV --head REV --worktree DIR --out DIR
  check_validation.py check --input DIR/input.json (REPORT | --run-out OUT --label LABEL --save FILE)

prepare first pins the brief (docs/CHAIN.md, Safety): B is
docs/briefs/<row-id>.md in the worktree; --brief-commit is the commit you
agreed it at, named in the workflow's arguments you approved. That commit
is on the branch (base is an ancestor of it, and it of head); between base
and it no brief but B changes; after it no file under docs/briefs/
changes, and B in the worktree is as committed. A fix brief's commits may
also add its reproducing test (*_test.go files, testdata/), committed red
with it; the fold moves the test into the fix's commit (fix_lane.py move).
The brief, the PLAN row
it is checked against, and the brief's mockup are read at that commit, so
a builder can't edit the checklist it is checked by, or the mockup.

prepare writes, in --out: checklist.json (check_brief.py --json; --draft
lets `Agreed: pending` through, for a trial), diff.patch (git diff
base...head), files.txt (git diff --name-status --no-renames base...head,
one `status<TAB>path` line each, the path unquoted; a changed path with a
tab or newline is refused) and input.json, the validator's prompt, which it
also prints; its shortstat (git diff --no-renames --shortstat base...head)
is what slice-build's reviews must say they saw. The worktree must be at
--head: the validator reads the code there.

check reads the validator's answer, of which the last ```json block is the
report (or the whole text, the JSON alone). The workflow names the answer
by its run and step (--run-out, --label): check reads it from the run's
journal (runlog.py), as the harness returned it to the script, and saves
a copy at --save; no agent ever retypes it (in the M2.3e runs a runner
retyping it as base64 changed it). By hand, REPORT is a file holding the
answer. check then checks what a
script can: the shape; base, head, brief and agreed against the input;
every checklist item once, in order; the status of each item against its
evidence kinds; the by-hand list; that every quote is on its line (or
within three lines) in the head commit (a misplaced one's problem says
where it is, in the files the diff changes), and is most of that line; that
each piece of evidence is in its kind of file, and is the test or file
the item names; in_diff against files.txt, and that plan, readme and
design evidence is changed in the diff; the protected paths, computed
again with the push gate's rule; and the verdict. It cannot judge whether a test really pins the behavior:
the reviews and the user do.

Exit status 0 when the report passes, printing what it checked
({"verdict": ..., "items": [[id, status], ...], "sha256": <of the answer's
UTF-8 bytes>, "report_sha256": <of the json block it checked>}) for the
workflow to compare with the answer and block it acts on; 1 with one
problem per line on stderr, and only for problems in the report; 2 on a
usage error, an input that isn't JSON, an answer that isn't text, or
when the journal has no such answer. Standard library only.
"""

import functools
import hashlib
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
runlog = _load("runlog", os.path.join(HERE, "runlog.py"))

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


def git_env():
    """The environment without GIT_*: rebase --exec exports GIT_DIR, which
    would point git at another repository than the worktree's."""
    return {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}


def git(worktree, *args):
    out = subprocess.run(["git", "-C", worktree] + list(args), check=True, capture_output=True, env=git_env()).stdout
    try:
        return out.decode("utf-8")
    except UnicodeDecodeError as e:
        raise UsageError("git %s: output that is not UTF-8 (a path?): %s" % (args[0], e))


BRIEF_PATH = re.compile(r"^docs/briefs/[^/]+\.md$")
# What a fix brief's commit may carry besides the brief: its reproducing
# test, never in a protected path. One rule with check_brief.py --staged.
red_test_path = check_brief.red_test_path


def is_ancestor(worktree, a, b):
    r = subprocess.run(["git", "-C", worktree, "merge-base", "--is-ancestor", a, b], capture_output=True,
                       env=git_env())
    if r.returncode not in (0, 1):
        raise UsageError("git merge-base: %s" % r.stderr.decode("utf-8", "replace").strip())
    return r.returncode == 0


def briefs_changed(worktree, a, b):
    """The paths under docs/briefs/ (in any case) changed between a and b."""
    fields = git(worktree, "diff", "-z", "--name-only", "--no-renames", a, b).split("\0")
    return sorted(p for p in fields if p.lower().startswith("docs/briefs/"))


def pin(worktree, rel, base, brief_commit, head):
    """Refuse a brief that isn't the one agreed at brief_commit (all SHAs)."""
    if brief_commit != base and not is_ancestor(worktree, base, brief_commit) \
            and not is_ancestor(worktree, brief_commit, base):
        # Neither contains the other: main moved after the branch was cut
        # (wf_06fc09b9-684, a PR merged in between).
        raise UsageError("base moved: %s is not an ancestor of the brief commit %s: rebase the branch onto "
                         "the base (origin/main) and pass the rebased brief commit; or the brief commit is "
                         "another branch's" % (base[:12], brief_commit[:12]))
    if brief_commit == base or not is_ancestor(worktree, base, brief_commit):
        raise UsageError("--brief-commit %s is not a commit of the branch after base" % brief_commit[:12])
    if not is_ancestor(worktree, brief_commit, head):
        raise UsageError("--brief-commit %s is not an ancestor of head" % brief_commit[:12])
    try:
        git(worktree, "cat-file", "-e", "%s:%s" % (brief_commit, rel))
    except subprocess.CalledProcessError:
        raise UsageError("%s is not in --brief-commit %s" % (rel, brief_commit[:12]))
    other = [p for p in briefs_changed(worktree, base, brief_commit) if p != rel]
    if other:
        raise UsageError("the branch changes another brief before --brief-commit: %s" % ", ".join(other))
    # The user agrees the brief by this SHA, and prepare() reads PLAN and the
    # mockup at it too: from the brief's first commit through the pin, a
    # commit changes the brief and nothing else. Commits before the first
    # (a draft mockup PR's) were agreed on their own.
    # The branch's own line (a merge's other side is not the branch's).
    commits = [x.split() for x in git(worktree, "rev-list", "--first-parent", "--reverse", "--parents",
                                      "%s..%s" % (base, brief_commit)).splitlines()]
    fix = check_brief.kind_of(rel.rsplit("/", 1)[-1]) == "fix"
    seen = False
    for c, *parents in commits:
        if seen and len(parents) > 1:
            raise UsageError("the merge %s comes between the brief's first commit and the pin: rebase "
                             "the branch instead, with the brief first" % c[:12])
        paths = [p for p in git(worktree, "diff-tree", "-z", "--root", "--no-commit-id", "--name-only", "-r",
                                "--no-renames", "-m", c).split("\0") if p]
        seen = seen or rel in paths
        more = sorted(set(p for p in paths if p != rel and not (fix and red_test_path(p))))
        if seen and more:
            raise UsageError("brief commit %s changes more than the brief%s: %s" % (
                c[:12], " and its reproducing test (*_test.go, testdata/)" if fix else "", ", ".join(more)))
    after = briefs_changed(worktree, brief_commit, head)
    if after:
        raise UsageError("a brief changed after --brief-commit %s: %s" % (brief_commit[:12], ", ".join(after)))
    if git(worktree, "status", "--porcelain", "--untracked-files=all", "--", "docs/briefs").strip():
        raise UsageError("the worktree has uncommitted changes under docs/briefs/")


def prepare(brief, base, head, worktree, out, brief_commit, draft=False):
    """Write the validator's input files in out; return the input object."""
    for rev in (base, head, brief_commit):
        if not REV.match(rev):
            raise UsageError("not a revision: %r" % rev)
    brief = os.path.realpath(brief)
    worktree = os.path.realpath(worktree)
    rel = os.path.relpath(brief, worktree).replace(os.sep, "/")
    if not BRIEF_PATH.match(rel):
        raise UsageError("the brief %s is not docs/briefs/<row-id>.md in the worktree" % brief)
    head_sha = git(worktree, "rev-parse", "--verify", head + "^{commit}").strip()
    at = git(worktree, "rev-parse", "HEAD").strip()
    if at != head_sha:
        raise UsageError("the worktree is at %s, not at %s (%s)" % (at[:12], head, head_sha[:12]))
    base_sha = git(worktree, "rev-parse", "--verify", base + "^{commit}").strip()
    pin_sha = git(worktree, "rev-parse", "--verify", brief_commit + "^{commit}").strip()
    pin(worktree, rel, base_sha, pin_sha, head_sha)
    os.makedirs(out, exist_ok=True)
    out = os.path.abspath(out)
    # The brief and PLAN as agreed: check_brief reads them at the pin.
    pinned = os.path.join(out, "pinned")
    os.makedirs(os.path.join(pinned, "docs", "briefs"), exist_ok=True)
    pinned_brief = os.path.join(pinned, rel)
    pinned_plan = os.path.join(pinned, "docs", "PLAN.md")
    for path, name in ((pinned_brief, rel), (pinned_plan, "docs/PLAN.md")):
        try:
            text = git(worktree, "show", "%s:%s" % (pin_sha, name))
        except subprocess.CalledProcessError:
            raise UsageError("%s is not in --brief-commit %s" % (name, pin_sha[:12]))
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
    # The mockup as agreed too: docs/mockups/ isn't protected, and the
    # validator compares the goldens with it. check_brief looks for it next
    # to the pinned brief's docs/.
    mockup = mockup_value(pinned_brief)
    if mockup != "none" and MOCKUP_PATH.match(mockup):
        try:
            text = git(worktree, "show", "%s:%s" % (pin_sha, mockup))
        except subprocess.CalledProcessError:
            text = None  # check_brief reports it missing
        if text is not None:
            os.makedirs(os.path.dirname(os.path.join(pinned, mockup)), exist_ok=True)
            with open(os.path.join(pinned, mockup), "w", encoding="utf-8") as f:
                f.write(text)
    problems, b = check_brief.check(pinned_brief, pinned_plan, draft)
    if problems:
        raise UsageError("\n".join("%s: %s" % (rel, p.replace(pinned_brief, rel).replace(pinned_plan, "docs/PLAN.md at --brief-commit")) for p in problems))
    b.pop("body", None)
    b.pop("table_header", None)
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
    mockup = mockup_path(pinned, mockup)
    inp = {
        "brief": brief, "checklist": paths["checklist"], "mockup": mockup,
        "worktree": worktree, "base": base_sha, "head": head_sha, "brief_commit": pin_sha,
        "diff": paths["diff"], "files": paths["files"],
        # What the reviews must say they saw (slice-build.js reviews()).
        "shortstat": git(worktree, "diff", "--no-renames", "--shortstat", rng).strip(),
    }
    with open(os.path.join(out, "input.json"), "w", encoding="utf-8") as f:
        json.dump(inp, f, indent=2)
        f.write("\n")
    return inp


MOCKUP_PATH = re.compile(r"^docs/mockups/m[0-9][\w.-]*\.html$")  # check_brief's rule


def mockup_value(brief_path):
    """The brief's Mockup path as check_brief reads it (the header field,
    its first word, no backticks), or none."""
    with open(brief_path, encoding="utf-8") as f:
        value = check_brief.parse(f.read())["fields"].get("Mockup") or "none"
    return value.split()[0].strip("`") if value.split() else "none"


def mockup_path(worktree, value):
    """The brief's Mockup as an absolute path under worktree (the pinned
    copy), or none."""
    if value == "none":
        return value
    parts = value.split("/")
    if os.path.isabs(value) or ".." in parts or parts[:2] != ["docs", "mockups"] or len(parts) < 3:
        raise UsageError("Mockup %r is not a file under docs/mockups/" % value)
    path = os.path.join(worktree, value)
    if not os.path.isfile(path):
        raise UsageError("Mockup %r: not in --brief-commit" % value)
    return path


def names_match(name, ref):
    """Whether ref is the named test (or a subtest of it); `X*` is a prefix."""
    if name.endswith("*"):
        return ref.startswith(name[:-1])
    return ref == name or ref.startswith(name + "/")


# What a name after a kind looks like; a word that doesn't is prose
# (`test that a cancel keeps the draft`), not a name. A Go test or fuzz
# test, with a subtest or a `*` prefix; a NOTES entry; a scenario file.
NAME = {
    "test": re.compile(r"(?:Test|Fuzz|Benchmark|Example)(?:[^a-z\W]\w*)?(?:/\S*)?\*?"),
    "notes": re.compile(r"N[0-9]+"),
    "hc": re.compile(r"(?:handcheck/)?[\w.-]+\.hc"),
}


def names(evidence_text, kind):
    """Every name the item's evidence text gives a kind (`test TestA; test
    TestB` → [TestA, TestB]), in order; [] if none."""
    out = []
    for part in evidence_text.split(";"):
        words = part.split()
        if len(words) >= 2 and words[0].strip("`") == kind:
            name = words[1].strip("`.,:")
            if kind in NAME and not NAME[kind].fullmatch(name):
                continue
            if kind == "hc" and name.startswith("handcheck/"):
                name = name[len("handcheck/"):]
            out.append(name)
    return out


def named(evidence_text, kind):
    """The first name the item's evidence text gives a kind, or None."""
    got = names(evidence_text, kind)
    return got[0] if got else None


def journal_answer(out, label):
    """The answer the step `label` of the run with this out directory
    returned to the script, from the run's journal; LookupError if none."""
    run = runlog.find_run(out=out, projects=runlog.PROJECTS)
    if run is None:
        raise LookupError("no slice-build run with out %s" % out)
    done = [a for a in run.agents if a.label == label and a.done and not a.superseded]
    if not done:
        raise LookupError("the run %s has no answer from %r" % (run.id, label))
    if not isinstance(done[-1].result, str):
        raise LookupError("the answer from %r is not text" % label)
    return done[-1].result


def sha256(text):
    """What the workflow compares: sha256 of the text's UTF-8 bytes."""
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def block(text):
    """The report's text: the last ```json block of the answer, or the text itself."""
    blocks = re.findall(r"^```json[ \t]*\n(.*?)^```[ \t]*$", text, re.S | re.M)
    return blocks[-1] if blocks else text


def extract(text):
    """The report: the last ```json block of the answer, or the text itself."""
    return json.loads(block(text))


def changed(files_text):
    """The paths of a --name-status --no-renames listing."""
    paths = []
    for line in files_text.splitlines():
        parts = line.split("\t")
        if len(parts) >= 2:
            paths.append(parts[-1])
    return paths


@functools.lru_cache(maxsize=1024)
def at_head(worktree, head, rel):
    """The lines of rel in the head commit, or None if it has no such file.
    Read from git, not the disk: an untracked file or an edit that is not
    committed is not evidence. Cached: locate() reads the diff's files for
    each misplaced quote."""
    r = subprocess.run(["git", "-C", worktree, "cat-file", "blob", "%s:%s" % (head, rel)],
                       capture_output=True, env=git_env())
    if r.returncode != 0:
        return None
    return tuple(r.stdout.decode("utf-8", "replace").splitlines())


def locate(worktree, head, quote, first, paths, most=3):
    """Where the quote is at head, as "path:line"s: in first (the cited
    file), then in the files the diff changes; for the retry's problem
    (R81: a quote cited at the wrong file, twice)."""
    q = quote.strip()
    got = []
    for rel in [first] + sorted(p for p in paths if p != first):
        lines = at_head(worktree, head, rel) if rel else None
        got += ["%s:%d" % (rel, i) for i, ln in enumerate(lines or [], 1) if q in ln]
        if len(got) >= most:
            break
    if not got:
        return "; it is in no file the diff changes: re-read the lines you cite"
    return "; it is at %s: re-read the lines you cite" % ", ".join(got[:most])


def quote_near(worktree, head, where, quote, paths=()):
    """A problem with a piece of evidence's where and quote, or None.
    paths: the files the diff changes, searched for a misplaced quote."""
    if not isinstance(where, str):
        return "where %r is not path:line" % (where,)
    m = re.match(r"^(.+):([0-9]+)$", where)
    if not m:
        return "where %r is not path:line" % where
    rel, line = m.group(1), int(m.group(2))
    if os.path.isabs(rel) or ".." in rel.split("/") or rel.startswith("./"):
        return "where %r is not a path relative to the worktree (no /, ./ or ..)" % where
    if not isinstance(quote, str) or not quote.strip():
        return "where %r: no quote" % where
    lines = at_head(worktree, head, rel)
    if lines is None:
        return "where %r: no such file in the head commit%s" % (where, locate(worktree, head, quote, None, paths))
    if not 1 <= line <= len(lines):
        return "where %r: the file has %d lines" % (where, len(lines))
    q = quote.strip()
    lo, hi = max(1, line - NEAR), min(len(lines), line + NEAR)
    if not any(q in lines[i - 1] for i in range(lo, hi + 1)):
        return "where %r: the quote is not on lines %d-%d: %r%s" % (where, lo, hi, q, locate(worktree, head, q, rel, paths))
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
        cited = set()
        for n, e in enumerate(evidence, 1):
            if not isinstance(e, dict):
                problems.append("%s: evidence %d is not an object" % (iid, n))
                continue
            if e.get("kind") not in needed:
                problems.append("%s: evidence %d has kind %r; the item's are %r" % (iid, n, e.get("kind"), needed))
                continue
            p = quote_near(worktree, inp["head"], e.get("where"), e.get("quote"), paths)
            if p:
                problems.append("%s: evidence %d: %s" % (iid, n, p))
                continue
            kind = e["kind"]
            rel = e["where"].rsplit(":", 1)[0]
            ok, what = KIND_FILE[kind] if kind in KIND_FILE else (lambda p: True, "")
            if not ok(rel):
                problems.append("%s: evidence %d: %s evidence must be in %s, not the file %s" % (iid, n, kind, what, rel))
                continue
            # An item may name several of one kind (`test TestA; test
            # TestB`): the evidence is one of them, and each is cited.
            want = names(text_of[iid], kind)
            if want and kind in ("test", "notes"):
                ref = e.get("ref")
                hit = [w for w in want if isinstance(ref, str) and names_match(w, ref)]
                if not hit:
                    problems.append("%s: evidence %d: ref %r is not the item's %s" % (iid, n, ref, " or ".join(want)))
                    continue
                # One entry cites one name: an exact name before a prefix
                # that covers it, a name not cited yet before one that is.
                hit.sort(key=lambda w: ((kind, w) in cited, w.endswith("*")))
                hit = hit[:1]
            elif want and kind == "hc":
                hit = [w for w in want if rel == "handcheck/" + w]
                if not hit:
                    problems.append("%s: evidence %d: %s is not the item's %s"
                                    % (iid, n, rel, " or ".join("handcheck/" + w for w in want)))
                    continue
            else:
                hit = []
            if e.get("in_diff") is not (rel in paths):
                problems.append("%s: evidence %d: in_diff is %r, but %s is %sin the diff"
                                % (iid, n, e.get("in_diff"), rel, "" if rel in paths else "not "))
                continue
            if kind in IN_DIFF and rel not in paths:
                problems.append("%s: evidence %d: %s evidence must be changed in the diff; %s is not"
                                % (iid, n, kind, rel))
                continue
            found.add(kind)
            cited.update((kind, w) for w in hit)
        # Only test, notes and hc names are refs (`design §6.4` names none).
        uncited = [(k, w) for k in dict.fromkeys(needed) if k in ("test", "notes", "hc")
                   for w in names(text_of[iid], k) if (k, w) not in cited]
        lacking = [k for k in dict.fromkeys(needed) if k not in found or any(u[0] == k for u in uncited)]
        if status == "by-hand" and needed:
            problems.append("%s: by-hand, but the item also needs %r" % (iid, needed))
        elif status == "evidenced" and [k for k in lacking if k not in found]:
            problems.append("%s: evidenced, but no valid evidence of kind %r"
                            % (iid, [k for k in lacking if k not in found]))
        elif status == "evidenced" and uncited:
            problems.append("%s: evidenced, but no valid evidence of %s"
                            % (iid, ", ".join("%s %s" % u for u in uncited)))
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
            need = ("brief", "brief-commit", "base", "head", "worktree", "out")
            if rest or set(opts) != set(need):
                raise UsageError(USAGE)
            inp = prepare(opts["brief"], opts["base"], opts["head"], opts["worktree"], opts["out"],
                          opts["brief-commit"], draft)
            json.dump(inp, sys.stdout, indent=2)
            print()
            return 0
        if cmd == "check":
            journal = {"input", "run-out", "label", "save"}
            if draft or not ((set(opts) == {"input"} and len(rest) == 1) or (set(opts) == journal and not rest)):
                raise UsageError(USAGE)
            try:
                with open(opts["input"], encoding="utf-8") as f:
                    inp = json.load(f)
            except ValueError as e:
                raise UsageError("--input: %s" % e)
            if rest:
                name = rest[0]
                with open(name, encoding="utf-8") as f:
                    text = f.read()
            else:
                try:
                    text = journal_answer(opts["run-out"], opts["label"])
                except LookupError as e:
                    print("check_validation: %s" % e, file=sys.stderr)
                    return 2
                name = opts["save"]
                try:
                    with open(name, "w", encoding="utf-8") as f:
                        f.write(text)
                except UnicodeError as e:
                    print("check_validation: the answer is not valid UTF-8 text: %s" % e, file=sys.stderr)
                    return 2
            try:
                report = extract(text)
            except ValueError as e:
                print("%s: no JSON report: %s" % (name, e), file=sys.stderr)
                return 1
            problems = check(inp, report)
            for p in problems:
                print("%s: %s" % (name, p), file=sys.stderr)
            if problems:
                return 1
            # What was checked, for the workflow to compare with the answer it acts on.
            json.dump({"verdict": report.get("verdict"),
                       "items": [[x.get("id"), x.get("status")] for x in report.get("items", [])],
                       "sha256": sha256(text), "report_sha256": sha256(block(text))}, sys.stdout)
            print()
            return 0
        raise UsageError(USAGE)
    except UsageError as e:
        print(e, file=sys.stderr)
        return 2
    except (OSError, subprocess.CalledProcessError) as e:
        print("check_validation: %s" % (getattr(e, "stderr", None) or e), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))

#!/usr/bin/env python3
"""The result check: what a chain branch may contain, read from git's data
alone (docs/CHAIN-ISOLATION.md, staged path step 1; docs/CHAIN.md, Safety).

Usage:
  result_check.py --repo DIR --base REV --head REV [--mainline REV] [--branch NAME]
                  [--brief docs/briefs/<row-id>.md --brief-commit REV]

It reads commits, trees, modes and blobs with tree-to-tree plumbing, and
never runs anything from the branch, so it can judge a branch nobody has
looked at: no worktree file, attribute or diff driver changes its answer
(a binary file is one with a NUL, as git decides without attributes). Run
it from the main checkout's copy, with --repo naming the branch's
worktree: the branch's own copy is the branch's code. The push gate calls
check() from its own copy on every branch the chain pushes
(APRON_CHAIN=1), the planner runs it by hand when it publishes, with
--brief-commit, and the porter of step 2 will run it on the fetched
bundle.

base is the run's base; mainline (default base) is the newest main the
branch may have merged in. The branch's own changes are the diff from
merge-base(mainline, head) to head. R2 to R6's per-file checks also run on
each commit of the branch (a merge against its main side), so a change one
commit makes and a later one undoes still counts. The checks:

  R1 ancestry: base is an ancestor of head and head is not base; a merge
     brings in only commits already on mainline.
  R2 protected paths: none changed (the push gate's is_protected).
  R3 tree shape: no submodule pointer, .gitmodules or symbolic link added
     or changed, no mode change, no new executable file.
  R4 files that act on checkout or in a build without being protected:
     .gitattributes and .envrc at any depth, go.mod, go.sum, go.work and
     go.work.sum below the root (the root's are protected), .golangci.*
     config: none changed.
  R5 path names: no control or bidi character in a changed path.
  R6 size: at most MAX_COMMITS commits and MAX_LINES changed lines, no file
     over MAX_FILE, no binary file outside a testdata/ folder.
  R7 branch name (with --branch): m<N>/<slug> or fix/<slug>.
  R8 brief pin (with --brief-commit): check_validation.py's pin().

Exit status 0 when the branch passes; 1 with one problem per line on
stderr; 2 on a usage error or a revision git can't read. Standard
library only.
"""

import argparse
import difflib
import importlib.util
import os
import re
import subprocess
import sys
import unicodedata

HERE = os.path.dirname(os.path.abspath(__file__))
CLAUDE = os.path.dirname(HERE)

# R6: a run that trips one stops and is looked at (decided 2026-12-11; the
# largest of the last 25 slice and fix branches: 16 commits, ~2,900 lines).
MAX_COMMITS = 25
MAX_LINES = 5000
MAX_FILE = 1 << 20

# R4, by base name, in any case and at any depth.
ACTING_FILES = {".gitattributes", "go.mod", "go.sum", "go.work", "go.work.sum", ".envrc"}
ACTING_PREFIX = ".golangci."

# R7
BRANCH = re.compile(r"(m[0-9]+|fix)/[a-z0-9]+(-[a-z0-9]+)*")

# R5: bidi marks, embeddings, overrides and isolates, and the line and
# paragraph separators; controls (Cc) and lone surrogates (a path that
# isn't UTF-8) by category.
BIDI = set("\u061c\u200e\u200f\u2028\u2029") | {chr(c) for c in range(0x202A, 0x202F)} \
    | {chr(c) for c in range(0x2066, 0x206A)}

GITLINK, SYMLINK, EXECUTABLE, NONE = "160000", "120000", "100755", "000000"


class CheckError(Exception):
    """A revision or repository git can't read."""


def _load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


_push_gate = None


def is_protected(path):
    """The push gate's rule, loaded on first use (the push gate loads this
    file, so loading it back at import would loop)."""
    global _push_gate
    if _push_gate is None:
        _push_gate = _load("push_gate", os.path.join(CLAUDE, "hooks", "push-gate.py"))
    return _push_gate.is_protected(path)


def run_git(repo, *args):
    """git's raw output as bytes. GIT_* is cleared: a linked worktree's
    caller may set GIT_DIR (rebase --exec does), which would point git at
    another repository."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    r = subprocess.run(["git", "-C", repo, "--no-pager", "-c", "core.quotePath=false"] + list(args),
                       capture_output=True, env=env)
    if r.returncode != 0:
        raise CheckError("git %s: %s" % (args[0], r.stderr.decode("utf-8", "replace").strip()))
    return r.stdout


def git(repo, *args):
    """git's output as text (paths with surrogateescape, so R5 sees a byte
    that isn't UTF-8)."""
    return run_git(repo, *args).decode("utf-8", "surrogateescape")


def is_ancestor(repo, a, b):
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    r = subprocess.run(["git", "-C", repo, "merge-base", "--is-ancestor", a, b], capture_output=True, env=env)
    if r.returncode not in (0, 1):
        raise CheckError("git merge-base: %s" % r.stderr.decode("utf-8", "replace").strip())
    return r.returncode == 0


def sha(repo, rev):
    return git(repo, "rev-parse", "--verify", "--end-of-options", rev + "^{commit}").strip()


def bad_char(c):
    return c in BIDI or unicodedata.category(c) in ("Cc", "Cs")


def shown(path):
    """A path safe to print: a control, bidi or undecodable character as an escape."""
    out = []
    for c in path:
        if not bad_char(c):
            out.append(c)
        elif 0xDC80 <= ord(c) <= 0xDCFF:
            out.append("\\x%02x" % (ord(c) - 0xDC00))
        else:
            out.append("\\u%04x" % ord(c) if ord(c) > 0xFF else "\\x%02x" % ord(c))
    return "".join(out)


# Tree-to-tree plumbing only, so nothing outside the two commits counts: not
# the worktree's .gitmodules (submodule.<name>.ignore) or config
# (diff.ignoreSubmodules), which could drop a gitlink, nor .gitattributes or
# info/attributes, which could hide a binary file or run a textconv driver.
DIFF_TREE = ("diff-tree", "-r", "-z", "--no-renames", "--ignore-submodules=none", "--no-textconv", "--no-ext-diff")


def raw_diff(repo, a, b):
    """[(old mode, new mode, old blob, new blob, status, path)] from git diff-tree --raw -z."""
    fields = git(repo, *DIFF_TREE, "--raw", "--no-abbrev", a, b).split("\0")
    out = []
    for i in range(0, len(fields) - 1, 2):
        meta = fields[i].lstrip(":").split()
        if len(meta) < 5:
            continue
        out.append((meta[0], meta[1], meta[2], meta[3], meta[4], fields[i + 1]))
    return out


def numstat(repo, a, b):
    """[(added, deleted, path)], added and deleted None where git calls the
    file binary. An attribute (-diff, binary, from info/attributes or
    core.attributesFile, which no flag turns off) can make it say so of a
    text file: changed_lines counts those."""
    out = []
    for rec in git(repo, *DIFF_TREE, "--numstat", "--text", a, b).split("\0"):
        parts = rec.split("\t", 2)
        if len(parts) != 3:
            continue
        add, dele, path = parts
        out.append((None, None, path) if add == "-" else (int(add), int(dele), path))
    return out


def blob_lines(repo, rev, path):
    try:
        return run_git(repo, "cat-file", "blob", "%s:%s" % (rev, path)).splitlines()
    except CheckError:
        return []  # not in rev: added or deleted


def changed_lines(repo, a, b, path):
    """Lines added and deleted in path from a to b, counted here, without git's attributes."""
    old, new = blob_lines(repo, a, path), blob_lines(repo, b, path)
    if len(old) + len(new) > 2 * MAX_LINES:
        return len(old) + len(new)  # an upper bound, and enough to say "too many" without a slow diff
    same = sum(n for _i, _j, n in difflib.SequenceMatcher(None, old, new, autojunk=False).get_matching_blocks())
    return len(old) - same + len(new) - same


def is_binary(repo, blob):
    """git's own test, without attributes: a NUL in the first 8,000 bytes."""
    return b"\0" in run_git(repo, "cat-file", "blob", blob)[:8000]


def in_testdata(path):
    return "testdata" in path.split("/")[:-1]


def file_problems(repo, entries, binary):
    """R2 to R6 for the files of one diff; adds each binary file's path to binary."""
    problems = []
    for old, new, old_blob, blob, status, path in entries:
        p, name = shown(path), os.path.basename(path).casefold()
        # R5
        if any(bad_char(c) for c in path):
            problems.append("path with a control or bidi character: %s" % p)
        # R2
        if is_protected(path):
            problems.append("protected path: %s" % p)
        # R3
        if GITLINK in (old, new):
            problems.append("submodule pointer: %s" % p)
        if name == ".gitmodules":
            problems.append("submodule list: %s" % p)
        if new == SYMLINK:
            problems.append("symbolic link: %s" % p)
        if old != NONE and new != NONE and old != new and GITLINK not in (old, new):
            problems.append("mode change: %s (%s to %s)" % (p, old, new))
        if old == NONE and new == EXECUTABLE:
            problems.append("new executable file: %s" % p)
        # R4
        if name in ACTING_FILES or name.startswith(ACTING_PREFIX):
            problems.append("acts on checkout or in a build: %s" % p)
        # R6, each file the branch adds or changes; a deleted binary
        # file's lines aren't counted either
        if new == NONE and old not in (GITLINK, SYMLINK) and is_binary(repo, old_blob):
            binary.add(path)
        if new in (NONE, GITLINK, SYMLINK):
            continue
        if int(git(repo, "cat-file", "-s", blob)) > MAX_FILE:
            problems.append("larger than 1 MiB: %s" % p)
        elif is_binary(repo, blob):
            binary.add(path)
            if not in_testdata(path):
                problems.append("binary file outside testdata/: %s" % p)
    return problems


def check(repo, head, base, mainline=None, branch=None, brief=None, brief_commit=None):
    """The problems of the branch at head, one string each; [] if it passes.
    Raises CheckError for a revision git can't read."""
    head, base = sha(repo, head), sha(repo, base)
    mainline = sha(repo, mainline) if mainline else base
    problems = []

    # R7
    if branch is not None and not BRANCH.fullmatch(branch):
        problems.append("branch name %s is not m<N>/<slug> or fix/<slug> (lower-case letters, digits, "
                        "hyphens)" % shown(branch))

    # R1
    if not is_ancestor(repo, base, head):
        problems.append("head %s does not descend from base %s" % (head[:12], base[:12]))
        return problems
    for line in git(repo, "rev-list", "--merges", "--parents", "%s..%s" % (base, head)).splitlines():
        c, _first, *others = line.split()
        stray = [p for p in others if not is_ancestor(repo, p, mainline)]
        if stray:
            problems.append("merge %s merges commits that are not on main (%s)" % (
                c[:12], ", ".join(p[:12] for p in stray)))
    own = git(repo, "merge-base", mainline, head).strip()
    if own == head:
        problems.append("no commits after base %s" % base[:12])
        return problems

    # R2 to R6 per file, on the branch's net diff and on each of its commits,
    # so a change one commit makes and a later one undoes still counts:
    # each commit can be checked out (rebase.py runs go test on each).
    found, binary = {}, set()
    diffs = [(own, head)]
    for line in git(repo, "rev-list", "--parents", "--reverse", "%s..%s" % (own, head)).splitlines():
        c, *parents = line.split()
        if len(parents) > 1:
            # a merge: its own changes are those against the main side
            # (R1 checked that side is on mainline)
            main_side = [p for p in parents[1:] if is_ancestor(repo, p, mainline)]
            parents = main_side[-1:] or parents[:1]
        diffs.extend((p, c) for p in parents)
    for i, (a, b) in enumerate(diffs):
        for p in file_problems(repo, raw_diff(repo, a, b), binary if i == 0 else set()):
            found.setdefault(p, None)
    problems.extend(found)

    # R6
    commits = int(git(repo, "rev-list", "--count", "%s..%s" % (own, head)).strip())
    if commits > MAX_COMMITS:
        problems.append("%d commits after base (at most %d)" % (commits, MAX_COMMITS))
    lines = 0
    for add, dele, path in numstat(repo, own, head):
        if path in binary:
            continue
        lines += add + dele if add is not None else changed_lines(repo, own, head, path)
    if lines > MAX_LINES:
        problems.append("%d changed lines (at most %d)" % (lines, MAX_LINES))

    # R8
    if brief_commit:
        cv = _load("check_validation", os.path.join(HERE, "check_validation.py"))
        try:
            cv.pin(repo, brief, base, sha(repo, brief_commit), head)
        except cv.UsageError as e:
            problems.append("brief: %s" % e)
        except subprocess.CalledProcessError as e:
            raise CheckError("brief pin: git %s: %s" % (e.cmd[3] if len(e.cmd) > 3 else "", (
                e.stderr or b"").decode("utf-8", "replace").strip()))
    return problems


def main(argv):
    ap = argparse.ArgumentParser(prog="result_check.py", add_help=True)
    ap.add_argument("--repo", required=True)
    ap.add_argument("--base", required=True)
    ap.add_argument("--head", required=True)
    ap.add_argument("--mainline")
    ap.add_argument("--branch")
    ap.add_argument("--brief")
    ap.add_argument("--brief-commit")
    try:
        a = ap.parse_args(argv)
    except SystemExit:
        return 2
    if bool(a.brief) != bool(a.brief_commit):
        print("result_check.py: --brief and --brief-commit go together", file=sys.stderr)
        return 2
    try:
        problems = check(a.repo, a.head, a.base, a.mainline, a.branch, a.brief, a.brief_commit)
    except CheckError as e:
        print("result_check.py: %s" % e, file=sys.stderr)
        return 2
    for p in problems:
        print(p, file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

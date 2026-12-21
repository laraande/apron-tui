#!/usr/bin/env python3
"""md_line_length.py BASE: the .md lines this branch adds, over 80 columns.

Reads the lines added from the merge base of BASE and HEAD to the
working tree (commits and uncommitted edits to tracked files), so the
~1000 long lines already in the repository never trip it. A file
renamed counts only its edits when git pairs the rename (50% similar
or more); a file split, copied or rewritten as it moves counts whole.
BASE is read as it is locally, without a fetch: `git fetch origin main`
refreshes origin/main, and a stale one also counts the lines main added
since. Prints `path:line: N columns` for each and exits 1; exits 0 when
there are none, 2 on a usage or git error.

Not checked, since they can't or needn't be wrapped: table rows (a line
starting with `|`), fenced code and its fences, lines with an http(s)
URL, headings, the front matter at the top of a file (a skill's
description is one line), and these files: protocol/ (the spec, a
submodule) and the files whose entries are one line each by their
format: docs/review/nits/ (one file per branch, written by its PR;
nits.py reads each nit from one line), docs/review/patterns/ (nits.py
reads each field from one line), docs/review/STANDARDS.md ("A rule is
one line") and docs/chain/proposals.md (ledger rows and the sweep log).
Nor are HISTORY.md's entries (`- **Fixed:** ...`, or another of its five
kinds), one line each by its rules: a new one may have no PR link, and
so no URL, yet. The rest of HISTORY.md is checked.

Columns count wide runes as two and combining marks as none.

Run by `make check` and by .claude/hooks/mark-ready.sh on both of its
paths; .claude/skills/slice-brief/check_brief.py applies long_lines to
every line of a brief; tests: test_md_line_length.py (make hooktest).
Standard library only.
docs/review/patterns/reflowed-paragraph-left-over-long.md.
"""

import os
import re
import subprocess
import sys
import unicodedata

LIMIT = 80
SKIPPED = ("protocol/", "docs/review/nits/", "docs/review/patterns/")
ONE_LINE_ENTRIES = ("docs/review/STANDARDS.md", "docs/chain/proposals.md")
HISTORY = "HISTORY.md"
# The five kinds HISTORY.md's rules give an entry.
HISTORY_ENTRY = re.compile(r"^- \*\*(New feature|Changed|Removed|Improved|Fixed):\*\* ")

FENCE = re.compile(r"^\s*(`{3,}|~{3,})(.*)$")
HEADING = re.compile(r"^ {0,3}#{1,6}(\s|$)")
URL = re.compile(r"https?://")
HUNK = re.compile(r"^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@")


def skipped_path(path):
    """Whether path is outside the check: not .md, under a skipped directory, or one-line entries."""
    return not path.endswith(".md") or path.startswith(SKIPPED) or path in ONE_LINE_ENTRIES


def width(line):
    """The columns line takes in a terminal: wide runes two, combining marks none."""
    n = 0
    for ch in line:
        if unicodedata.combining(ch) or unicodedata.category(ch) in ("Mn", "Me", "Cf"):
            continue
        n += 2 if unicodedata.east_asian_width(ch) in ("W", "F") else 1
    return n


def long_lines(text, added, path=None):
    """The (line number, width) of each line of text in added over LIMIT and not skipped.

    path is the file's, from the repository's top: in HISTORY.md, entry
    lines are skipped too.
    Line numbers count from 1. The whole text is read so that a fence
    or front matter opened before the added lines is known.
    """
    out = []
    fence = None  # the opening fence's character and length, while in one
    front = False
    # Split at \n only, as git numbers its hunks: splitlines would also
    # break at a form feed, U+2028 or a lone \r and shift the numbers.
    for i, line in enumerate(text.split("\n"), 1):
        line = line.removesuffix("\r")
        if i == 1 and line.rstrip() == "---":
            front = True
            continue
        if front:
            if line.rstrip() in ("---", "..."):
                front = False
            continue
        f = FENCE.match(line)
        if fence:
            if f and f.group(1)[0] == fence[0] and len(f.group(1)) >= fence[1] and not f.group(2).strip():
                fence = None
            continue
        if f and not (f.group(1)[0] == "`" and "`" in f.group(2)):
            fence = (f.group(1)[0], len(f.group(1)))
            continue
        if i not in added:
            continue
        if line.lstrip().startswith("|") or HEADING.match(line) or URL.search(line):
            continue
        if path == HISTORY and HISTORY_ENTRY.match(line):
            continue
        w = width(line)
        if w > LIMIT:
            out.append((i, w))
    return out


def git(*args):
    # Literal pathspecs: a file named [ab].md or :x.md is that file, not a
    # pattern or pathspec magic.
    return subprocess.run(["git", "--literal-pathspecs", *args], check=True, capture_output=True).stdout


def changed_files(base):
    """(old path, new path) of each .md file changed since base, renames paired.

    From `git diff -z --name-status`, so any path comes through whole.
    Deleted files are left out: they add no lines.
    """
    fields = git("diff", "-z", "--name-status", "-M", "--diff-filter=ACMRT", base, "--").decode().split("\0")
    out = []
    i = 0
    while i < len(fields) and fields[i]:
        status = fields[i]
        if status[0] in "RC":
            old, new = fields[i + 1], fields[i + 2]
            i += 3
        else:
            old = new = fields[i + 1]
            i += 2
        if not skipped_path(new):
            out.append((old, new))
    return out


def added_lines(base, old, new):
    """The numbers of the lines of new that the diff from base adds."""
    paths = [old] if old == new else [old, new]
    patch = git("diff", "-U0", "-M", "--no-color", "--no-ext-diff", base, "--", *paths).decode(errors="replace")
    added = set()
    for line in patch.splitlines():
        h = HUNK.match(line)
        if h:
            start, count = int(h.group(1)), int(h.group(2) or "1")
            added.update(range(start, start + count))
    return added


def main(argv):
    if len(argv) != 2:
        print("usage: md_line_length.py BASE", file=sys.stderr)
        return 2
    base = argv[1]
    try:
        # Pathspecs are relative to the current directory, git's paths to the top.
        os.chdir(git("rev-parse", "--show-toplevel").decode().strip())
        merge_base = git("merge-base", base, "HEAD").decode().strip()
        report = []
        for old, new in changed_files(merge_base):
            added = added_lines(merge_base, old, new)
            if not added:
                continue
            with open(new, encoding="utf-8", errors="replace", newline="") as f:
                text = f.read()
            report += ["%s:%d: %d columns" % (new, n, w) for n, w in long_lines(text, added, new)]
    except subprocess.CalledProcessError as e:
        print("md_line_length.py: git %s failed (is %s a ref?): %s"
              % (" ".join(e.cmd[2:4]), base, e.stderr.decode(errors="replace").strip()), file=sys.stderr)
        return 2
    for r in report:
        print(r)
    if report:
        print("md_line_length.py: %d added .md line(s) over %d columns: wrap them "
              "(docs/review/STANDARDS.md, Docs)" % (len(report), LIMIT), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

#!/usr/bin/env python3
"""Sentences repeated or closely reworded across the guides: the copies of
a rule that drift apart (docs/review/STANDARDS.md, Docs: a guide points to
a rule's home instead of restating it). Standard library only. Read only.

    guide_dupes.py [--root D] [--min-words N] [--threshold T] [--limit N] [FILE...]

With no FILE, it reads the guides (GUIDES below, less RECORDS) under the
root (by default the checkout this script is in, whatever the cwd); a FILE
is a path relative to the root too. It prints groups of sentences from two
or more files that share most of their words, the group spread over the
most files first, each sentence as `path:line: text`, the line the one it
starts on. Exit 0 whatever it finds: a report, not a check. Exit 2 when a
file can't be read, the root holds no guide, or an option is wrong.

A sentence is a piece of a paragraph, a list item or a table cell, outside
fenced code, HTML comments and YAML front matter, ended by `.`, `!` or `?`
before a space; in a `.js` file only the text of its string literals and
template literals (the workflow's prompts) is read. Two sentences match
when the Jaccard index of their word sets, after dropping the most common
English words and markdown marks, is at least the threshold (0.5 by
default; 1.0 is the same words). Two sentences are compared only if they
share a word that is in at most 5% of all sentences (or 20 sentences, if
more): copies made only of frequent words are not found. Sentences with
fewer than --min-words such words (6 by default) are left out: short ones
match by chance. Matches within one file are not reported.
"""

import argparse
import glob
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from printsafe import clean  # noqa: E402

# The guides: what an agent or a person reads to learn how work is done,
# pr-ready's list (step 0) plus the review standards, tools/README.md and
# the workflow's prompts. Records are not guides: they cite rules, they
# don't hold them. NOTES.md, PLAN and BACKLOG are records (BACKLOG's intro
# holds rules, but its entries would bury them), and so is everything
# under docs/ below its top level but STANDARDS.md. Scripts' usage text
# and docstrings are not read: each describes its own script.
GUIDES = [
    "*.md",
    "docs/*.md",
    "docs/review/STANDARDS.md",
    "handcheck/README.md",
    "tools/README.md",
    ".claude/agents/*.md",
    ".claude/skills/*/SKILL.md",
    ".claude/workflows/*.js",
]
RECORDS = frozenset({"NOTES.md", "docs/PLAN.md", "docs/BACKLOG.md"})

STOP = frozenset(
    """a an and are as at be been but by can do does each for from has have
    if in into is it its may must no not of on once one or so that the their
    them then there these they this those to was were what when where which
    while who will with without would you your""".split()
)

_FENCE = re.compile(r"^\s*(```|~~~)")
_HEADING = re.compile(r"#{1,6}(\s|$)")
_ITEM = re.compile(r"^\s*([-*+]|\d+[.)]|[a-z][.)])\s+")
_SPLIT = re.compile(r"(?<=[.!?])\s+")
_WORD = re.compile(r"[a-z0-9][a-z0-9_'./-]*[a-z0-9]|[a-z0-9]")
# A JS string literal: '...' or "..." on one line, or a `...` template.
_LITERAL = re.compile(r"'(?:[^'\\\n]|\\.)*'|\"(?:[^\"\\\n]|\\.)*\"|`(?:[^`\\]|\\.)*`", re.S)
_ESCAPE = re.compile(r"\\(.)")


def units(text, js=False):
    """(line, sentence) for each sentence of a guide's text, line 1-based:
    the line the sentence starts on."""
    if js:
        return _js_units(text)
    out = []
    para = []  # (line, text) of the paragraph's lines

    def flush():
        if para:
            out.extend(_sentences(para))
            para.clear()

    lines = text.splitlines()
    skip_to = 0
    if lines and lines[0].strip() == "---":  # YAML front matter
        for n, line in enumerate(lines[1:], 2):
            if line.strip() == "---":
                skip_to = n
                break
    in_fence = in_comment = False
    for n, line in enumerate(lines, 1):
        if n <= skip_to:
            continue
        if in_comment:
            in_comment = "-->" not in line
            continue
        if _FENCE.match(line):
            flush()
            in_fence = not in_fence
            continue
        if in_fence:
            continue
        s = line.strip()
        if s.startswith("<!--"):
            flush()
            in_comment = "-->" not in s
            continue
        if not s or _HEADING.match(s):
            flush()
            continue
        if s.startswith("|"):
            flush()
            for cell in s.strip("|").split("|"):
                out.extend(_sentences([(n, cell)]))
            continue
        if _ITEM.match(line):
            flush()
            s = _ITEM.sub("", line, count=1).strip()
        para.append((n, s))
    flush()
    return out


def _js_units(text):
    out = []
    for m in _LITERAL.finditer(text):
        line = text.count("\n", 0, m.start()) + 1
        body = m.group(0)[1:-1]
        quoted = m.group(0)[0] != "`"
        if quoted:  # one source line: an escaped newline adds none
            body = _ESCAPE.sub(lambda e: "\n" if e.group(1) == "n" else e.group(1), body)
        for u_line, u in units(body):
            out.append((line if quoted else line + u_line - 1, u))
    return out


def _sentences(parts):
    """The sentences of a paragraph given as (line, text) pieces, each with
    the line it starts on."""
    joined, marks = "", []
    for n, t in parts:
        if joined:
            joined += " "
        marks.append((len(joined), n))
        joined += t
    out, pos = [], 0
    for m in [*_SPLIT.finditer(joined), None]:
        end = m.start() if m else len(joined)
        s = joined[pos:end].strip()
        if s:
            out.append(([n for off, n in marks if off <= pos][-1], s))
        if m:
            pos = m.end()
    return out


def words(sentence):
    """The sentence's content words: lower case, markdown marks and the
    common English words dropped, a plural's trailing s cut."""
    s = re.sub(r"[*_`\[\]()>]", " ", sentence.lower())
    out = set()
    for w in _WORD.findall(s):
        if w in STOP:
            continue
        if len(w) > 3 and w.endswith("s") and not w.endswith("ss"):
            w = w[:-1]
        out.add(w)
    return frozenset(out)


def guide_paths(root):
    """The guides under root that exist, as paths relative to root, sorted."""
    found = set()
    for pat in GUIDES:
        for p in glob.glob(os.path.join(glob.escape(root), pat)):
            rel = os.path.relpath(p, root)
            if os.path.isfile(p) and rel not in RECORDS:
                found.add(rel)
    return sorted(found)


def groups(docs, threshold=0.5, min_words=6, max_df=0.05):
    """Groups of matching sentences across files.

    docs: {path: text}. Returns a list of groups, each a sorted list of
    (path, line, sentence), the group over the most files first. A word in
    more than max_df of all sentences (at least 20) does not by itself make
    two sentences candidates, but counts in their index."""
    items = []
    for path in sorted(docs):
        for line, s in units(docs[path], js=path.endswith(".js")):
            w = words(s)
            if len(w) >= min_words:
                items.append((path, line, s, w))
    index = {}
    for i, it in enumerate(items):
        for w in it[3]:
            index.setdefault(w, []).append(i)
    cap = max(20, int(max_df * len(items)))
    parent = list(range(len(items)))

    def find(i):
        while parent[i] != i:
            parent[i] = parent[parent[i]]
            i = parent[i]
        return i

    for i, (path, _, _, wi) in enumerate(items):
        seen = set()
        for w in wi:
            post = index[w]
            if len(post) > cap:
                continue
            for j in post:
                if j <= i or j in seen:
                    continue
                seen.add(j)
                if items[j][0] == path:
                    continue
                wj = items[j][3]
                if len(wi & wj) / len(wi | wj) >= threshold:
                    parent[find(i)] = find(j)
    by_root = {}
    for i in range(len(items)):
        by_root.setdefault(find(i), []).append(i)
    out = []
    for members in by_root.values():
        files = {items[i][0] for i in members}
        if len(files) < 2:
            continue
        out.append(sorted((items[i][0], items[i][1], items[i][2]) for i in members))
    out.sort(key=lambda g: (-len({p for p, _, _ in g}), -len(g), g[0]))
    return out


def main(argv=None):
    here = os.path.dirname(os.path.abspath(__file__))
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--root", default=os.path.dirname(os.path.dirname(here)))
    ap.add_argument("--threshold", type=float, default=0.5)
    ap.add_argument("--min-words", type=int, default=6)
    ap.add_argument("--limit", type=int, default=0, help="groups to print (0: all)")
    ap.add_argument("files", nargs="*")
    a = ap.parse_args(argv)
    if not 0 < a.threshold <= 1:
        ap.error("--threshold must be in (0, 1]")
    if a.limit < 0:
        ap.error("--limit must be 0 or more")
    paths = a.files or guide_paths(a.root)
    if not paths:
        print(f"guide_dupes: no guides under {clean(a.root)}", file=sys.stderr)
        return 2
    docs = {}
    for p in paths:
        try:
            with open(os.path.join(a.root, p), encoding="utf-8") as f:
                docs[p] = f.read()
        except (OSError, UnicodeDecodeError) as e:
            print(f"guide_dupes: cannot read {clean(p)}: {clean(e)}", file=sys.stderr)
            return 2
    gs = groups(docs, a.threshold, a.min_words)
    shown = gs[: a.limit] if a.limit else gs
    for n, g in enumerate(shown, 1):
        nfiles = len({p for p, _, _ in g})
        print(f"## {n}: {len(g)} sentences in {nfiles} files")
        for p, line, s in g:
            print(f"{clean(p)}:{line}: {clean(s, 300)}")
        print()
    print(f"{len(gs)} groups in {len(docs)} files" + (f", {len(shown)} shown" if a.limit else ""))
    return 0


if __name__ == "__main__":
    sys.exit(main())

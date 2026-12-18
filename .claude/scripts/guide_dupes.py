#!/usr/bin/env python3
"""Sentences repeated or closely reworded across the guides: the copies of
a rule that drift apart (docs/review/STANDARDS.md, Docs: a guide points to
a rule's home instead of restating it). Standard library only. Read only.

    guide_dupes.py [--root D] [--min-words N] [--threshold T] [--limit N] [FILE...]

With no FILE, it reads the guides (GUIDES below) under the root (by
default the checkout this script is in, whatever the cwd). It prints
groups of sentences from two or more files that share most of their
words, the group spread over the most files first, each sentence as
`path:line: text`. Exit 0 whatever it finds: a report, not a check.

A sentence is a piece of a paragraph, a list item or a table cell, outside
fenced code, ended by `.`, `!` or `?` before a space; in a `.js` file
only the text of its template literals (the workflow's prompts) is read.
Two sentences match when the Jaccard index of their word sets, after
dropping the most common English words and markdown marks, is at least
the threshold (0.5 by default; 1.0 is the same words). Sentences with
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

# The guides: what an agent or a person reads to learn how work is done.
# Records (BACKLOG, PLAN, NOTES, the journal, briefs, reviews) are not
# guides: they cite rules, they don't hold them.
GUIDES = [
    "CLAUDE.md",
    "CONTRIBUTING.md",
    "MAINTAINING.md",
    "docs/PROCESS.md",
    "docs/HANDCHECK.md",
    "docs/CONFORMANCE.md",
    "docs/review/STANDARDS.md",
    "handcheck/README.md",
    "tools/README.md",
    ".claude/agents/*.md",
    ".claude/skills/*/SKILL.md",
    ".claude/workflows/*.js",
]

STOP = frozenset(
    """a an and are as at be been but by can do does each for from has have
    if in into is it its may must no not of on once one or so that the their
    them then there these they this those to was were what when where which
    while who will with without would you your""".split()
)

_FENCE = re.compile(r"^\s*(```|~~~)")
_ITEM = re.compile(r"^\s*([-*+]|\d+[.)]|[a-z][.)])\s+")
_SPLIT = re.compile(r"(?<=[.!?])\s+")
_WORD = re.compile(r"[a-z0-9][a-z0-9_'./-]*[a-z0-9]|[a-z0-9]")
_TEMPLATE = re.compile(r"`((?:[^`\\]|\\.)*)`", re.S)


def units(text, js=False):
    """(line, sentence) for each sentence of a guide's text, line 1-based."""
    if js:
        return _js_units(text)
    out = []
    para, start = [], 0

    def flush():
        if para:
            out.extend(_sentences(" ".join(para), start))
            para.clear()

    in_fence = False
    for n, line in enumerate(text.splitlines(), 1):
        if _FENCE.match(line):
            flush()
            in_fence = not in_fence
            continue
        if in_fence:
            continue
        s = line.strip()
        if not s or s.startswith("#") or s.startswith("<!--"):
            flush()
            continue
        if s.startswith("|"):
            flush()
            for cell in s.strip("|").split("|"):
                out.extend(_sentences(cell, n))
            continue
        if _ITEM.match(line):
            flush()
            s = _ITEM.sub("", line, count=1).strip()
        if not para:
            start = n
        para.append(s)
    flush()
    return out


def _js_units(text):
    out = []
    for m in _TEMPLATE.finditer(text):
        line = text.count("\n", 0, m.start()) + 1
        body = m.group(1)
        if "\n" not in body:
            continue  # a short literal: a path or a command, not prose
        for u_line, u in units(body):
            out.append((line + u_line - 1, u))
    return out


def _sentences(para, line):
    return [(line, s.strip()) for s in _SPLIT.split(para) if s.strip()]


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
        for p in glob.glob(os.path.join(root, pat)):
            if os.path.isfile(p):
                found.add(os.path.relpath(p, root))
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
    paths = a.files or guide_paths(a.root)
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

#!/usr/bin/env python3
"""Read a backlog, docs/BACKLOG.md or docs/TOOLING.md, as one text.

Usage:
  entries.py backlog|tooling [--rev REV]    default: the checkout this script is in

REV is read as this checkout has it, with no fetch: run `git fetch origin`
before `--rev origin/main`.

Each entry is a file of its own, so that two branches that add or close
entries change different files and merge with no conflict. The two .md
files hold the rules, the sections and their intros. A section with
entries has a line

    Entries: [backlog/bugs/](backlog/bugs/)

which names their folder, relative to docs/. An entry is a .md file in
it: its title on the first line (`# <title>`), a blank line, its text. A
folder also holds an empty .gitkeep, which stays when its last entry goes:
without it git takes a folder whose only entry moved for a renamed one, and
an entry another branch adds there conflicts.

The text printed is the file with each such line replaced by the
folder's entries, in the order of their file names, each title a heading
one level below its section's: `### ` under a `## ` section, `#### `
under a `### ` group. That is the form the file had before its entries
moved out (2026-12-28), and a REV from before then prints as it was.

The form is checked by TestEntryFiles (internal/archtest). Exit 0; 2 on a
usage error, or when the file is not there. Standard library only.
"""

import os
import re
import subprocess
import sys

DOCS = {"backlog": "docs/BACKLOG.md", "tooling": "docs/TOOLING.md"}
FOLDERS = {"docs/BACKLOG.md": "docs/backlog", "docs/TOOLING.md": "docs/tooling"}
ENTRIES = re.compile(r"Entries: \[([a-z0-9/-]+)/\]\(\1/\)")


def owns(doc, path):
    """Whether path (from the repo's root) is doc or one of its entries."""
    return path == doc or (path.startswith(FOLDERS[doc] + "/") and path.endswith(".md"))


def compose(head, read_folder):
    """The whole text of a backlog: head, the .md file's own, with the
    entries read_folder(folder) returns (texts, in order; folder is
    relative to docs/) in place of each Entries line."""
    out, level, fenced = [], 2, False
    for line in head.splitlines():
        if line.startswith("```"):
            fenced = not fenced
        m = None if fenced else ENTRIES.fullmatch(line)
        if m is None:
            h = None if fenced else re.match(r"#+(?= )", line)
            if h:
                level = len(h.group())
            out.append(line)
            continue
        for text in read_folder(m.group(1)):
            out += ("#" * level + text.strip("\n")).split("\n") + [""]
        if out and not out[-1]:
            out.pop()  # the blank line after the Entries line is there already
    return "".join(line + "\n" for line in out)


def tree_text(path):
    """The whole text of the backlog file at path, its entries beside it.
    Raises OSError when path can't be read."""
    def read(p):
        with open(p, encoding="utf-8") as f:
            return f.read()

    def folder(name):
        d = os.path.join(os.path.dirname(path), *name.split("/"))
        names = sorted(os.listdir(d)) if os.path.isdir(d) else []
        return [read(os.path.join(d, n)) for n in names if n.endswith(".md")]

    return compose(read(path), folder)


def rev_text(git, rev, doc):
    """The whole text of doc (docs/BACKLOG.md or docs/TOOLING.md) at rev.
    git(*args) returns a git command's output in the repository, and
    raises or returns "" when it fails."""
    listed = git("ls-tree", "-r", "-z", "--name-only", "--full-tree", rev, "--", FOLDERS[doc] + "/") or ""
    paths = sorted(p for p in listed.split("\0") if p.endswith(".md"))
    return compose(git("show", "%s:%s" % (rev, doc)) or "",
                   lambda name: [git("show", "%s:%s" % (rev, p)) for p in paths if os.path.dirname(p) == "docs/" + name])


def main(argv):
    if len(argv) not in (1, 3) or argv[0] not in DOCS or (len(argv) == 3 and (argv[1] != "--rev" or argv[2].startswith("-"))):
        print("usage: entries.py backlog|tooling [--rev REV]", file=sys.stderr)
        return 2
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

    def git(*args):
        return subprocess.run(("git", "-C", root) + args, check=True, capture_output=True, encoding="utf-8").stdout

    try:
        text = rev_text(git, argv[2], DOCS[argv[0]]) if len(argv) == 3 else tree_text(os.path.join(root, DOCS[argv[0]]))
    except (OSError, subprocess.CalledProcessError) as e:
        print("entries.py: %s" % ((getattr(e, "stderr", None) or str(e)).strip()), file=sys.stderr)
        return 2
    sys.stdout.write(text)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

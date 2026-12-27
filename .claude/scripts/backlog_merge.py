#!/usr/bin/env python3
"""Merge docs/BACKLOG.md by entry, and check that a merge of main did.

Usage:
  backlog_merge.py install                  set up the git merge driver
  backlog_merge.py driver %O %A %B %L %S %X %Y   the driver (git runs it)
  backlog_merge.py check [<merge commit>]   default HEAD

The file is cut into blocks: the text before the first `## ` heading,
each `## ` section's heading and intro, and each `### ` entry (its title
line to the next heading; lines in ``` fences are body). An entry is
known by its section and title, so a move to another section is a
removal and an addition. So is a new title, but one entry removed and
one added at the same place in a section (between the same two blocks
the side kept) are taken as a rename. Blocks compare without their
trailing blank lines.

`install` writes `merge.backlog.*` to this repository's git config (the
shared one: every worktree uses it). The driver it names is the main
checkout's copy of this script, by absolute path: git runs a driver in
the working tree being merged, and a relative path would run a
branch's own copy at its rebase. When that copy is missing (the main
checkout on an older commit), the command runs `git merge-file`
instead, which stops with conflict markers where the changes overlap.
`.gitattributes` names the driver for docs/BACKLOG.md; in a clone that
has not run `install`, git merges the file as any other and stops on a
conflict.

`driver` is the three-way merge git runs at a rebase, merge, cherry-pick
or pull. Each side's added, removed and changed blocks are applied; a
renamed entry keeps its place, and one a side added goes at the end of
its section, the branch's own after main's
(at a rebase or a cherry-pick of a range, git's "ours" is main's side;
otherwise, at a merge or a single cherry-pick, ours is taken as the
branch). These fall back to `git merge-file` on the whole file, with
git's conflict labels: two different changes to one block, a block one
side changed or renamed and the other removed, an entry the two sides
renamed differently, a title twice in one section, an entry whose
section the other side removed, and the blocks reordered
(unless both sides reordered them the same way). merge-file merges
changes on separate lines with no conflict, and stops with markers
where they overlap. Exit 0 merged, 1 conflict.

`check` reads a merge commit M (main merged into a branch). The
branch's changes are the blocks that differ between the merge base of
M's parents and its first parent. Every block where M differs from its
second parent (main) must be one of them, with the branch's text, and
each of them must be in M as the branch has it. The blocks M shares
with main must be in main's order, but for those the branch added or
moved itself. Each block that is not so is a problem line on stdout
(exit 1). This catches what a merge driver or a hand resolution can
get wrong: an entry main removed brought back, a heading left without
its body, one of the branch's entries lost, an entry moved. A block
both sides changed (a rename is a change) has no one right text: its
line asks for a read, and the merge is right when the entry holds both
changes. An order line can follow a merge the driver made: it puts an
entry main added in the middle of a section at the section's end.
Exit 0 clean, 2 on a usage error or a git command that fails.

Standard library only.
"""

import os
import shlex
import subprocess
import sys

PATH = "docs/BACKLOG.md"
# Run by git through the shell; %S %X %Y come quoted. Without the script
# (the main checkout on an older commit), git's own line merge.
DRIVER = ('f=%s; if [ -f "$f" ]; then python3 -I -B "$f" driver %%O %%A %%B %%L %%S %%X %%Y; '
          'else git merge-file --marker-size %%L -L %%X -L %%S -L %%Y -- %%A %%O %%B; fi')
USAGE = ("usage: backlog_merge.py install | backlog_merge.py driver <base> <ours> <theirs> <marker-size>"
         " [<base label> <ours label> <theirs label>]"
         " | backlog_merge.py check [<merge commit>]")


class UsageError(Exception):
    pass


class Duplicate(Exception):
    pass


def blocks(text):
    """Cut text into [(key, raw text)], in order. Keys: ("pre",), ("sec",
    heading line) and ("ent", its section's heading line or None, title
    line). Raises Duplicate on a key seen twice."""
    out = []
    key, cur, section, fenced = ("pre",), [], None, False
    for line in text.splitlines(keepends=True):
        if line.startswith("```"):
            fenced = not fenced
        elif not fenced and line.startswith(("## ", "### ")):
            out.append((key, "".join(cur)))
            head = line.rstrip()
            if line.startswith("## "):
                section, key = head, ("sec", head)
            else:
                key = ("ent", section, head)
            cur = []
        cur.append(line)
    out.append((key, "".join(cur)))
    seen = set()
    for k, _ in out:
        if k in seen:
            raise Duplicate(name(k))
        seen.add(k)
    return out


def norm(raw):
    """A block as compared: without its trailing blank lines."""
    return None if raw is None else raw.rstrip("\n")


def name(key):
    if key[0] == "pre":
        return "the text before the first section"
    if key[0] == "sec":
        return key[1]
    return key[2][len("### "):]


def renames(before, after):
    """{new key: old key} of the entries `after` renamed in place: one
    entry removed and one added between the same two blocks that both
    lists of keys hold, in one section."""
    kept = set(before) & set(after)

    def places(keys):
        """{(the kept block before, the section): the entries there that
        are not kept}."""
        out, prev = {}, None
        for k in keys:
            if k in kept:
                prev = k
            elif k[0] == "ent":
                out.setdefault((prev, k[1]), []).append(k)
        return out

    removed, added = places(before), places(after)
    return {new[0]: removed[at][0] for at, new in added.items()
            if len(new) == 1 and len(removed.get(at, [])) == 1}


def moved(want, got):
    """The keys of `got` out of the order `want` has them in: those outside
    a longest run of shared keys in `want`'s order. Keys that only one
    list holds don't count."""
    at = {k: i for i, k in enumerate(want)}
    shared = [k for k in got if k in at]
    # The longest increasing subsequence ending at each key; the file has
    # a few hundred blocks, so the square of that is fine.
    best, prev = [], []
    for i, k in enumerate(shared):
        j = max((j for j in range(i) if at[shared[j]] < at[k]), key=lambda j: best[j], default=None)
        best.append(1 if j is None else best[j] + 1)
        prev.append(j)
    keep = set()
    i = max(range(len(shared)), key=lambda i: best[i], default=None)
    while i is not None:
        keep.add(shared[i])
        i = prev[i]
    return [k for k in shared if k not in keep]


def merge(base, ours, theirs, ours_last):
    """Three-way merge by block (the module doc). Returns the merged text,
    or None when the two sides' changes don't fit together. ours_last:
    ours is the branch, so its new entries stay after theirs in their
    section; otherwise theirs go last."""
    try:
        b, o, t = blocks(base), blocks(ours), blocks(theirs)
    except Duplicate:
        return None
    bd, od, td = dict(b), dict(o), dict(t)
    # The blocks on all three sides keep their order, or both sides
    # changed it the same way.
    ob = [k for k, _ in b if k in od and k in td]
    oo = [k for k, _ in o if k in bd and k in td]
    ot = [k for k, _ in t if k in bd and k in od]
    if (oo != ob or ot != ob) and oo != ot:
        return None

    ours_renamed, theirs_renamed = renames(bd, od), renames(bd, td)
    # An entry one side renamed and the other removed, or renamed to
    # another title.
    for renamed, other in ((ours_renamed, td), (theirs_renamed, od)):
        if any(old not in other and new not in other for new, old in renamed.items()):
            return None
    res = [[k, raw] for k, raw in o]

    def index(k):
        return next((i for i, (rk, _) in enumerate(res) if rk == k), -1)

    def section_end(sec):
        """Where a new entry of theirs goes in section sec: at its end, or
        before ours' new entries there (not a renamed one, which has its
        place) when ours go last; -1 when the result has no such
        section."""
        start = index(("sec", sec) if sec is not None else ("pre",))
        if start < 0:
            return -1
        end = start + 1
        while end < len(res) and res[end][0][0] == "ent":
            end += 1
        if ours_last:
            while (end - 1 > start and res[end - 1][0] not in bd and res[end - 1][0] in od
                   and res[end - 1][0] not in ours_renamed):
                end -= 1
        return end

    def after_prev_section(k):
        """Where a new section of theirs goes: after the nearest section
        before it in theirs that the result has, and that section's
        entries."""
        keys = [tk for tk, _ in t]
        for prev in reversed(keys[:keys.index(k)]):
            i = index(prev)
            if prev[0] != "ent" and i >= 0:
                i += 1
                while i < len(res) and res[i][0][0] == "ent":
                    i += 1
                return i
        return -1

    # Theirs in order (a new section before its new entries), then the
    # blocks theirs removed.
    for k, traw in t + [(k, None) for k, _ in b if k not in td]:
        bv, ov, tv = norm(bd.get(k)), norm(od.get(k)), norm(traw)
        if tv == bv or ov == tv:
            continue
        if ov != bv:
            return None
        if tv is None:
            del res[index(k)]
        elif ov is not None:
            res[index(k)][1] = traw
        else:
            if k in theirs_renamed:
                # Its old self is still there: theirs' removals come last.
                at = index(theirs_renamed[k])
            else:
                at = section_end(k[1]) if k[0] == "ent" else after_prev_section(k)
            if at < 0:
                return None
            res.insert(at, [k, traw])

    # Every entry is still under its own section's heading.
    sec = None
    for k, _ in res:
        if k[0] == "sec":
            sec = k[1]
        elif k[0] == "ent" and k[1] != sec:
            return None

    # A blank line before every heading, as the file has it: blocks
    # compare without their trailing blank lines, so a side's fix of a
    # missing one is no change, and a removal can bring two blocks
    # together.
    for i in range(len(res) - 1):
        raw = res[i][1]
        if raw and not raw.endswith("\n\n"):
            res[i][1] = raw.rstrip("\n") + "\n\n"
    text = "".join(raw for _, raw in res)
    if ours.endswith("\n") and not ours.endswith("\n\n"):
        text = text.rstrip("\n") + "\n"
    return text


def git(*args):
    r = subprocess.run(["git"] + list(args), capture_output=True, text=True, encoding="utf-8")
    if r.returncode != 0:
        raise UsageError("git %s failed: %s" % (" ".join(args[:2]), r.stderr.strip() or "exit %d" % r.returncode))
    return r.stdout


def replaying():
    """True while a rebase or a cherry-pick of a range (the sequencer;
    rebase.py's replay of the review mark) is in progress here: git's
    "ours" is then the side being replayed onto, not the branch."""
    return any(os.path.isdir(git("rev-parse", "--git-path", d).strip())
               for d in ("rebase-merge", "rebase-apply", "sequencer"))


def driver(base, ours, theirs, marker, labels=("base", "ours", "theirs")):
    """The merge driver: writes the merge to ours and returns 0, or falls
    back to git merge-file (markers in ours) and returns 1 on its conflict."""
    try:
        texts = []
        for p in (base, ours, theirs):
            with open(p, encoding="utf-8", newline="") as f:
                texts.append(f.read())
        got = merge(*texts, ours_last=not replaying())
    except (UnicodeDecodeError, UsageError):
        got = None
    if got is not None:
        with open(ours, "w", encoding="utf-8", newline="") as f:
            f.write(got)
        return 0
    b, o, t = labels
    r = subprocess.run(["git", "merge-file", "--marker-size", marker,
                        "-L", o, "-L", b, "-L", t, "--", ours, base, theirs])
    return 0 if r.returncode == 0 else 1


def check(rev):
    """The problem lines for merge commit rev (the module doc)."""
    if rev.startswith("-"):
        raise UsageError("not a revision: %r" % rev)
    sha = git("rev-parse", "--verify", "--quiet", rev + "^{commit}").strip()
    parents = git("rev-list", "--parents", "-n", "1", sha).split()[1:]
    if len(parents) != 2:
        raise UsageError("%s is not a merge commit (it has %d parents)" % (rev, len(parents)))
    branch, main = parents
    mb = git("merge-base", branch, main).strip()
    try:
        before, own_side, main_side, merged = (dict(blocks(git("show", "%s:%s" % (r, PATH))))
                                               for r in (mb, branch, main, sha))
    except Duplicate as e:
        return ['"%s": twice in one section' % e]
    own = {k: norm(own_side.get(k)) for k in set(before) | set(own_side)
           if norm(before.get(k)) != norm(own_side.get(k))}
    # The entries one side renamed and the other changed, by the new title.
    both = {new for side, other in ((own_side, main_side), (main_side, own_side))
            for new, old in renames(before, side).items()
            if new not in other and norm(other.get(old)) != norm(before[old])}
    problems = []
    keys = list(merged) + [k for k in list(main_side) + list(own) if k not in merged]
    for k in dict.fromkeys(keys):
        m, got = norm(main_side.get(k)), norm(merged.get(k))
        if k in both or k in own:
            if k in both or got != own[k] and m not in (own[k], norm(before.get(k))):
                problems.append('"%s": the branch and main both changed it; read the merged entry, '
                                'which is right when it holds both changes' % name(k))
            elif got != own[k]:
                problems.append('"%s": the branch changed it, and the merge has not kept that change' % name(k))
        elif got != m:
            if got is None:
                problems.append('"%s": main has it, and the merge lost it' % name(k))
            elif m is None:
                problems.append('"%s": in the merge, but not on main, and the branch did not add it' % name(k))
            else:
                problems.append('"%s": differs from main, and the branch did not change it' % name(k))
    # The order: main's, but for the blocks the branch added (main may
    # have added the same one elsewhere) or moved.
    its_own = {k for k in own_side if k not in before} | set(moved(list(before), list(own_side)))
    want = [k for k in main_side if k in merged and k not in its_own]
    for k in moved(want, list(merged)):
        # Never the first: that is the text before the first section.
        problems.append('"%s": not in main\'s place, which is after "%s"' % (name(k), name(want[want.index(k) - 1])))
    return problems


def driver_command():
    """The merge.backlog.driver value: this script in the main checkout
    (the parent of the shared git directory), quoted for the shell git
    runs it with."""
    common = git("rev-parse", "--path-format=absolute", "--git-common-dir").strip()
    if os.path.basename(common) != ".git":
        raise UsageError("no main checkout: the git directory is %s" % common)
    script = os.path.join(os.path.dirname(common), ".claude", "scripts", "backlog_merge.py")
    return DRIVER % shlex.quote(script)


def main(argv):
    try:
        if argv == ["install"]:
            git("config", "merge.backlog.name", "docs/BACKLOG.md by entry (.claude/scripts/backlog_merge.py)")
            git("config", "merge.backlog.driver", driver_command())
            return 0
        if argv[:1] == ["driver"] and len(argv) in (5, 8):
            return driver(*argv[1:5], labels=tuple(argv[5:]) or ("base", "ours", "theirs"))
        if argv[:1] == ["check"] and len(argv) <= 2:
            problems = check(argv[1] if len(argv) == 2 else "HEAD")
            for p in problems:
                print("%s: %s" % (PATH, p))
            return 1 if problems else 0
        raise UsageError("unknown arguments")
    except UsageError as e:
        print("backlog_merge.py: %s\n%s" % (e, USAGE), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

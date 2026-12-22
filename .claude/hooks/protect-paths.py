#!/usr/bin/env python3
"""Hook for builder agents: the protected paths (docs/PROCESS.md,
"Protected paths"; the list's home is is_protected in push-gate.py).

It acts only on a call whose hook input says `agent_type` is `builder`
(the agent of .claude/agents/builder.md, which builds a slice or fix from
its brief). Every other session and agent passes: a tooling PR changes
protected paths by design.

  - PreToolUse (Edit, Write, NotebookEdit): refuses, with exit 2, a file
    that is a protected path of the checkout it is in, or that is inside
    a submodule (protocol/).
  - PostToolUse and PostToolUseFailure (Edit, Write, NotebookEdit,
    Bash): reads what a checkout's branch changes (committed since its
    merge-base with origin/main, staged, unstaged and untracked) and,
    with exit 2, tells the builder each protected path among it, to
    undo. This is how a write made through Bash is found: a command is
    searched for worktree paths, never parsed for what it writes. After
    an edit the checkout is the one the edited file is in, and the hook
    notes it for this builder (below). After Bash the hook first notes
    each worktree the command names, then reads each checkout noted for
    this builder, and the cwd's.
  - SubagentStop (builder): the same read of those checkouts; with a
    protected path changed, the builder may not stop (exit 2) until it is
    undone. Once per stop: with `stop_hook_active` it passes, so a
    builder that can't undo the change still ends, and says so.

Which checkout a builder works in: the hook input's cwd is the planner
session's folder (often the main checkout), not the worktree the builder
was given, and the builder reaches the worktree by absolute paths and
`git -C`. So each edit's checkout, and each of the repository's worktrees
whose absolute path is in a Bash command, is noted in a file named by the
input's `agent_id` under `<git common dir>/protect-paths/` (shared by a
repository's worktrees; never removed, a line for each checkout). The
Bash and stop reads go to the noted checkouts, the worktrees this command
names (noted or not: there may be no usable `agent_id`) and the cwd's
checkout, but never to one that is on `main` by then: no builder works
there, and what is uncommitted there is someone else's. One git can't
read is passed over, and the others are still read. A worktree the
builder only read from is noted too, so the message says to leave a
change that is not the builder's own.

What it doesn't see: a Bash write in a checkout that is not the cwd's,
that this builder has edited no file in and that no command of its has
named by the absolute path git lists, written out (missed: a relative
path, `~` or `$HOME`, a backslash before a space, a link to it, a path a
script holds); and a call made by an agent the builder starts (the
builder's definition takes the Agent tool away). It guards against a
builder's mistake, not an attacker; the reviews read the whole diff, and
the planner reads the branch's changed paths when the run returns
(slice-brief, step 5).

When it can't judge a call (input it can't read, git failing for another
reason than "not a git repository", an internal error), it refuses a
builder's Edit, Write or NotebookEdit before it runs and lets everything
else through.

Run with python3 -I (.claude/settings.json), so nothing in the working
directory can shadow the standard library.
"""

import importlib.util
import json
import os
import re
import subprocess
import sys

AGENT = "builder"
AGENT_ID = re.compile(r"[A-Za-z0-9_-]{1,64}")
NOTES = "protect-paths"
EDIT_TOOLS = ("Edit", "Write", "NotebookEdit")
WHY = ("a slice or fix never changes a protected path (docs/PROCESS.md, \"Protected paths\"): "
       "if the brief needs it, leave that part undone and say so at the end")


class GitFailed(Exception):
    pass


def is_protected(path):
    """push-gate.py's is_protected, the list's home; loaded on first use,
    so a failure to load it is judged like any other (main's caller)."""
    if "gate" not in _loaded:
        here = os.path.dirname(os.path.abspath(__file__))
        spec = importlib.util.spec_from_file_location("push_gate", os.path.join(here, "push-gate.py"))
        gate = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(gate)
        _loaded["gate"] = gate
    return _loaded["gate"].is_protected(path)


_loaded = {}


def block(msg):
    print("protect-paths: " + msg, file=sys.stderr)
    sys.exit(2)


def shown(path):
    """A path for a message: control characters replaced, cut at 120."""
    return "".join(ch if ch.isprintable() else "?" for ch in path)[:120]


def git(d, *args):
    """A git command's stdout in d; GitFailed when it can't run or fails."""
    try:
        r = subprocess.run(("git", "-C", d) + args, capture_output=True, timeout=30,
                           env=dict(os.environ, LC_ALL="C"))
    except (OSError, subprocess.TimeoutExpired) as e:
        raise GitFailed("git %s: %s" % (args[0], e))
    if r.returncode != 0:
        raise GitFailed("git %s failed: %s" % (args[0], r.stderr.decode("utf-8", "replace").strip()[:200]))
    return r.stdout.decode("utf-8", "surrogateescape")


def existing_dir(path):
    """The nearest folder that exists, from path upward (a new file's folder may not)."""
    d = os.path.realpath(path)
    while not os.path.isdir(d):
        up = os.path.dirname(d)
        if up == d:
            break
        d = up
    return d


def checkout(d):
    """(toplevel, inside a submodule) of the checkout that holds d, or
    (None, False) when d is in no git repository. Any other failure of
    git (not runnable, a timeout, a refused or broken repository, a
    folder inside .git) is GitFailed: the caller can't judge."""
    try:
        top = git(d, "rev-parse", "--show-toplevel").rstrip("\n")
    except GitFailed as e:
        if "not a git repository" in str(e):
            return None, False
        raise
    return top, bool(git(d, "rev-parse", "--show-superproject-working-tree").strip())


def changed(top):
    """The paths the checkout's branch changes: committed since its
    merge-base with origin/main (none when there is no such base),
    staged, unstaged and untracked. A renamed file counts under both
    names; a submodule only when its commit moved."""
    out = set()
    try:
        base = git(top, "merge-base", "HEAD", "origin/main").strip()
    except GitFailed:
        base = None
    if base:
        out.update(p for p in git(top, "diff", "--no-renames", "--name-only", "-z", base, "HEAD").split("\0") if p)
    status = git(top, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all",
                 "--ignore-submodules=dirty")
    out.update(e[3:] for e in status.split("\0") if len(e) > 3)
    return out


def notes_file(d, agent_id):
    """The file that lists the checkouts noted for this builder, or None
    (no usable agent_id, or d in no repository)."""
    if not isinstance(agent_id, str) or not AGENT_ID.fullmatch(agent_id):
        return None
    try:
        common = git(d, "rev-parse", "--path-format=absolute", "--git-common-dir").rstrip("\n")
    except GitFailed:
        return None
    return os.path.join(common, NOTES, agent_id)


def noted(d, agent_id):
    """The checkouts noted for this builder that still exist."""
    f = notes_file(d, agent_id)
    try:
        with open(f, encoding="utf-8", errors="surrogateescape") as fh:
            return [t for t in dict.fromkeys(fh.read().split("\n")) if t and os.path.isdir(t)]
    except (OSError, TypeError):
        return []


def note(top, agent_id):
    """Note that this builder works in the checkout top: it edited a file
    there, or a Bash command of its named it."""
    f = notes_file(top, agent_id)
    if f is None or top in noted(top, agent_id) or "\n" in top:
        return
    try:
        os.makedirs(os.path.dirname(f), exist_ok=True)
        with open(f, "a", encoding="utf-8", errors="surrogateescape") as fh:
            fh.write(top + "\n")
    except OSError:
        pass


def on_main(top):
    return git(top, "branch", "--show-current").strip() == "main"


def named_worktrees(command, cwd):
    """The worktrees of the cwd's repository whose absolute path is in a
    Bash command, but none on main. A path counts only when it is no part
    of a longer name on either side (wt is not named by wt-2 or wt@old,
    nor by /backup<wt>; -C<wt> does name it), and one inside another
    worktree names the inner one."""
    if not isinstance(command, str):
        return []
    try:
        listed = git(cwd, "worktree", "list", "--porcelain", "-z")
    except GitFailed:
        return []
    main_at = {}
    for entry in listed.split("\0\0"):
        lines = entry.split("\0")
        if lines[0].startswith("worktree "):
            main_at[lines[0][len("worktree "):]] = "branch refs/heads/main" in lines
    if not main_at:
        return []
    # Longest first, so that the inner of two nested worktrees matches.
    paths = "|".join(re.escape(p) for p in sorted(main_at, key=len, reverse=True))
    found = re.findall(r"(?:(?<![\w.@+~%%-])|(?<=-C))(?:%s)(?![\w.@+~%%-])" % paths, command)
    return [t for t in dict.fromkeys(found) if not main_at[t] and os.path.isdir(t)]


def tops_to_read(cwd, agent_id, named=()):
    """The checkouts a Bash call or a stop is judged by: those noted for
    this builder, those the command names and the cwd's, but none that is
    on main or that git can't read."""
    tops = noted(cwd, agent_id) + list(named)
    try:
        top, sub = checkout(cwd)
        if top is not None and not sub:
            tops.append(top)
    except GitFailed:
        pass
    out = []
    for t in dict.fromkeys(tops):
        try:
            if not on_main(t):
                out.append(t)
        except GitFailed:
            pass
    return out


def edited_file(inp):
    p = inp.get("file_path") or inp.get("notebook_path") or ""
    return p if isinstance(p, str) else ""


def pre_edit(inp, cwd):
    path = edited_file(inp)
    if not path:
        return
    path = os.path.join(cwd, path)
    folder = existing_dir(os.path.dirname(path))
    top, sub = checkout(folder)
    if top is None:
        return
    if sub:
        block("%s is inside a submodule; %s." % (shown(path), WHY))
    # realpath: a link is judged by where a write through it lands.
    rel = os.path.relpath(os.path.realpath(path), os.path.realpath(top))
    if is_protected(rel.replace(os.sep, "/")):
        block("%s is a protected path; %s." % (shown(rel), WHY))


def state(tops, then):
    """Refuse, naming each one, when a branch of these checkouts changes a
    protected path. A checkout git can't read hides no other."""
    found = []
    for top in tops:
        try:
            hits = sorted(p for p in changed(top) if is_protected(p))
        except GitFailed:
            continue
        if hits:
            found.append("the branch in %s changes %s (%s)" % (
                shown(top), "a protected path" if len(hits) == 1 else "protected paths",
                ", ".join(shown(p) for p in hits[:10]) + (", ..." if len(hits) > 10 else "")))
    if found:
        block("%s; %s. %s" % ("; ".join(found), WHY, then))


def main(data):
    if not isinstance(data, dict) or data.get("agent_type") != AGENT:
        return
    event = data.get("hook_event_name") or ""
    tool = data.get("tool_name") or ""
    inp = data.get("tool_input")
    inp = inp if isinstance(inp, dict) else {}
    cwd = data.get("cwd") or os.getcwd()
    agent_id = data.get("agent_id")
    how = ("delete a new file, `git restore` a changed one, or make a commit that takes back a committed one; "
           "a change you did not make is someone else's: leave it, and say so at the end")
    if event == "PreToolUse" and tool in EDIT_TOOLS:
        pre_edit(inp, cwd)
    elif event in ("PostToolUse", "PostToolUseFailure"):
        path = edited_file(inp) if tool in EDIT_TOOLS else ""
        if path:
            top, sub = checkout(existing_dir(os.path.dirname(os.path.join(cwd, path))))
            tops = [] if top is None or sub else [top]
            for t in tops:
                note(t, agent_id)
        else:
            named = named_worktrees(inp.get("command"), cwd) if tool == "Bash" else []
            for t in named:
                note(t, agent_id)
            tops = tops_to_read(cwd, agent_id, named)
        state(tops, "Undo the change (%s) before going on." % how)
    elif event == "SubagentStop" and not data.get("stop_hook_active"):
        state(tops_to_read(cwd, agent_id), "Undo the change (%s), or end by saying you could not." % how)


def _fail_closed(data, why):
    """A builder's edit that could not be judged is refused before it runs."""
    if (isinstance(data, dict) and data.get("agent_type") == AGENT
            and data.get("hook_event_name") == "PreToolUse" and data.get("tool_name") in EDIT_TOOLS):
        block("could not check this edit (%s); refusing it." % shown(why))


if __name__ == "__main__":
    raw = sys.stdin.read()
    try:
        parsed = json.loads(raw)
    except ValueError:
        # Not readable: refuse only what looks like a builder's edit.
        if '"builder"' in raw and '"PreToolUse"' in raw and any('"%s"' % t in raw for t in EDIT_TOOLS):
            block("could not read the hook input; refusing a builder's edit.")
        sys.exit(0)
    try:
        main(parsed)
    except SystemExit:
        raise
    except Exception as e:  # noqa: BLE001
        _fail_closed(parsed, "%s: %s" % (type(e).__name__, e))

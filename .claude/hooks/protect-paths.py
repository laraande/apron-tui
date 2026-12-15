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
  - PostToolUse (Edit, Write, NotebookEdit, Bash): reads what the
    checkout's branch changes (committed since its merge-base with
    origin/main, staged, unstaged and untracked) and, with exit 2, tells
    the builder each protected path among it, to undo. This is how a
    write made through Bash is found: nothing here parses a command. The
    checkout is the one the edited file is in, or for Bash the hook's cwd.
  - SubagentStop (builder): the same read of the cwd's checkout; with a
    protected path changed, the builder may not stop (exit 2) until it is
    undone. Once per stop: with `stop_hook_active` it passes, so a
    builder that can't undo the change still ends, and says so.

What it doesn't see: a Bash write in a checkout that is neither the cwd
nor the home of a later Edit or Write. It guards against a builder's
mistake, not an attacker; the reviews read the whole diff.

When it can't judge a call (input it can't read, git failing, an internal
error), it refuses a builder's Edit, Write or NotebookEdit before it runs
and lets everything else through.

Run with python3 -I (.claude/settings.json), so nothing in the working
directory can shadow the standard library.
"""

import importlib.util
import json
import os
import subprocess
import sys

_here = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location("push_gate", os.path.join(_here, "push-gate.py"))
push_gate = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(push_gate)

AGENT = "builder"
EDIT_TOOLS = ("Edit", "Write", "NotebookEdit")
WHY = ("a slice or fix never changes a protected path (docs/PROCESS.md, \"Protected paths\"): "
       "if the brief needs it, stop and ask")


class GitFailed(Exception):
    pass


def block(msg):
    print("protect-paths: " + msg, file=sys.stderr)
    sys.exit(2)


def shown(path):
    """A path for a message: control characters replaced, cut at 120."""
    return "".join(ch if ch.isprintable() else "?" for ch in path)[:120]


def git(d, *args):
    """A git command's stdout in d; GitFailed when it can't run or fails."""
    try:
        r = subprocess.run(("git", "-C", d) + args, capture_output=True, timeout=30)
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
    (None, False) when d is in no git work tree."""
    try:
        top = git(d, "rev-parse", "--show-toplevel").rstrip("\n")
    except GitFailed:
        return None, False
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


def protected_changes(d):
    """The protected paths the branch of d's checkout changes, sorted."""
    top, sub = checkout(d)
    if top is None or sub:
        return []
    return sorted(p for p in changed(top) if push_gate.is_protected(p))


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
    if push_gate.is_protected(rel.replace(os.sep, "/")):
        block("%s is a protected path; %s." % (shown(rel), WHY))


def state(d, then):
    hits = protected_changes(d)
    if hits:
        block("this branch changes %s (%s); %s. %s" % (
            "a protected path" if len(hits) == 1 else "protected paths",
            ", ".join(shown(p) for p in hits[:10]) + (", ..." if len(hits) > 10 else ""), WHY, then))


def main(data):
    if not isinstance(data, dict) or data.get("agent_type") != AGENT:
        return
    event = data.get("hook_event_name") or ""
    tool = data.get("tool_name") or ""
    inp = data.get("tool_input")
    inp = inp if isinstance(inp, dict) else {}
    cwd = data.get("cwd") or os.getcwd()
    undo = "Undo the change (git restore, or a commit that takes it back) before going on."
    if event == "PreToolUse" and tool in EDIT_TOOLS:
        pre_edit(inp, cwd)
    elif event == "PostToolUse":
        path = edited_file(inp) if tool in EDIT_TOOLS else ""
        state(existing_dir(os.path.dirname(os.path.join(cwd, path))) if path else cwd, undo)
    elif event == "SubagentStop" and not data.get("stop_hook_active"):
        state(cwd, "Undo the change, or end by saying you could not.")


def _fail_closed(data, why):
    """A builder's edit that could not be judged is refused before it runs."""
    if (isinstance(data, dict) and data.get("agent_type") == AGENT
            and data.get("hook_event_name") == "PreToolUse" and data.get("tool_name") in EDIT_TOOLS):
        block("could not check this edit (%s); refusing it." % why)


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

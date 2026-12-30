#!/usr/bin/env python3
"""Hook for every session: one worktree each (docs/PROCESS.md, "Hooks").

Several sessions work side by side, each in a worktree of its own, and all
of them start in the main checkout. The first worktree a session changes
becomes its lane; a change in another one asks the user first.

  - PreToolUse (Edit, Write, NotebookEdit, and a Bash command that runs
    git commit or git push): answers "ask" when the session has a lane and
    the call changes another worktree. The reason names both. A worktree
    that `make worktree` made in this session (its lock names the session
    and `worktree.py add`; one from `worktree.py claim` doesn't count) is
    not asked about.
  - PostToolUse (the same calls), and PostToolUseFailure for Bash, whose
    commit may have landed before a later part failed: the call ran, so
    the worktree PreToolUse read for it is noted as the session's. That is
    how the first one becomes the lane, and how one the user let through
    is not asked about again.

A lane is a worktree of this project's repository (CLAUDE_PROJECT_DIR, or
the cwd) that is on a branch other than main. The main checkout on main, a
detached worktree (a scratch copy, a rebase under way), a submodule and
any other repository are none: a change there passes and binds nothing.

Lanes are kept by the input's session_id, which a session's agents share,
in `<git common dir>/lane-guard/<session_id>`: a line for each worktree,
and a line `?<tool_use_id> <worktree>` for a call that may add one.
A session after /clear is a new one, with no lane yet. A worktree that is
gone frees its session. Files are never removed.

What it doesn't see: two sessions in the same worktree; any other Bash
write (sed -i, a redirection, git reset, a script or make target that
commits); a `git -C` or cd whose folder is a $VAR; a command with `cd -`,
pushd or popd. Commands are read by push-gate.py's walker, with its
limits; a `( ... )` with a cd in it is read apart from what follows it,
unless it holds more parentheses.

It guards against a mix-up, not an attacker: a call it can't judge (input
or a command it can't read, no session_id, git failing) passes, and the
gates on main and on protected paths are other hooks.

Run with python3 -I (.claude/settings.json), so nothing in the working
directory can shadow the standard library.
"""

import importlib.util
import json
import os
import re
import subprocess
import sys

SESSION_ID = re.compile(r"[A-Za-z0-9_-]{1,64}")
NOTES = "lane-guard"
# A subshell with a cd in it: the folder is back to the old one after its `)`.
SUBSHELL_CD = re.compile(r"(?:(?<=[;&|\n])|^)\s*\(([^()]*\bcd\s[^()]*)\)")
CD_BACK = re.compile(r"\bcd\s+-(?![\w-])|\b(?:pushd|popd)\b")
EDIT_TOOLS = ("Edit", "Write", "NotebookEdit")


class GitFailed(Exception):
    pass


class Unreadable(Exception):
    """A command push-gate.py's walker can't read."""


def git(d, *args):
    """A git command's stdout in d; GitFailed when it can't run or fails."""
    try:
        r = subprocess.run(("git", "-C", d) + args, capture_output=True, timeout=10,
                           env=dict(os.environ, LC_ALL="C"))
    except (OSError, subprocess.TimeoutExpired) as e:
        raise GitFailed(str(e))
    if r.returncode != 0:
        raise GitFailed(r.stderr.decode("utf-8", "replace"))
    return r.stdout.decode("utf-8", "surrogateescape").rstrip("\n")


def common_dir(d):
    return os.path.realpath(git(d, "rev-parse", "--path-format=absolute", "--git-common-dir"))


def existing_dir(path):
    """The nearest folder that exists, from path upward (a new file's folder may not)."""
    d = os.path.realpath(path)
    while not os.path.isdir(d) and os.path.dirname(d) != d:
        d = os.path.dirname(d)
    return d


def branch(top):
    return git(top, "branch", "--show-current")


def lane_of(d, common):
    """The worktree that holds the folder d, or None when it is no lane."""
    try:
        if common_dir(d) != common or branch(d) in ("", "main"):
            return None
        return os.path.realpath(git(d, "rev-parse", "--show-toplevel"))
    except GitFailed:
        return None


def git_write_dir(d, args):
    """The folder a git commit or push with these arguments runs in, or None."""
    i = 0
    while i < len(args) and args[i].startswith("-"):
        if args[i] in _gate().GIT_GLOBAL_VALUE and i + 1 < len(args):
            if args[i] == "-C":
                d = os.path.normpath(os.path.join(d, os.path.expanduser(args[i + 1])))
            i += 1
        i += 1
    return d if i < len(args) and args[i] in ("commit", "push") and os.path.isdir(d) else None


_loaded = []


def _gate():
    """push-gate.py, whose walker splits a command and follows its cd."""
    if not _loaded:
        here = os.path.dirname(os.path.abspath(__file__))
        spec = importlib.util.spec_from_file_location("push_gate", os.path.join(here, "push-gate.py"))
        gate = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(gate)
        _loaded.append(gate)
    return _loaded[0]


def command_dirs(command, cwd):
    """The folders in which a Bash command runs git commit or git push.
    This copy of the walker hands each git call here instead of judging it.
    It follows a cd but not the way back, so a subshell is read as the end
    of what comes before it, and then left out for what comes after."""
    if CD_BACK.search(command):
        return []
    m = SUBSHELL_CD.search(command)
    if m:
        before, after = command[:m.start()], command[m.end():]
        return command_dirs(before + "\n" + m.group(1), cwd) + command_dirs(before + "\ntrue " + after, cwd)
    gate, found = _gate(), []

    def seen(d, args, raw=""):
        d = git_write_dir(d, args)
        if d:
            found.append(d)

    def unreadable(msg):
        raise Unreadable(msg)

    gate.gate_git, gate.gate_gh, gate.block = seen, lambda d, args: None, unreadable
    gate.gate_bash(command, cwd)
    return found


def lanes_changed(tool, inp, cwd, common):
    """The lanes this call changes, each once, in order."""
    if tool in EDIT_TOOLS:
        path = inp.get("file_path") or inp.get("notebook_path")
        # realpath: a link is judged by where a write through it lands.
        dirs = [existing_dir(os.path.dirname(os.path.realpath(os.path.join(cwd, path))))] if path else []
    else:
        dirs = command_dirs(inp.get("command") or "", cwd)
    return [t for t in dict.fromkeys(lane_of(d, common) for d in dirs) if t]


def made_by(top, session):
    """Whether `make worktree` made this worktree in this session: its lock
    says so. A lock from `worktree.py claim` names a session that goes on in
    a worktree it didn't make, so it doesn't count."""
    try:
        with open(git(top, "rev-parse", "--path-format=absolute", "--git-path", "locked"), encoding="utf-8") as fh:
            reason = fh.read()
        return "(worktree.py claim)" not in reason and session in re.findall(r"[A-Za-z0-9_-]+", reason)
    except (GitFailed, OSError):
        return False


def noted(f, prefix=""):
    """The session's worktrees that still exist, the first its lane; with a
    call's prefix, the ones PreToolUse read for that call."""
    try:
        with open(f, encoding="utf-8", errors="surrogateescape") as fh:
            lines = [ln[len(prefix):] for ln in fh.read().split("\n") if ln.startswith(prefix)]
    except OSError:
        return []
    return [t for t in dict.fromkeys(lines) if t.startswith("/") and os.path.isdir(t)]


def note(f, tops, prefix=""):
    os.makedirs(os.path.dirname(f), exist_ok=True)
    with open(f, "a", encoding="utf-8", errors="surrogateescape") as fh:
        fh.write("".join(prefix + t + "\n" for t in tops if "\n" not in t))


def shown(top):
    """`folder (branch)` for a message, control characters replaced."""
    try:
        name = "%s (%s)" % (os.path.basename(top), branch(top))
    except GitFailed:
        name = os.path.basename(top)
    return "".join(ch if ch.isprintable() else "?" for ch in name)[:160]


def main(raw):
    data = json.loads(raw)
    tool, inp = data.get("tool_name"), data.get("tool_input")
    session, cwd = data.get("session_id"), data.get("cwd") or os.getcwd()
    if tool not in EDIT_TOOLS + ("Bash",) or not SESSION_ID.fullmatch(session):
        return
    if tool == "Bash" and not re.search(r"commit|push", inp.get("command") or ""):
        return
    common = common_dir(os.environ.get("CLAUDE_PROJECT_DIR") or cwd)
    f = os.path.join(common, NOTES, session)
    own, call = noted(f), "?%s " % data.get("tool_use_id")
    if data.get("hook_event_name") != "PreToolUse":
        # As read before the call: a cd in it may have moved the cwd since.
        new = [t for t in noted(f, call) if t not in own]
        if new:
            note(f, new)
        return
    changed = lanes_changed(tool, inp, cwd, common)
    new = [t for t in changed if t not in own]
    if not new:
        return
    note(f, new, call)
    own = own or changed[:1]
    other = [t for t in changed if t not in own and not made_by(t, session)]
    if other:
        print(json.dumps({"hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "ask",
            "permissionDecisionReason": "lane-guard: this session works in %s, and this changes %s, which may be "
                                        "another session's. Allow it only if this session should work there too. An agent "
                                        "that is refused stays in its own worktree and reports this." % (
                                            shown(own[0]), ", ".join(shown(t) for t in other)),
        }}))


if __name__ == "__main__":
    try:
        main(sys.stdin.read())
    except Exception:  # noqa: BLE001  a mix-up guard: what it can't judge passes
        pass

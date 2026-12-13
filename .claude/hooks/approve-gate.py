"""PreToolUse hook (every tool): only the user approves slice-build's arguments.

docs/CHAIN.md, "Starting the workflow": the planner writes the arguments
as pending (.claude/chain/approve.py pending) and the user approves them by
typing `! make approve`, which runs as the user's own command, outside
every PreToolUse hook. So Claude's own tools must not do it. Refused, with
exit 2:
  - Bash: make (or gmake) with the target approve; approve.py with the
    subcommand approve; either inside `sh -c`, `bash -c`, `zsh -c` or
    `eval`; and any command whose text names the approved file
    (chain-args-approved);
  - Write, Edit, MultiEdit and NotebookEdit on a file of that name.
The pending file, `approve.py pending` and `approve.py check` (the
preflight's) pass.

Commands are split into simple commands with pr-gate.py's helpers
(quotes, comments, heredocs; variable assignments and wrappers such as env
and timeout dropped). It guards against a planner that skips the user's
go, not an attacker: approve.py's own functions called from `python -c`,
a copy of the script under another name, or the file name built at run
time are not seen. A command it cannot read or parse, or an internal
error, refuses a call that mentions approve beside make or approve.py, or
the approved file; every other call passes, so a broken gate does not stop
all work.

Run with python3 -I (see approve-gate.sh), so nothing in the working
directory can shadow the standard library.
"""

import importlib.util
import json
import os
import re
import sys

_here = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location("pr_gate", os.path.join(_here, "pr-gate.py"))
pr_gate = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(pr_gate)

APPROVED = "chain-args-approved"  # approve.py's APPROVED, without .json
MENTION = re.compile(r"\b(g?make|approve\.py)\b[\s\S]*\bapprove\b")
SHELLS = ("sh", "bash", "zsh", "dash")
WRITERS = ("Write", "Edit", "MultiEdit", "NotebookEdit")


def block(msg):
    print("approve-gate: " + msg + "; only the user approves slice-build's arguments, by typing ! make approve", file=sys.stderr)
    sys.exit(2)


def approves(words):
    """Whether one simple command approves: make's target or approve.py's subcommand."""
    words = pr_gate.strip_env(words)
    if not words:
        return False
    name = os.path.basename(words[0])
    if name in ("make", "gmake"):
        return "approve" in words[1:]
    for i, w in enumerate(words):
        if os.path.basename(w) == "approve.py":
            return "approve" in words[i + 1:]
    if name in SHELLS or name == "eval":
        scripts = words[1:] if name == "eval" else [w for i, w in enumerate(words[1:], 1)
                                                    if i > 1 and words[i - 1].startswith("-") and "c" in words[i - 1][1:]]
        return any(command_approves(" ".join(scripts) if name == "eval" else s) for s in scripts)
    return False


def command_approves(cmd):
    cmd = pr_gate.normalize(cmd)
    if not MENTION.search(cmd):
        return False
    try:
        return any(approves(w) for w in pr_gate.commands(cmd))
    except ValueError:
        block("could not parse the command")


def main(raw):
    try:
        data = json.loads(raw)
        tool = data.get("tool_name", "")
        given = data.get("tool_input", {}) or {}
    except Exception:
        if APPROVED in raw or MENTION.search(raw):
            block("could not read the hook input")
        return
    if tool in WRITERS:
        path = given.get("file_path") or given.get("notebook_path") or ""
        if os.path.basename(str(path)).startswith(APPROVED):
            block("a write to the approved arguments")
        return
    if tool != "Bash":
        return
    cmd = given.get("command", "") or ""
    if APPROVED in cmd.replace("\\\n", ""):
        block("a command that names the approved arguments")
    if command_approves(cmd):
        block("a command that approves slice-build's arguments")


if __name__ == "__main__":
    raw = sys.stdin.read()
    try:
        main(raw)
    except SystemExit:
        raise
    except Exception as e:
        # A broken gate refuses only what it guards, not every call.
        if APPROVED in raw or MENTION.search(raw):
            block("internal error (%s)" % e)

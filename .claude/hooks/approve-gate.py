"""PreToolUse hook (every tool): Claude's own tools don't approve slice-build's arguments.

docs/chain/CHAIN-2026-12-14.md, "Starting the workflow": the planner writes the arguments
as pending (.claude/chain/approve.py pending) and the user approves them by
typing `! make approve`, which runs as the user's own command, outside
every PreToolUse hook. So Claude's own tools must not do it. Refused, with
exit 2:
  - Bash: a simple command with the word make (or gmake) and, after it,
    the word approve (so `xargs make approve`, `sudo make approve` and
    `find . -exec make approve ';'` too); approve.py with the word approve
    after it; python's `-m approve` (the script run as a module), but
    not in echo, printf, grep, egrep, fgrep, rg, git or gh, whose words
    are text; each of these
    inside `sh -c`, `bash -c`, `zsh -c`, `dash -c` (options with a value,
    such as `-o pipefail`, before it), `eval`, `$(...)` or
    backquotes, after shell keywords (`if ...; then make approve; fi`,
    `{ make approve; }`), with quotes inside a word (`make ap""prove`),
    `$'...'` escapes as bash and zsh decode them (`make $'appr\\x6fve'`)
    or a backslash line break; a shell reading its script from a pipe
    or a heredoc, when the command mentions approve beside make or
    approve.py; `xargs make` (or approve.py) in a command with the word
    approve anywhere; and any command whose text names the approved file
    (chain-args-approved); each of these words, the file's name too, as
    written and as the shell reads it (pr_gate.mentions);
  - Write, Edit, MultiEdit and NotebookEdit on a file of that name.
The pending file, `approve.py pending`, `approve.py check` (the
preflight's) and `approve.py take` (the workflow's `approve take`
runner) pass.

Commands are split into simple commands with push-gate.py's parser
(quotes, comments, substitutions, redirections, keywords, wrappers such
as env, sudo and xargs). It guards against a planner that skips the
user's go, not an attacker: approve.py's own functions called from
`python -c`, a copy of the script under another name, the target or the
file name built at run time (`make $(echo approve)`), or Claude editing
approve.py, the Makefile, this hook or .claude/settings.json are not seen.
A command it cannot read or parse (a heredoc whose body it can't find
exactly, pr_gate.strip_heredocs, too), or an internal error, refuses a call
that mentions approve beside make or approve.py, or the approved file;
every other call passes, so a broken gate does not stop all work.

Run with python3 -I (see approve-gate.sh), so nothing in the working
directory can shadow the standard library.
"""

import importlib.util
import json
import os
import re
import sys

_here = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location("push_gate", os.path.join(_here, "push-gate.py"))
push_gate = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(push_gate)
pr_gate = push_gate.pr_gate

APPROVED = "chain-args-approved"  # approve.py's APPROVED, without .json
MENTION = re.compile(r"\b(g?make|approve\.py)\b[\s\S]*\bapprove\b")
WORD = re.compile(r"\bapprove\b")
NAMES_APPROVED = re.compile(re.escape(APPROVED))
SHELLS = ("sh", "bash", "zsh", "dash")
# Commands whose words are text, not a command to run.
PRINTERS = ("echo", "printf", "grep", "egrep", "fgrep", "rg", "git", "gh")
WRITERS = ("Write", "Edit", "MultiEdit", "NotebookEdit")


def block(msg):
    print("approve-gate: " + msg + "; only the user approves slice-build's arguments, by typing ! make approve", file=sys.stderr)
    sys.exit(2)


def mentions(cmd):
    """MENTION, as written and as the shell reads its words
    (pr_gate.mentions): quotes and backslashes inside words taken out
    (make ap""prove), $'...' escapes decoded (make $'appr\\x6fve')."""
    return pr_gate.mentions(MENTION, cmd)


def script_of(words):
    """A shell's -c script (the word after the option bundle holding c),
    "" for a shell that reads its script from stdin, None for a script file."""
    i = 1
    while i < len(words):
        a = words[i]
        if a in ("-o", "+o", "-O", "+O"):  # bash -o pipefail -c '...'
            i += 2
            continue
        if not a.startswith(("-", "+")):
            return None
        i += 1
        if a.startswith("-") and not a.startswith("--") and "c" in a:
            rest = words[i:]
            if rest[:1] == ["--"]:  # bash -c -- 'script'
                rest = rest[1:]
            return rest[0] if rest else ""
    return ""


def approves(words, raw, depth):
    """Whether one simple command approves."""
    piped = "xargs" in (os.path.basename(w) for w in words)
    words = push_gate.command_words(words)
    if not words:
        return False
    names = [os.path.basename(w) for w in words]
    if names[0] in PRINTERS:  # echo make approve, grep -e make -e approve
        return False
    # xargs make: the target comes from stdin, so any approve in the command
    if piped and names[0] in ("make", "gmake", "approve.py") and pr_gate.mentions(WORD, raw):
        return True
    for i, n in enumerate(names):
        if n in ("make", "gmake", "approve.py") and "approve" in words[i + 1:]:
            return True
        if n == "-m" and names[0].startswith("python") and i + 1 < len(words) and words[i + 1] == "approve":
            return True
    if names[0] == "eval":
        return depth < 4 and command_approves(" ".join(words[1:]), depth + 1)
    if names[0] in SHELLS:
        s = script_of(words)
        if s is None:
            return False
        if s == "":  # from a pipe or a heredoc: what it runs is not in words
            return mentions(raw)
        return depth < 4 and command_approves(s, depth + 1)
    return False


def command_approves(cmd, depth=0):
    raw = cmd
    # Backslash line breaks joined as sh joins them and heredoc bodies
    # dropped, as push-gate does; the raw text kept for a shell reading one.
    inner = []
    try:
        cmd = pr_gate.strip_heredocs(cmd)
        cmds = [w for r in push_gate.readings(cmd, inner) for w in r]
    except Exception:  # a bug in the reading too: refused here, not passed on
        joined = re.sub(r"(?<!\\)((?:\\\\)*)\\\n", r"\1", raw)
        if mentions(raw) or mentions(joined):  # joined: every line break
            block("could not parse the command")
        return False
    if any(command_approves(t, depth + 1) for t in dict.fromkeys(inner) if depth < 4):
        return True
    return any(approves(w, raw, depth) for w in cmds)


def main(raw):
    try:
        data = json.loads(raw)
        tool = data.get("tool_name", "")
        given = data.get("tool_input", {}) or {}
    except Exception:
        if pr_gate.mentions(NAMES_APPROVED, raw) or mentions(raw):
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
    # as written and as the shell reads its words (a line break joined,
    # appro''ved, $'\x61pproved')
    if pr_gate.mentions(NAMES_APPROVED, cmd):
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
        if pr_gate.mentions(NAMES_APPROVED, raw) or mentions(raw):
            block("internal error (%s)" % e)

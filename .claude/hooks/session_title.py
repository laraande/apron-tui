"""SessionStart and UserPromptSubmit hook: the Claude Code session takes its rex tab's name.

The skills name the rex tab (a window, in rex's CLI) the session runs
in (`rex window rename <label>`, docs/PROCESS.md, "Session names");
Claude itself can't rename its own session, but a hook's
`hookSpecificOutput.sessionTitle` can, with the same effect as
`/rename`. So on each prompt this hook reads the label of the rex
window holding the pane and, when it differs from the session's custom
title (`session_title` in the hook input), returns it as the new
title. The window, not the rex session: one rex session holds many
tabs, each with its own Claude Code session, and its one name would
go to all of them.

Only a label in the session-name format is taken: one of the kinds
`slice`, `fix`, `tools` or `docs`, a hyphen, then lower-case letters,
digits and hyphens, at most 64 characters in all. Anything else (rex's
generated names such as `Window aa9e87a1`, a hand-check window's
`hc-pr407`, a label the user typed) leaves the title alone, so a name
the user gave with `/rename` is kept.

Never blocks and never fails a prompt: outside rex (no `REX_BLOCK`),
without `rex`, when `rex` fails, times out or prints something else,
or on unreadable input, it prints nothing and exits 0.
"""

import json
import os
import re
import subprocess
import sys

KINDS = ("slice", "fix", "tools", "docs")
LABEL = re.compile(r"(?:%s)-[a-z0-9]+(?:-[a-z0-9]+)*" % "|".join(KINDS))
MAX_LEN = 64
REX_TIMEOUT = 5  # seconds; the hook's own limit for UserPromptSubmit is 30


def valid_label(label):
    """Whether label is a session name this hook may copy to the title."""
    return isinstance(label, str) and len(label) <= MAX_LEN and LABEL.fullmatch(label) is not None


def rex_label(env):
    """The label of the rex window (tab) holding this pane, or None.

    `rex window inspect` with no window uses the one holding
    REX_BLOCK; without REX_BLOCK the pane is not in rex.
    """
    if not env.get("REX_BLOCK"):
        return None
    try:
        out = subprocess.run(["rex", "window", "inspect", "--json"], env=env,
                             capture_output=True, text=True, timeout=REX_TIMEOUT)
    except (OSError, subprocess.SubprocessError):
        return None
    if out.returncode != 0:
        return None
    try:
        label = json.loads(out.stdout).get("label")
    except (ValueError, AttributeError):
        return None
    return label if isinstance(label, str) else None


def title_output(hook_input, label):
    """The hook's JSON output setting the title to label, or None to leave it."""
    if not valid_label(label):
        return None
    if hook_input.get("session_title") == label:
        return None
    event = hook_input.get("hook_event_name")
    if event not in ("SessionStart", "UserPromptSubmit"):
        return None
    return {"hookSpecificOutput": {"hookEventName": event, "sessionTitle": label}}


def main(stdin, env):
    try:
        hook_input = json.loads(stdin)
    except ValueError:
        return None
    if not isinstance(hook_input, dict):
        return None
    return title_output(hook_input, rex_label(env))


if __name__ == "__main__":
    try:
        result = main(sys.stdin.read(), dict(os.environ))
    except Exception:  # a naming hook must never stop a prompt
        result = None
    if result is not None:
        print(json.dumps(result))
    sys.exit(0)

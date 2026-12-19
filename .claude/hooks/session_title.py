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
`hc-pr407`, a label the user typed) leaves the title alone. The idle
names the handoff skill gives a tab when its session ends, `idle` or
`idle-` and one of those kinds (`idle-tools`), are in the format too.
A title already set and out of that format (a name the user gave with
`/rename`) is kept: only a missing title or one in the format
(an idle name included) is replaced.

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
IDLE = re.compile(r"idle(?:-(?:%s))?" % "|".join(KINDS))
MAX_LEN = 64
REX_TIMEOUT = 3  # seconds; settings.json gives the hook 10


def valid_label(label):
    """Whether label is a session name or an idle name, which this hook may copy to the title."""
    if not isinstance(label, str) or len(label) > MAX_LEN:
        return False
    return LABEL.fullmatch(label) is not None or IDLE.fullmatch(label) is not None


def rex_label(env):
    """The label of the rex window (tab) holding this pane, or None.

    `rex window inspect` with no window uses the one holding
    REX_BLOCK; without REX_BLOCK the pane is not in rex. rex is told
    not to start a server (`--autostart=false`) and to give up within
    REX_TIMEOUT, and runs in its own process group with no stdin, so
    nothing it leaves behind can hold the hook's pipes open.
    """
    if not env.get("REX_BLOCK"):
        return None
    try:
        out = subprocess.run(["rex", "window", "inspect", "--json", "--autostart=false",
                              "--timeout", "%ds" % REX_TIMEOUT], env=env,
                             stdin=subprocess.DEVNULL, start_new_session=True,
                             capture_output=True, text=True, timeout=REX_TIMEOUT + 1)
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
    title = hook_input.get("session_title")
    if title == label:
        return None
    if title and not valid_label(title):  # the user's own /rename name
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


def run(stdin, env, out):
    """Write the hook's output for stdin to out; never raises."""
    try:
        result = main(stdin.read(), env)
    except Exception:  # a naming hook must never stop a prompt
        result = None
    if result is not None:
        out.write(json.dumps(result) + "\n")


if __name__ == "__main__":
    run(sys.stdin, dict(os.environ), sys.stdout)
    sys.exit(0)

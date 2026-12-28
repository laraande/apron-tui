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

The title can change only when a session starts or a prompt is sent,
never while Claude works. So a prompt that starts work names the tab
itself, before Claude does: when the tab is free (an idle name, or
rex's generated `Window aa9e87a1`), the hook takes the name from the
prompt (`name_from_prompt`), renames the tab, and gives the session the
same title. In order, it takes: the `rex window rename <name>` a
handoff prompt asks for; `BRANCH=<branch>`; the row or item title after
`/slice-brief`, `/tools-session`, `/fix-session` or `/fix-brief`; the
first branch named that exists; the one pull request named, if open. A
branch gets its open PR's number; one whose newest PR is merged or
closed names nothing. The prompt is only read for these forms, and only
a name in the format below reaches rex. A tab with any other name is
never renamed, but for the dots of a slice's row id
(`slice-m3.12c3-tap` becomes `slice-m312c3-tap`).

`session_title.py worktree <branch>` (`make worktree`) names a free tab
for the branch, for work that no prompt named; the title follows on the
next prompt.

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
or on unreadable input, it prints nothing and exits 0. When git or gh
fails, the name does without what they would have said.
"""

import json
import os
import re
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
KINDS = ("slice", "fix", "tools", "docs")
LABEL = re.compile(r"(?:%s)-[a-z0-9]+(?:-[a-z0-9]+)*" % "|".join(KINDS))
IDLE = re.compile(r"idle(?:-(?:%s))?" % "|".join(KINDS))
MAX_LEN = 64
# Seconds; settings.json gives the hook 20, more than the slowest prompt
# takes (two rex calls, one gh call and the git calls, each cut off).
REX_TIMEOUT = 3
GH_TIMEOUT = 3
GIT_TIMEOUT = 1
GENERATED = re.compile(r"Window [0-9a-f]{8}")
ROW = r"[Mm](\d+)\.(\d+)([a-z]\d*)?"
BRANCH = r"(?:feat|fix|docs|refactor|test|chore|ci|build|perf|style|revert|design|m\d+)/[a-z0-9][a-z0-9.-]*"
ITEM_KINDS = {"tools-session": "tools", "fix-session": "fix", "fix-brief": "fix"}
ITEM_WORDS = 5
MAX_BRANCHES = 2  # branches of one prompt looked up


def valid_label(label):
    """Whether label is a session name or an idle name, which this hook may copy to the title."""
    if not isinstance(label, str) or len(label) > MAX_LEN:
        return False
    return LABEL.fullmatch(label) is not None or IDLE.fullmatch(label) is not None


def fix_row_id(label):
    """label with the dots of a slice's row id taken out; any other label as it is."""
    if not isinstance(label, str):
        return label
    return re.sub(r"\Aslice-%s(?=-|\Z)" % ROW, lambda r: "slice-m" + "".join(g or "" for g in r.groups()), label)


def free_tab(label):
    """Whether the tab is named for no work: an idle name, or one rex generated."""
    return isinstance(label, str) and (IDLE.fullmatch(label) or GENERATED.fullmatch(label)) is not None


def make_label(kind, text, number=None):
    """`<kind>-<text>[-pr<number>]` in the session-name format, or None when text holds nothing for it."""
    slug = "-".join(re.findall(r"[a-z0-9]+", text.lower()))
    end = "-pr%d" % number if number else ""
    label = ("%s-%s" % (kind, slug))[:MAX_LEN - len(end)].rstrip("-") + end
    return label if slug and valid_label(label) else None


def name_for_branch(branch, repo, number=None, row=""):
    """The session name of a branch's work (docs/PROCESS.md, "Session names").

    `fix` is for a branch that changes product code; one with no commits
    yet goes by its type.
    """
    kind, _, slug = branch.partition("/")
    if re.fullmatch(r"m\d+", kind):
        return make_label("slice", row + " " + slug, number)
    if kind in ("docs", "design"):
        return make_label("docs", slug, number)
    product = repo.product_code(branch)
    if product is None:
        product = kind in ("fix", "feat")
    return make_label("fix" if product else "tools", slug, number)


def name_from_prompt(text, repo):
    """The name of the work a prompt starts, or None when it names none (the module's docstring has the order)."""
    text = re.sub(r"\A\s*<pasted_content[^>]*>", "", text).strip()
    rename = re.search(r"\brex window rename\s+([\w.-]+)", text)
    if rename:
        label = fix_row_id(rename[1].rstrip(".-"))
        if len(label) <= MAX_LEN and LABEL.fullmatch(label):
            return label
    rows = re.search(r"\b%s\b" % ROW, text)
    row = "m" + "".join(g or "" for g in rows.groups()) if rows else ""

    new = re.search(r"\bBRANCH=(%s)(?![\w/])" % BRANCH, text)
    if new:
        return name_for_branch(new[1].rstrip(".-"), repo, row=row)

    skill, _, item = text.partition("\n")[0].partition(" ")
    skill = skill.lstrip("/") if skill.startswith("/") else ""
    if skill == "slice-brief":
        return make_label("slice", row) if re.search(r"\b%s\b" % ROW, item) else None
    if skill in ITEM_KINDS:
        words = re.findall(r"[a-z0-9]+", item.lower())[:ITEM_WORDS]
        if not words or (len(words) == 1 and words[0].isdigit()):  # a line of a list shown earlier
            return None
        return make_label(ITEM_KINDS[skill], " ".join(words))

    named = (b.rstrip(".-") for b in re.findall(r"(?<![\w./-])(%s)(?![\w/])" % BRANCH, text))
    for branch in list(dict.fromkeys(named))[:MAX_BRANCHES]:
        if repo.exists(branch):
            number, state = repo.pr_of(branch) or (None, "OPEN")
            return name_for_branch(branch, repo, number, row) if state == "OPEN" else None

    numbers = set(re.findall(r"(?:/apron-tui/pull/|(?<![\w/])#)(\d{1,6})\b", text))
    if len(numbers) == 1:
        number = int(numbers.pop())
        branch, state = repo.branch_of(number) or (None, None)
        if state == "OPEN" and re.fullmatch(BRANCH, branch):
            return name_for_branch(branch, repo, number, row)
    return None


class Repo:
    """What the names need of git and GitHub; each answer is None (or False) when the command fails."""

    def __init__(self, path, env):
        self.path = path
        self.env = {k: v for k, v in env.items() if not k.startswith("GIT_") and k != "GH_TOKEN"}  # gh: the keyring's sign-in

    def _run(self, timeout, *argv):
        try:
            r = subprocess.run(argv, cwd=self.path, env=self.env, stdin=subprocess.DEVNULL, start_new_session=True,
                               capture_output=True, text=True, timeout=timeout)
        except (OSError, ValueError, subprocess.SubprocessError):
            return None
        return r.stdout if r.returncode == 0 else None

    def _json(self, *argv):
        try:
            return json.loads(self._run(GH_TIMEOUT, *argv) or "null")
        except ValueError:
            return None

    def _ref(self, branch):
        """The branch's ref here, else on origin as last fetched, or None."""
        for ref in ("refs/heads/" + branch, "refs/remotes/origin/" + branch):
            if self._run(GIT_TIMEOUT, "git", "show-ref", "--verify", "--quiet", ref) is not None:
                return ref
        return None

    def exists(self, branch):
        return self._ref(branch) is not None

    def product_code(self, branch):
        """Whether the branch changes `internal/` or `cmd/`; None when it changes nothing yet."""
        ref = self._ref(branch)
        out = ref and self._run(GIT_TIMEOUT, "git", "diff", "--name-only", "-z", "refs/remotes/origin/main..." + ref)
        if not out:
            return None
        return any(p.startswith(("internal/", "cmd/")) for p in out.split("\0"))

    def pr_of(self, branch):
        """(number, state) of the newest pull request from the branch, or None."""
        prs = self._json("gh", "pr", "list", "--state=all", "--head=" + branch, "--json=number,state,isCrossRepository")
        ours = [p for p in prs if isinstance(p, dict) and p.get("isCrossRepository") is False
                and isinstance(p.get("number"), int)] if isinstance(prs, list) else []
        newest = max(ours, key=lambda p: p["number"], default=None)
        return (newest["number"], newest.get("state")) if newest else None

    def branch_of(self, number):
        """(branch, state) of a pull request from this repository, or None."""
        pr = self._json("gh", "pr", "view", str(number), "--json=headRefName,state,isCrossRepository")
        if not isinstance(pr, dict) or pr.get("isCrossRepository") is not False or not isinstance(pr.get("headRefName"), str):
            return None
        return pr["headRefName"], pr.get("state")


def rename_tab(label, env):
    """Rename the rex window holding this pane; whether it worked. Only for a valid_label."""
    try:
        r = subprocess.run(["rex", "window", "rename", label, "--autostart=false", "--timeout", "%ds" % REX_TIMEOUT],
                           env=env, stdin=subprocess.DEVNULL, start_new_session=True, capture_output=True,
                           timeout=REX_TIMEOUT + 1)
    except (OSError, subprocess.SubprocessError):
        return False
    return r.returncode == 0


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
    label = rex_label(env)
    text = hook_input.get("prompt")
    if hook_input.get("hook_event_name") == "UserPromptSubmit" and isinstance(text, str):
        want = name_from_prompt(text, Repo(ROOT, env)) if free_tab(label) else fix_row_id(label)
        if want != label and valid_label(want) and rename_tab(want, env):
            label = want
    return title_output(hook_input, label)


def name_worktree(branch, env):
    """Name a free tab for the branch `make worktree` just made."""
    if re.fullmatch(BRANCH, branch) and free_tab(rex_label(env)):
        label = name_for_branch(branch, Repo(ROOT, env))
        if label:
            rename_tab(label, env)


def run(stdin, env, out):
    """Write the hook's output for stdin to out; never raises."""
    try:
        result = main(stdin.read(), env)
    except Exception:  # a naming hook must never stop a prompt
        result = None
    if result is not None:
        out.write(json.dumps(result) + "\n")


if __name__ == "__main__":
    if sys.argv[1:2] == ["worktree"]:
        try:
            name_worktree(sys.argv[2], dict(os.environ))
        except Exception:  # a name must never fail make worktree
            pass
        sys.exit(0)
    run(sys.stdin, dict(os.environ), sys.stdout)
    sys.exit(0)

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
same title. It reads only these forms:

- a `rex window rename <name>` the prompt asks for;
- the row or item after `/slice-brief`, `/tools-session`,
  `/fix-session` or `/fix-brief` (an existing branch there names itself);
- the one branch it names: `BRANCH=<branch>`, or one that exists. After
  `/pr-ready`, the first line is read before the rest;
- with no branch named, the one pull request it starts with, or, after
  `/pr-ready`, names.

A branch gets its open PR's number. A slice's row id comes from the PR's
title, or is the only one in the prompt; without it there is no name.
A wrong name is worse than none, since other sessions read it, so these
name nothing: two candidates, a question (it ends with `?`), any other
slash command, a branch whose newest PR is merged or closed or could not
be read, and text that is not the user's (an agent's report, another
session's message, a summary). Only a name in the format below reaches
rex. A tab with any other name is never renamed, but for a slice's row
id (`slice-M3.12c3-tap` becomes `slice-m312c3-tap`).

`session_title.py worktree <branch>` (`make worktree`) names a free tab
for the branch, for work that no prompt named (not for a slice, whose
row id it doesn't know); the title follows on the next prompt.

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
or on unreadable input, it prints nothing and exits 0. When gh fails,
a branch or pull request names nothing.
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
NOT_THE_USERS = ("<", "[", "Another Claude session", "This session is being continued")  # how text Claude Code sends starts


def valid_label(label):
    """Whether label is a session name or an idle name, which this hook may copy to the title."""
    if not isinstance(label, str) or len(label) > MAX_LEN:
        return False
    return LABEL.fullmatch(label) is not None or IDLE.fullmatch(label) is not None


def row_id(match):
    """The id of a ROW match as names write it: `M3.12c3` is `m312c3`."""
    return "m" + "".join(g or "" for g in match.groups())


def only_row(text):
    """The slice row text names, as names write it; "" when it names none, or several."""
    rows = {row_id(r) for r in re.finditer(r"\b%s\b" % ROW, text)}
    return rows.pop() if len(rows) == 1 else ""


def fix_row_id(label):
    """label with a slice's row id in lower case without dots; any other label as it is."""
    if not isinstance(label, str):
        return label
    return re.sub(r"\Aslice-%s(?=-|\Z)" % ROW.replace(r"\.", r"\.?"), lambda r: "slice-" + row_id(r), label)


def free_tab(label):
    """Whether the tab is named for no work: an idle name, or one rex generated."""
    return isinstance(label, str) and (IDLE.fullmatch(label) or GENERATED.fullmatch(label)) is not None


def make_label(kind, text, number=None):
    """`<kind>-<text>[-pr<number>]` in the session-name format, or None when text holds nothing for it."""
    slug = "-".join(re.findall(r"[a-z0-9]+", text.lower()))
    end = "-pr%d" % number if number else ""
    label = ("%s-%s" % (kind, slug))[:MAX_LEN - len(end)].rstrip("-") + end
    return label if slug and valid_label(label) else None


def name_for_branch(branch, repo, number=None, row="", tooling=False):
    """The session name of a branch's work (docs/PROCESS.md, "Session names"), or None for a slice with no row.

    `fix` is for a branch that changes product code; one with no commits
    yet goes by its type, but `fix/` is tooling in a tooling session's tab.
    """
    kind, _, slug = branch.partition("/")
    if re.fullmatch(r"m\d+", kind):
        return make_label("slice", row + " " + slug, number) if row else None
    if kind in ("docs", "design"):
        return make_label("docs", slug, number)
    product = repo.product_code(branch)
    if product is None:
        product = kind in ("fix", "feat") and not tooling
    return make_label("fix" if product else "tools", slug, number)


def name_with_pr(branch, pr, repo, text, tooling):
    """The name of a branch that exists; pr is what repo.pr_of gave for it."""
    if pr is None or pr[1] not in ("OPEN", "NONE"):
        return None
    number, _, title = pr
    return name_for_branch(branch, repo, number, only_row(title) or only_row(text), tooling)


def branches_in(text, repo):
    """(new, known, named): the branches after `BRANCH=`, the others that exist, and whether any other is named.

    A token counts only whole, so no part of a path or of a longer name
    does; one with a file's extension is a path.
    """
    new, known, named = set(), set(), False
    for start, token in re.findall(r"(\bBRANCH=)?([^\s`'\"“”‘’()\[\],;:!?]+)", text):
        token = token.rstrip(".")
        if not re.fullmatch(BRANCH, token) or (not start and re.search(r"\.[a-z]+\Z", token)):
            continue
        if start:
            new.add(token)
        elif repo.exists(token):
            known.add(token)
        else:
            named = True
    return new, known - new, named


def name_from_work(text, whole, repo, tooling, pr_anywhere=False):
    """The name of the one branch, or else the one pull request (at text's start, or anywhere), text is about."""
    new, known, named = branches_in(text, repo)
    if len(new) + len(known) > 1:
        return None
    if new:
        return name_for_branch(new.pop(), repo, row=only_row(whole), tooling=tooling)
    if known:
        branch = known.pop()
        return name_with_pr(branch, repo.pr_of(branch), repo, whole, tooling)
    first = re.match(r"(?:PR\s+)?(?:https://github\.com/[\w-]+/apron-tui/pull/|#)\d", text)
    numbers = set(re.findall(r"(?:/apron-tui/pull/|(?<![\w/])#)(\d{1,6})\b", text))
    if named or not (first or pr_anywhere) or len(numbers) != 1:
        return None
    branch, pr = repo.branch_of(int(numbers.pop())) or (None, None)
    if branch is None or not re.fullmatch(BRANCH, branch):
        return None
    return name_with_pr(branch, pr, repo, whole, tooling)


def name_from_item(kind, item, repo, tooling):
    """The name of the item a session command starts: its first words, or the branch it names."""
    _, known, _ = branches_in(item, repo)
    if known:
        return name_from_work(item, item, repo, tooling)
    words = re.findall(r"[a-z0-9]+", item.lower())[:ITEM_WORDS]
    if "/" in item.split(" ")[0] or all(w.isdigit() for w in words):  # a path; lines of a list shown earlier
        return None
    return make_label(kind, " ".join(words))


def name_from_prompt(text, repo, tooling=False):
    """The name of the work a prompt starts, or None when it names none (the module's docstring has the forms)."""
    text = re.sub(r"\A\s*<pasted_content[^>]*>", "", text)
    text = re.sub(r"</pasted_content[^>]*>\s*\Z", "", text).strip()
    if text.startswith(NOT_THE_USERS):
        return None
    command = re.match(r"/([\w:-]+)(?:[ \t]+(.*))?", text)
    if not command and text.endswith("?"):
        return None
    renames = {fix_row_id(r.rstrip(".")) for r in re.findall(r"\brex window rename\s+[`'\"]?([^\s`'\",;:)]+)", text)}
    renames = [r for r in renames if len(r) <= MAX_LEN and LABEL.fullmatch(r)]
    if renames:
        return renames[0] if len(renames) == 1 else None
    if not command:
        return name_from_work(text, text, repo, tooling)

    skill, item = command[1], (command[2] or "").strip()
    if skill == "slice-brief":
        row = only_row(item)
        slugs = [b.partition("/")[2] for b in branches_in(text, repo)[0] if re.match(r"m\d", b)]
        return make_label("slice", row + " " + (slugs[0] if len(slugs) == 1 else "")) if row else None
    if skill in ITEM_KINDS:
        return name_from_item(ITEM_KINDS[skill], item, repo, tooling)
    if skill == "pr-ready":
        rest = text[len("/pr-ready"):].strip()
        if any(branches_in(item, repo)) or re.search(r"#\d|/pull/\d", item):
            rest = item
        return name_from_work(rest, text, repo, tooling, pr_anywhere=True)
    return None


class Repo:
    """What the names need of git and GitHub; each answer is None (or False) when the command fails."""

    def __init__(self, path, env):
        self.path = path
        self.refs = None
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
        if self.refs is None:
            out = self._run(GIT_TIMEOUT, "git", "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes/origin")
            self.refs = set((out or "").split("\n"))
        return next((r for r in ("refs/heads/" + branch, "refs/remotes/origin/" + branch) if r in self.refs), None)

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
        """(number, state, title) of the newest pull request from the branch, state NONE when it has none; None when gh fails."""
        prs = self._json("gh", "pr", "list", "--state=all", "--head=" + branch, "--json=number,state,title,isCrossRepository")
        if not isinstance(prs, list) or not all(isinstance(p, dict) and isinstance(p.get("number"), int) for p in prs):
            return None
        newest = max((p for p in prs if p.get("isCrossRepository") is False), key=lambda p: p["number"], default=None)
        return (newest["number"], newest.get("state"), str(newest.get("title"))) if newest else (None, "NONE", "")

    def branch_of(self, number):
        """(branch, what pr_of gives) of a pull request from this repository, or None."""
        pr = self._json("gh", "pr", "view", str(number), "--json=headRefName,state,title,isCrossRepository")
        if not isinstance(pr, dict) or pr.get("isCrossRepository") is not False or not isinstance(pr.get("headRefName"), str):
            return None
        return pr["headRefName"], (number, pr.get("state"), str(pr.get("title")))


def rename_tab(window, label, env):
    """Rename the rex window with this id; whether it worked. Only for a valid_label."""
    try:
        r = subprocess.run(["rex", "window", "rename", window, label, "--autostart=false", "--timeout", "%ds" % REX_TIMEOUT],
                           env=env, stdin=subprocess.DEVNULL, start_new_session=True, capture_output=True,
                           timeout=REX_TIMEOUT + 1)
    except (OSError, subprocess.SubprocessError):
        return False
    return r.returncode == 0


def rex_window(env):
    """(id, label) of the rex window (tab) holding this pane, or (None, None).

    `rex window inspect` with no window uses the one holding
    REX_BLOCK, but the active one when that pane is gone, so the answer
    counts only if it lists the pane. Without REX_BLOCK the pane is not
    in rex. rex is told
    not to start a server (`--autostart=false`) and to give up within
    REX_TIMEOUT, and runs in its own process group with no stdin, so
    nothing it leaves behind can hold the hook's pipes open.
    """
    if not env.get("REX_BLOCK"):
        return None, None
    try:
        out = subprocess.run(["rex", "window", "inspect", "--json", "--autostart=false",
                              "--timeout", "%ds" % REX_TIMEOUT], env=env,
                             stdin=subprocess.DEVNULL, start_new_session=True,
                             capture_output=True, text=True, timeout=REX_TIMEOUT + 1)
    except (OSError, subprocess.SubprocessError):
        return None, None
    if out.returncode != 0:
        return None, None
    try:
        window = json.loads(out.stdout)
        panes = [b["block_id"] for layer in window["layers"] for b in layer["blocks"]]
        found = window["window_id"], window["label"]
    except (ValueError, KeyError, TypeError):
        return None, None
    if env["REX_BLOCK"] not in panes or not all(isinstance(f, str) for f in found):
        return None, None
    return found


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
    window, label = rex_window(env)
    text = hook_input.get("prompt")
    if hook_input.get("hook_event_name") == "UserPromptSubmit" and isinstance(text, str):
        want = name_from_prompt(text, Repo(ROOT, env), label == "idle-tools") if free_tab(label) else fix_row_id(label)
        if want != label and valid_label(want) and rename_tab(window, want, env):
            label = want
    return title_output(hook_input, label)


def name_worktree(branch, env):
    """Name a free tab for the branch `make worktree` just made."""
    window, label = rex_window(env)
    if re.fullmatch(BRANCH, branch) and free_tab(label):
        want = name_for_branch(branch, Repo(ROOT, env), tooling=label == "idle-tools")
        if want:
            rename_tab(window, want, env)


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

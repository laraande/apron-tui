"""PreToolUse hook (Bash): the gate on opening a PR or marking it ready.

Refuses, with exit 2, these gh commands unless .claude/hooks/mark-ready.sh
has recorded the commit they act on, with no uncommitted changes to
tracked files:
  - gh pr create / gh pr new, unless -d or --draft (a mockup draft);
  - gh pr ready, unless --undo; with a PR number, URL or branch, the
    PR's head commit is the one checked;
  - gh api calls that mark a PR ready: one that writes (by api_method)
    with ready_for_review in its words, and any gh api call in a command
    whose text holds markPullRequestReadyForReview anywhere (its words,
    a heredoc body, a variable), whatever the method.
The command is split into its simple commands, and `cd <dir>` before a
gh command moves the checkout the gate looks at. Only gh as a command
word counts, so text that mentions gh (echo, grep, a commit message,
a heredoc body) passes. A command it cannot parse that mentions those gh
commands is refused, and so is one with a heredoc whose end word is not
plain (strip_heredocs), since its body can't be found exactly. gh pr create also needs the commit pushed, since
the PR is made from the pushed branch.

It guards against skipped steps, not an attacker: gh inside `bash -c`,
`$(...)` or a subshell's own `cd`, a flag value that looks like a
flag (`--body --draft`), a request body or field read from a file
(`--input <file>`, `-F query=@file`), and a mutation name built at run
time or escaped (`\\u0052` in JSON), are not seen.

Run with python3 -I (see pr-gate.sh), so nothing in the working
directory can shadow the standard library.
"""

import json
import os
import re
import shlex
import subprocess
import sys

SEPARATORS = {"&&", "||", ";", "|", "&", "\n", "(", ")"}
MENTION = re.compile(
    r"\bgh\b[^\n]*\b(pr\s+(create|new|ready)|api)\b|markpullrequestreadyforreview|ready_for_review",
    re.IGNORECASE,
)


def block(msg):
    print("pr-gate: " + msg, file=sys.stderr)
    sys.exit(2)


def git(d, *args):
    r = subprocess.run(
        ["git", "-C", d, *args], capture_output=True, text=True, timeout=20
    )
    if r.returncode != 0:
        raise RuntimeError(r.stderr.strip() or "git %s failed" % args[0])
    return r.stdout.strip()


# A heredoc opener whose end word the gates read exactly: letters, digits
# and _, not starting with a digit, unquoted or quoted whole ('EOF',
# "EOF"), up to a blank, an operator or the line's end.
PLAIN_OPENER = re.compile(r"<<(-?)[ \t]*(['\"]?)([A-Za-z_][A-Za-z0-9_]*)\2(?=[ \t|&;()<>]|$)")
READY_MUTATION = "markpullrequestreadyforreview"
# Same as push-gate.py's GH_FIELD, api_fields and api_method: keep them in step.
GH_FIELD = ("-f", "-F", "--field", "--raw-field")


def strip_heredocs(cmd):
    """cmd (its backslash line breaks already joined) with heredoc bodies
    dropped, keeping each opening line, its opener as `<< WORD`
    (`cat <<EOF | gh ...`). A heredoc starts at << outside quotes, not at
    <<<; its body starts on the next line, after the bodies of the
    heredocs opened before it on the same line, and ends at the first
    line equal to its word (after leading tabs, for <<-), or at the end of
    cmd. A comment (a # that starts a word outside quotes, to the line's
    end) opens no heredoc and no quote. Raises ValueError, for the gate's "could not parse" rule, at an
    opener whose word isn't plain (PLAIN_OPENER): quoted in part
    (<<A"B", <<\\EOF), with $ or a backquote, starting with a digit, or
    none; bash reads more of those than this does, so their body can't be
    found exactly. A << in arithmetic ($((1<<2))) or a parameter expansion
    is refused alike."""
    lines, out, n, sq, dq = cmd.split("\n"), [], 0, False, False
    while n < len(lines):
        line, kept, ends, i = lines[n], [], [], 0
        while i < len(line):
            ch = line[i]
            if ch == "\\" and not sq:
                kept.append(line[i:i + 2])
                i += 2
                continue
            if ch == "'" and not dq:
                sq = not sq
            elif ch == '"' and not sq:
                dq = not dq
            elif not sq and not dq and ch == "#" and (i == 0 or line[i - 1] in " \t;&|()<>"):
                kept.append(line[i:])  # a comment: its quotes and << are text
                break
            elif not sq and not dq and line.startswith("<<", i):
                if line.startswith("<<<", i):
                    kept.append("<<<")
                    i += 3
                    continue
                m = PLAIN_OPENER.match(line, i)
                if not m:
                    raise ValueError("a heredoc word that isn't plain (letters, digits and _, quoted whole or not at all)")
                ends.append((m.group(3), m.group(1) == "-"))
                kept.append("<< " + m.group(3))
                i = m.end()
                continue
            kept.append(ch)
            i += 1
        out.append("".join(kept))
        n += 1
        for word, dash in ends:
            while n < len(lines):
                body = lines[n]
                n += 1
                if (body.lstrip("\t") if dash else body) == word:
                    break
    return "\n".join(out)


def normalize(cmd):
    """Joins backslash line breaks and drops heredoc bodies (strip_heredocs,
    which raises ValueError for a heredoc word it can't read)."""
    return strip_heredocs(cmd.replace("\\\n", " "))


def api_fields(args):
    """The name=value fields of a gh api call (-f, -F and their long forms)."""
    out, take = [], False
    for a in args:
        if take:
            out.append(a)
            take = False
        elif a in GH_FIELD:
            take = True
        elif a[:2] in ("-f", "-F") and not a.startswith("--"):
            out.append(a[2:])
        elif a.startswith(("--field=", "--raw-field=")):
            out.append(a.split("=", 1)[1])
    return out


def api_method(args):
    """The HTTP method of a gh api call: -X, or POST when it sends fields."""
    for i, a in enumerate(args):
        if a in ("-X", "--method") and i + 1 < len(args):
            return args[i + 1].upper()
        if a.startswith("--method="):
            return a.split("=", 1)[1].upper()
        if a.startswith("-X") and len(a) > 2:
            return a[2:].upper()
    if api_fields(args) or "--input" in args or any(a.startswith("--input=") for a in args):
        return "POST"
    return "GET"


def commands(cmd):
    """Splits cmd into simple commands (lists of words). A word starting
    with # starts a comment, to the end of its line, as in sh."""
    out = []
    for line in cmd.split("\n"):
        lex = shlex.shlex(line, posix=True, punctuation_chars=";&|()")
        lex.whitespace_split = True
        lex.commenters = ""
        cur = []
        for tok in lex:
            if tok.startswith("#"):
                break
            if tok in SEPARATORS or set(tok) <= set(";&|()"):
                if cur:
                    out.append(cur)
                cur = []
            else:
                cur.append(tok)
        if cur:
            out.append(cur)
    return out


def strip_env(words):
    """Drops variable assignments and wrappers (env, time, timeout, ...)."""
    i = 0
    while i < len(words):
        w = words[i]
        if re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", w) or w in ("!", "command", "exec", "nohup", "time"):
            i += 1
        elif w in ("env", "nice", "timeout"):
            i += 1
            while i < len(words) and words[i].startswith("-"):
                i += 2 if words[i] in ("-u", "-n", "-s", "-k") else 1
            if w == "timeout" and i < len(words):
                i += 1  # the duration
        else:
            break
    return words[i:]


def check(d, sha=None, what="HEAD", pushed=False):
    """Blocks unless the marker in checkout d names sha (default: HEAD)."""
    try:
        top = git(d, "rev-parse", "--show-toplevel")
        head = git(top, "rev-parse", "HEAD")
        marker = git(top, "rev-parse", "--git-path", "claude-pr-ready")
        if not os.path.isabs(marker):
            marker = os.path.join(top, marker)
        dirty = git(top, "status", "--porcelain", "--untracked-files=no")
    except Exception as e:  # not a checkout, or git failed
        block("cannot check %s: %s" % (d, e))
    sha = sha or head
    try:
        with open(marker) as f:
            marked = f.read().strip()
    except OSError:
        marked = ""
    if marked != sha or sha != head:
        block(
            "%s %s has not passed .claude/hooks/mark-ready.sh in %s (marked: %s, HEAD: %s). "
            "Finish the pr-ready skill (hand check, make check, conformance, reviews, "
            "fixups folded in), then run the mark script in that worktree."
            % (what, sha[:12], top, marked[:12] or "none", head[:12])
        )
    if dirty:
        block("%s has uncommitted changes; commit them and run .claude/hooks/mark-ready.sh again." % top)
    if pushed:
        try:
            up = git(top, "rev-parse", "@{upstream}")
        except Exception:
            up = ""
        if up != head:
            block("push %s first (git push -u origin <branch>): the PR is made from the pushed branch." % head[:12])


def has_flag(args, *names):
    for a in args:
        if a in names:
            return True
        for n in names:
            if n.startswith("--") and a.startswith(n + "="):
                return a.split("=", 1)[1].lower() in ("true", "t", "1")
    return False


def positional(args):
    """Arguments that are not flags or the value of -R/--repo."""
    out, skip = [], False
    for a in args:
        if skip:
            skip = False
        elif a in ("-R", "--repo"):
            skip = True
        elif not a.startswith("-"):
            out.append(a)
    return out


def flag_value(args, *names):
    for i, a in enumerate(args):
        if a in names and i + 1 < len(args):
            return args[i + 1]
        for n in names:
            if n.startswith("--") and a.startswith(n + "="):
                return a.split("=", 1)[1]
    return None


def gate_gh(d, args, mutation_in_command=False):
    if not args:
        return
    if args[0] == "pr" and len(args) > 1 and args[1] in ("create", "new"):
        rest = args[2:]
        if has_flag(rest, "-d", "--draft"):
            return
        head = flag_value(rest, "-H", "--head")
        if head is not None:
            try:
                branch = git(d, "branch", "--show-current")
            except Exception as e:
                block("cannot check %s: %s" % (d, e))
            if head.split(":")[-1] != branch:
                block("gh pr create --head %s is not this checkout's branch (%s); run it from that branch's worktree." % (head, branch))
        check(d, pushed=True)
    elif args[0] == "pr" and len(args) > 1 and args[1] == "ready":
        rest = args[2:]
        if has_flag(rest, "--undo"):
            return
        target = positional(rest)[:1]
        repo = flag_value(rest, "-R", "--repo")
        view = ["gh", "pr", "view", *target, "--json", "headRefOid", "-q", ".headRefOid"]
        if repo:
            view += ["-R", repo]
        try:
            r = subprocess.run(view, cwd=d, capture_output=True, text=True, timeout=30)
        except Exception as e:
            block("cannot find the PR's head commit: %s" % e)
        if r.returncode != 0 or not r.stdout.strip():
            block("cannot find the head commit of PR %s: %s" % (target[0] if target else "for this branch", r.stderr.strip()))
        check(d, r.stdout.strip(), "PR %s's head" % (target[0] if target else "for this branch"))
    elif args[0] == "api":
        joined = " ".join(args).lower()
        # The mutation may reach this call other than in its words: a
        # heredoc to its --input (directly or through a pipe), or a
        # variable. Any mention in the command's text counts.
        if (
            READY_MUTATION in joined
            or mutation_in_command
            or ("ready_for_review" in joined and api_method(args) != "GET")
        ):
            block("marking a PR ready through gh api is not allowed; use gh pr ready from the branch's worktree.")


def main():
    raw = sys.stdin.read()
    try:
        data = json.loads(raw)
        cmd = data.get("tool_input", {}).get("command", "") or ""
        d = data.get("cwd") or os.getcwd()
    except Exception:
        if MENTION.search(raw):
            block("could not read the hook input; refusing a command that may open or ready a PR.")
        return
    # sh joins a backslash-newline with nothing between, even inside a word.
    mutation_in_command = READY_MUTATION in cmd.replace("\\\n", "").lower()
    try:
        cmd = normalize(cmd)
    except ValueError as e:
        if MENTION.search(cmd):
            block("could not parse the command (%s); refusing a command that may open or ready a PR." % e)
        return
    if not MENTION.search(cmd):
        return
    try:
        cmds = commands(cmd)
    except ValueError:
        block("could not parse the command; refusing a command that may open or ready a PR.")
    for words in cmds:
        words = strip_env(words)
        if not words:
            continue
        if words[0] == "cd":
            target = os.path.expanduser(words[1]) if len(words) > 1 else os.path.expanduser("~")
            d = os.path.normpath(os.path.join(d, target))
        elif os.path.basename(words[0]) == "gh":
            gate_gh(d, words[1:], mutation_in_command)


if __name__ == "__main__":
    try:
        main()
    except SystemExit:
        raise
    except Exception as e:
        block("internal error (%s); refusing a command that may open or ready a PR." % e)

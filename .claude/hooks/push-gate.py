"""PreToolUse hook (every tool): the gate on what reaches GitHub.

Refuses, with exit 2, in every session:
  - git push to main: a refspec whose destination is main (main,
    heads/main, refs/heads/main) or holds a *, a push with no refspec
    from the main branch, and --all, --mirror and --branches;
  - deleting a remote branch: --delete, -d, --prune, a :branch refspec,
    and gh api DELETE on a branch ref;
  - gh pr merge (with or without --auto), and gh api writes that merge a
    PR or branch, turn on auto-merge, change refs/heads/main, or commit to
    main through the contents API; GraphQL mutations that merge, queue a
    merge, or update or delete a ref (reads, GETs and queries, pass);
  - gh repo edit --enable-auto-merge;
  - MCP tools whose name holds "merge", delete_branch or delete_ref, and
    MCP branch writes (push, create_or_update_file, ...) to main;
  - a session link (a Claude-Session trailer or a claude.ai session
    link) or a Co-Authored-By line naming Claude (commit_trailers.py,
    which says what counts), which the user's instructions forbid in
    a commit: a git commit whose message would carry one (its -m,
    --message and --trailer values, its -F file, and, for a message
    from a heredoc or $(...), the command's whole text, so a command
    that only names a link beside a git commit is refused too); a git
    push whose new commits carry one (those reachable from its sources,
    the branch with no refspec, that no remote-tracking ref holds, so a
    link already pushed stops no later push of the same commit, while a
    rebased copy of it is new and must be reworded); and a gh pr create
    or gh pr new, draft or not, whose branch (HEAD, or --head) has one
    in a commit since its merge base with origin/main. Both read the
    remote-tracking refs as last fetched (`git fetch origin` refreshes
    them). A source or head git can't resolve locally, or one written
    as a $variable or $(...), is not checked: git refuses such a push,
    and a head that exists only on origin was pushed from elsewhere.
    Tags (--tags) and the PR's title and body are not read.
A force-push of a branch other than main passes: folding review fixes
into a draft mockup PR's pushed commits needs one. No push is checked for
what its branch changes, only for its commit messages (docs/PROCESS.md,
"Hooks").
The user merges PRs (CLAUDE.md); nothing here has an override.

Commands are split into simple commands (quotes, comments, redirections
and shell keywords understood; pr-gate.py's helpers are loaded from that
file), with `cd <dir>` and `git -C <dir>` tracked to find the branch, and
the scripts of `sh -c` and `eval` and the commands inside $(...), `...`
and <(...) checked too. It guards against mistakes,
not an attacker: git or gh in an alias or a script, a cd to an unexpanded
$VAR, a brace expansion, or a GraphQL query read from a file are not
seen. A push refspec holding a $VAR or $(...) is not expanded: its
destination is refused on main, and the message names the way past. GitHub's ruleset on main is the
boundary (docs/PROCESS.md, "Hooks").

When it cannot judge a call (input it cannot read or parse, an internal
error, or push-gate.sh finding no python3 or this file failing), it
refuses the call only if it is a Bash command that mentions push or
merge as a word, or an MCP tool that may merge, push or delete a branch;
a Bash command it can't split (a quote left open, a quote after $$, a
$' after a $( in "..." or in backquotes, a $'...' that decodes to a NUL
or past Unicode's last code point) is refused if it names git or
gh, also with quotes, backslashes or $'...' escapes in the word (gi''t,
$'\\x67it': the shell's reading, pr_gate.mentions);
a heredoc whose body it can't find exactly, or a << it takes for one
(`$((1<<4))`, pr_gate.strip_heredocs), also refuses one that names git
or gh. Every other call passes, so a
broken gate does not stop all work.

Run with python3 -I (see push-gate.sh), so nothing in the working
directory can shadow the standard library.
"""

import importlib.util
import json
import os
import re
import shlex
import subprocess
import sys

_here = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location("pr_gate", os.path.join(_here, "pr-gate.py"))
pr_gate = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(pr_gate)
_spec = importlib.util.spec_from_file_location("commit_trailers", os.path.join(_here, "commit_trailers.py"))
commit_trailers = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(commit_trailers)

MENTION = re.compile(r"\b(git|gh)\b", re.IGNORECASE)
PUSH_OR_MERGE = re.compile(r"\b(push|merge)\b", re.IGNORECASE)
# Protected paths (docs/PROCESS.md, "Protected paths"): no slice or fix
# branch may change them. CLAUDE.md and CLAUDE.local.md count anywhere; the protocol
# submodule pointer shows as the path "protocol". make reads GNUmakefile
# before Makefile, and Go builds vendor/ and a go.work's modules without
# go.sum's check. docs/chain/ holds the proposals ledger, whose rows only
# the user declines; docs/review/ the review standards and the nit
# patterns, and CONTRIBUTING.md and MAINTAINING.md how they change: no
# builder may edit what it is reviewed against, nor docs/PROCESS.md, the
# rules it is built under. protect-paths.py refuses a builder agent's
# change to one.
PROTECTED_FILES = {".mcp.json", "Makefile", "GNUmakefile", "handcheck/handcheck.conf",
                   "CONTRIBUTING.md", "MAINTAINING.md", "docs/PROCESS.md",
                   "go.mod", "go.sum", "go.work", "go.work.sum", "protocol"}
PROTECTED_DIRS = (".claude/", "tools/", ".github/", "vendor/", "docs/chain/", "docs/review/")
# git options that take a value as the next word, before the subcommand
GIT_GLOBAL_VALUE = {"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env"}
# git push options that take a value as the next word
PUSH_VALUE = {"-o", "--push-option", "--repo", "--receive-pack", "--exec"}
# REST calls that merge or turn on auto-merge, when not a GET
GH_API_MERGE = re.compile(r"/pulls/[^/\s]+/merge\b|/merges\b", re.IGNORECASE)
# GraphQL mutations that merge, queue a merge, or move or delete a ref
GH_GRAPHQL_WRITE = re.compile(
    r"mergepullrequest|enablepullrequestautomerge|mergebranch|enqueuepullrequest|deleteref|updateref",
    re.IGNORECASE,
)
GH_FIELD = ("-f", "-F", "--field", "--raw-field")
# gh api options that take a value as the next word
GH_API_VALUE = {"-X", "--method", "-H", "--header", "-q", "--jq", "-t", "--template",
                "--input", "--hostname", "--cache", "-p", "--preview", *GH_FIELD}
# MCP tools that write to a branch, refused when the branch is main
MCP_BRANCH_WRITE = ("push", "create_or_update_file", "delete_file", "update_ref", "create_commit")
MAIN_REFS = ("main", "heads/main", "refs/heads/main")

# Words before a command that the gate skips: shell keywords and wrappers.
KEYWORDS = {"if", "then", "else", "elif", "do", "while", "until", "{", "}", "!", "time"}
# Wrappers whose options take a value as the next word.
WRAPPER_VALUE = {
    "sudo": {"-u", "-g", "-h", "-p", "-C", "-D", "-r", "-t", "-U", "-T"},
    "xargs": {"-n", "-I", "-L", "-P", "-d", "-E", "-s", "-a"},
}
SHELLS = {"sh", "bash", "zsh", "dash"}
REDIRECT = re.compile(r"[0-9]*(?:&>>|&>|>>|>&|<&|>\||<>|<<<|<<|>|<)")


def subst_end(cmd, i):
    """The index just past the ')' that closes the $( or <( opened before
    i, counting nested parentheses and skipping quotes."""
    depth, quote, n = 1, None, len(cmd)
    while i < n:
        c = cmd[i]
        if c == "\\" and quote != "'":
            i += 2
            continue
        if quote:
            if c == quote:
                quote = None
        elif c in "'\"":
            quote = c
        elif c == "(":
            depth += 1
        elif c == ")":
            depth -= 1
            if depth == 0:
                return i + 1
        i += 1
    raise ValueError("unclosed substitution")


def substitution(cmd, i, quote=None):
    """If a $(...), `...`, <(...) or >(...) starts at i: (its end, its
    inner command); else None. In double quotes only $( and ` count."""
    if cmd.startswith("$(", i) or quote is None and cmd.startswith(("<(", ">("), i):
        end = subst_end(cmd, i + 2)
        return end, cmd[i + 2:end - 1]
    if cmd[i] == "`":
        j = i + 1
        while j < len(cmd) and cmd[j] != "`":
            j += 2 if cmd[j] == "\\" else 1
        if j >= len(cmd):
            raise ValueError("unclosed backquote")
        # in backquotes, \` and \\ stand for ` and \ (sh's rule)
        return j + 1, re.sub(r"\\([`\\$])", r"\1", cmd[i + 1:j])
    return None


def clean(cmd, inner):
    """Turns newlines outside quotes into ';' and drops comments and
    redirections (operator and target), so a multi-line quoted string is
    one word and `2>&1` is not read as a refspec. Each $(...), `...`,
    <(...) and >(...) becomes the word _SUBST_ and its command is added to
    inner, to be checked on its own. A # starts a comment only at a word's
    start, not after an escaped character. Raises ValueError for words
    after a # glued to an unescaped ) (pr_gate.words_after_glued_hash)."""
    out, i, n, quote, escaped = [], 0, len(cmd), None, -1
    while i < n:
        c = cmd[i]
        if quote != "'":
            sub = substitution(cmd, i, quote)
            if sub:
                i, text = sub
                inner.append(text)
                out.append("_SUBST_")
                continue
        if quote == "'":
            out.append(c)
            if c == "'":
                quote = None
            i += 1
            continue
        if c == "\\" and i + 1 < n:
            out.append(cmd[i:i + 2])
            escaped = i + 1
            i += 2
            continue
        if quote == '"':
            out.append(c)
            if c == '"':
                quote = None
            i += 1
            continue
        if c in "'\"":
            quote = c
            out.append(c)
            i += 1
            continue
        # an escaped blank or operator ends no word (\;#x is one word)
        at_word = i == 0 or cmd[i - 1] in " \t\n;&|()" and escaped != i - 1
        if c == "#" and at_word:
            end = cmd.find("\n", i)
            tail = cmd[i:] if end < 0 else cmd[i:end]
            if i > 0 and cmd[i - 1] == ")" and pr_gate.words_after_glued_hash(tail):
                raise ValueError("words after a # glued to a ), which bash may run")
            while i < n and cmd[i] != "\n":
                i += 1
            continue
        if c == "\n":
            out.append(" ; ")
            i += 1
            continue
        m = REDIRECT.match(cmd, i) if at_word or c in "<>" else None
        if m:
            i = m.end()
            while i < n and cmd[i] in " \t":
                i += 1
            # the target: one word, quotes included; outside '...' a \
            # escapes the next character
            q = None
            while i < n:
                ch = cmd[i]
                if ch == "\\" and q != "'":
                    i += 2
                    continue
                if q:
                    if ch == q:
                        q = None
                elif ch in "'\"":
                    q = ch
                elif ch in " \t\n;&|()<>":
                    break
                i += 1
            out.append(" ")
            continue
        out.append(c)
        i += 1
    return "".join(out)


def split(cmd):
    """Splits cmd (already cleaned) into simple commands."""
    lex = shlex.shlex(cmd, posix=True, punctuation_chars=";&|()")
    lex.whitespace_split = True
    lex.commenters = ""
    out, cur = [], []
    for tok in lex:
        if set(tok) <= set(";&|()"):
            if cur:
                out.append(cur)
            cur = []
        else:
            cur.append(tok)
    if cur:
        out.append(cur)
    return out


def readings(cmd, inner):
    """cmd's simple commands, split(clean(cmd)), as one reading; when cmd
    holds a $', one more of cmd with its $'...' quotes read and their
    escapes decoded (pr_gate.ansi_c_quotes), or two where bash and zsh
    decode them apart: clean() reads $'...' only as '...', so that
    $'\\'' would hide the rest of the line and $'\\x67it' read as x67it.
    A gate checks every reading.
    Raises ValueError when either can't be read."""
    out = [split(clean(cmd, inner))]
    if "$'" in cmd:
        for ansi in dict.fromkeys(pr_gate.ansi_c_quotes(cmd, zsh) for zsh in (False, True)):
            out.append(split(clean(ansi, inner)))
    return out


def command_words(words):
    """Drops assignments, wrappers and keywords before the command word."""
    while True:
        before = len(words)
        words = pr_gate.strip_env(words)
        while words and words[0] in KEYWORDS:
            words = words[1:]
        if words and words[0] in WRAPPER_VALUE:
            values, i = WRAPPER_VALUE[words[0]], 1
            while i < len(words) and words[i].startswith("-"):
                i += 2 if words[i] in values else 1
            words = words[i:]
        if len(words) == before:
            return words


# push or merge as a word, not inside a path such as apron-tui-push-gate.
RISKY = re.compile(r"(?<![\w.-])(push|merge)(?![\w.-])|pullrequest|automerge", re.IGNORECASE)


def block(msg):
    print("push-gate: " + msg, file=sys.stderr)
    sys.exit(2)


def current_branch(d):
    try:
        return pr_gate.git(d, "branch", "--show-current")
    except Exception as e:
        block("cannot find the branch in %s: %s" % (d, e))


def unread(ref):
    """Whether a ref holds a $variable or a substitution, which the gate
    does not expand or run: what the shell pushes is unknown here."""
    return "_SUBST_" in ref or "$" in ref


def shown(ref):
    """A ref as the user wrote it, near enough: a substitution as $(...)."""
    return ref.replace("_SUBST_", "$(...)")


def is_protected(path):
    """Whether a repository path is protected (used by the slice-brief
    checker check_brief.py and the builder agents' hook protect-paths.py;
    no push is checked against it). Case is ignored: a Mac checkout puts .Claude/x
    in .claude/, and Claude Code reads claude.md. A protected folder named
    alone (".claude", "tools/", "docs/chain") counts, as a brief may name
    one; so does a trailing slash ("protocol/")."""
    p = path.casefold().rstrip("/")
    return (os.path.basename(p) in _CLAUDE_FILES_CF or p in _PROTECTED_FILES_CF
            or (p + "/").startswith(_PROTECTED_DIRS_CF))


_CLAUDE_FILES_CF = {"claude.md", "claude.local.md"}
_PROTECTED_FILES_CF = {f.casefold() for f in PROTECTED_FILES}
_PROTECTED_DIRS_CF = tuple(d.casefold() for d in PROTECTED_DIRS)


def resolves(d, ref):
    """Whether ref names a commit in the repository at d."""
    try:
        pr_gate.git(d, "rev-parse", "--verify", "--quiet", ref + "^{commit}")
        return True
    except Exception:
        return False


def gate_links(d, revs, what):
    """Refuses when a commit `git log revs` lists in d carries a session
    link or a Claude co-author line (commit_trailers.py); what says which
    commits, for the message."""
    try:
        report = commit_trailers.found(revs, cwd=d)
    except subprocess.CalledProcessError as e:
        block("cannot read the commit messages %s: %s" % (what, e.stderr.decode(errors="replace").strip()))
    if report:
        block("%d session link(s) or Claude co-author line(s) in the commit messages %s (read against the remote-tracking refs "
              "as last fetched; `git fetch origin` refreshes them):\n%s\n%s"
              % (len(report), what, "\n".join(report), commit_trailers.FIX))


# git commit's short options that take a value, attached or as the next word
COMMIT_SHORT_VALUE = "mFcCt"


def trailer_line(value):
    """A --trailer value as the line git writes: git takes '=' as well as
    ':' after the key, and writes ':'."""
    key, eq, rest = value.partition("=")
    return key + ":" + rest if eq and ":" not in key else value


def gate_commit(d, args, raw):
    """Refuses a git commit whose message would carry a session link or a
    Claude co-author line (commit_trailers.py): in an -m, --message or
    --trailer value (whose key git also takes before '='), in its -F file,
    or anywhere in the command's text raw (a heredoc body or a $(...)
    message is read nowhere else)."""
    texts, files = [raw], []
    i = 0
    while i < len(args):
        a, nxt = args[i], args[i + 1] if i + 1 < len(args) else ""
        if a == "--":
            break
        if a in ("--message", "--trailer", "--file"):
            (files if a == "--file" else texts).append(trailer_line(nxt) if a == "--trailer" else nxt)
            i += 2
            continue
        name, eq, val = a.partition("=")
        if eq and name in ("--message", "--trailer", "--file"):
            (files if name == "--file" else texts).append(trailer_line(val) if name == "--trailer" else val)
        elif re.fullmatch(r"-[A-Za-z].*", a):
            for j, c in enumerate(a[1:], 1):
                if c in COMMIT_SHORT_VALUE:
                    v = a[j + 1:]
                    if not v:
                        v, i = nxt, i + 1
                    if c == "m":
                        texts.append(v)
                    elif c == "F":
                        files.append(v)
                    break
                if c in "Su":  # an optional value, attached only
                    break
        i += 1
    for f in files:
        path = os.path.join(d, os.path.expanduser(f))
        if f != "-" and os.path.isfile(path):
            try:
                with open(path, errors="replace") as fh:
                    texts.append(fh.read())
            except OSError:
                pass
    links = [line for t in texts for line in commit_trailers.session_links(t)]
    if links:
        block("this git commit's message, or its command, holds %d session link(s) or Claude co-author line(s):\n%s\n"
              "The user's instructions forbid them in a commit: write the message without them."
              % (len(links), "\n".join(dict.fromkeys(links))))


def short_flags(a):
    """The letters of a bundle of short flags (-fu), or '' for anything else."""
    if re.fullmatch(r"-[A-Za-z]+", a):
        return a[1:]
    return ""


def gate_push(d, args):
    flags, words, skip = [], [], False
    for a in args:
        if skip:
            skip = False
        elif a in PUSH_VALUE:
            skip = True
        elif a.startswith("-o") and len(a) > 2:
            continue  # -o<option>
        elif a == "--":
            continue
        elif a.startswith("-"):
            flags.append(a)
        else:
            words.append(a)
    for f in flags:
        name = f.split("=", 1)[0]
        letters = short_flags(f)
        if name in ("--delete", "--prune") or "d" in letters:
            block("deleting a remote branch is not allowed from Claude; do it by hand if it is meant.")
        if name in ("--all", "--mirror", "--branches"):
            block("git push %s would push main; push the one branch." % name)
    # with --repo the remote is not a word, so every word is a refspec
    has_repo = any(a == "--repo" or a.startswith("--repo=") for a in args)
    refspecs = words if has_repo else words[1:]
    sources = [] if refspecs else ["HEAD"]
    for r in refspecs:
        src = r.lstrip("+").partition(":")[0]
        if src and not unread(src):
            sources.append("HEAD" if src == "@" else src)
    if not refspecs:
        if current_branch(d) == "main":
            block("pushing main is not allowed; changes reach main only through a PR the user merges.")
    else:
        for r in refspecs:
            src, sep, dst = r.lstrip("+").partition(":")
            if sep and not src:
                block("a :branch refspec deletes the remote branch; not allowed from Claude.")
            if src in ("HEAD", "@"):
                src = current_branch(d)
            if not sep:
                dst = src
            # a * destination (refs/heads/*:refs/heads/*) is every branch
            if "*" in dst:
                block("a push with a * refspec would push main; push the one branch.")
            if dst in MAIN_REFS or dst in ("HEAD", "@") and current_branch(d) == "main":
                block("pushing to main is not allowed; changes reach main only through a PR the user merges.")
            # a destination from $var or $(...) is unknown: judged as the
            # branch the shell is on. Not resolved: a prefix assignment,
            # a subshell, IFS or ${b#...} make the value read here differ
            # from the one the shell pushes.
            if unread(dst) and current_branch(d) == "main":
                block("cannot read the push destination %s (a variable or $(...) is not expanded here), "
                      "and the shell is on main, so it is judged as a push to main; write the branch "
                      "name out, or cd into the branch's worktree first." % shown(dst))
    sources = [s for s in dict.fromkeys(sources) if resolves(d, s)]
    if sources:
        gate_links(d, [*sources, "--not", "--remotes"], "this push adds")


# gh pr create's flags that take a value (pflag: the next word, or
# --flag=value; a short one also attached, -Hx, -H=x, or last in a
# bundle, -dH x)
PR_CREATE_LONG_VALUE = {"--assignee", "--base", "--body", "--body-file", "--head", "--label",
                        "--milestone", "--project", "--recover", "--reviewer", "--template",
                        "--title", "--repo"}
PR_CREATE_SHORT_VALUE = "aBbFHlmprTtR"


def pr_create_head(args):
    """The --head of a gh pr create's arguments as pflag reads them (the
    last one wins), or None."""
    head, i = None, 0
    while i < len(args):
        a, nxt = args[i], args[i + 1] if i + 1 < len(args) else None
        if a == "--":
            break
        if a.startswith("--"):
            name, eq, val = a.partition("=")
            if name == "--head":
                head = val if eq else nxt
            if not eq and name in PR_CREATE_LONG_VALUE:
                i += 1
        elif a.startswith("-") and len(a) > 1:
            for j, c in enumerate(a[1:], 1):
                if c in PR_CREATE_SHORT_VALUE:
                    v = a[j + 1:]
                    if v.startswith("="):
                        v = v[1:]
                    elif not v:
                        v, i = nxt, i + 1
                    if c == "H":
                        head = v
                    break
        i += 1
    return head


def gate_pr_create(d, args):
    """A gh pr create's branch (HEAD, or --head's, without an owner:)
    is checked for session links and Claude co-author lines since its merge
    base with origin/main."""
    if pr_gate.asks_help(args):
        return
    head = (pr_create_head(args) or "HEAD").rpartition(":")[2]
    if unread(head) or not resolves(d, head) or not resolves(d, "origin/main"):
        return
    try:
        base = pr_gate.git(d, "merge-base", "origin/main", head)
    except Exception as e:
        block("cannot find where %s leaves origin/main: %s" % (head, e))
    gate_links(d, [base + ".." + head], "of %s since origin/main" % head)


def gate_git(d, args, raw=""):
    i = 0
    while i < len(args) and args[i].startswith("-"):
        a = args[i]
        if a in GIT_GLOBAL_VALUE and i + 1 < len(args):
            if a == "-C":
                d = os.path.normpath(os.path.join(d, os.path.expanduser(args[i + 1])))
            i += 2
        else:
            i += 1
    if i < len(args) and args[i] == "push":
        gate_push(d, args[i + 1:])
    elif i < len(args) and args[i] == "commit":
        gate_commit(d, args[i + 1:], raw)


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


def api_endpoint(args):
    """The first argument of a gh api call that is not an option or the
    value of one."""
    skip = False
    for a in args:
        if skip:
            skip = False
        elif a in GH_API_VALUE:
            skip = True
        elif not a.startswith("-"):
            return a
    return ""


def gate_api(args):
    fields = api_fields(args)
    endpoint = "/" + api_endpoint(args).lstrip("/")
    if endpoint == "/graphql":
        query = " ".join(fields)
        if re.search(r"\bmutation\b", query) and GH_GRAPHQL_WRITE.search(query):
            block("gh api mutations that merge, queue a merge or change a ref are not allowed from Claude.")
        return
    method = api_method(args)
    if method == "GET":
        return
    names = [f.split("=", 1)[0] for f in fields]
    if GH_API_MERGE.search(endpoint) or "allow_auto_merge" in names:
        block("gh api calls that merge or turn on auto-merge are not allowed; the user merges PRs.")
    if "/git/refs" in endpoint and method == "DELETE":
        block("deleting a branch through gh api is not allowed from Claude.")
    if re.search(r"/git/refs/heads/main(?![\w/.-])", endpoint):
        block("changing main through gh api is not allowed; changes reach main only through a PR the user merges.")
    if "/contents/" in endpoint and method in ("PUT", "DELETE"):
        branch = [f.split("=", 1)[1] for f in fields if f.startswith("branch=")]
        if not branch or branch[-1] in MAIN_REFS:
            block("a contents API write without branch= (or with branch=main) commits to main; not allowed.")


def gate_gh(d, args):
    out, skip = [], False
    for a in args:  # drop -R/--repo: they may come before the subcommand
        if skip:
            skip = False
        elif a in ("-R", "--repo"):
            skip = True
        elif not a.startswith("--repo="):
            out.append(a)
    args = out
    if not args:
        return
    if args[0] == "pr" and len(args) > 1 and args[1] == "merge":
        block("gh pr merge is not allowed; the user merges PRs.")
    if args[0] == "repo" and len(args) > 1 and args[1] == "edit":
        if any(a.split("=", 1)[0] == "--enable-auto-merge" for a in args[2:]):
            block("turning on auto-merge is not allowed; the user merges PRs.")
    if args[0] == "pr" and len(args) > 1 and args[1] in ("create", "new"):
        gate_pr_create(d, args[2:])
    if args[0] == "api":
        gate_api(args[1:])


def gate_mcp(tool, inp):
    name = tool.lower()
    if "merge" in name:
        block("%s is not allowed; the user merges." % tool)
    if "delete_branch" in name or "delete_ref" in name:
        block("%s is not allowed; deleting a remote branch is done by hand." % tool)
    if any(w in name for w in MCP_BRANCH_WRITE) and isinstance(inp, dict):
        if any(str(inp.get(k, "")) in MAIN_REFS for k in ("branch", "ref")):
            block("%s on main is not allowed; changes reach main only through a PR the user merges." % tool)


def gate_bash(cmd, d, depth=0, raw=None):
    raw = cmd if raw is None else raw  # the text as given, heredoc bodies kept
    # pr_gate.strip_heredocs joins backslash line breaks as sh does (not
    # in '...', a comment or a quoted heredoc's body) and drops heredoc bodies,
    # keeping the rest of each opening line (`cat <<EOF | gh pr merge 5`),
    # and refuses as unparsed a heredoc word it can't read
    try:
        cmd = pr_gate.strip_heredocs(cmd)
    except ValueError as e:
        # wider than the rule below: a hidden body may hold any git or gh
        # call; the raw text and every line break joined, so a word split by
        # one is seen, and so is a line after a comment's `\`, which joins
        # nothing (`# x\` then `gh api ...` would read `xgh`)
        joined = re.sub(r"(?<!\\)((?:\\\\)*)\\\n", r"\1", cmd)
        if any(pr_gate.mentions(MENTION, t) or pr_gate.mentions(PUSH_OR_MERGE, t) for t in (cmd, joined)):
            block("could not parse the command (%s); refusing a command that may push or merge." % e)
        return
    # as written and as the shell reads its words (gi''t, $'\x67it')
    if not pr_gate.mentions(MENTION, cmd):
        return
    inner = []
    try:
        cmd_readings = readings(cmd, inner)
    except Exception:  # a bug in the reading too: refused here, not passed on
        # any git or gh command (MENTION matched above): the gate also
        # guards gh api ref writes and deletes, which name neither push
        # nor merge
        block("could not parse the command; refusing a git or gh command that may push, merge or change a ref.")
    for text in dict.fromkeys(inner) if depth < 4 else []:
        gate_bash(text, d, depth + 1, raw)
    start = d
    for cmds in cmd_readings:
        d = start  # each reading walks its cd commands from the start
        for words in cmds:
            words = command_words(words)
            if not words:
                continue
            name = os.path.basename(words[0])
            if name == "cd":
                target = os.path.expanduser(words[1]) if len(words) > 1 else os.path.expanduser("~")
                target = os.path.normpath(os.path.join(d, target))
                if os.path.isdir(target):  # else (an unexpanded $VAR) keep d
                    d = target
            elif name == "git":
                gate_git(d, words[1:], raw)
            elif name == "gh":
                gate_gh(d, words[1:])
            elif depth < 4 and name == "eval":
                gate_bash(" ".join(words[1:]), d, depth + 1, raw)
            elif depth < 4 and name in SHELLS:
                # sh -c 'script': the script is the word after the option
                # bundle that holds c.
                for i, a in enumerate(words[1:], 1):
                    if not a.startswith("-"):
                        break
                    if not a.startswith("--") and "c" in a and i + 1 < len(words):
                        gate_bash(words[i + 1], d, depth + 1, raw)
                        break


def risky(data):
    """Whether a call the gate could not judge may push or merge."""
    if not isinstance(data, dict):
        return pr_gate.mentions(RISKY, data)
    tool = str(data.get("tool_name", ""))
    if tool.startswith("mcp__"):
        return bool(re.search(r"merge|push|delete_branch|_ref", tool, re.IGNORECASE))
    inp = data.get("tool_input")
    return tool == "Bash" and isinstance(inp, dict) and pr_gate.mentions(RISKY, str(inp.get("command", "")))


def main(raw):
    try:
        data = json.loads(raw)
        tool = data.get("tool_name", "") or ""
        inp = data.get("tool_input", {}) or {}
        d = data.get("cwd") or os.getcwd()
    except Exception:
        if risky(raw):
            block("could not read the hook input; refusing a call that may push or merge.")
        return
    if tool.startswith("mcp__"):
        gate_mcp(tool, inp)
    if tool == "Bash":
        gate_bash(inp.get("command", "") or "", d)


if __name__ == "__main__":
    raw = sys.stdin.read()
    try:
        main(raw)
    except SystemExit:
        raise
    except Exception as e:
        # Fail closed only for what might push or merge, so a broken hook
        # does not stop every other tool call.
        try:
            data = json.loads(raw)
        except Exception:
            data = raw
        if risky(data):
            block("internal error (%s); refusing a call that may push or merge." % e)

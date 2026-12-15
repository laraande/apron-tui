"""PreToolUse hook (every tool): the gate on what reaches GitHub.

Refuses, with exit 2, in every session:
  - git push to main: a refspec whose destination is main, a push with no
    refspec from the main branch, and --all and --mirror;
  - deleting a remote branch: --delete, -d, --prune, a :branch refspec,
    and gh api DELETE on a branch ref;
  - gh pr merge (with or without --auto), and gh api writes that merge a
    PR or branch, turn on auto-merge, change refs/heads/main, or commit to
    main through the contents API; GraphQL mutations that merge, queue a
    merge, or update or delete a ref (reads, GETs and queries, pass);
  - gh repo edit --enable-auto-merge;
  - MCP tools whose name holds "merge", delete_branch or delete_ref, and
    MCP branch writes (push, create_or_update_file, ...) to main.
And only with APRON_CHAIN=1 in the environment, which nothing sets (it
marks a session of the archived slice-build chain,
docs/chain/CHAIN-2026-12-14.md):
  - force-pushes: --force, -f, --force-with-lease, --force-if-includes,
    and a +refspec (outside the chain, folding review fixes into a draft
    mockup PR's pushed commits still needs one);
  - git push of a branch under another name, or of one whose name is
    not m<N>/<slug> or fix/<slug>;
  - git push of any branch that fails the result check
    (.claude/chain/result_check.py, run against origin/main, which must
    be origin's main as git ls-remote reads it: a local ref that is
    missing or differs, a main that can't be read, a push URL that isn't
    origin's fetch URL, or a push to another remote, is refused): among its
    checks, a diff that touches a protected path (docs/PROCESS.md,
    "Protected paths":
    CLAUDE.md anywhere, CLAUDE.local.md, .claude/, .mcp.json, Makefile,
    GNUmakefile, tools/, handcheck/handcheck.conf, .github/, go.mod,
    go.sum, go.work, go.work.sum, vendor/, docs/chain/, docs/review/,
    CONTRIBUTING.md, MAINTAINING.md, protocol), a submodule, symbolic
    link or mode change, a file that acts on checkout or in a build, and
    size limits. When the check can't run, the push is refused;
  - git push that would send refs it doesn't name, which the result check
    never reads: --tags, --follow-tags, push.followTags (without
    --no-follow-tags), remote.*.push, push.default=matching with no
    refspec, and git -c push.*, remote.*, url.* or branch.* (which can
    also send the push elsewhere), include.* or includeIf.*, --git-dir,
    --work-tree, or any GIT_* variable, on the command.
The user merges PRs (CLAUDE.md); nothing here has an override.

Commands are split into simple commands (quotes, comments, redirections
and shell keywords understood; pr-gate.py's helpers are loaded from that
file), with `cd <dir>` and `git -C <dir>` tracked to find the branch, and
the scripts of `sh -c` and `eval` and the commands inside $(...), `...`
and <(...) checked too. It guards against mistakes,
not an attacker: git or gh in an alias or a script, a cd to an unexpanded
$VAR, a brace expansion, or a GraphQL query read from a file are not
seen. A push refspec holding a $VAR or $(...) is not expanded: its
destination is refused on main, and its source while the chain runs,
and the message names the way past. GitHub's ruleset on main is the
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

MENTION = re.compile(r"\b(git|gh)\b", re.IGNORECASE)
PUSH_OR_MERGE = re.compile(r"\b(push|merge)\b", re.IGNORECASE)
# Protected paths (docs/PROCESS.md, "Protected paths"): no slice or fix
# branch may change them. CLAUDE.md and CLAUDE.local.md count anywhere; the protocol
# submodule pointer shows as the path "protocol". make reads GNUmakefile
# before Makefile, and Go builds vendor/ and a go.work's modules without
# go.sum's check. docs/chain/ holds the proposals ledger, whose rows only
# the user declines; docs/review/ the review standards and the nit
# patterns, and CONTRIBUTING.md and MAINTAINING.md how they change: no
# builder may edit what it is reviewed against.
PROTECTED_FILES = {".mcp.json", "Makefile", "GNUmakefile", "handcheck/handcheck.conf",
                   "CONTRIBUTING.md", "MAINTAINING.md",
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


def chain_running():
    return os.environ.get("APRON_CHAIN") == "1"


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


_result_check = None


def result_check():
    """.claude/chain/result_check.py, loaded on first use: only the chain's
    pushes need it, and it loads this file back for is_protected."""
    global _result_check
    if _result_check is None:
        path = os.path.join(os.path.dirname(_here), "chain", "result_check.py")
        spec = importlib.util.spec_from_file_location("result_check", path)
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        _result_check = mod
    return _result_check


_origin_main = {}


def origin_main(d):
    """Origin's main, checked against the local origin/main: its commit
    when the two agree. Code in the worktree can move the local ref (git
    update-ref) onto a commit of its own, which the result check would
    then take as main's and never check, so the gate reads main from
    origin (git ls-remote) and refuses when the local ref is missing,
    differs, or origin's main can't be read. ls-remote reads origin's
    fetch URL, so origin's push URLs must be that URL too (a pushurl or
    pushInsteadOf would send the push elsewhere; gate_remote checks that
    the push goes to origin). Read once per hook call, with no terminal
    prompt and without the worktree's remote.origin.uploadpack or
    core.sshCommand (a credential helper or askpass it sets may still
    run)."""
    if d in _origin_main:
        return _origin_main[d]
    try:
        local = pr_gate.git(d, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/main^{commit}")
    except Exception as e:
        block("cannot read the local origin/main in %s (%s), which the result check measures the "
              "branch from (docs/chain/CHAIN-2026-12-14.md, Safety); if it is missing, run git fetch origin and push "
              "again." % (d, e))
    try:
        fetch = pr_gate.git(d, "remote", "get-url", "origin")
        pushes = pr_gate.git(d, "remote", "get-url", "--push", "--all", "origin").splitlines()
    except Exception as e:
        block("cannot read origin's URLs in %s (%s); while the chain runs, the result check "
              "measures the branch from origin's main." % (d, e))
    other = [u for u in pushes if u != fetch]
    if other or not pushes:
        block("origin pushes to %s but is read from %s (a remote.origin.pushurl or url.*.pushInsteadOf); "
              "while the chain runs, the gate reads main where the push goes; unset it by hand."
              % (other[0] if other else "nothing", fetch))
    env = dict(os.environ, GIT_TERMINAL_PROMPT="0", GIT_SSH_COMMAND="ssh -o BatchMode=yes")
    try:
        r = subprocess.run(["git", "-C", d, "ls-remote", "--upload-pack=git-upload-pack", "origin",
                            "refs/heads/main"], capture_output=True, text=True, timeout=15, env=env)
        if r.returncode != 0:
            raise RuntimeError(r.stderr.strip() or "exit %d" % r.returncode)
        out = r.stdout
    except Exception as e:
        block("could not read origin's main (git ls-remote origin refs/heads/main: %s); while the "
              "chain runs, the result check measures the branch from it, and a push it can't "
              "check is refused." % e)
    # ls-remote's pattern matches the end of a name (refs/x/refs/heads/main
    # too): take the line for refs/heads/main itself.
    remote = ""
    for line in out.splitlines():
        parts = line.split("\t")
        if len(parts) == 2 and parts[1] == "refs/heads/main":
            remote = parts[0]
    if not remote:
        block("origin has no main (git ls-remote origin refs/heads/main printed nothing); while "
              "the chain runs, the result check measures the branch from it.")
    if remote != local:
        block("the local origin/main (%s) is not origin's main (%s); the result check measures "
              "the branch from main (docs/chain/CHAIN-2026-12-14.md, Safety); run git fetch origin and push again."
              % (local[:12], remote[:12]))
    _origin_main[d] = local
    return local


def gate_remote(d, words, has_repo):
    """While the chain runs: the push goes to origin, whose main
    origin_main reads. Not --repo, a URL or another remote; a push that
    names no remote goes where git picks (branch.<b>.pushRemote,
    remote.pushDefault, branch.<b>.remote, else origin), which must be
    origin too."""
    if has_repo:
        block("while the chain runs, a push goes to origin; drop --repo (git push -u origin HEAD).")
    if words:
        if words[0] != "origin":
            block("while the chain runs, a push goes to origin, whose main the result check reads; "
                  "here it goes to %s (git push -u origin HEAD)." % shown(words[0]))
        return
    branch = current_branch(d)
    for key in ("branch.%s.pushRemote" % branch, "remote.pushDefault", "branch.%s.remote" % branch):
        r = subprocess.run(["git", "-C", d, "config", "--get", key], capture_output=True, text=True, timeout=20)
        if r.returncode == 0:
            name = r.stdout.strip()
            if name != "origin":
                block("%s is %s, so git push would go there, not to origin, whose main the result "
                      "check reads; name it: git push -u origin HEAD." % (key, name))
            return


def gate_result(d, src, dst):
    """While the chain runs: the branch goes out under its own name, and
    passes the result check (docs/chain/CHAIN-2026-12-14.md, Safety). Against origin's
    main, read by origin_main (the local origin/main must agree with it):
    base is where the branch left it, and a merge may bring in only
    main's commits."""
    if unread(src) or unread(dst):
        block("cannot read the branch %s pushes (a variable or $(...) is not expanded here), "
              "and while the chain runs it must pass the result check (docs/chain/CHAIN-2026-12-14.md, Safety); "
              "write the branch name out, or cd into the branch's worktree first and push it as "
              "HEAD (git push -u origin HEAD)." % shown(src if unread(src) else dst))
    if not src or src != dst:
        block("while the chain runs, a branch is pushed under its own name (here %s to %s); "
              "cd into the branch's worktree and push it as HEAD (git push -u origin HEAD)."
              % (src or "a detached HEAD", dst))
    main = origin_main(d)
    try:
        rc = result_check()
        try:
            base = pr_gate.git(d, "merge-base", main, src)
        except Exception:
            base = main  # no common history: R1 says so
        problems = rc.check(d, src, base, mainline=main, branch=dst)
    except Exception as e:
        block("the result check could not run on %s in %s (%s); while the chain runs, a push "
              "it can't check is refused." % (src, d, e))
    if problems:
        block("%s fails the result check (.claude/chain/result_check.py; docs/chain/CHAIN-2026-12-14.md, Safety): %s"
              % (src, "; ".join(problems)))


def is_protected(path):
    """Whether a repository path is protected (also used by the chain's
    gates.py, check_validation.py and audit_run.py, and by the slice-brief
    checker check_brief.py). Case is ignored: a Mac checkout puts .Claude/x
    in .claude/, and Claude Code reads claude.md. A protected folder named
    alone (".claude", "tools/", "docs/chain") counts, as a brief may name
    one; so does a trailing slash ("protocol/")."""
    p = path.casefold().rstrip("/")
    return (os.path.basename(p) in _CLAUDE_FILES_CF or p in _PROTECTED_FILES_CF
            or (p + "/").startswith(_PROTECTED_DIRS_CF))


_CLAUDE_FILES_CF = {"claude.md", "claude.local.md"}
_PROTECTED_FILES_CF = {f.casefold() for f in PROTECTED_FILES}
_PROTECTED_DIRS_CF = tuple(d.casefold() for d in PROTECTED_DIRS)


def short_flags(a):
    """The letters of a bundle of short flags (-fu), or '' for anything else."""
    if re.fullmatch(r"-[A-Za-z]+", a):
        return a[1:]
    return ""


def push_config(d):
    """{key: [values]} of the config that makes git push send refs the
    command doesn't name: push.followTags, push.default and remote.*.push
    (keys lower-cased, as git config prints them)."""
    r = subprocess.run(["git", "-C", d, "config", "--get-regexp", r"^(push\.(followtags|default)|remote\..*\.push)$"],
                       capture_output=True, text=True, timeout=20)
    if r.returncode not in (0, 1):  # 1: none set
        raise RuntimeError(r.stderr.strip() or "git config failed")
    out = {}
    for line in r.stdout.splitlines():
        k, _, v = line.partition(" ")
        out.setdefault(k, []).append(v)
    return out


def gate_unnamed_refs(d, flags, refspecs, git_config, git_env=()):
    """While the chain runs: a push sends only the refs the command names,
    so each one passes the result check. Tags (--tags, --follow-tags,
    push.followTags) and config refspecs (remote.*.push, push.default
    matching) would send others unchecked, and so would config set for
    the command alone (git -c, GIT_CONFIG_* on the command; url.* and
    branch.* too, which can move the push off origin, and include.* or
    includeIf.*, which can read in any of them), which the gate's own
    read of the config doesn't see. Not seen: a GIT_CONFIG_* exported by
    an earlier command, and config an earlier part of the same Bash call
    writes (git config, git remote set-url && git push): the gate reads
    the config before any of the call runs (hooks are advisory,
    docs/PROCESS.md, "Hooks")."""
    names = [f.split("=", 1)[0] for f in flags]
    if "--tags" in names or "--follow-tags" in names:
        block("while the chain runs, a push sends only its branch, which the result check reads; "
              "drop %s." % ("--tags" if "--tags" in names else "--follow-tags"))
    if git_env:
        block("while the chain runs, %s on a push can change what git pushes, which the gate "
              "doesn't see; push without it." % git_env[0])
    for c in git_config:
        if re.match(r"(push|remote|url|branch|include|includeif)\.", c, re.IGNORECASE):
            block("while the chain runs, git -c %s can make a push send refs the gate doesn't check, "
                  "or send it somewhere other than origin; push without it." % c.split("=", 1)[0])
    try:
        cfg = push_config(d)
    except Exception as e:
        block("cannot read the push config in %s (%s); while the chain runs, a push the gate "
              "can't judge is refused." % (d, e))
    # a bare "followTags" line (no value) means true
    if any(v.lower() in ("", "true", "yes", "on", "1") for v in cfg.get("push.followtags", [])[-1:]) \
            and "--no-follow-tags" not in names:
        block("push.followTags is set, so the push would send tags the result check doesn't read; "
              "add --no-follow-tags.")
    pushes = sorted(k for k in cfg if k.startswith("remote."))
    if pushes:
        block("%s is set, so the push would follow it and send refs the result check doesn't read; "
              "unset it by hand." % pushes[0])
    if not refspecs and cfg.get("push.default", [""])[-1].lower() == "matching":
        block("push.default is matching, so a push without a refspec sends every matching branch; "
              "name the branch (git push -u origin HEAD).")


def gate_push(d, args, git_config=(), git_env=()):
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
        if chain_running() and (name in ("--force", "--force-with-lease", "--force-if-includes") or "f" in letters):
            block("force-pushes are not allowed; a pushed branch is never rewritten (CLAUDE.md, docs/chain/CHAIN-2026-12-14.md).")
        if name in ("--delete", "--prune") or "d" in letters:
            block("deleting a remote branch is not allowed from Claude; do it by hand if it is meant.")
        if name in ("--all", "--mirror", "--branches"):
            block("git push %s would push main; push the one branch." % name)
    # with --repo the remote is not a word, so every word is a refspec
    has_repo = any(a == "--repo" or a.startswith("--repo=") for a in args)
    refspecs = words if has_repo else words[1:]
    if chain_running():
        gate_unnamed_refs(d, flags, refspecs, git_config, git_env)
        gate_remote(d, words, has_repo)
    if not refspecs:
        branch = current_branch(d)
        if branch == "main":
            block("pushing main is not allowed; changes reach main only through a PR the user merges.")
        pushes = [(branch, branch)]
    else:
        pushes = []
        for r in refspecs:
            if r.startswith("+") and chain_running():
                block("a +refspec forces the push; force-pushes are not allowed.")
            src, sep, dst = r.lstrip("+").partition(":")
            if sep and not src:
                block("a :branch refspec deletes the remote branch; not allowed from Claude.")
            if src in ("HEAD", "@"):
                src = current_branch(d)
            if not sep:
                dst = src
            if dst.startswith("refs/heads/"):
                dst = dst[len("refs/heads/"):]
            if dst == "main" or dst in ("HEAD", "@") and current_branch(d) == "main":
                block("pushing to main is not allowed; changes reach main only through a PR the user merges.")
            # a destination from $var or $(...) is unknown: judged as the
            # branch the shell is on. Not resolved: a prefix assignment,
            # a subshell, IFS or ${b#...} make the value read here differ
            # from the one the shell pushes.
            if unread(dst) and current_branch(d) == "main":
                block("cannot read the push destination %s (a variable or $(...) is not expanded here), "
                      "and the shell is on main, so it is judged as a push to main; write the branch "
                      "name out, or cd into the branch's worktree first." % shown(dst))
            if src.startswith("refs/heads/"):
                src = src[len("refs/heads/"):]
            pushes.append((src, dst))
    for src, dst in pushes if chain_running() else []:
        gate_result(d, src, dst)


def gate_git(d, args, git_env=()):
    i, git_config = 0, []
    while i < len(args) and args[i].startswith("-"):
        a = args[i]
        if a in GIT_GLOBAL_VALUE and i + 1 < len(args):
            if a == "-C":
                d = os.path.normpath(os.path.join(d, os.path.expanduser(args[i + 1])))
            elif a in ("-c", "--config-env"):
                git_config.append(args[i + 1])
            i += 2
        else:
            if a.startswith("--config-env="):
                git_config.append(a.split("=", 1)[1])
            i += 1
    if i < len(args) and args[i] == "push":
        other = [a for a in args[:i] if a.split("=", 1)[0] in ("--git-dir", "--work-tree")]
        if other and chain_running():
            # the push would use another repository's origin and config,
            # which the gate, reading d's, doesn't check
            block("while the chain runs, a push runs in the branch's own worktree; drop %s and cd "
                  "into it (git push -u origin HEAD)." % other[0].split("=", 1)[0])
        gate_push(d, args[i + 1:], git_config, git_env)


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


def gate_gh(args):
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


def gate_bash(cmd, d, depth=0):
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
        gate_bash(text, d, depth + 1)
    start = d
    for cmds in cmd_readings:
        d = start  # each reading walks its cd commands from the start
        for words in cmds:
            whole, words = words, command_words(words)
            if not words:
                continue
            # GIT_* set on the command itself (GIT_CONFIG_COUNT=1 ... git push,
            # env GIT_DIR=...): git sees it, the gate's own reads don't
            git_env = [w.split("=", 1)[0] for w in whole[:len(whole) - len(words)] if re.match(r"GIT_\w*=", w)]
            name = os.path.basename(words[0])
            if name == "cd":
                target = os.path.expanduser(words[1]) if len(words) > 1 else os.path.expanduser("~")
                target = os.path.normpath(os.path.join(d, target))
                if os.path.isdir(target):  # else (an unexpanded $VAR) keep d
                    d = target
            elif name == "git":
                gate_git(d, words[1:], git_env)
            elif name == "gh":
                gate_gh(words[1:])
            elif depth < 4 and name == "eval":
                gate_bash(" ".join(words[1:]), d, depth + 1)
            elif depth < 4 and name in SHELLS:
                # sh -c 'script': the script is the word after the option
                # bundle that holds c.
                for i, a in enumerate(words[1:], 1):
                    if not a.startswith("-"):
                        break
                    if not a.startswith("--") and "c" in a and i + 1 < len(words):
                        gate_bash(words[i + 1], d, depth + 1)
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

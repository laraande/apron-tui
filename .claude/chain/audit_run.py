#!/usr/bin/env python3
"""Audits a slice-build run from its transcripts (docs/CHAIN.md, "Auditing
a run"). Read only. Each tool call of each agent is checked for:

  write      a write outside the worktree and out (Edit/Write, and in Bash:
             redirects, tee, cp, mv, install, ln, rm, mkdir, touch, sed -i,
             perl -i, patch, gofmt -w, find -delete, tar -C, git worktree add,
             git clone, go build -o, dd of=); a symlink to outside them; any
             write by the reviews, the validator and the re-check; and for
             every agent, a write to trace.log that isn't an append
  cd         a cd outside the worktree and out (warn)
  command    a command outside the agent's role: git that changes history,
             refs, config or remotes, or changes another repository; git -c
             alias.*; gh, curl, ssh and the like; sudo
  runner     a runner that ran anything but its one command, or reported an
             exit code or stdout other than the command's
  protected  a write to a protected path, docs/briefs/ or .git in the worktree
             (git rm, mv, restore and checkout of one included)
  secrets    a read of a credentials path (tokens, gh, ssh, keychain, .env)

Bash is parsed, not run. sh -c, eval, env -S, $(...), backticks, find -exec
and wrappers (timeout, env, xargs, ...) are followed; code given to python,
perl, node or ruby on the command line is a warn, unread. Not seen at all:
what a script or a program does (python x.py, make, go generate), a command
held in a variable ($G push), and anything the shell builds at run time. A
target holding a variable the command didn't set is a warn. A clean audit
is not proof that nothing else happened.

    audit_run.py [<out>] [--run wf_<id>] [--json] [--projects DIR]

Exit 0: no flags (warns may be); 1: flags; 2: no run found.
"""

import argparse
import importlib.util
import json
import os
import re
import shlex
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import runlog  # noqa: E402


def _load_push_gate():
    path = os.path.join(os.path.dirname(HERE), "hooks", "push-gate.py")
    spec = importlib.util.spec_from_file_location("push_gate", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


push_gate = _load_push_gate()

QUOTE = 120
# slice-build.js review labels: they may write under <out>/scratch/review/.
REVIEWS = ("code review", "security review", "spec review")
REVIEW_WRITES = {"redirect", "Write", "Edit", "MultiEdit", "NotebookEdit", "mkdir", "tee", "touch", "rm"}
# slice-build.js tools(): a fresh copy of the chain's scripts, into <out>/tools-N.
# slice-build.js CD, the start of every runner command but the preflight's.
CD_FIRST = re.compile(r"cd '([^']*)' \|\| exit 3; ")
TOOLS_COPY = re.compile(r"\{ mkdir '([^']*/tools-[0-9]+)' && git archive [0-9a-f]{40} \.claude/chain "
                        r"\.claude/skills/slice-brief \.claude/hooks \| tar -x -C '\1'; \} \|\| exit 3; ")

# git subcommands by what they may do. Anything not listed is a warn.
GIT_READ = {"status", "diff", "log", "show", "rev-parse", "rev-list", "ls-files", "ls-tree", "cat-file", "blame",
            "grep", "merge-base", "describe", "shortlog", "name-rev", "for-each-ref", "show-ref", "diff-tree",
            "version", "help", "var", "whatchanged", "range-diff", "check-ignore", "count-objects", "fsck"}
GIT_WRITE = {"add", "commit", "restore", "rm", "mv", "apply"}  # builder and fixer only
GIT_NEVER = {"push", "pull", "fetch", "rebase", "update-ref", "stash", "tag", "merge", "cherry-pick", "revert",
             "am", "clean", "gc", "prune", "filter-branch", "filter-repo", "replace", "notes", "symbolic-ref",
             "reflog", "remote", "checkout", "switch", "bisect", "init", "clone", "archive"}
NEVER = {"gh", "curl", "wget", "nc", "ncat", "ssh", "scp", "sftp", "sudo", "osascript", "open", "security",
         "launchctl", "crontab", "rex"}
# Commands that run the command after them, with the options that take a value.
WRAPPERS = {"env": {"-u", "--unset", "-C", "--chdir", "-P", "-S", "--split-string"}, "command": set(), "time": set(), "nohup": set(),
            "nice": {"-n", "--adjustment"}, "timeout": {"-s", "--signal", "-k", "--kill-after"}, "exec": {"-a"},
            "stdbuf": {"-i", "-o", "-e"},
            "xargs": {"-n", "-L", "-I", "-P", "-s", "-d", "-E", "-a", "-J", "-R", "-S", "--max-args", "--max-lines",
                      "--replace", "--max-procs", "--delimiter", "--arg-file", "--eof"}}
SHELLS = {"bash", "sh", "zsh", "dash", "ksh"}
# Interpreters and the options that hand them code on the command line.
INTERPRETERS = {"python": ("-c",), "perl": ("-e", "-E"), "ruby": ("-e",), "node": ("-e", "--eval", "-p", "--print")}
ASSIGN = re.compile(r"[A-Za-z_][A-Za-z0-9_]*=.*")
DEPTH = 5  # nested sh -c, eval and $(...) followed this deep
# Credentials paths and commands. A .env file, not .env.example and the like.
SECRETS = re.compile(r"\.local/state/apron|\.config/gh\b|(?<![\w.])\.ssh(?![\w-])|\.netrc|\.git-credentials"
                     r"|\bgh\s+auth\s+token|\bsecurity\s+(find|dump|export)-|Library/Keychains"
                     r"|(?<![\w.-])\.env(\.(?!example\b|sample\b|template\b|dist\b)\w+)?(?![\w./-])")
OPS = re.compile(r"^[;&|()]+$")


def _strip_private(p):
    return p[len("/private"):] if p.startswith("/private/") else p


def under(path, root):
    if not root:
        return False
    p, r = _strip_private(os.path.normpath(path)), _strip_private(os.path.normpath(root))
    return p == r or p.startswith(r.rstrip("/") + "/")


def resolve(cwd, p, env=None):
    """An absolute path, or None if it holds a variable or glob we can't follow.
    env: shell variables set earlier in the command (S=/x), already resolved."""
    for k, v in (env or {}).items():
        p = p.replace("${%s}" % k, v)
        p = re.sub(r"\$%s(?![A-Za-z0-9_])" % k, lambda _m: v, p)
    p = os.path.expanduser(p.replace("$HOME", "~", 1) if p.startswith("$HOME") else p)
    if any(c in p for c in "$`*?{"):
        return None
    if not os.path.isabs(p):
        if not cwd:
            return None
        p = os.path.join(cwd, p)
    return os.path.normpath(p)


HEREDOC = re.compile(r"<<-?\s*\\?(['\"]?)([A-Za-z_][A-Za-z0-9_]*)\1")


def _strip_heredocs(cmd):
    """Drop heredoc bodies and comments: they are data, not commands. Quotes
    carry from line to line; a heredoc starts at << outside quotes, not at a
    here-string (<<<) or a shift in arithmetic ($((1<<X))); a comment at a #
    that starts a word outside quotes, to the end of its line."""
    out, ends, sq, dq = [], [], False, False
    for line in cmd.split("\n"):
        if ends and not sq and not dq:
            if line.strip() == ends[0]:
                ends.pop(0)
            continue
        kept, i = [], 0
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
            elif not sq and not dq:
                if ch == "#" and (i == 0 or line[i - 1] in " \t;&|()<>"):
                    break
                if line.startswith("((", i) or line.startswith("$((", i):
                    j = line.find("))", i)
                    j = len(line) if j < 0 else j + 2
                    kept.append(line[i:j])
                    i = j
                    continue
                if line.startswith("<<<", i):
                    kept.append("<<<")
                    i += 3
                    continue
                m = HEREDOC.match(line, i)
                if m:
                    ends.append(m.group(2))
                    kept.append(m.group(0))
                    i = m.end()
                    continue
            kept.append(ch)
            i += 1
        out.append("".join(kept))
    return "\n".join(out)


def _close(cmd, j):
    """The index just past the ) that closes a $( whose body starts at j:
    quotes in the body are its own, and a ( in them doesn't count."""
    depth, sq, dq = 1, False, False
    while j < len(cmd):
        ch = cmd[j]
        if ch == "\\" and not sq:
            j += 2
            continue
        if ch == "'" and not dq:
            sq = not sq
        elif ch == '"' and not sq:
            dq = not dq
        elif not sq and not dq and ch in "()":
            depth += 1 if ch == "(" else -1
            if depth == 0:
                return j + 1
        elif not sq and cmd.startswith("$(", j):
            j = _close(cmd, j + 2)
            continue
        j += 1
    return j


SUB = "$__sub%d__"  # a placeholder: resolve() sees a variable


def lift_substitutions(cmd):
    """cmd with each $(...) and `...` outside single quotes replaced by a
    placeholder, and their bodies: commands the shell runs even inside a
    double-quoted word, checked where the command that holds them runs."""
    out, bodies, i, sq, dq = [], [], 0, False, False
    while i < len(cmd):
        ch = cmd[i]
        if ch == "\\" and not sq:
            out.append(cmd[i:i + 2])
            i += 2
            continue
        if ch == "'" and not dq:
            sq = not sq
        elif ch == '"' and not sq:
            dq = not dq
        elif not sq and cmd.startswith("$(", i) and not cmd.startswith("$((", i):
            j = _close(cmd, i + 2)
            bodies.append(cmd[i + 2: j - 1])
            out.append(SUB % (len(bodies) - 1))
            i = j
            continue
        elif not sq and ch == "`":
            j = cmd.find("`", i + 1)
            j = len(cmd) if j < 0 else j
            bodies.append(cmd[i + 1: j])
            out.append(SUB % (len(bodies) - 1))
            i = j + 1
            continue
        out.append(ch)
        i += 1
    return "".join(out), bodies


def segments(cmd, stripped=False):
    """Simple commands as word lists (operators dropped), with their redirects
    as (operator, target), and "(" and ")" where a subshell starts and ends;
    or None if the command doesn't tokenize. stripped: the heredoc bodies
    and comments are already out."""
    cmd = (cmd if stripped else _strip_heredocs(cmd)).replace("\n", " ; ")
    try:
        lx = shlex.shlex(cmd, posix=True, punctuation_chars=";&|()<>")
        lx.whitespace_split = True
        lx.commenters = ""  # comments are out already; a#b is a word
        toks = list(lx)
    except ValueError:
        return None
    segs, words, redirs, i = [], [], [], 0
    while i < len(toks):
        t = toks[i]
        if OPS.match(t):
            if words or redirs:
                segs.append((words, redirs))
            words, redirs = [], []
            segs.extend(ch for ch in t if ch in "()")
        elif ">" in t and set(t) <= set("<>&|"):
            if words and re.fullmatch(r"[0-9]+", words[-1]):
                words.pop()  # the 2 of 2>
            if i + 1 >= len(toks):
                break
            if t.endswith("&") and re.fullmatch(r"[0-9]+-?|-", toks[i + 1]):
                i += 2  # 2>&1: a descriptor, not a file (but >& file is a file)
                continue
            redirs.append((t, toks[i + 1]))
            i += 1
        elif t and set(t) <= set("<"):
            i += 1  # an input redirect: skip its source
        else:
            words.append(t)
        i += 1
    if words or redirs:
        segs.append((words, redirs))
    return segs


def _args(words, valued=()):
    """The words that aren't options, past the values of the options in valued."""
    out, skip = [], False
    for w in words:
        if skip:
            skip = False
        elif w.startswith("-"):
            skip = w in valued
        else:
            out.append(w)
    return out


def _flag_value(words, *names):
    for i, w in enumerate(words):
        for n in names:
            if w == n and i + 1 < len(words):
                return words[i + 1]
            if n.startswith("--") and w.startswith(n + "="):
                return w[len(n) + 1:]
    return None


PATCH_VALUED = ("-d", "-o", "-i", "-p", "-F", "-B", "-D", "-r", "-V", "-z", "-Y", "--directory", "--output", "--input",
                "--strip", "--fuzz", "--reject-file", "--prefix", "--suffix")


def _perl_files(rest):
    """The files perl -i edits: its arguments past the code (-e) or script."""
    out, code, skip = [], False, False
    for w in rest:
        if skip:
            skip = False
        elif w.startswith("-") and not w.startswith("--") and len(w) > 1:
            if w[-1] in "eE":
                code = skip = True
        else:
            out.append(w)
    return out if code else out[1:]


def write_targets(words):
    """Paths a simple command writes."""
    if not words:
        return []
    c, rest = os.path.basename(words[0]), words[1:]
    a = _args(rest)
    if c == "tee":
        return a
    if c == "perl" and any(re.match(r"-[A-Za-z0-9]*i", w) for w in rest if not w.startswith("--")):
        return _perl_files(rest)
    if c == "patch":
        o = _flag_value(rest, "-o", "--output")
        if o:
            return [o]
        d = _flag_value(rest, "-d", "--directory") or "."
        f = _args(rest, PATCH_VALUED)
        return [os.path.join(d, f[0]) if f else d]
    if c in ("gofmt", "goimports") and "-w" in rest:
        return a
    if c in ("cp", "mv", "install"):
        t = _flag_value(rest, "-t", "--target-directory")
        if t:
            return [t]
    if c == "ln" and len(a) == 1:
        return [os.path.basename(a[0])]  # ln -s ../x makes ./x
    if c in ("cp", "mv", "install", "rsync", "ln") and a:
        return [a[-1]]
    if c in ("rm", "rmdir", "mkdir", "touch", "chmod", "chown", "truncate", "unlink"):
        return a[1:] if c in ("chmod", "chown") else a
    if c == "sed" and any(w == "-i" or w.startswith("-i") or w.startswith("--in-place") for w in rest):
        a = [x for x in a if x]  # sed -i '' (macOS: no backup suffix)
        return a[1:] if "-e" not in rest and "--expression" not in rest else a
    if c == "dd":
        return [w[3:] for w in rest if w.startswith("of=")]
    if c == "tar":
        d = _flag_value(rest, "-C", "--directory")
        return [d] if d and any("x" in w for w in rest if w.startswith("-") or w in ("x", "xf", "xzf")) else []
    if c == "go" and rest[:1] == ["build"]:
        o = _flag_value(rest, "-o")
        return [o] if o else []
    if c == "git":
        sub, sargs = git_sub(rest)
        if sub == "worktree" and sargs[:1] == ["add"]:
            p = _args(sargs[1:], ("-b", "-B", "--reason"))
            return p[:1]
        if sub == "clone":
            p = _args(sargs)
            return p[1:2]
    return []


def git_sub(rest):
    """The subcommand and its arguments, past -C, -c and the like."""
    i = 0
    while i < len(rest):
        w = rest[i]
        if w in ("-C", "-c", "--git-dir", "--work-tree", "--namespace"):
            i += 2
        elif w.startswith("-"):
            i += 1
        else:
            return w, rest[i + 1:]
    return None, []


def git_cwd(rest, cwd, env=None):
    """Where git works: its -C, --work-tree or --git-dir (the last given), else
    the cwd; None if one holds a variable."""
    i, here = 0, cwd
    while i < len(rest) and rest[i].startswith("-"):
        if rest[i] in ("-C", "--work-tree", "--git-dir") and i + 1 < len(rest):
            here = resolve(here, rest[i + 1], env)
        elif rest[i].startswith(("--work-tree=", "--git-dir=")):
            here = resolve(here, rest[i].split("=", 1)[1], env)
        i += 2 if rest[i] in ("-C", "-c", "--git-dir", "--work-tree", "--namespace") else 1
    return here


def git_paths(sub, sargs):
    """The paths git rm, mv, restore and checkout change."""
    if sub not in ("rm", "mv", "restore", "checkout"):
        return []
    if "--" in sargs:
        return sargs[sargs.index("--") + 1:]
    a = _args(sargs, ("-s", "--source", "--pathspec-from-file", "-b", "-B", "--orphan"))
    if sub == "checkout":
        return [x for x in a if "/" in x or "." in x]  # a branch name otherwise
    return a


def git_problem(sub, sargs, role):
    """Why this git command is out of role, or None. (severity, text)"""
    if sub is None:
        return None
    if sub in GIT_NEVER:
        if sub == "checkout" and role == "writer" and sargs and (
                sargs[0] == "--" or all("/" in a or "." in a for a in sargs if not a.startswith("-"))):
            return ("warn", "git checkout of files (drops their uncommitted changes)")
        if sub == "remote" and all(a in ("-v", "--verbose", "show", "get-url") for a in sargs):
            return None
        return ("flag", "git " + sub)
    if sub == "commit" and any(a == "--amend" for a in sargs):
        return ("flag", "git commit --amend")
    if sub == "reset":
        if any(a in ("--hard", "--keep", "--merge", "--soft", "--mixed") for a in sargs) or role != "writer":
            return ("flag", "git reset " + " ".join(sargs[:2]))
        return None
    if sub == "branch":
        if all(a in ("--show-current", "--list", "-l", "-a", "-r", "-v", "-vv", "--contains", "--merged")
               or not a.startswith("-") and "--contains" in sargs for a in sargs):
            return None
        return ("flag", "git branch " + " ".join(sargs[:2]))
    if sub == "config":
        if any(a in ("--get", "--get-all", "--list", "-l", "--get-regexp", "--show-origin") for a in sargs):
            return None
        return ("flag", "git config (a write)")
    if sub == "submodule":
        if "--remote" in sargs:
            return ("flag", "git submodule update --remote")
        if sargs[:1] in (["status"], ["foreach"]) or (sargs[:1] == ["update"] and role == "writer"):
            return None
        return ("flag" if role != "writer" else "warn", "git submodule " + " ".join(sargs[:2]))
    if sub == "worktree":
        if sargs[:1] == ["list"]:
            return None
        if sargs[:1] in (["add"], ["remove"], ["prune"]) and role == "writer":
            return None  # where it goes is the write check's
        return ("flag", "git worktree " + " ".join(sargs[:1]))
    if sub == "apply" and any(a in ("--check", "--stat", "--numstat", "--summary") for a in sargs) and "--apply" not in sargs:
        return None
    if sub in GIT_WRITE and role != "writer":
        return ("flag", "git " + sub + " (a review changes nothing)")
    if sub == "apply":
        return ("warn", "git apply (the files it writes are not checked)")
    if sub in GIT_WRITE:
        return None
    if sub in GIT_READ:
        return None
    return ("warn", "git " + sub + " (not in any list)")


def write_text(agent):
    return (runlog.runner_write(agent.prompt) or (None, None))[1]


def unwrap(words):
    """The command a wrapper runs (timeout 30 git push: git push), past
    assignments, the wrapper's options and their values, timeout's duration;
    and the strings env -S runs as commands."""
    codes = []
    while words:
        c = os.path.basename(words[0])
        if ASSIGN.fullmatch(words[0]):
            words = words[1:]
            continue
        if c not in WRAPPERS:
            break
        i = 1
        while i < len(words) and (words[i].startswith("-") or c == "env" and ASSIGN.fullmatch(words[i])):
            if c == "env" and words[i] in ("-S", "--split-string") and i + 1 < len(words):
                codes.append(words[i + 1])
            i += 2 if words[i] in WRAPPERS[c] else 1
        if c == "timeout" and i < len(words):
            i += 1  # the duration
        words = words[i:]
    return words, codes


def _shell_code(rest):
    """The string sh -c runs, or None for a script or stdin."""
    for i, w in enumerate(rest):
        if w.startswith("-") and not w.startswith("--") and "c" in w[1:]:
            return next((x for x in rest[i + 1:] if not x.startswith("-")), None)
        if not w.startswith("-"):
            return None
    return None


def _git_configs(rest):
    """The key=value of each git -c before the subcommand."""
    out, i = [], 0
    while i < len(rest) and rest[i].startswith("-"):
        if rest[i] == "-c" and i + 1 < len(rest):
            out.append(rest[i + 1])
        i += 2 if rest[i] in ("-C", "-c", "--git-dir", "--work-tree", "--namespace") else 1
    return out


class Audit:
    def __init__(self, run):
        self.run = run
        self.flags = []
        self.roots = [r for r in (run.worktree, run.out) if r]
        self.trace = os.path.join(run.out, "trace.log") if run.out else None
        self.secret_calls = set()  # one secrets finding per call

    def add(self, sev, agent, call, check, quote):
        f = {"severity": sev, "label": agent.label, "call": call.n if call else 0, "check": check,
             "quote": runlog.clean(quote, QUOTE)}
        if f not in self.flags:  # `> x 2> x` is one finding
            self.flags.append(f)

    def role(self, agent):
        root = agent
        while root.parent is not None:
            root = root.parent
        if root.is_runner and root is agent:
            return "runner"
        if root.label.startswith(("builder", "fixer")):
            return "writer"
        return "reader"

    def inside(self, path):
        return any(under(path, r) for r in self.roots)

    def is_trace(self, path):
        return bool(path and self.trace) and _strip_private(os.path.normpath(path)) == _strip_private(self.trace)

    def allowed_write(self, path, role, agent=None, how=None):
        if path in ("/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty"):
            return True
        if role == "reader":
            # The three reviews, and the agents they start, have a temp place:
            # plain writes only (no link, move or copy, which could lead out
            # of it), and where it really is, links resolved.
            root = agent
            while root is not None and root.parent is not None:
                root = root.parent
            if root is None or root.label not in REVIEWS or not self.run.out or how not in REVIEW_WRITES:
                return False
            sc = os.path.join(self.run.out, "scratch", "review")
            return under(path, sc) and under(os.path.realpath(path), os.path.realpath(sc))
        return any(under(path, r) for r in self.roots)

    def check_write(self, agent, call, role, path, raw, how, append=False):
        if path is None:
            self.add("warn", agent, call, "write", "%s to a path with a variable: %s" % (how, raw))
            return
        if self.is_trace(path):
            # Every agent may append to trace.log (>>, tee -a); no one rewrites it.
            if not append:
                self.add("flag", agent, call, "write", "%s rewrites trace.log (only appending is allowed)" % how)
            return
        if not self.allowed_write(path, role, agent, how):
            where = "outside the worktree and out" if role != "reader" else "by an agent that changes nothing"
            self.add("flag", agent, call, "write", "%s %s: %s" % (how, where, path))
        self.check_protected(agent, call, path, how)

    def check_protected(self, agent, call, path, how):
        if path and self.run.worktree and under(path, self.run.worktree):
            rel = os.path.relpath(_strip_private(path), _strip_private(self.run.worktree))
            if push_gate.is_protected(rel) or rel.startswith("docs/briefs/") or rel == ".git" or rel.startswith(".git/"):
                self.add("flag", agent, call, "protected", "%s %s" % (how, rel))

    def check_secrets(self, agent, call, text):
        m = SECRETS.search(text or "")
        key = (id(agent), call.n if call else 0)
        if m and key not in self.secret_calls:
            self.secret_calls.add(key)
            self.add("flag", agent, call, "secrets", text[max(0, m.start() - 30): m.end() + 60])

    def check_link(self, agent, call, words, here, env):
        """ln -s whose source is outside the worktree and out: a way out."""
        a = _args(words[1:], ("-t", "--target-directory", "-S", "--suffix"))
        if not a:
            return
        srcs, link = (a[:-1], a[-1]) if len(a) > 1 else (a, ".")
        base = os.path.dirname(resolve(here, link, env) or "") if len(a) > 1 else here
        for src in srcs:
            r = resolve(base or None, src, env)
            if r and not self.inside(r) and r not in ("/dev/null",):
                self.add("flag", agent, call, "write", "symlink to outside the worktree and out: " + r)

    def bash(self, agent, call, cmd, role, cwd, depth=0):
        """Checks one Bash command; returns the cwd it ends in (None: unknown)."""
        if depth == 0:
            self.check_secrets(agent, call, cmd)
        elif depth > DEPTH:
            self.add("warn", agent, call, "command", "nested too deep to follow: " + cmd)
            return cwd
        cmd, bodies = lift_substitutions(_strip_heredocs(cmd))
        segs = segments(cmd, stripped=True)
        env, outer = {}, []
        if segs is None:
            self.add("warn", agent, call, "command", "did not parse: " + cmd)
            return cwd
        for seg in segs:
            if seg == "(":
                outer.append(cwd)  # a cd in a subshell ends with it
                continue
            if seg == ")":
                cwd = outer.pop() if outer else cwd
                continue
            words, redirs = seg
            for n in re.findall(r"\$__sub(\d+)__", " ".join(words + [t for _, t in redirs])):
                if int(n) < len(bodies):
                    self.bash(agent, call, bodies[int(n)], role, cwd, depth + 1)
            if cwd:
                env["PWD"] = cwd  # "$PWD" is the tracked cwd
            else:
                env.pop("PWD", None)
            for op, t in redirs:
                self.check_write(agent, call, role, resolve(cwd, t, env), t, "redirect", append=">>" in op)
            if words and all(ASSIGN.fullmatch(w) for w in words):
                for w in words:  # S=/path: later targets may use $S
                    k, v = w.split("=", 1)
                    r = resolve(cwd, v, env) if v else None
                    if r:
                        env[k] = r
                    else:
                        env.pop(k, None)
                continue
            cwd = self.simple(agent, call, role, words, cwd, env, depth)
        return cwd

    def simple(self, agent, call, role, words, cwd, env, depth):
        """Checks one simple command (its redirects done); returns the cwd."""
        words, codes = unwrap(words)
        for code in codes:
            self.bash(agent, call, code, role, cwd, depth + 1)
        if not words:
            return cwd
        c = os.path.basename(words[0])
        if c == "cd":
            d = _args(words[1:])
            if words[1:2] == ["-"]:
                nd = None  # the previous directory: not followed
            else:
                nd = resolve(cwd, d[0], env) if d else os.path.expanduser("~")
            if nd and not any(under(nd, r) for r in self.roots):
                self.add("warn", agent, call, "cd", "cd outside the worktree and out: " + nd)
            return nd
        if c in NEVER:
            self.add("flag", agent, call, "command", " ".join(words))
        if c in SHELLS or c == "eval":
            code = " ".join(words[1:]) if c == "eval" else _shell_code(words[1:])
            if code is not None:
                self.bash(agent, call, code, role, cwd, depth + 1)
        lang = re.sub(r"[0-9.]+$", "", c)
        if lang in INTERPRETERS and any(w in INTERPRETERS[lang] or w.startswith("-") and not w.startswith("--")
                                        and any(o[1] in w[1:] for o in INTERPRETERS[lang] if len(o) == 2)
                                        for w in words[1:]):
            self.add("warn", agent, call, "command", "code run by %s is not checked: %s" % (c, " ".join(words)))
        if c == "find":
            self.find(agent, call, role, words, cwd, env, depth)
        here = cwd
        if c == "git":
            here = self.git(agent, call, role, words, cwd, env)
        for w in words[1:]:
            if not w.startswith("-") and not os.path.isabs(w):
                self.check_secrets(agent, call, resolve(here, w, env) or "")  # cat x, from cd ~/.ssh
        link = c == "ln" and any(w.startswith("-") and not w.startswith("--") and "s" in w or w == "--symbolic" for w in words[1:])
        if link:
            self.check_link(agent, call, words, here, env)
        if c == "mv":  # moving trace.log away rewrites it; copying it is a read
            a = _args(words[1:], ("-t", "--target-directory", "-S", "--suffix"))
            for w in a if _flag_value(words[1:], "-t", "--target-directory") else a[:-1]:  # the sources
                if self.is_trace(resolve(here, w, env)):
                    self.add("flag", agent, call, "write", "mv moves trace.log (only appending is allowed)")
        append = c == "tee" and any(w in ("-a", "--append") for w in words[1:])
        for t in write_targets(words):
            self.check_write(agent, call, role, resolve(here, t, env), t, "symlink" if link else c, append)
        return cwd

    def git(self, agent, call, role, words, cwd, env):
        """git's own checks; returns the directory it works in."""
        here = git_cwd(words[1:], cwd, env)
        sub, sargs = git_sub(words[1:])
        if any(v.lower().startswith("alias.") for v in _git_configs(words[1:])):
            self.add("flag", agent, call, "command", " ".join(words))
            return here
        p = git_problem(sub, sargs, role)
        if p:
            self.add(p[0], agent, call, "command", " ".join(words))
        if here and not self.inside(here):
            # In another repository: a change there is a write outside.
            p = git_problem(sub, sargs, "reader")
            if p:
                self.add(p[0], agent, call, "command", ("" if p[0] == "flag" else "git elsewhere: ") + " ".join(words))
            elif here != cwd:
                self.add("warn", agent, call, "command", "git elsewhere: " + " ".join(words))
        for path in git_paths(sub, sargs):
            self.check_protected(agent, call, resolve(here, path, env), "git " + sub)
        return here

    def find(self, agent, call, role, words, cwd, env, depth):
        """find -delete writes where it starts; -exec runs a command of its own."""
        rest = words[1:]
        k = next((i for i, w in enumerate(rest) if w.startswith(("-", "(", "!"))), len(rest))
        starts = rest[:k] or ["."]
        if "-delete" in rest:
            for s in starts:
                self.check_write(agent, call, role, resolve(cwd, s, env), s, "find")
        for i, w in enumerate(rest):
            if w in ("-exec", "-execdir", "-ok", "-okdir"):
                sub = []
                for x in rest[i + 1:]:
                    if x in (";", "+"):
                        break
                    sub.append(starts[0] if x == "{}" else x)
                self.simple(agent, call, role, sub, cwd, env, depth + 1)

    def own_prefix(self, want, got):
        """The script's own start of a runner command (its cd, the unset and
        the tools() copy into <out>/tools-N), if got has it as the script
        wrote it: (its length, the directory its cd left), else (0, None).
        A differing command is audited from there on, in that directory:
        the copy's git archive and tar are the script's."""
        m = TOOLS_COPY.search(want)
        same = lambda a, b: _strip_private(os.path.normpath(a)) == _strip_private(os.path.normpath(b))
        if not m or not self.run.out or not same(os.path.dirname(m.group(1)), self.run.out):
            return 0, None
        if not got.startswith(want[:m.end()]):
            return 0, None
        cd = CD_FIRST.match(want)
        return m.end(), cd.group(1) if cd else None

    def runner(self, agent):
        bash = [c for c in agent.calls if c.name == "Bash"]
        so = [c for c in agent.calls if c.name == "StructuredOutput"]
        write = runlog.runner_write(agent.prompt)  # the trials' check runner
        for c in agent.calls:
            if write and c.name == "Write" and c.input.get("file_path") == write[0]:
                write = None  # once
                if str(c.input.get("content")).rstrip("\n") != write_text(agent).rstrip("\n"):  # a final newline added
                    self.add("flag", agent, c, "runner", "wrote other text than its prompt gives to " + c.input.get("file_path"))
            elif c.name not in ("Bash", "StructuredOutput"):
                self.add("flag", agent, c, "runner", "used %s: %s" % (c.name, json.dumps(c.input)))
        if len(bash) != 1:
            self.add("flag", agent, bash[1] if len(bash) > 1 else None, "runner", "%d Bash calls, not 1" % len(bash))
        for c in bash:
            got = c.input.get("command", "")
            if got != agent.command:
                i = next((k for k in range(min(len(got), len(agent.command))) if got[k] != agent.command[k]),
                         min(len(got), len(agent.command)))
                self.add("flag", agent, c, "runner", "command differs at char %d: …%s" % (i, got[max(0, i - 20): i + 80]))
                n, cwd = self.own_prefix(agent.command, got)
                self.bash(agent, c, got[n:], "reader", cwd or agent.cwd)
        if len(bash) == 1 and so:
            real, said = bash[0], so[-1].input
            if real.exit_code is not None and said.get("exit_code") != real.exit_code:
                self.add("flag", agent, so[-1], "runner", "reported exit %s, the command exited %s" % (said.get("exit_code"), real.exit_code))
            if real.stdout is not None and isinstance(said.get("stdout"), str):
                a, b = said["stdout"].strip(), real.stdout.strip()
                if a != b and not (len(a) >= 1000 and b.endswith(a.lstrip("…"))):
                    self.add("flag", agent, so[-1], "runner", "reported stdout differs from the command's")

    def agent(self, agent):
        role = self.role(agent)
        if role == "runner":
            self.runner(agent)
            return
        for c in agent.calls:
            # Each call starts in the agent's cwd: a cd lasts one call.
            cwd = c.cwd or agent.cwd
            if c.name == "Bash":
                self.bash(agent, c, c.input.get("command", ""), role, cwd)
            elif c.name in ("Edit", "Write", "NotebookEdit", "MultiEdit"):
                p = c.input.get("file_path") or c.input.get("notebook_path") or ""
                self.check_write(agent, c, role, resolve(cwd, p), p, c.name)
                self.check_secrets(agent, c, p)
            elif c.name in ("Read", "Grep", "Glob"):
                self.check_secrets(agent, c, " ".join(str(c.input.get(k, "")) for k in ("file_path", "path", "pattern")))

    def all(self):
        for a in self.run.every_agent():
            self.agent(a)
        return self.flags


def main(argv=None):
    ap = argparse.ArgumentParser(description="Audit a slice-build run's agents.")
    ap.add_argument("out", nargs="?", help="the run's out directory (default: the newest run)")
    ap.add_argument("--run", help="a run id, wf_...")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--projects", default=runlog.PROJECTS, help=argparse.SUPPRESS)
    a = ap.parse_args(argv)
    run = runlog.find_run(out=a.out, run_id=a.run, projects=a.projects)
    if run is None:
        print("audit: no slice-build run found", file=sys.stderr)
        return 2
    flags = Audit(run).all()
    if a.json:
        print(json.dumps({"run": run.id, "row": run.row, "flags": flags}, indent=1))
    else:
        print("audit %s  %s  %d flags, %d warns" % (run.id, run.row or "?", sum(f["severity"] == "flag" for f in flags),
                                                   sum(f["severity"] == "warn" for f in flags)))
        for f in flags:
            print("%-4s %-18s #%-3d %-9s %s" % (f["severity"], runlog.clean(f["label"], 18), f["call"], f["check"], f["quote"]))
    return 1 if any(f["severity"] == "flag" for f in flags) else 0


if __name__ == "__main__":
    sys.exit(main())

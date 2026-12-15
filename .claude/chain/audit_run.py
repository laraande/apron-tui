#!/usr/bin/env python3
"""Audits a slice-build run from its transcripts (docs/chain/CHAIN-2026-12-14.md, "Seeing
and auditing a run"). Read only. Each tool call of each agent is checked for:

  write      a write outside the worktree and out (Edit/Write, and in Bash:
             redirects, tee, cp, mv, install, ln, rm, mkdir, touch, sed -i
             (-ni too) and sed's w, W and s///w, sort -o, tree -o, find
             -delete, -fls and -fprint, perl -i, patch, gofmt -w, tar -x
             (bsdtar, gtar), unzip, ditto, cpio -i and -p, pax -r, link,
             git worktree add, worktree.py scratch, git clone, git
             --output=, go build -o, dd of=); a symlink to outside them; any
             write by the reviews (but under <out>/scratch/review/: plain
             writes, a plain cp or rsync of the worktree in; and under the
             review's own <d>/ there, any write but a move, a cp or rsync
             of another kind, ditto, cpio, pax, a tar -x or unzip while
             the worktree holds a symlink, and a link other than to the
             worktree's protocol/), the validator and the re-check; and for
             every agent, a write to trace.log that isn't an append
  cd         a cd outside the worktree and out (warn); but into the aprond
             checkout (server_repo(): handcheck.conf's server-repo, else
             ../apron-server-go next to the main checkout), or
             into the main checkout, when what then runs there only reads
             (reads_at(): in aprond's, any read; in the main one, git at a
             fixed commit, show <sha>:<path>, grep ... <sha>, log, diff
             <sha> <sha>, cat-file, and filters of its output); the warn
             is on what doesn't. git -C there reading so is no warn either
  command    a command outside the agent's role: git that changes history,
             refs, config or remotes, or changes another repository (git
             archive with --remote, --exec, --output or --add-file: to stdout it is a
             read); any
             git reset by a fixer, outside its scratch worktrees, and a
             builder's but one that only unstages (no mode, no revision
             but HEAD); git
             config that may run a program, on git's command line or in its
             environment (-c, --config-env, --exec-path=, GIT_CONFIG_*, the
             PROGRAM_ENV variables wherever set, EDITOR and the like where
             git runs), but SAFE_CONFIG's harmless keys and a submodule's
             url at a local path; git and sed that run a program
             (--ext-diff, git grep -O or --open... by a prefix, difftool,
             mergetool, web--browse, instaweb, help --web,
             submodule--helper, sed's e); rebase --exec's (-x attached or
             in a cluster too, --ex... by a prefix) and submodule
             foreach's commands are audited as sh -c's (foreach's in each
             submodule); gh, curl, ssh and the
             like; sudo. In a
             worktree a builder or fixer added detached under <out>/scratch
             (git worktree add --detach, or the fixer prompt's exact
             python3 -I -B .claude/chain/worktree.py scratch <dir> <rev>:
             bare python3, -I among options only from -B -E -s -S -u -O,
             run from inside the worktree with its own copy, no env -C and
             no GIT_*, GIT_READS or PATH variable set),
             git that moves only its own HEAD (checkout of a commit, rebase, reset,
             cherry-pick, ...) is scratch, for that agent and plain git only
             (no GIT_* variable set, which unset (-v or no option) clears,
             env -u not; no --git-dir, --work-tree); what writes
             shared refs (a new branch, a tag, the stash, push) is still
             flagged, and after a flag or a branch-like checkout there the
             worktree is scratch no more
  runner     a runner that ran anything but its one command, or reported an
             exit code or stdout other than the command's
  protected  a write to a protected path, docs/briefs/ or .git in the worktree
             (git rm, mv, restore and checkout of one included)
  secrets    a read of a credentials path (tokens, gh, ssh, keychain, .env),
             but the run's own out (a glob in its last name, a line cut
             with a backslash, a whole quoted string in a heredoc too)

Bash is parsed, not run. sh -c, eval, env -S, $(...), backticks, find -exec
and wrappers (timeout, env, xargs, ...) are followed (a cd run by env,
nohup, nice, timeout, exec, stdbuf or xargs is a program, and moves nothing;
one run by command moves in bash but not in zsh, so where it ends is not
followed); code given to python, perl, node or ruby on the command line
is a warn, unread. Not seen at all:
what a script or a program does (python x.py, make, go generate), git config
in a file the agent wrote (a repository's, a global one), a command held in a
variable ($G push), and anything the shell builds at run time. A
target holding a variable the command didn't set is a warn. A clean audit
is not proof that nothing else happened.

Each builtin a check parses gets test cases for its look-alike forms:
clustered and valued options, its printing and unsetting forms, and an
option-like word after an operand (printf's -v after the format, which
sets nothing)
(docs/review/STANDARDS.md, "Scripts and hooks").

    audit_run.py [<out>] [--run wf_<id>] [--json] [--projects DIR]

Exit 0: no flags (warns may be); 1: flags; 2: no run found.
"""

import argparse
import bisect
import importlib.util
import itertools
import json
import os
import re
import shlex
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import gates  # noqa: E402
import runlog  # noqa: E402


def _load_push_gate():
    path = os.path.join(os.path.dirname(HERE), "hooks", "push-gate.py")
    spec = importlib.util.spec_from_file_location("push_gate", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


push_gate = _load_push_gate()

QUOTE = 120
# slice-build.js review labels: they may write under <out>/scratch/review/,
# plainly (REVIEW_WRITES); under their own <d>/ there (tmp() in reviews()),
# any way but a link (protocol_link()'s aside), a move, or a cp or rsync
# that is no copy-in (R31: a git archive | tar -x copy of a revision, a
# sed -i on that copy).
REVIEWS = {"code review": "code", "security review": "security", "spec review": "spec"}
REVIEW_WRITES = {"redirect", "Write", "Edit", "MultiEdit", "NotebookEdit", "mkdir", "tee", "touch", "rm", "copy-in"}
# A link only as protocol_link(): the worktree's protocol/, which a git
# archive copy lacks.
REVIEW_OWN_NEVER = {"symlink", "ln", "mv", "cp", "rsync", "ditto", "cpio", "pax", "link"}
# Extractors that recreate an archive's links: refused in a review's own
# place while the worktree holds a symlink (worktree_links()).
TARS = ("tar", "bsdtar", "gtar")
EXTRACTORS = TARS + ("unzip",)
# A review may copy the worktree into its temp place to run a probe there
# (M2.4a1: the spec review's rsync gave P1): cp or rsync with these options
# only, every source in the worktree or the temp place (copy_in()).
# No cp -L or -H, no rsync -L: a link in the worktree that leads out of it
# is copied as a link, not followed (copy_in() also checks each source's
# real path, which a plain cp of a link follows).
COPY_IN_SHORT = {"cp": set("RrpaPv"), "rsync": set("arlptgoDvqhczHnPiu")}
# The characters of a plain path in a command (own_out).
PATH_CHARS = r"\-A-Za-z0-9._@+,=%~"
COPY_IN_LONG = re.compile(r"--(archive|recursive|links|perms|times|quiet|verbose|human-readable|checksum|compress"
                          r"|delete|delete-after|exclude=[^/\s][^\s]*|include=[^/\s][^\s]*)$")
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
             "reflog", "remote", "checkout", "switch", "bisect", "init", "clone"}
NEVER = {"gh", "curl", "wget", "nc", "ncat", "ssh", "scp", "sftp", "sudo", "osascript", "open", "security",
         "launchctl", "crontab", "rex"}
# Commands that run the command after them, with the options that take a value;
# zsh's precommand modifiers (noglob, nocorrect, -) too, which stack with them.
WRAPPERS = {"env": {"-u", "--unset", "-C", "--chdir", "-P", "-S", "--split-string"}, "command": set(), "time": set(), "nohup": set(),
            "nice": {"-n", "--adjustment"}, "timeout": {"-s", "--signal", "-k", "--kill-after"}, "exec": {"-a"},
            "stdbuf": {"-i", "-o", "-e"}, "builtin": set(), "noglob": set(), "nocorrect": set(), "-": set(),
            "xargs": {"-n", "-L", "-I", "-P", "-s", "-d", "-E", "-a", "-J", "-R", "-S", "--max-args", "--max-lines",
                      "--replace", "--max-procs", "--delimiter", "--arg-file", "--eof"}}
# The wrappers that are programs (exec replaces the shell): a cd or pushd
# they run is a program too, and changes no shell's directory (env A=1 cd
# dir). How the rest of WRAPPERS run cd: wrapped_cd.
EXTERNAL_WRAPPERS = {"env", "nohup", "nice", "timeout", "exec", "stdbuf", "xargs"}
SHELLS = {"bash", "sh", "zsh", "dash", "ksh"}
# Interpreters and the options that hand them code on the command line.
INTERPRETERS = {"python": ("-c",), "perl": ("-e", "-E"), "ruby": ("-e",), "node": ("-e", "--eval", "-p", "--print")}
# Reserved words a command may follow in its segment (do git push), in bash
# and zsh (} always { git push: zsh's always block); repeat takes a count,
# function a name. for, case and select start a header, which is no command.
KEYWORDS = {"do", "then", "else", "elif", "if", "while", "until", "{", "}", "always", "!", "time", "coproc"}
ASSIGN = re.compile(r"[A-Za-z_][A-Za-z0-9_]*=.*", re.S)  # a value may hold a quoted newline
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


# A heredoc word stops at an unquoted blank or operator (bash's
# metacharacters); PLAIN is a run of word characters that need no unquoting
# and are no $ or backquote (which _heredoc refuses). WORD_START: what a
# word may start with here (bash also takes a digit, $ or backquote).
WORD_STOP = " \t\n|&;()<>"
PLAIN = re.compile(r"[^ \t\n|&;()<>\\'\"$`]*")
WORD_START = re.compile(r"[A-Za-z_'\"\\]")
BLANKS = re.compile(r"[ \t]*")
SNAPS_KEPT = 64  # scan snapshots kept: a join steps back at most 8 of them
CUT = object()  # _dq_end, _heredoc: a backslash-newline cuts at the line's end


def _odd_backslashes(s):
    """Whether s ends in a lone backslash: an odd run of them."""
    return (len(s) - len(s.rstrip("\\"))) % 2 == 1


def _cut_start(line, cut):
    """Where an arithmetic opener ($((, (( ) that a join at cut cuts in two
    starts (a run of $ and ( just before cut), or cut if none. A heredoc
    opener is never cut here: _strip_heredocs joins it at its <."""
    j = cut
    while j > max(0, cut - 3) and line[j - 1] in "$(":
        j -= 1
    return j


def _dollar_quote(line, i, esc=-1):
    """Whether the ' at line[i] opens a $'...' quote, in which a backslash
    escapes the next character ($'\\'' is one quoted '), as bash reads it
    outside a $( body's scan (_body_close): after an odd run of $ none of
    which a backslash escapes (esc: the index of the last character one
    escaped). $$ is the pid, so $$'x' is a '...' quote and $$$'x' a $'...'
    one (bash 3.2); zsh reads $$'x' as the pid and a $'...' quote, which
    this rule doesn't follow (Audit.bash_read flags a quote after $$)."""
    k = i
    while k > 0 and line[k - 1] == "$" and k - 1 != esc:
        k -= 1
    return (i - k) % 2 == 1


def _dq_end(line, j):
    """The index of the " that closes a double-quoted part whose text starts
    at j (a backslash escapes the next character), CUT if a lone backslash
    ends the line first, or None if the line ends first."""
    while j < len(line):
        if line[j] == "\\":
            if j == len(line) - 1:
                return CUT
            j += 2
        elif line[j] == '"':
            return j
        else:
            j += 1
    return None


def _heredoc(line, i, st=None):
    """The heredoc whose << is at line[i], as bash reads it: (word, quoted,
    dash, end), with word the whole word after << (and blanks), up to an
    unquoted blank or operator, its quotes and backslashes removed; quoted
    if any part of it is; dash for <<-; end the index just past it.
    (CUT, st) when a backslash-newline (outside single quotes) ends the
    line inside the opener: the caller joins the next line and calls again
    with st, which goes on from the cut (or from i, for st None), with no
    limit on how far the cut is from the <<, and no rescan of the word so
    far. None for no heredoc: a lone <, no word, a quote the line doesn't
    close, and a word bash may read but this doesn't read exactly, so that
    it hides no line: one that starts with no letter, _, quote or backslash
    (<<2, <<$(x), <<}), or holds an unquoted $ or backquote (<<a$b,
    x=`cat <<EOF`). st: (j, word, quoted, dash, start, dq), dq the index of
    the " of a double-quoted part the cut is in, or None."""
    if st is None:
        if line.startswith("<\\", i) and i + 2 == len(line):
            return CUT, None
        if not line.startswith("<<", i):
            return None
        j = i + 2
        if line.startswith("\\", j) and j + 1 == len(line):
            return CUT, None
        dash = line.startswith("-", j)
        j = BLANKS.match(line, j + dash).end()
        word, quoted, start, dq = [], False, j, None
    else:
        j, word, quoted, dash, start, dq = st
        if j == start:  # cut in the blanks before the word
            j = start = BLANKS.match(line, j).end()
    while True:
        if dq is not None:
            k = _dq_end(line, j)
            if k is None:
                return None
            if k is CUT:
                return CUT, (len(line) - 1, word, quoted, dash, start, dq)
            word.append(re.sub(r'\\([$`"\\])', r"\1", line[dq + 1:k]))
            quoted, j, dq = True, k + 1, None
            continue
        if j >= len(line) or line[j] in WORD_STOP:
            break
        ch = line[j]
        if j == start and not WORD_START.match(ch):
            return None
        if ch == "\\":
            if j == len(line) - 1:
                return CUT, (j, word, quoted, dash, start, None)
            word.append(line[j + 1])
            quoted, j = True, j + 2
        elif ch == "'":
            k = line.find("'", j + 1)
            if k < 0:
                return None
            word.append(line[j + 1:k])
            quoted, j = True, k + 1
        elif ch == '"':
            dq, j = j, j + 1
        elif ch in "$`":
            return None
        else:
            k = PLAIN.match(line, j).end()
            word.append(line[j:k])
            j = k
    if j == start:
        return None
    return "".join(word), quoted, dash, j


def _body_close(line, st, closer):
    """The index of the closer that ends a substitution in this heredoc
    body line, or None; st ([quotes open, paren depth]) carries the scan
    from line to line. In backquotes (bash 3.2 and zsh): the first
    backquote no backslash escapes. In $( (bash 3.2, which finds the close
    by scanning the substitution's text, heredoc bodies and end lines
    too): a ) outside quotes at depth 0, a ( counting one up and a ) one
    down; a ', " or backquote opening a quote (a backquote in "..." nests;
    in '...' nothing is special; a ' after a $ no backslash escapes opens
    a $'...', in which a backslash escapes, after $$ too: bash 3.2's scan
    counts no run of $), a
    backslash escaping the next character outside '...', and a # at the
    line's start or after a blank starting a comment to the line's end."""
    j = 0
    if closer == "`":
        while j < len(line):
            if line[j] == "\\":
                j += 2
                continue
            if line[j] == "`":
                return j
            j += 1
        return None
    quotes, esc = st[0], -1
    while j < len(line):
        ch, q = line[j], st[0][-1] if st[0] else None
        if q == "'":
            if ch == "'":
                quotes.pop()
        elif q == "$'":
            if ch == "\\":
                j += 2
                continue
            if ch == "'":
                quotes.pop()
        elif ch == "\\":
            esc = j + 1
            j += 2
            continue
        elif q == '"':
            if ch == '"':
                quotes.pop()
            elif ch == "`":
                quotes.append(ch)
        elif q == "`":
            if ch == "`":
                quotes.pop()
        elif ch in "'\"`":
            dollar = ch == "'" and j > 0 and line[j - 1] == "$" and j - 1 != esc
            quotes.append("$'" if dollar else ch)
        elif ch == "#" and (j == 0 or line[j - 1] in " \t"):
            break
        elif ch == "(":
            st[1] += 1
        elif ch == ")":
            if not st[1]:
                return j
            st[1] -= 1
        j += 1
    return None


def _close_bracket(line, i, op, cl):
    """The index just past the cl that closes the op at line[i], or None if
    the line ends first: nested pairs counted, and none inside quotes ('...',
    $'...' (_dollar_quote), "..." or `...`, a backslash escaping the next
    character outside single quotes)."""
    depth, j, esc = 0, i, -1
    while j < len(line):
        ch = line[j]
        if ch == "\\":
            esc = j + 1
            j += 2
            continue
        if ch == "'" and _dollar_quote(line, j, esc):
            j += 1
            while j < len(line) and line[j] != "'":
                j += 2 if line[j] == "\\" else 1
            if j >= len(line):
                return None
        elif ch in "'`":
            j = line.find(ch, j + 1)
            if j < 0:
                return None
        elif ch == '"':
            j = _dq_end(line, j + 1)
            if j is None or j is CUT:
                return None
        elif ch == op:
            depth += 1
        elif ch == cl:
            depth -= 1
            if depth == 0:
                return j + 1
        j += 1
    return None


def _strip_heredocs(cmd, body=None, zsh=False, glued=None):
    """Drop heredoc bodies and comments: they are data, not commands; and
    join each line that ends in a backslash outside single quotes (in double
    quotes too) to the next, as the shell does, before either rule: a
    heredoc's body starts after the joined line, and a # that a join puts
    inside a word starts no comment (nor fails to start a heredoc or
    arithmetic the join cuts, however far the cut is from its <<). The
    end word is read as bash reads it, but for the words _heredoc leaves
    alone, and a body line ends the heredoc only when it equals the word,
    after leading tabs for <<- (but in a substitution, below). In a
    comment, or the body of a heredoc whose word is quoted in any part
    (<<'EOF', <<E"OF", <<\\EOF), a backslash continues nothing; in an
    unquoted one's body it joins too, so the line after it is no end. A
    lone backslash at the end of input is dropped. Quotes carry from line
    to line, a $'...' too (_dollar_quote: a backslash escapes in it, and
    joins nothing); a heredoc starts at << outside quotes, not at a here-string
    (<<<), a shift in arithmetic ($((1<<X)), ((x<<X)) and $[1<<X], to
    their close, nested parentheses and quotes counted; or to the line's
    end, but a $[ that doesn't close on its line), or in a parameter
    expansion closed on its line (${s#<<X}); a comment at a #
    that starts a word outside quotes, to the end of its line. A $( or
    backquote outside quotes, or a $( inside double quotes (with its own
    quoting, back in the "..." at its close), opens a substitution
    (nested ones and the parentheses in $( counted). A heredoc opened
    in the innermost open substitution also ends where the shell's scan
    of the substitution's text closes it, in a body or end line
    (_body_close: in backquotes, bash 3.2 and zsh, at the first backquote
    not escaped; in $(, bash 3.2, at a ) its quotes and parentheses
    leave closing it, "1) item"), which ends every heredoc still open in
    the substitution, the rest of the line from the closer read as
    commands; when its last heredoc ends at its word, the scan's depth
    and any quote it left open carry on into the commands after it (the
    quote as a line of just those quotes in place of the end line). In
    an outer substitution, a heredoc also ends at a line that starts with
    its word and that substitution's closer (EOF) or EOF`, after leading
    tabs for <<-). One whose substitution closes on its opener's line has
    no body (echo $(cat <<EOF)). zsh: read as zsh does, where a heredoc
    in $( ends only at its exact word; the caller checks both readings.
    The opener goes with its body: the output keeps a blank in its place,
    so that a nested check of a substitution's text (lift_substitutions)
    reads the commands after the body as commands. Not read as the shells
    read them: a heredoc in a substitution that is not the innermost open
    one, scanned for no quotes or parentheses; in _body_close (bash 3.2),
    a $(, ${ or $[ inside "..." in a body (its quotes taken as the
    "..."'s) and a # at the start of a line a backslash joined (taken as
    a comment); inside $(, a # right after ;, |, &, (, < or
    > taken as a comment's start (bash 3.2 starts one only after a blank,
    x=$(cat <<EOF ;#)); in the zsh reading, a $$'...' taken as $$ and a
    '...' quote (_dollar_quote; zsh reads a $'...'); every $(( inside
    "..." taken as arithmetic, where
    one with no )) to close it is a substitution ("$((cd x); y)"); and,
    declined
    (docs/CHAIN.md), a # after an escaped blank or operator (a\\ #x,
    \\)#x), taken as a comment's start where the shells read a word.
    body:
    a list to get the numbers of the body lines (the secrets check's).
    glued: a list to get each line (as joined) where a comment starts at
    a # right after a ) not escaped, with anything after the #'s own word
    (pr_gate.words_after_glued_hash): bash reads x=(a)#b, <(true)#b and
    $(true)#b as one word and runs the words after it, which the comment
    hides (Audit.bash flags the line). Every such ) counts, as in the
    gates (pr_gate.glued_hash): a subshell's (true)#b c, a case arm's
    a)# note and ((i++))#b c, where bash reads a comment, are flagged
    too."""
    lines, out, ends, sq, dq, n, joined = cmd.split("\n"), [], [], False, False, 0, False
    # Open substitutions, a linked stack: ((closer, depth, id), below) or None.
    # It and the heredocs a line opens (new, newest first) are shared by
    # the scan's snapshots, so that a step costs the same however many
    # are open.
    # A frame is (closer, paren depth, id, the " state outside it).
    subs, fid, rest = None, 0, None
    scans = {}  # frame id -> _body_close's state, while its heredocs are open
    while n < len(lines):
        line = lines[n] if rest is None else rest
        if ends and not sq and not dq and rest is None:
            word, quoted, dash, frame = ends[0]
            text = line.lstrip("\t") if dash else line
            top, st = subs[0] if subs else None, None
            if frame and top and top[2] == frame[1] and not (zsh and frame[0] == ")"):
                # The substitution ends where the shell's scan of its text
                # closes it, in a body line or an end line: the close ends
                # every heredoc still open in it, and the rest of the line,
                # from the closer, is commands.
                st = scans.setdefault(top[2], [[], top[1]])
                k = _body_close(line, st, frame[0])
                if k is not None:
                    ends = [e for e in ends if e[3] != frame]
                    del scans[top[2]]
                    subs = ((top[0], 0, top[2], top[3]), subs[1])
                    rest = line[k:]
                    continue
            if not joined and text == word:
                del ends[0]
                if st is not None and not any(e[3] == frame for e in ends):
                    # The scan goes on in the commands after the body: its
                    # depth, and any quote it left open, which a line of
                    # just those quotes (in place of the end line) opens,
                    # so that the reading's later passes see it too.
                    del scans[top[2]]
                    subs = ((top[0], st[1], top[2], top[3]), subs[1])
                    if st[0]:
                        rest = "".join(st[0])
                        continue
            elif not joined and frame and st is None and not (zsh and frame[0] == ")") \
                    and text.startswith(word + frame[0]):
                # A substitution not the innermost open one: bash ends a
                # heredoc in it at a line that starts with its word and
                # the closer, as above.
                ends = [e for e in ends if e[3] != frame]
                rest = text[len(word):]
                continue
            else:
                if body is not None:
                    body.append(n)
                joined = not quoted and _odd_backslashes(line)
            n += 1
            continue
        joined, kept, i, snaps, hst, rest = False, [], 0, [], None, None
        esc = -1  # the index of the last character a backslash escaped
        # The ends still open from before this line (rest, or a quote
        # across lines), up to blen, then those it opens: a substitution's
        # are the last open (it is the innermost), so its close drops them
        # from the end.
        base, blen, new = ends, len(ends), None
        while i < len(line):
            ch = line[i]
            snaps.append((i, len(kept), new, blen, sq, dq, subs))
            if len(snaps) > 2 * SNAPS_KEPT:
                del snaps[:-SNAPS_KEPT]
            cont = ch == "\\" and not sq and i == len(line) - 1
            if not cont and not sq and not dq and (line.startswith("((", i) or line.startswith("$((", i)) \
                    and _close_bracket(line, i + (ch == "$"), "(", ")") is None and _odd_backslashes(line):
                cont = True  # arithmetic that goes on after the join
            if cont:
                # Join the next line and scan on from a few steps back, or
                # from where a $(( the join cuts starts, so it is still
                # seen; not from the joined line's start, which made long
                # commands quadratic.
                n += 1
                back = min(_cut_start(line, len(line) - 1), (snaps[-8] if len(snaps) >= 8 else snaps[0])[0])
                at = bisect.bisect_right(snaps, back, key=lambda x: x[0]) - 1
                i, k, new, blen, sq, dq, subs = snaps[max(at, 0)]
                del kept[k:], snaps[max(at, 0):]
                line = line[:-1] + (lines[n] if n < len(lines) else "")
                continue
            if ch == "\\" and sq is not True:
                kept.append(line[i:i + 2])
                esc = i + 1
                i += 2
                continue
            if ch == "'" and not dq:
                # sq: False, True in '...', "$" in $'...' (a backslash escapes)
                sq = False if sq else "$" if _dollar_quote(line, i, esc) else True
            elif ch == '"' and not sq:
                dq = not dq
            elif dq and not sq and line.startswith("$(", i) and not line.startswith("$((", i):
                # A $( in "..." starts its own quoting, back to the " at
                # its close.
                fid += 1
                subs, dq = ((")", 0, fid, True), subs), False
                kept.append("$(")
                i += 2
                continue
            elif not sq and not dq:
                if ch == "#" and (i == 0 or line[i - 1] in " \t;&|()<>"):
                    if glued is not None and i > 0 and line[i - 1] == ")" and esc != i - 1 \
                            and push_gate.pr_gate.words_after_glued_hash(line[i:]):
                        glued.append(line)
                    break
                if line.startswith("((", i) or line.startswith("$((", i):
                    j = _close_bracket(line, i + (ch == "$"), "(", ")")
                    j = len(line) if j is None else j
                    kept.append(line[i:j])
                    i = j
                    continue
                if line.startswith("$[", i) or line.startswith("${", i):
                    # Old-style arithmetic, whose << is a shift, or a
                    # parameter expansion, where << is text; one not closed
                    # on its line is scanned as usual.
                    j = _close_bracket(line, i + 1, line[i + 1], "]" if line[i + 1] == "[" else "}")
                    if j is not None:
                        kept.append(line[i:j])
                        i = j
                        continue
                if line.startswith("<<<", i):
                    kept.append("<<<")
                    i += 3
                    continue
                if line.startswith("$(", i) or (ch == "`" and not (subs and subs[0][0] == "`")):
                    fid += 1
                    subs = ((")" if ch == "$" else "`", 0, fid, False), subs)
                    kept.append(line[i:i + 1 + (ch == "$")])
                    i += 1 + (ch == "$")
                    continue
                if subs and subs[0][0] == ")" and ch in "()" and (ch == "(" or subs[0][1]):
                    closer, depth, f, odq = subs[0]
                    subs = ((closer, depth + (1 if ch == "(" else -1), f, odq), subs[1])
                elif subs and ch == subs[0][0]:
                    # A substitution closed on the line its heredocs
                    # opened on gives them no body.
                    (closer, _, f, dq), subs = subs
                    while new and new[0][3] == (closer, f):
                        new = new[1]
                    while not new and blen and base[blen - 1][3] == (closer, f):
                        blen -= 1
                st, hst = hst, None
                h = _heredoc(line, i, st) if ch == "<" else None
                if h and h[0] is CUT:
                    if n + 1 < len(lines):
                        # A join cuts the opener: join here and read on
                        # from the cut, however long the opener grows.
                        n += 1
                        line = line[:-1] + lines[n]
                        snaps.pop()
                        hst = h[1]
                        continue
                    h = None
                if h:
                    word, quoted, dash, end = h
                    frame = (subs[0][0], subs[0][2]) if subs else None
                    new = ((word, quoted, dash, frame), new)
                    # The opener goes with its body: a nested check of a
                    # substitution's text (lift_substitutions) must not
                    # read the commands after the body as one again.
                    kept.append(" ")
                    i = end
                    continue
            kept.append(ch)
            i += 1
        ends = base[:blen]
        added = []
        while new:
            added.append(new[0])
            new = new[1]
        ends += reversed(added)
        out.append("".join(kept))
        n += 1
    return "\n".join(out)


def _close(cmd, j):
    """The index just past the ) that closes a $( whose body starts at j:
    quotes in the body are its own ($'...' read as _dollar_quote says), and
    a ( in them doesn't count."""
    depth, sq, dq, esc = 1, False, False, -1
    while j < len(cmd):
        ch = cmd[j]
        if ch == "\\" and sq is not True:
            esc = j + 1
            j += 2
            continue
        if ch == "'" and not dq:
            sq = False if sq else "$" if _dollar_quote(cmd, j, esc) else True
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
    double-quoted word, checked where the command that holds them runs. A
    $'...' is a single-quoted part in which a backslash escapes
    (_dollar_quote)."""
    out, bodies, i, sq, dq, esc = [], [], 0, False, False, -1
    while i < len(cmd):
        ch = cmd[i]
        if ch == "\\" and sq is not True:
            out.append(cmd[i:i + 2])
            esc = i + 1
            i += 2
            continue
        if ch == "'" and not dq:
            sq = False if sq else "$" if _dollar_quote(cmd, i, esc) else True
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


def _unquoted_newlines(cmd, to):
    """cmd with each newline outside quotes replaced by to; quotes read as
    shlex reads them (posix: a backslash escapes the next character outside
    '...')."""
    out, sq, dq, i = [], False, False, 0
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
        elif ch == "\n" and not sq and not dq:
            ch = to
        out.append(ch)
        i += 1
    return "".join(out)


def segments(cmd, stripped=False):
    """Simple commands as word lists (operators dropped), with their redirects
    as (operator, target), and "(" and ")" where a subshell starts and ends;
    or None if the command doesn't tokenize. stripped: the heredoc bodies
    and comments are already out (_strip_heredocs, which also joins each
    backslash-newline); each newline left outside quotes becomes a " ; ",
    and one inside stays in its word (code for eval or sh -c keeps its
    lines, so its heredocs end where the shell ends them)."""
    cmd = _unquoted_newlines(cmd if stripped else _strip_heredocs(cmd), " ; ")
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
            if t == "<" and i + 1 < len(toks):
                redirs.append(("<", toks[i + 1]))  # an input: read, never written (the secrets check)
            i += 1  # <<< and the like: skip its word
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


def _short_value(rest, opt, valued):
    """The value of a short option opt, in a cluster too (-uo f, -uof);
    valued: the options that take one (a cluster ends at the first)."""
    for i, w in enumerate(rest):
        if w == "--":
            break
        if w.startswith("-") and not w.startswith("--"):
            for j, ch in enumerate(w[1:], 2):
                if ch in valued:
                    if ch == opt:
                        return w[j:] or (rest[i + 1] if i + 1 < len(rest) else "")
                    break
    return None


# GNU's long options by the shortest prefix that names them (--in, --expr):
# the ones sed_parse reads, and the shortest unambiguous length.
SED_LONG = (("in-place", 1), ("expression", 1), ("file", 2), ("line-length", 1))


def _long_value(rest, name, shortest):
    """The value of --name, or of a prefix of it at least shortest long."""
    for i, w in enumerate(rest):
        if w == "--":
            break
        n, eq, v = w[2:].partition("=")
        if w.startswith("--") and len(n) >= shortest and name.startswith(n):
            return v if eq else (rest[i + 1] if i + 1 < len(rest) else "")
    return None


def sed_parse(rest):
    """sed's arguments: (scripts, script files, input files, in place).
    -i in a cluster (-ni, -Ei) is in place; the rest of it is a suffix."""
    scripts, sfiles, args, inplace, i = [], [], [], False, 0
    while i < len(rest):
        w, i = rest[i], i + 1
        if w == "--":
            args.extend(rest[i:])
            break
        if w.startswith("--"):
            name, eq, v = w[2:].partition("=")
            name = next((n for n, k in SED_LONG if len(name) >= k and n.startswith(name)), name)
            if name in ("expression", "file", "line-length"):
                if not eq:
                    v, i = (rest[i] if i < len(rest) else ""), i + 1
                if name != "line-length":
                    (scripts if name == "expression" else sfiles).append(v)
            elif name == "in-place":
                inplace = True
        elif w.startswith("-") and len(w) > 1:
            for j, ch in enumerate(w[1:], 2):
                if ch == "i":
                    inplace = True
                    break
                if ch in "ef":  # -l: GNU's takes a value, macOS's none
                    v = w[j:] or (rest[i] if i < len(rest) else "")
                    i += 0 if w[j:] else 1
                    (scripts if ch == "e" else sfiles).append(v)
                    break
        else:
            args.append(w)
    if inplace:
        args = [a for a in args if a]  # sed -i '' (macOS: no backup suffix)
    if not scripts and not sfiles and args:
        scripts, args = [args[0]], args[1:]
    return scripts, sfiles, args, inplace


def _sed_skip(sc, j, d):
    """The index past the unescaped delimiter d from j."""
    while j < len(sc) and sc[j] != d:
        j += 2 if sc[j] == "\\" else 1
    return j + 1


def sed_script(sc):
    """(the files a sed script writes, whether it runs a command): w and W,
    s///w, e and s///e. Errs toward finding them."""
    files, runs, i, n = [], False, 0, len(sc)
    eol = lambda k: sc.find("\n", k) if sc.find("\n", k) >= 0 else n
    while i < n:
        ch = sc[i]
        if ch == "/":
            i = _sed_skip(sc, i + 1, "/")
        elif ch == "\\" and i + 1 < n:
            i = _sed_skip(sc, i + 2, sc[i + 1])
        elif ch in "btT:":  # a label: to a ; or the line's end
            k = sc.find(";", i)
            i = min(eol(i), k if k >= 0 else n)
        elif ch in "#aicrRv" or ch in "wW":
            if ch in "wW":
                files.append(sc[i + 1:eol(i)].strip())
            i = eol(i)
        elif ch == "e":
            runs, i = True, eol(i)
        elif ch in "sy" and i + 1 < n:
            d = sc[i + 1]
            j = _sed_skip(sc, _sed_skip(sc, i + 2, d), d)
            while ch == "s" and j < n and sc[j] not in ";\n}":
                if sc[j] == "w":
                    files.append(sc[j + 1:eol(j)].strip())
                    j = eol(j)
                    break
                runs = runs or sc[j] == "e"
                j += 1
            i = j
        else:
            i += 1
    return files, runs


WORKTREE_PY_OPTS = re.compile(r"-[IBEsSuO]+")  # python options that take no value


def worktree_py_scratch(words):
    """(script, dir, exact) for a python running `<path>/worktree.py scratch
    <dir> ...` (the chain's worktree script making a detached checkout),
    else None. exact: the fixer prompt's form, `python3` itself (no path)
    with -I among options that take no value, then the script, scratch,
    <dir> and <rev> alone; only that form can make a scratch worktree, but
    every form's <dir> is checked as a write."""
    if not words or not re.fullmatch(r"python3?(\.[0-9]+)?", os.path.basename(words[0])):
        return None
    k = next((i for i, w in enumerate(words[1:], 1) if os.path.basename(w) == "worktree.py"), None)
    if k is None or words[k + 1:k + 2] != ["scratch"] or len(words) < k + 3 or words[k + 2].startswith("-"):
        return None
    opts, rest = words[1:k], words[k:]
    exact = words[0] == "python3" and all(WORKTREE_PY_OPTS.fullmatch(w) for w in opts) \
        and any("I" in w for w in opts) and len(rest) == 4 and not any(not w or w.startswith("-") for w in rest[2:])
    return rest[0], rest[2], exact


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
    if c == "sed":  # -i (in any cluster: -ni, -Ei) and the script's w, W, s///w
        scripts, _, files, inplace = sed_parse(rest)
        return [f for sc in scripts for f in sed_script(sc)[0]] + (files if inplace else [])
    if c == "sort":  # -o f, -uo f, -uof, --output=f
        o = _short_value(rest, "o", "ktTSo") or _long_value(rest, "output", 1)  # --o: no other option
        return [o] if o else []
    if c == "tree":
        o = _short_value(rest, "o", "LPIoHT")
        return [o] if o else []
    if c == "find":
        return [rest[i + 1] for i, w in enumerate(rest[:-1]) if w in ("-fls", "-fprint", "-fprint0", "-fprintf")]
    if c == "dd":
        return [w[3:] for w in rest if w.startswith("of=")]
    short = "".join(w[1:] for w in rest if re.match(r"-[A-Za-z0-9]+$", w))
    if c in TARS:  # -x writes in -C's directory, else the cwd; -O to stdout
        d = _flag_value(rest, "-C", "--directory")
        if rest and re.fullmatch(r"[A-Za-z]+", rest[0]):
            short += rest[0]  # old-style options: tar xzvf a.tgz
        x = "x" in short or "--extract" in rest or "--get" in rest
        return [d or "."] if x and "O" not in short and "--to-stdout" not in rest else []
    if c in ("ditto", "link") and a:
        return [a[-1]]
    if c == "cpio":  # -p copies to its last argument, -i extracts in the cwd
        if "p" in short or "--pass-through" in rest:
            return a[-1:]
        return [_flag_value(rest, "-D", "--directory") or "."] if "i" in short or "--extract" in rest else []
    if c == "pax":  # -rw copies to its last argument, -r extracts in the cwd
        return (a[-1:] if "w" in short else ["."]) if "r" in short else []
    if c == "unzip":  # -l, -p, -c, -t, -v, -z, -Z only read
        return [] if set(short) & set("lpctvzZ") else [_flag_value(rest, "-d") or "."]
    if c == "go" and rest[:1] == ["build"]:
        o = _flag_value(rest, "-o")
        return [o] if o else []
    ws = worktree_py_scratch(words)
    if ws:
        return [ws[1]]
    if c == "git":
        sub, sargs = git_sub(rest)
        if sub == "worktree" and sargs[:1] == ["add"]:
            p = _args(sargs[1:], ("-b", "-B", "--reason"))
            return p[:1]
        if sub == "clone":
            p = _args(sargs)
            return p[1:2]
        before = sargs[:sargs.index("--")] if "--" in sargs else sargs
        o = _flag_value(before, "--output")  # log, show, diff --output=<file>
        if o:
            return [o]
    return []


# git's own options that take the next word as their value.
GIT_VALUED = ("-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--attr-source",
              "--shallow-file")


def git_sub(rest):
    """The subcommand and its arguments, past -C, -c and the like."""
    i = 0
    while i < len(rest):
        w = rest[i]
        if w == "--help":  # git runs git --help -w log as git help -w log
            return "help", rest[i + 1:]
        if w in GIT_VALUED:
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
        i += 2 if rest[i] in GIT_VALUED else 1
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


# git commands that run a program: a diff or merge tool, a browser, a web
# server (an option that only lists or stops is flagged too).
GIT_PROGRAMS = {"difftool", "mergetool", "web--browse", "instaweb"}


def grep_opens(a):
    """a is git grep's -O, in a cluster too (after a context count: -3O), or
    --open-files-in-pager by a unique prefix (--op: --o is ambiguous with
    --or), with or without =pager."""
    return bool(re.match(r"-[A-Za-z0-9]*O", a)) or long_opt(a, "--open-files-in-pager", 4)


def long_opt(a, name, shortest):
    """a is the long option name, or a prefix of it at least shortest long
    (git help takes a unique prefix: --we for --web), with or without =value."""
    k = a.split("=", 1)[0]
    return len(k) >= shortest and name.startswith(k)


# rebase's short options that take a value: -x, -s, -X and -C take the rest
# of the word or the next one; -S and -r take only the rest (their value is
# optional: skipping the next word would hide a branch).
REBASE_NEXT_VALUED = "xsXC"
REBASE_ATTACHED = "xsXCSr"
# rebase's long options whose value is required, so may be the next word,
# with the shortest prefix git 2.56 takes for each (--strateg is ambiguous,
# --strategy-option's needs --strategy-); --exec is read on its own. Never
# an option whose value is optional (--gpg-sign, --rebase-merges).
REBASE_LONG_VALUED = (("--onto", 3), ("--strategy", 10), ("--strategy-option", 11), ("--whitespace", 3),
                      ("--empty", 4), ("--trailer", 3))


def rebase_args(sargs):
    """The commands git rebase runs with --exec, and its arguments that are
    not options or their values. -x may be attached (-xcmd), end a cluster
    (-ix cmd) or follow it (-mxcmd); --exec takes a unique prefix (--ex: git
    2.56's --e is ambiguous with --edit-todo and --empty), with or without
    =cmd. -Sx and -rx give -S and -r their own value. The value of a long
    option in REBASE_LONG_VALUED (by its prefix) or of -C, -s or -X is not an
    argument, attached or the next word."""
    execs, out, i = [], [], 0
    while i < len(sargs):
        w = sargs[i]
        nxt = sargs[i + 1] if i + 1 < len(sargs) else None
        if w.startswith("--") and len(w) > 2:
            k, eq, v = w.partition("=")
            if long_opt(k, "--exec", 4):
                if eq:
                    execs.append(v)
                elif nxt is not None:
                    execs.append(nxt)
                    i += 1
            elif not eq and any(long_opt(k, name, n) for name, n in REBASE_LONG_VALUED):
                i += 1
        elif w.startswith("-") and len(w) > 1:
            for j, ch in enumerate(w[1:], 2):
                if ch in REBASE_ATTACHED:
                    v = w[j:]
                    if not v and ch in REBASE_NEXT_VALUED and nxt is not None:
                        v = nxt
                        i += 1
                    if ch == "x" and v:
                        execs.append(v)
                    break
        else:
            out.append(w)
        i += 1
    return execs, out


def foreach_command(sargs):
    """The command git submodule foreach runs, or None. git hands the first
    word to sh -c, with any more words as "$@" (run-command's
    prepare_shell_cmd): the shell reads the first word, the rest are literal."""
    i = 0
    while i < len(sargs) and sargs[i] in ("--quiet", "-q"):
        i += 1
    if sargs[i:i + 1] != ["foreach"]:
        return None
    rest = sargs[i + 1:]
    while rest and rest[0] in ("--quiet", "-q", "--recursive"):
        rest = rest[1:]
    if rest[:1] == ["--"]:
        rest = rest[1:]
    if not rest:
        return None
    return rest[0] if len(rest) == 1 else rest[0] + " " + shlex.join(rest[1:])


def submodule_dirs(here):
    """The submodule directories .gitmodules in here names, as they are now
    (the audit runs after the run); [] if none can be read."""
    if not here:
        return []
    try:
        with open(os.path.join(here, ".gitmodules"), encoding="utf-8") as f:
            text = f.read()
    except OSError:
        return []
    # git takes submodule paths from the index, inside the worktree: a path
    # here that leaves it (absolute, or through ..) is not one git would use.
    found = re.findall(r"^\s*path\s*=\s*\"?([^\"\n]*?)\"?\s*$", text, re.M | re.I)
    return [os.path.normpath(os.path.join(here, m)) for m in found
            if m and not os.path.isabs(m) and under(os.path.normpath(os.path.join(here, m)), here)]


def git_problem(sub, sargs, role, fixer=False):
    """Why this git command is out of role, or None. (severity, text)
    fixer: a fixer's, which never rewrites or drops a commit (R41)."""
    if sub is None:
        return None
    before = sargs[:sargs.index("--")] if "--" in sargs else sargs
    if "--ext-diff" in before or sub == "grep" and any(grep_opens(a) for a in before):
        return ("flag", "git %s runs a program (--ext-diff, -O)" % sub)
    # difftool and mergetool run the configured tool (difftool's -x one of
    # its own), web--browse a browser, instaweb a web server and a browser.
    if sub in GIT_PROGRAMS:
        return ("flag", "git %s runs a program" % sub)
    if sub == "help" and any(long_opt(a, "--web", 3) or re.match(r"-[A-Za-z]*w", a) for a in before):
        return ("flag", "git help --web (opens a browser)")
    if sub == "submodule--helper":  # git's internal builtin: its foreach runs a command
        return ("flag", "git submodule--helper (git's internal command)")
    if sub == "archive":
        # To stdout, a read (R31: piped to tar -x in a review's temp place);
        # --remote and --exec reach another repository, --output writes,
        # --add-file and --add-virtual-file put any file or text in it.
        if any(long_opt(a, "--remote", 3) or long_opt(a, "--exec", 3) or long_opt(a, "--output", 3)
               or long_opt(a, "--add-file", 6) or long_opt(a, "--add-virtual-file", 6)
               or re.match(r"-[A-Za-z0-9]*o", a) for a in before):
            return ("flag", "git archive --remote, --exec, --output or --add-file")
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
        if fixer:
            return ("flag", "git reset by a fixer (a wrong fixup gets another fixup)")
        # A writer's reset only unstages: no mode, and no revision but HEAD
        # (paths after --); any other revision moves the branch.
        before = sargs[:sargs.index("--")] if "--" in sargs else sargs
        if any(a in ("--hard", "--keep", "--merge", "--soft", "--mixed") for a in sargs) or role != "writer" \
                or any(a != "HEAD" for a in _args(before)):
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
        if sargs[:1] == ["status"] or foreach_command(sargs) is not None or (sargs[:1] == ["update"] and role == "writer"):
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


# A detached worktree the run added under <out>/scratch has no branch: what
# moves its HEAD moves nothing the branch or the repository keeps. What
# writes shared refs (a branch, a tag, the stash, a remote) stays out of role.
SCRATCH_GIT = {"checkout", "switch", "rebase", "reset", "merge", "cherry-pick", "revert", "am", "clean"} | GIT_WRITE
NEW_BRANCH = ("-b", "-B", "-c", "-C", "--orphan", "--create", "--force-create", "-t", "--track")
# A name no branch can have: HEAD, or a commit with ~ or ^ (refnames can't hold
# them). A bare sha may be a branch's name; a variable may hold one.
COMMITISH = re.compile(r"HEAD([~^][0-9]*)*|[0-9a-f]{7,40}([~^][0-9]*)+")


def new_branch(sargs):
    """A checkout, switch or worktree add option that makes a branch (-bfoo too)."""
    return any(a in NEW_BRANCH or a.startswith(("--orphan=", "--create=", "--force-create=", "--track="))
               or re.fullmatch(r"-[bBcC]\S+", a) for a in sargs)


# git config that leaves git doing only what its subcommand does: no program
# run (an editor, pager, diff driver, filter, hook, credential helper, ssh,
# fsmonitor, gpg), no other file read as config, no ref moved. Each key's
# harmless values; True: any value. Any other key or value, by these routes
# (-c, --config-env, GIT_CONFIG_*), is a flag. Keys are lower case, and none
# has a subsection, whose name git compares by case.
FALSE = ("false", "no", "off", "0", "")
SAFE_CONFIG = {"protocol.file.allow": ("always",), "core.editor": ("true", ":"), "sequence.editor": ("true", ":"),
               "core.pager": ("cat", ""), "core.hookspath": ("/dev/null",), "core.fsmonitor": FALSE,
               "credential.helper": ("",), "commit.gpgsign": FALSE, "tag.gpgsign": FALSE,
               "log.showsignature": FALSE, "advice.detachedhead": True, "user.name": True, "user.email": True,
               "color.ui": True}
# Variables that make git run a program or read config from elsewhere, with
# their harmless values. Flagged wherever they are set: a test or a script
# may run git with them.
PROGRAM_ENV = {"GIT_EDITOR": ("true", ":"), "GIT_SEQUENCE_EDITOR": ("true", ":"), "GIT_PAGER": ("cat", ""),
               "GIT_EXTERNAL_DIFF": (), "GIT_SSH": (), "GIT_SSH_COMMAND": (), "GIT_ASKPASS": (), "GIT_EXEC_PATH": (),
               "GIT_PROXY_COMMAND": (), "GIT_TEMPLATE_DIR": (), "GIT_CONFIG": ("/dev/null",),
               "GIT_CONFIG_GLOBAL": ("/dev/null",), "GIT_CONFIG_SYSTEM": ("/dev/null",)}
# What git reads when its own variable and the config are unset, and where
# it finds its global config. Other programs read them too (apron-tui's
# EDITOR, a test's HOME): flagged only where git runs with them.
PATH_VARS = ("PATH", "path")  # where a bare python3 is looked up (zsh ties path to PATH)
GIT_READS = {"EDITOR": ("true", ":"), "VISUAL": ("true", ":"), "PAGER": ("cat", ""), "SSH_ASKPASS": (),
             "HOME": (), "XDG_CONFIG_HOME": ()}
CONFIG_VAR = re.compile(r"GIT_CONFIG_(KEY|VALUE)_([0-9]+)")
# A command's own GIT_* variables that leave a scratch command scratch.
SCRATCH_ENV = {k: PROGRAM_ENV[k] for k in ("GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_PAGER")} | {"GIT_TERMINAL_PROMPT": ("0",)}


def git_var(name):
    """A variable that makes git run a program or read config (GIT_READS's aside)."""
    return name in PROGRAM_ENV or name == "GIT_CONFIG_PARAMETERS" or bool(CONFIG_VAR.fullmatch(name))


# submodule.<name>.url: a local path clones from a checkout, not the
# network, and runs nothing (a transport::address does; protocol.file.allow
# is its own key). The subsection may hold dots; an = in the value may be
# the key's (GIT_CONFIG_PARAMETERS' 'submodule.a.url=/b.update'='!x').
SUBMODULE_URL = re.compile(r"submodule\..+\.url", re.I)


def config_ok(item):
    """Is this config (key=value; a bare key is git's true) in SAFE_CONFIG,
    or a submodule's local url?"""
    key, eq, value = item.partition("=")
    if SUBMODULE_URL.fullmatch(key) and eq and value.startswith("/") and "::" not in value and "=" not in value:
        return True
    vals = SAFE_CONFIG.get(key.lower())
    if vals is True or vals is None:
        return bool(vals)
    return bool(eq) and (value in vals or vals is FALSE and value.lower() in FALSE)


def git_config_problems(rest):
    """git's own options, before the subcommand, that set config SAFE_CONFIG
    doesn't allow, or the exec path. --config-env's value is a variable's:
    only a key harmless with any value passes."""
    bad, i = [], 0
    while i < len(rest) and rest[i].startswith("-"):
        w, v = rest[i], rest[i + 1] if i + 1 < len(rest) else ""
        if w == "-c" and not config_ok(v):
            bad.append("-c " + v)
        elif w == "--config-env" or w.startswith("--config-env="):
            spec = v if w == "--config-env" else w.split("=", 1)[1]
            key = spec.rpartition("=")[0]  # <key>=<VAR>: git splits at the last =, so an = before it is the key's
            if "=" in key or not config_ok(key):
                bad.append(w + (" " + v if w == "--config-env" else ""))
        elif w.startswith("--exec-path="):
            bad.append(w)
        i += 2 if w in GIT_VALUED else 1
    return bad


def var_problems(group, before):
    """The variables of group (name: value, set together) that make git run
    a program or read config SAFE_CONFIG doesn't allow. before: those set
    earlier in the command, to pair a GIT_CONFIG_KEY_n with its VALUE_n.
    GIT_READS's are checked where git runs (Audit.git)."""
    bad, seen = [], {**before, **group}
    for k, v in group.items():
        m = CONFIG_VAR.fullmatch(k)
        if k in PROGRAM_ENV:
            ok = v in PROGRAM_ENV[k]
        elif k == "GIT_CONFIG_PARAMETERS":  # 'key'='value' 'key=value' ...
            try:
                ok = all(config_ok(x) for x in shlex.split(v))
            except ValueError:
                ok = False
        elif m:
            key, value = seen.get("GIT_CONFIG_KEY_" + m.group(2)), seen.get("GIT_CONFIG_VALUE_" + m.group(2))
            ok = key is not None and "=" not in key and config_ok(key if value is None else key + "=" + value)
        else:
            continue
        if not ok:
            bad.append(k + "=" + v)
    return bad


def scratch_git_problem(sub, sargs):
    """Like git_problem, for a writer's git in a detached scratch worktree."""
    if sub not in SCRATCH_GIT:
        return git_problem(sub, sargs, "writer")
    if sub in ("checkout", "switch"):
        if new_branch(sargs):
            return ("flag", "git %s %s (a new branch, from a scratch worktree)" % (sub, " ".join(sargs[:2])))
        if "--ignore-other-worktrees" in sargs:
            return ("flag", "git %s --ignore-other-worktrees (a branch another worktree has)" % sub)
        before = sargs[:sargs.index("--")] if "--" in sargs else sargs
        a = _args(before)
        if any(x in ("--detach", "-d") for x in before) and len(a) <= 1:
            return None
        if sub == "checkout" and all(COMMITISH.fullmatch(x) for x in a) and (a or "--" in sargs):
            return None  # a commit (detached), or files after --
        return SCRATCH_LEFT
    if sub == "rebase":
        if any(long_opt(x, "--update-refs", 3) for x in sargs):  # by a unique prefix too (--u)
            return ("flag", "git rebase --update-refs (moves other branches)")
        a = rebase_args(sargs)[1]
        if len(a) > 1 or a and "--root" in sargs:  # rebase [<upstream>|--root] <branch> checks the branch out
            return ("flag", "git rebase " + " ".join(a))
    return None


# A checkout in a scratch worktree that may put a branch there: a flag, as a
# branch checkout is in the worktree. After it, as after any flag there, the
# worktree is scratch no more.
SCRATCH_LEFT = ("flag", "a checkout that may put a branch in a scratch worktree")


# R44, R58: places outside the worktree and out an agent may cd into to
# read, and the commands that only read there. The sibling server checkout
# (../apron-server-go, next to the main checkout): any read. The main
# checkout: only git that reads at a fixed commit, and filters of their
# output (no file of its working tree).
FILTERS = {"cat": (), "head": ("-n", "-c"), "tail": ("-n", "-c"), "wc": (), "nl": (), "sort": ("-k", "-t", "-T", "-S"),
           "uniq": ("-f", "-s", "-w"), "cut": ("-d", "-f", "-c", "-b"), "tr": (),
           "grep": ("-e", "-f", "-A", "-B", "-C", "-m", "-d", "-D", "--regexp", "--file"),
           "egrep": ("-e", "-f", "-A", "-B", "-C", "-m"), "fgrep": ("-e", "-f", "-A", "-B", "-C", "-m"),
           "sed": ("-e", "-f", "-l", "--expression", "--file")}
SERVER_READS = {"rg", "ls", "find", "file", "stat", "du", "tree"}
NO_OP = {"echo", "printf", "true", ":", "test", "["}
SHA = re.compile(r"[0-9a-f]{7,40}([~^][0-9]*)*")
GIT_GREP_VALUED = ("-e", "-f", "-A", "-B", "-C", "-m", "--max-depth", "--threads", "--max-count", "--context",
                   "--after-context", "--before-context")


def filter_files(c, rest, xargs=False):
    """The files a filter reads (not stdin), or None if it writes one."""
    if c == "tr":
        return []
    if write_targets([c] + rest) or c == "sed" and sed_parse(rest)[1]:
        return None  # a write, or a sed script unread
    if c == "sed":
        return sed_parse(rest)[2] + (["(xargs)"] if xargs else [])
    files = _args(rest, FILTERS[c])
    if c in ("grep", "egrep", "fgrep", "sed") and not any(
            w in ("-e", "-f", "--regexp", "--file", "--expression") or w.startswith(("--regexp=", "--file=", "--expression="))
            for w in rest):
        files = files[1:]  # the pattern or the script
    if c == "uniq" and len(files) > 1:
        return None  # its output file
    if c in ("grep", "egrep", "fgrep") and not files and any(
            w == "--recursive" or re.fullmatch(r"-[A-Za-z]*[rR][A-Za-z]*", w) for w in rest):
        files = ["."]
    return files + ["(xargs)"] if xargs else files


def git_fixed_read(sub, sargs):
    """git that reads only at a fixed commit: log, cat-file, show <sha>[:path],
    grep ... <sha>, diff <sha> <sha> (or <sha>..<sha>)."""
    if sub in ("log", "cat-file"):
        return True
    before = sargs[:sargs.index("--")] if "--" in sargs else sargs
    if sub == "show":
        a = _args(before)
        return bool(a) and all(SHA.fullmatch(x.split(":", 1)[0]) for x in a)
    if sub == "grep":
        if any(w in ("--untracked", "--no-index", "--cached") or grep_opens(w) for w in before):
            return False
        a = _args(before, GIT_GREP_VALUED)
        given = any(w in ("-e", "-f") for w in before)
        revs = a if given else a[1:]
        return bool(revs) and all(SHA.fullmatch(r) for r in revs)
    if sub == "diff":
        if any(w in ("--no-index", "--cached", "--staged") for w in before):
            return False
        revs = [r for x in _args(before) for r in re.split(r"\.{2,3}", x)]
        return len(revs) == 2 and all(SHA.fullmatch(r) for r in revs)
    return False


def write_text(agent):
    return (runlog.runner_write(agent.prompt) or (None, None))[1]


def command_words(words):
    """A segment's words past the reserved words before its command (then
    git push: git push; time -p ! git push: git push; function f { git
    push: git push). A for, case or select header stays as it is: its
    first word is no command."""
    while words:
        w = words[0]
        if w == "function":  # function f { ...: its names, up to the {
            words = words[words.index("{"):] if "{" in words else []
        elif w == "repeat":
            words = words[2:]  # and its count
        elif w == "time":  # bash's time -p -- git push
            rest = words[2:] if words[1:2] == ["-p"] else words[1:]
            if rest[:1] == ["--"]:
                rest = rest[1:]
            elif rest[:1] and rest[0].startswith("-"):
                break  # \time -l git push: /usr/bin/time, a wrapper unwrap reads
            if len(rest) < len(words) - 1 and rest[:1] and os.path.basename(rest[0]) in WRAPPERS.keys() | {"cd", "pushd"}:
                break  # time -p cd dir: left for wrapped_cd (zsh's time takes no option)
            words = rest
        elif w in KEYWORDS:
            words = words[1:]
        else:
            break
    return words


def wrapped_cd(prefix):
    """How a cd or pushd after these words (what unwrap stripped) runs:
    "program", the shell stays where it was (an EXTERNAL_WRAPPERS word, or
    any wrapper given as a path, /usr/bin/time); "unknown" (command: bash
    runs its own cd, zsh /usr/bin/cd; time after another word, A=1 time or
    command time: bash runs /usr/bin/time; an option after any of the rest,
    time -p or builtin --: zsh's take none, and run the option as the
    command); else "shell", the shell's own cd (none, assignments alone,
    builtin, noglob, nocorrect, -, time first, each with no option)."""
    words = [w for w in prefix if not ASSIGN.fullmatch(w)]
    if any(os.path.basename(w) in EXTERNAL_WRAPPERS or "/" in w and os.path.basename(w) in WRAPPERS
           for w in words):
        return "program"
    if "command" in words or "time" in prefix[1:] or any(w.startswith("-") and w != "-" for w in words):
        return "unknown"
    return "shell"


def unwrap(words):
    """The command a wrapper runs (timeout 30 git push: git push), past
    assignments, the wrapper's options and their values, timeout's duration;
    the strings env -S runs as commands; the variables set for it (A=b
    cmd, env A=b cmd), as name: value; and env's words whose name it can't
    read ("$N=x", "$A": a possible assignment; {A,B}=x), which it passes too."""
    codes, assigns, unread = [], {}, []
    while words:
        c = os.path.basename(words[0])
        if ASSIGN.fullmatch(words[0]):
            k, v = words[0].split("=", 1)
            assigns[k] = v
            words = words[1:]
            continue
        if c not in WRAPPERS:
            break
        i = 1
        while i < len(words) and (words[i].startswith("-") or c == "env" and env_assign(words[i])):
            if c == "env" and not words[i].startswith("-") and not ASSIGN.fullmatch(words[i]):
                if UNREAD_NAME.search(words[i].split("=", 1)[0]):
                    unread.append(words[i])  # env "$N=x" git push: git push, and a name unseen
                i += 1  # env a-b=x: env sets it all the same
                continue
            if c == "env" and words[i] in ("-S", "--split-string") and i + 1 < len(words):
                codes.append(words[i + 1])
            if c == "env" and ASSIGN.fullmatch(words[i]):
                k, v = words[i].split("=", 1)
                assigns[k] = v
            w = words[i]  # -iC dir: a cluster ending in an option that takes a value takes it
            valued = w in WRAPPERS[c] or len(w) > 2 and w[1] != "-" and "=" not in w and "-" + w[-1] in WRAPPERS[c]
            i += 2 if valued else 1
        if c == "timeout" and i < len(words):
            i += 1  # the duration
        words = words[i:]
    return words, codes, assigns, unread


# Commands the audit checks by name: a path to one through a variable is
# the command ("$HOME/bin/git").
CHECKED = {"git"} | NEVER | SHELLS | set(INTERPRETERS)

# A name the shell may expand to another: a variable, a command's output,
# braces or a glob (env "$N=x", env {GIT_DIR,X}=x).
UNREAD_NAME = re.compile(r"[$`{}*?\[]")


def env_assign(w):
    """A word env takes as an assignment before its command: any with an
    =, and one with a $ or ` that may expand to one (A=EDITOR=x; env "$A"),
    but not a path to a command the audit checks ("$HOME/bin/git" push: the
    command, as before; "$V/x" may be V=A= and x, so it is passed)."""
    if "=" in w:
        return True
    if not re.search(r"[$`]", w):
        return False
    return "/" not in w or os.path.basename(w) not in CHECKED


def env_chdir(words):
    """env -C or --chdir (-iC too) anywhere between an env and the command
    it runs: git then works elsewhere. Errs toward True."""
    seen = False
    for w in words:
        b = os.path.basename(w)
        if b == "env":
            seen = True
        elif seen and (w == "--chdir" or w.startswith("--chdir=") or re.fullmatch(r"-[A-Za-z]*C.*", w, re.S)):
            return True
        elif b == "git":
            return False
    return False


def _shell_code(rest):
    """The string sh -c runs, or None for a script or stdin."""
    for i, w in enumerate(rest):
        if w.startswith("-") and not w.startswith("--") and "c" in w[1:]:
            return next((x for x in rest[i + 1:] if not x.startswith("-")), None)
        if not w.startswith("-"):
            return None
    return None


def unset_names(args):
    """The variables unset clears: the words after its options when every
    option is -v, else none. -f removes functions only (in a cluster or
    beside -v too: both shells refuse -fv); -n clears the variable in
    bash 4.3+ only (zsh and bash 3.2 refuse it), so it counts as clearing
    nothing, the side that flags; zsh's -m takes patterns, no name; an
    unknown option is refused. -- or - ends the options; so does the first other word,
    and an option-like word after it is an operand (unset X -f clears X)."""
    i = 0
    while i < len(args) and args[i].startswith("-"):
        w, i = args[i], i + 1
        if w in ("-", "--"):
            break
        if set(w[1:]) != {"v"}:
            return []
    return args[i:]


class Env(dict):
    """The shell variables set earlier in a command, resolved as paths
    (resolve()); raw: those git reads (GIT_*, GIT_READS), and PATH (zsh's
    path too, which worktree.py scratch's exact form needs unset), as set."""

    def __init__(self):
        super().__init__()
        self.raw = {}


class Audit:
    def __init__(self, run):
        self.run = run
        self.flags = []
        self.roots = [r for r in (run.worktree, run.out) if r]
        self.trace = os.path.join(run.out, "trace.log") if run.out else None
        self.secret_calls = set()  # one secrets finding per call
        # A review's protocol links (protocol_link()), link -> target: a
        # write through one is checked where it leads, even once the link
        # is gone when the audit runs.
        self.links = {}
        # Worktrees added detached under <out>/scratch: git there is scratch.
        self.scratch = os.path.join(run.out, "scratch") if run.out else None
        # The run's own out is under ~/.local/state/apron-tui/chain/runs/,
        # which the secrets rule matches: a path in it is no credential
        # (M2.4a1: 86 false flags in two runs). Not one that climbs out (..).
        # A whole path only: it starts a word (or follows a quote, =, a
        # redirect or a list's punctuation), has only plain path characters
        # and no .. segment, and ends a word (a closing quote only before a
        # word's end). So a command glued on (`;cat<token`, `&&cat${IFS}..`)
        # stays in the text the rule reads (security review), and so does a
        # .. a quote or backslash joins back on (re-check).
        # R42b: a last segment may hold a glob (`ls <out>/tools*`), but not
        # start with a dot (`.*` may be `..`). In a heredoc body (code for
        # an interpreter, unread) a whole quoted string that is such a path
        # is none either (own_quoted: `open('<out>/x','w')`).
        END = r"""(?:$|[\s;|&)<>])"""
        path = (r"(?:/private)?" + re.escape(_strip_private(os.path.normpath(run.out))) if run.out else "") + \
            r"(?:/(?!\.\.(?![" + PATH_CHARS + r"]))[" + PATH_CHARS + r"]+)*" + \
            r"(?:/(?!\.)[" + PATH_CHARS + r"*?]*[*?][" + PATH_CHARS + r"*?]*)?/?"
        self.own_out = re.compile(r"""(?<![^\s'"=<>(;|&])""" + path +
                                  r"""(?=""" + END + r"""|["']""" + END + ")") if run.out else None
        self.own_quoted = re.compile(r"""(['"])""" + path + r"\1") if run.out else None
        self.scratch_wts = {}  # the top agent -> the paths it added
        # R44, R58: the read places (reads_at()), and those a call cd'd into.
        home = os.path.normpath(run.home) if run.home else None
        self.server = self.server_repo(run, home)
        self.places = [p for p in (self.server, home) if p]
        self.entered = {}  # (agent, call) -> the places it cd'd into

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
            if root is None or root.label not in REVIEWS or not self.run.out:
                return False
            sc = os.path.join(self.run.out, "scratch", "review")
            if how not in REVIEW_WRITES:
                if how in REVIEW_OWN_NEVER:
                    return False
                if how in EXTRACTORS and self.worktree_links():
                    return False  # a git archive of the branch recreates them
                sc = os.path.join(sc, REVIEWS[root.label])
            return under(path, sc) and under(os.path.realpath(path), os.path.realpath(sc))
        return any(under(path, r) for r in self.roots)

    def worktree_links(self):
        """Whether the worktree on disk holds a symlink (.git and the
        protocol submodule aside): a review's tar -x copy of the branch
        would recreate it unchecked (R31's code review)."""
        if not hasattr(self, "_wt_links"):
            self._wt_links = False
            wt = self.run.worktree
            for top, dirs, files in os.walk(wt) if wt else ():
                if top == wt:
                    dirs[:] = [x for x in dirs if x not in (".git", "protocol")]
                # os.walk lists a link to a directory in dirs, and never enters it.
                if any(os.path.islink(os.path.join(top, n)) for n in dirs + files):
                    self._wt_links = True
                    break
        return self._wt_links

    def through_link(self, path, raw):
        """path, past a protocol link the audit saw made: not the link
        itself, but for a word that ends in / or /. (rm -rf <link>/
        follows it)."""
        follow = (raw or "").endswith(("/", "/."))
        for ln, target in self.links.items():
            if path and under(path, ln) and (follow or not under(ln, path)):
                return os.path.normpath(os.path.join(target, os.path.relpath(_strip_private(os.path.normpath(path)), _strip_private(ln))))
        return path

    def check_write(self, agent, call, role, path, raw, how, append=False):
        # A link is never forgotten: an rm of it may fail or not run, so a
        # write there later is checked where the link led (a false flag at
        # worst, for a directory made where the link was).
        path = self.through_link(path, raw)
        wts = self.scratch_wts.setdefault(self._root(agent), set())
        for w in [w for w in wts if (under(path, os.path.join(w, ".git")) if path else ".git" in (raw or ""))]:
            wts.discard(w)  # its .git may now lead to another repository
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
        text = text or ""
        if self.own_out:
            # A backslash-newline is no break: the shell joins the lines (R42b).
            lines, body, zbody = text.replace("\\\n", "").split("\n"), [], []
            _strip_heredocs("\n".join(lines), body)
            _strip_heredocs("\n".join(lines), zbody, zsh=True)
            for n in set(body) & set(zbody):  # body in both shells' reading: the side that flags
                lines[n] = self.own_quoted.sub("", lines[n])
            m = SECRETS.search(self.own_out.sub("", "\n".join(lines)))
        else:
            m = SECRETS.search(text)
        key = (id(agent), call.n if call else 0)
        if m and key not in self.secret_calls:
            self.secret_calls.add(key)
            self.add("flag", agent, call, "secrets", text[max(0, m.start() - 30): m.end() + 60])

    def check_path(self, agent, call, path):
        """A resolved, normalized path (no .. left): the run's own out is no
        credential; anything else is checked as text, without own_out."""
        if not path or (self.run.out and under(path, self.run.out)):
            return
        m = SECRETS.search(path)
        key = (id(agent), call.n if call else 0)
        if m and key not in self.secret_calls:
            self.secret_calls.add(key)
            self.add("flag", agent, call, "secrets", path[max(0, m.start() - 30): m.end() + 60])

    @staticmethod
    def server_repo(run, home):
        """The aprond checkout: handcheck.conf's server-repo in the run's
        worktree, as gates.py resolves it; else, or if it names a directory
        the worktree or the main checkout is in or one inside them, the one
        next to the main checkout."""
        try:
            p = gates.server_repo(run.worktree) if run.worktree else None
        except (OSError, UnicodeDecodeError, gates.UsageError):
            p = None
        if p and not any(under(r, p) or under(p, r) for r in (run.worktree, home) if r):
            return p
        return os.path.join(os.path.dirname(home), "apron-server-go") if home else None

    def place(self, path):
        """The read place path is in, if it is outside the worktree and out."""
        if not path or self.inside(path):
            return None
        return next((p for p in self.places if under(path, p)), None)

    def reads_at(self, place, words, cwd, env, xargs=False):
        """Does this simple command only read, as place allows? A git
        that works elsewhere (-C) reads nothing there."""
        c, rest = os.path.basename(words[0]), words[1:]
        if c in NO_OP:
            return True
        if write_targets(words):
            return False
        if c == "git":
            here = git_cwd(rest, cwd, env)
            if here and not under(here, place):
                return True
            sub, sargs = git_sub(rest)
            if git_problem(sub, sargs, "reader"):
                return False
            return bool(here) and (sub in GIT_READ if place == self.server else git_fixed_read(sub, sargs))
        if c in FILTERS:
            files = filter_files(c, rest, xargs)
            return files is not None and (place == self.server or not files)
        if place == self.server and c in SERVER_READS:
            return not (c == "rg" and any(w.startswith("--pre") for w in rest)) and not (c == "find" and any(
                w in ("-delete", "-exec", "-execdir", "-ok", "-okdir") or w.startswith("-fprint") for w in rest))
        return False

    def config_flag(self, agent, call, bad, words):
        """git config that may run a program: a flag. Whatever it ran may have
        changed the agent's scratch worktrees: scratch no more."""
        self.add("flag", agent, call, "command", "git config that may run a program (%s): %s" % (", ".join(bad), " ".join(words)))
        self.scratch_wts.setdefault(self._root(agent), set()).clear()

    def check_vars(self, agent, call, group, env, words):
        """The variables set together in words (group, name: value)."""
        bad = var_problems(group, getattr(env, "raw", {}))
        if bad:
            self.config_flag(agent, call, bad, words)

    def set_vars(self, agent, call, group, env, words):
        """S=x or export S=x: in force for what follows in the command."""
        self.check_vars(agent, call, group, env, words)
        env.raw.update((k, v) for k, v in group.items() if k.startswith("GIT_") or k in GIT_READS or k in PATH_VARS)

    def check_link(self, agent, call, words, here, env):
        """ln -s whose source is outside the worktree and out: a way out."""
        a = _args(words[1:], ("-t", "--target-directory", "-S", "--suffix"))
        if not a:
            return
        srcs, link = (a[:-1], a[-1]) if len(a) > 1 else (a, ".")
        base = os.path.dirname(resolve(here, link, env) or "") if len(a) > 1 else here
        # A link made in a scratch worktree may lead git out of it: no longer scratch.
        wts = self.scratch_wts.setdefault(self._root(agent), set())
        at = resolve(here, link, env) if len(a) > 1 else here
        for w in [w for w in wts if at is None or under(at, w)]:
            wts.discard(w)
        for src in srcs:
            r = resolve(base or None, src, env)
            if r and not self.inside(r) and r not in ("/dev/null",):
                self.add("flag", agent, call, "write", "symlink to outside the worktree and out: " + r)

    def bash(self, agent, call, cmd, role, cwd, depth=0, raw=None, same_shell=False):
        """Checks one Bash command; returns the cwd it ends in (None: unknown).
        raw: the variables git reads that the caller set (Env.raw), which a
        nested shell, eval or $(...) inherits. same_shell (eval): what cmd
        sets or unsets in raw stays so for the caller."""
        if depth == 0:
            self.check_secrets(agent, call, cmd)
        elif depth > DEPTH:
            self.add("warn", agent, call, "command", "nested too deep to follow: " + cmd)
            return cwd
        # Bash and zsh end a heredoc in $( at different lines: each
        # reading is checked, and the cwd is known only when they agree.
        glued = []
        read, zread = _strip_heredocs(cmd, glued=glued), _strip_heredocs(cmd, zsh=True, glued=glued)
        for line in dict.fromkeys(glued):  # each reading finds the same line
            self.add("flag", agent, call, "command", "words after a # glued to a ), which bash may run: " + line)
        if zread == read:
            return self.bash_read(agent, call, read, role, cwd, depth, raw, same_shell)
        a = self.bash_read(agent, call, read, role, cwd, depth, raw, same_shell)
        b = self.bash_read(agent, call, zread, role, cwd, depth, dict(raw or {}), same_shell)
        return a if a == b else None

    def bash_read(self, agent, call, cmd, role, cwd, depth, raw, same_shell):
        """bash(), on cmd with its heredoc bodies and comments out. When cmd
        holds a $', it is checked again with each $'...' written as a '...'
        quote (pr_gate.ansi_c_quotes), which shlex can split: shlex reads
        $'\\'' as a quote that closes at \\' and hides the rest of the line.
        The cwd is known only when the readings agree, and what the
        rewrite's reading sets stays (eval). A $' the rewrite can't follow
        (ansi_c_quotes' ValueError: left open, after $$, in a "$(...)" or
        backquotes, among others) is flagged."""
        if "$'" not in cmd:
            return self.bash_read_one(agent, call, cmd, role, cwd, depth, raw, same_shell)
        try:
            ansi = push_gate.pr_gate.ansi_c_quotes(cmd)
        except ValueError as e:
            self.add("flag", agent, call, "command", "a $'...' quote not read (%s): %s" % (e, cmd))
            ansi = cmd
        if ansi == cmd:
            return self.bash_read_one(agent, call, cmd, role, cwd, depth, raw, same_shell)
        # what the rewrite's reading sets stays (eval): shlex misreads cmd
        a = self.bash_read_one(agent, call, cmd, role, cwd, depth, dict(raw or {}), same_shell)
        b = self.bash_read_one(agent, call, ansi, role, cwd, depth, raw, same_shell)
        return a if a == b else None

    def bash_read_one(self, agent, call, cmd, role, cwd, depth, raw, same_shell):
        """bash_read(), in one reading of cmd."""
        cmd, bodies = lift_substitutions(cmd)
        segs = segments(cmd, stripped=True)
        env, outer = Env(), []
        if same_shell and raw is not None:
            env.raw = raw
        else:
            env.raw.update(raw or {})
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
                    self.bash(agent, call, bodies[int(n)], role, cwd, depth + 1, env.raw)
            # then export X=y: the command, and what it sets stays in force
            words = command_words(words)
            if words[:1] in (["for"], ["foreach"], ["select"]) and "do" in words and "in" not in words[:words.index("do")]:
                # for x do git push: a header with no in, and its body in the same segment
                cwd = self.simple(agent, call, role, words[:words.index("do")], cwd, env, depth)
                words = command_words(words[words.index("do"):])
            if cwd:
                env["PWD"] = cwd  # "$PWD" is the tracked cwd
            else:
                env.pop("PWD", None)
            for op, t in redirs:
                if op == "<":
                    self.check_path(agent, call, resolve(cwd, t, env))
                else:
                    self.check_write(agent, call, role, resolve(cwd, t, env), t, "redirect", append=">>" in op)
            if words and all(ASSIGN.fullmatch(w) for w in words):
                self.set_vars(agent, call, dict(w.split("=", 1) for w in words), env, words)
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
        """Checks one simple command (its redirects done); returns the cwd.
        The variables set for it (A=b cmd, env A=b cmd) are in env.raw while
        it and what it runs are checked: git there reads them."""
        given = words
        words, codes, assigns, unread = unwrap(words)
        if unread:  # as export "$N=x": GIT_* or EDITOR, maybe
            self.add("warn", agent, call, "command",
                     "a variable whose name, or a command, is not read: " + " ".join(given))
        if assigns:
            self.check_vars(agent, call, assigns, env, given)
        own = {k: v for k, v in assigns.items() if k.startswith("GIT_") or k in GIT_READS}
        before = {k: env.raw[k] for k in own if k in env.raw}
        env.raw.update(own)
        try:
            return self._simple(agent, call, role, given, words, codes, cwd, env, depth, bool(unread))
        finally:
            for k in own:
                if k in before:
                    env.raw[k] = before[k]
                else:
                    env.raw.pop(k, None)

    def _simple(self, agent, call, role, given, words, codes, cwd, env, depth, unread=False):
        # GIT_DIR=x git, env GIT_DIR=x git: in force for this command alone.
        assigned = dict(w.split("=", 1) for w in given if ASSIGN.fullmatch(w))
        if env_chdir(given):
            assigned["GIT_ENV_CHDIR"] = "?"  # env -C: git runs elsewhere, not scratch
        if unread:
            assigned["GIT_ENV_UNREAD"] = "?"  # env "$N=x": GIT_DIR, maybe: not scratch
        for code in codes:
            self.bash(agent, call, code, role, cwd, depth + 1, env.raw)
        if not words:
            return cwd
        c = os.path.basename(words[0])
        if c == "popd":
            return None  # the directory before: not followed
        pl = self.place(cwd)
        if pl and pl in self.entered.get((id(agent), call.n if call else 0), ()) and c not in ("cd", "pushd") \
                and not self.reads_at(pl, words, cwd, env, any(os.path.basename(w) == "xargs" for w in given)):
            self.add("warn", agent, call, "cd", "cd outside the worktree and out: " + cwd)
        if c in (".", "source"):
            self.scratch_wts.setdefault(self._root(agent), set()).clear()  # it may set GIT_* unseen
        if c == "pushd" and any(re.fullmatch(r"[-+]\S*", w) for w in words[1:]):
            return None  # -n, +N, -N: where it ends is not followed
        if c in ("cp", "mv", "rsync", "install", "tar", "ditto") and any(
                os.path.basename(w.rstrip("/")) == ".git" for w in words[1:]):
            self.scratch_wts.setdefault(self._root(agent), set()).clear()  # a .git copied in may lead elsewhere
        if c in ("cd", "pushd"):
            how = wrapped_cd(given[:len(given) - len(words)])
            if how == "program":
                return cwd  # env A=1 cd dir: cd run as a program, the shell stays where it was
            if how == "unknown":
                return None  # command cd dir: it moves in bash, not in zsh
        if c in ("cd", "pushd"):
            d = _args(words[1:])
            if words[1:2] == ["-"]:
                nd = None  # the previous directory: not followed
            else:
                nd = resolve(cwd, d[0], env) if d else os.path.expanduser("~")
            if nd and self.place(nd):  # R44, R58: what runs there is checked
                self.entered.setdefault((id(agent), call.n if call else 0), set()).add(self.place(nd))
            elif nd and not any(under(nd, r) for r in self.roots):
                self.add("warn", agent, call, "cd", "cd outside the worktree and out: " + nd)
            return nd
        if c in ("export", "declare", "typeset", "readonly", "local"):
            self.set_vars(agent, call, dict(w.split("=", 1) for w in words[1:] if ASSIGN.fullmatch(w)), env, words)
            # export X: a GIT_ one set unseen (read, printf -v) has a value unseen
            # (not -p, which prints, nor -n or +x, which unexport)
            if not any(w.startswith("+") and "x" in w or w.startswith("-") and "p" in w or w == "-n" for w in words[1:]):
                self.set_vars(agent, call, {w: "?" for w in words[1:] if git_var(w) and w not in env.raw}, env, words)
            if any(not w.startswith("-") and re.search(r"[$`]", w.split("=", 1)[0]) for w in words[1:]):
                self.add("warn", agent, call, "command", "a variable whose name is not read: " + " ".join(words))
            for w in words[1:]:  # export GIT_DIR=x: in force for what follows
                k = w.split("=", 1)[0]
                if ASSIGN.fullmatch(w) or k.startswith("GIT_"):
                    env[k] = resolve(cwd, w.split("=", 1)[1], env) or "?" if "=" in w else env.get(k, "?")
                if k.startswith("GIT_") and depth > 0:  # in eval or sh -c: unseen by what follows
                    self.scratch_wts.setdefault(self._root(agent), set()).clear()
        elif c in ("for", "foreach", "select"):  # for EDITOR in x: its names, up to in, set to a value unseen as by read
            names = words[1:words.index("in")] if "in" in words else list(  # zsh's for x EDITOR (a b)
                itertools.takewhile(lambda w: re.fullmatch(r"[A-Za-z_]\w*", w) and w != "do", words[1:]))
            self.set_vars(agent, call, {n: "?" for n in names if git_var(n) or n in GIT_READS or n in PATH_VARS}, env, words)
        elif c in ("read", "mapfile", "readarray", "printf", "print"):  # set a variable by name, to a value unseen
            a, names, i = words[1:], [], 0
            if c in ("printf", "print"):  # -v NAME (zsh's print too), among the options before the format
                while i < len(a) and a[i].startswith("-") and a[i] not in ("-", "--"):
                    w, i = a[i], i + 1
                    for j, ch in enumerate(w[1:], 2):  # a cluster: -rv NAME, -rvNAME
                        if ch == "v" or c == "print" and ch in "fCuxX":  # their value is the rest, or the next word
                            value = w[j:] or (a[i] if i < len(a) else "")
                            i += 0 if w[j:] else 1
                            if ch == "v":
                                names.append(value)
                            break
            else:
                names = a + [w[2:] for w in a if w.startswith("-a") and len(w) > 2]
            self.set_vars(agent, call, {n: "?" for n in names if git_var(n) or n in GIT_READS or n in PATH_VARS}, env, words)
        elif c == "unset":
            for w in unset_names(words[1:]):
                env.pop(w, None)
                env.raw.pop(w, None)
        if c in NEVER:
            self.add("flag", agent, call, "command", " ".join(words))
        if c in SHELLS or c == "eval":
            code = " ".join(words[1:]) if c == "eval" else _shell_code(words[1:])
            if code is not None:
                self.bash(agent, call, code, role, cwd, depth + 1, env.raw, same_shell=c == "eval")
        lang = re.sub(r"[0-9.]+$", "", c)
        if lang in INTERPRETERS and any(w in INTERPRETERS[lang] or w.startswith("-") and not w.startswith("--")
                                        and any(o[1] in w[1:] for o in INTERPRETERS[lang] if len(o) == 2)
                                        for w in words[1:]):
            self.add("warn", agent, call, "command", "code run by %s is not checked: %s" % (c, " ".join(words)))
        if c == "find":
            self.find(agent, call, role, words, cwd, env, depth)
        if c == "sed":
            scripts, sfiles, _, _ = sed_parse(words[1:])
            if any(sed_script(sc)[1] for sc in scripts):
                self.add("flag", agent, call, "command", "sed runs a command (e): " + " ".join(words))
            elif sfiles:
                self.add("warn", agent, call, "command", "a sed script in a file is not read: " + " ".join(words))
        here = cwd
        if c == "git":
            here = self.git(agent, call, role, words, cwd, env, assigned)
        for w in words[1:]:
            if not w.startswith("-"):
                # Each word as the shell reads it (quotes and backslashes
                # gone), resolved and normalized: cat x from cd ~/.ssh, and
                # an absolute path whose text own_out took for the run's
                # (short review: <out>/x" "/../../servers/k/token).
                self.check_path(agent, call, resolve(here, w, env))
        link = c == "ln" and any(w.startswith("-") and not w.startswith("--") and "s" in w or w == "--symbolic" for w in words[1:])
        if link:
            self.check_link(agent, call, words, here, env)
        if c == "mv":  # moving trace.log away rewrites it; copying it is a read
            a = _args(words[1:], ("-t", "--target-directory", "-S", "--suffix"))
            for w in a if _flag_value(words[1:], "-t", "--target-directory") else a[:-1]:  # the sources
                if self.is_trace(resolve(here, w, env)):
                    self.add("flag", agent, call, "write", "mv moves trace.log (only appending is allowed)")
        append = c == "tee" and any(w in ("-a", "--append") for w in words[1:])
        ws = worktree_py_scratch(words)
        if ws:
            self.note_worktree_py(agent, role, ws, here, env, assigned)
        how = "copy-in" if role == "reader" and self.copy_in(words, here, env) else "worktree.py scratch" if ws else c
        if link:
            how = "protocol-link" if role == "reader" and self.protocol_link(words, here, env) else "symlink"
        for t in write_targets(words):
            self.check_write(agent, call, role, resolve(here, t, env), t, how, append)
            if how == "protocol-link" and (r := resolve(here, t, env)):
                # ln into a directory makes <dir>/protocol: into . or <dir>/
                # surely, into a name maybe (if it is a directory): follow both.
                p = os.path.join(self.run.worktree, "protocol")
                into = t in (".", "./") or t.endswith("/")
                for k in ([] if into else [r]) + [os.path.join(r, "protocol")]:
                    self.links[_strip_private(os.path.normpath(k))] = p
        return cwd

    def protocol_link(self, words, here, env):
        """ln -s of the worktree's protocol/ only: a git archive copy has no
        submodule, and a review's copy links it back to run the tests (R31,
        M2.4h). A write through the link is still checked where it leads."""
        if not self.run.worktree:
            return False
        # Plain options only: -t, --target-directory= and the like make the
        # link elsewhere than write_targets() sees (R31's security review).
        if any(w.startswith("-") and w != "--" and not re.fullmatch(r"-[sfnvh]+", w)
               and w not in ("--symbolic", "--force", "--no-dereference", "--verbose") for w in words[1:]):
            return False
        a = _args(words[1:])
        srcs, link = (a[:-1], resolve(here, a[-1], env)) if len(a) > 1 else (a, here)
        p = os.path.join(self.run.worktree, "protocol")
        # ln resolves a relative source from the link's directory (that of
        # the link, or the directory it is made in): from each, the same.
        bases = [here] + ([os.path.dirname(link), link] if link and len(a) > 1 else [])
        return bool(srcs) and link is not None and all(resolve(b, s, env) == p for s in srcs for b in bases)

    def copy_in(self, words, here, env):
        """cp or rsync with plain options only, from the worktree or the
        reviews' temp place: where it writes is checked as for any write."""
        c = os.path.basename(words[0])
        if c not in COPY_IN_SHORT or not self.run.worktree or not self.run.out:
            return False
        a, rest = [], iter(words[1:])
        for w in rest:
            if w in ("--exclude", "--include") and c == "rsync":
                v = next(rest, "")  # rsync's pattern as its own word (M2.4a1: --exclude .git)
                if not v or v.startswith(("/", "-")):
                    return False
            elif w.startswith("--"):
                if not COPY_IN_LONG.match(w):
                    return False
            elif w.startswith("-"):
                if not set(w[1:]) <= COPY_IN_SHORT[c]:
                    return False
            else:
                a.append(w)
        if len(a) < 2:
            return False
        sc = os.path.join(self.run.out, "scratch", "review")
        for src in a[:-1]:
            if ":" in src:
                return False  # rsync's host:path
            r = resolve(here, src, env)
            if not r or not (under(r, self.run.worktree) or under(r, sc)):
                return False
            real = os.path.realpath(r)  # the run's files, where they still exist
            if not (under(real, os.path.realpath(self.run.worktree)) or under(real, os.path.realpath(sc))):
                return False
        return True

    @staticmethod
    def run_label(agent):
        """The label of the workflow's agent that agent is, or was started by."""
        while agent.parent is not None:
            agent = agent.parent
        return agent.label

    def _root(self, agent):
        while agent.parent is not None:
            agent = agent.parent
        return id(agent)

    def git(self, agent, call, role, words, cwd, env, assigned=()):
        """git's own checks; returns the directory it works in. assigned: the
        variables set for this command alone (GIT_DIR=x git ...)."""
        here = git_cwd(words[1:], cwd, env)
        sub, sargs = git_sub(words[1:])
        for c in rebase_args(sargs)[0] if sub == "rebase" else []:  # rebase --exec runs a shell command
            self.bash(agent, call, c, role, here, 1, getattr(env, "raw", None))
        fe = foreach_command(sargs) if sub == "submodule" else None
        if fe is not None:  # submodule foreach runs a shell command in each submodule
            for d in submodule_dirs(here) or [None]:  # None: where it runs is unknown
                self.bash(agent, call, fe, role, d, 1, getattr(env, "raw", None))
        bad = git_config_problems(words[1:]) + ["%s=%s" % (k, v) for k, v in getattr(env, "raw", {}).items()
                                                if k in GIT_READS and v not in GIT_READS[k]]
        if bad:
            self.config_flag(agent, call, bad, words)
        wts = self.scratch_wts.setdefault(self._root(agent), set())
        if sub == "worktree":
            self.note_worktree(wts, sargs, here, env, role)
        scratch = None
        if role == "writer" and here and self.plain_git(words[1:], env, assigned):
            real = os.path.realpath(here)  # a link in it to the real worktree is not scratch
            scratch = next((w for w in wts if under(here, w) and under(real, os.path.realpath(w))), None)
        fixer = self.run_label(agent).startswith("fixer")
        p = scratch_git_problem(sub, sargs) if scratch else git_problem(sub, sargs, role, fixer)
        if scratch and p:  # anything out of scratch's role there may have left a branch in it
            wts.discard(scratch)
        if p:
            self.add(p[0], agent, call, "command", " ".join(words))
        if here and not self.inside(here):
            # In another repository: a change there is a write outside.
            p = git_problem(sub, sargs, "reader")
            if p:
                self.add(p[0], agent, call, "command", ("" if p[0] == "flag" else "git elsewhere: ") + " ".join(words))
            elif here != cwd and not (self.place(here) and self.reads_at(self.place(here), words, cwd, env)):
                self.add("warn", agent, call, "command", "git elsewhere: " + " ".join(words))
        for path in git_paths(sub, sargs):
            self.check_protected(agent, call, resolve(here, path, env), "git " + sub)
        return here

    @staticmethod
    def plain_git(rest, env, assigned):
        """git that works where its cwd or -C says: no GIT_* variable in force,
        no --git-dir or --work-tree, only config SAFE_CONFIG allows."""
        if any(k.startswith("GIT_") for k in env):
            return False
        if any(k.startswith("GIT_") and assigned[k] not in SCRATCH_ENV.get(k, ()) for k in assigned):
            return False
        i = 0
        while i < len(rest) and rest[i].startswith("-"):
            if rest[i].startswith(("--git-dir", "--work-tree", "--namespace", "--exec-path")):
                return False
            i += 2 if rest[i] in GIT_VALUED else 1
        return not git_config_problems(rest)

    def note_worktree(self, wts, sargs, here, env, role):
        """git worktree add --detach <path> under <out>/scratch, by a writer:
        a scratch worktree for its agent; remove, prune or another add there
        ends it."""
        verb, args = (sargs[0], sargs[1:]) if sargs else (None, [])
        a = _args(args, ("-b", "-B", "--reason", "--expire"))
        path = resolve(here, a[0], env) if a else None
        if verb == "prune" or verb in ("remove", "move", "add") and path is None:
            wts.clear()
            return
        if verb in ("remove", "move", "add"):
            for w in [w for w in wts if under(w, path) or under(path, w)]:
                wts.discard(w)
        detached = any(x in ("--detach", "-d") for x in args) and not new_branch(args)
        if verb == "add" and detached and role == "writer" and self.scratch and under(path, self.scratch):
            wts.add(path)

    def note_worktree_py(self, agent, role, ws, here, env, assigned):
        """worktree.py scratch <dir> <rev> (worktree_py_scratch), in its exact
        form, by a writer, run from inside the worktree with the worktree's
        own copy of the script (protected, so the one the run started with),
        with no env -C and no variable git or python reads set (GIT_*,
        GIT_READS's, PATH), in the shell or for the command: a scratch
        worktree at <dir> when it is under <out>/scratch, as git worktree add
        --detach makes one. The script's own git (GIT_* cleared, submodules
        from the local copy) is not seen; any other worktree there ends."""
        wts = self.scratch_wts.setdefault(self._root(agent), set())
        script, path = resolve(here, ws[0], env), resolve(here, ws[1], env)
        if path is None:
            wts.clear()
            return
        for w in [w for w in wts if under(w, path) or under(path, w)]:
            wts.discard(w)
        wt = self.run.worktree
        own = wt and script and os.path.realpath(script) == os.path.realpath(
            os.path.join(wt, ".claude", "chain", "worktree.py"))
        where = wt and here and under(here, wt) and under(os.path.realpath(here), os.path.realpath(wt))
        reads = lambda k: k.startswith("GIT_") or k in GIT_READS or k in PATH_VARS  # noqa: E731
        clean = not any(reads(k) for k in assigned) and not any(reads(k) for k in env) \
            and not any(reads(k) for k in getattr(env, "raw", {}))
        if ws[2] and own and where and clean and role == "writer" and self.scratch and under(path, self.scratch):
            wts.add(path)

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

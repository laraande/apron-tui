"""PreToolUse hook (Bash): the gate on opening a PR or marking it ready.

Refuses, with exit 2, these gh commands unless .claude/hooks/mark-ready.sh
has recorded the commit they act on, with no uncommitted changes to
tracked files:
  - gh pr create / gh pr new, unless -d or --draft (a mockup draft);
  - gh pr ready, unless --undo; with a PR number, URL or branch, the
    PR's head commit is the one checked;
  - neither of those with -h or --help before any `--` and not after
    a flag word (where gh may take it as that flag's value), which
    prints gh's usage and acts on nothing;
  - gh api calls that mark a PR ready: one that writes (by api_method)
    with ready_for_review in its words, and any gh api call in a command
    whose text holds markPullRequestReadyForReview anywhere (its words,
    a heredoc body, a variable), whatever the method.
The command is split into its simple commands, and `cd <dir>` before a
gh command moves the checkout the gate looks at. Only gh as a command
word counts, so text that mentions gh (echo, grep, a commit message,
a heredoc body) passes. Each word counts as the shell reads it, with
its quotes and backslashes taken out and the escapes of $'...' decoded
as bash and as zsh decode them: g''h pr rea''dy and gh pr $'\\x72eady'
are gh pr ready. A command it cannot parse that mentions those gh
commands is refused, also when it fails only at a heredoc whose body
can't be found exactly (strip_heredocs). gh pr create also needs the
commit pushed, since the PR is made from the pushed branch.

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
# and _, not starting with a digit, unquoted, quoted whole ('EOF', "EOF")
# or after one backslash (\EOF), up to a blank, an operator or the line's
# end.
_WORD = r"[A-Za-z_][A-Za-z0-9_]*"
PLAIN_OPENER = re.compile(
    r"<<(-?)[ \t]*(?:\\(?P<b>%s)|(?P<q>['\"]?)(?P<w>%s)(?P=q))(?=[ \t|&;()<>]|$)" % (_WORD, _WORD)
)
READY_MUTATION = "markpullrequestreadyforreview"
# Same as push-gate.py's GH_FIELD, api_fields and api_method: keep them in step.
GH_FIELD = ("-f", "-F", "--field", "--raw-field")


def closes_group(frame, stack, inside):
    """After the pop of frame (stack: what is left), drops from inside (the
    stack depths of this line's heredoc openers) those the frame held, and
    raises ValueError when the frame is a $(, <( or ` that held one: bash
    then reads the body inside it, before the line goes on
    (`x=$(cat <<EOF)`)."""
    held = [d for d in inside if d > len(stack)]
    if held and frame in ("$(", "<(", "`"):
        raise ValueError("a heredoc opened inside a $(, <( or ` that closes on the same line")
    inside[:] = [d for d in inside if d <= len(stack)]


# A backslash at a line's end, escaped or not, so the count is an upper
# bound (strip_heredocs joins each line ending in a lone one to the next,
# reading the joined line again, so their number is bounded).
BREAK = re.compile(r"\\\n")
MAX_JOINS = 1000
# What makes it matter whether a # starts a comment: read as code, it
# opens a quote, a substitution or a heredoc.
RISKY_COMMENT = re.compile(r"['\"`<]|\$\(")


def odd_backslashes(s):
    """Whether s ends in a lone backslash: an odd run of them."""
    return (len(s) - len(s.rstrip("\\"))) % 2 == 1


def strip_heredocs(cmd):
    """cmd with its backslash line breaks joined and heredoc bodies
    dropped, keeping each opening line, its opener as `<< WORD`
    (`cat <<EOF | gh ...`).

    A line ending in an odd run of backslashes is joined to the next with
    nothing between, as sh does, before the line is read: but not in a
    '...' quote (in $'...' it is, as zsh does) or a comment, nor in the
    body of a heredoc whose word is quoted (<<'EOF', <<"EOF", <<\\EOF).
    In an unquoted heredoc's body the joined line is the one compared with
    the word, so `E\\` then `OF` ends a <<EOF body, and the line after
    `x\\` is no end. For <<-, bash drops the joined line's leading tabs and
    zsh the first line's before the join; where the two readings end the
    body differently (`\\` then a tab and `EOF`), this raises ValueError.
    So does a command with more than MAX_JOINS backslash line breaks,
    since each join reads its line again.

    A heredoc starts at << outside quotes, not at <<<; its body starts on
    the next line, after the bodies of the heredocs opened before it on
    the same line, and ends at the first line equal to its word (after
    leading tabs, for <<-). Quotes are '...', "..." and $'...' (where a
    backslash escapes the next character). A comment (a # that starts a
    word outside quotes, at the line's start or after a blank or an
    operator, to the line's end) opens no heredoc and no quote. An
    indented # inside backquotes, ${...}, $[...] or a [[ =~ ( ]] group
    is misread so, where the shell ends the comment sooner or reads
    text. A `)` closes the innermost $(, <( or (, so one in a case
    pattern or ${...} inside $(...) is misread (docs/TOOLING.md, "Gate
    and hook parsing bugs").

    Raises ValueError, for the gate's "could not parse" rule, where this
    reading may differ from bash's: at an opener whose word isn't plain
    (PLAIN_OPENER: quoted in part as in <<A"B", with $ or a backquote,
    starting with a digit, or none); at a heredoc with no end line, since
    bash may end it where this doesn't (`EOF)` inside `$(...)`), and a
    << that is no heredoc (`$((1 << n))`) would hide every later line;
    at an opening line that a quote, `$(` or a backquote carries on to
    the next line, where bash starts the body later; at a heredoc opened
    inside a $(, <( or backquote that closes on its own line
    (closes_group); at a # right after a group's ), which shells read
    as a comment in some forms and as part of a word in others, when the
    rest of the line holds a quote, a backquote, a $( or a <; and at a
    line's first # with such a rest, when the lines before leave more
    than $( open (by glued_hash's reading): in backquotes, ${...},
    arithmetic or a [[ =~ ( ]] group it is no comment to the line's end,
    and other groups are refused with them. So a << in
    arithmetic or a parameter expansion (`$((1<<2))`, `${s#<<x}`) is
    refused alike, unless a line equal to its word follows."""
    # stack: the open quotes and groups, innermost last: ' (quote), $'
    # (ANSI-C quote), " (double quote), $( (command substitution), <( (a
    # process substitution, also >(), ( (any other group) and ` (backquote). Inside "..." a $( or ` starts a new command context.
    if len(BREAK.findall(cmd)) > MAX_JOINS:
        # each join reads its line again from the start: bound the work
        raise ValueError("more than %d backslash line breaks" % MAX_JOINS)
    lines, out, n, stack = cmd.split("\n"), [], 0, []
    before, read = [], 0  # what out's first read lines leave open (glued_hash)
    while n < len(lines):
        line, kept, ends, i, at_opener, inside = lines[n], [], [], 0, None, []
        stack0, join, unread = list(stack), False, None
        # where a $ starts an expansion; a ( group ends (-2: nowhere, as -1
        # would be right before the line's first character)
        dollar = closed = -2
        while i < len(line):
            ch, top = line[i], stack[-1] if stack else ""
            if top == "'":
                if ch == "'":
                    stack.pop()
            elif ch == "\\":
                if i == len(line) - 1 and n + 1 < len(lines):
                    join = True  # outside '...' and comments (they break first)
                    break
                kept.append(line[i:i + 2])
                i += 2
                continue
            elif top == "$'":
                if ch == "'":
                    stack.pop()
            elif line.startswith("$(", i) and top != "$'":
                stack.append("$(")
                kept.append("$(")
                i += 2
                continue
            elif ch == "`":
                if top == "`":
                    closes_group(stack.pop(), stack, inside)
                else:
                    stack.append("`")
            elif top == '"':
                if ch == '"':
                    stack.pop()
            elif ch == "'":
                stack.append("$'" if dollar == i - 1 else "'")
            elif ch == '"':
                stack.append('"')
            elif ch == "(":
                stack.append("<(" if line[i - 1:i] in "<>" and i > 0 else "(")
            elif ch == ")":
                if top in ("$(", "<(", "("):
                    closes_group(stack.pop(), stack, inside)
                    closed = i if top != "$(" else -2
            elif ch == "#" and closed == i - 1:
                # after a group's ): a comment in some shells and forms
                # (a subshell, f(), zsh's x=(a)), a word in others (bash's
                # x=(a), <(...)); refused where the two readings differ
                if RISKY_COMMENT.search(line, i):
                    raise ValueError("a # after a ) that shells read as a comment or as a word")
                kept.append(line[i:])
                break
            elif ch == "#" and (i == 0 or line[i - 1] in " \t;&|(<>"):
                if i == 0 and RISKY_COMMENT.search(line):
                    while read < len(out):
                        glued_hash(out[read], before)
                        read += 1
                    if any(f != "$(" for f in before):
                        raise ValueError("a # at a line's start inside a group, where it may be no comment")
                kept.append(line[i:])  # a comment: its quotes and << are text
                break
            elif ch == "$" and dollar != i - 1:  # $$ is one expansion
                dollar = i
            elif line.startswith("<<", i):
                if line.startswith("<<<", i):
                    kept.append("<<<")
                    i += 3
                    continue
                m = PLAIN_OPENER.match(line, i)
                if not m:
                    unread = "a heredoc word that isn't plain (letters, digits and _, quoted whole or not at all)"
                    if not odd_backslashes(line) or n + 1 == len(lines):
                        raise ValueError(unread)
                    # a join at the line's end may complete it (<<EO\ then F)
                    kept.append("<<")
                    i += 2
                    continue
                word = m.group("b") or m.group("w")
                ends.append((word, m.group(1) == "-", bool(m.group("b") or m.group("q"))))
                if at_opener is None:
                    at_opener = list(stack)
                inside.append(len(stack))
                kept.append("<< " + word)
                i = m.end()
                continue
            kept.append(ch)
            i += 1
        if join:
            # read the joined line again from its start, so that what the
            # join puts together ($\ then (, <<EO\ then F) is read whole
            lines[n:n + 2] = [line[:-1] + lines[n + 1]]
            stack[:] = stack0
            continue
        if unread:
            raise ValueError(unread)
        # bash starts the bodies after the first newline outside the quotes
        # and groups opened since the first opener
        if ends and stack != at_opener[:len(stack)]:
            raise ValueError("a heredoc whose opening line a quote or $( carries on to the next line")
        out.append("".join(kept))
        n += 1
        for word, dash, quoted in ends:
            while True:
                if n == len(lines):
                    raise ValueError("a heredoc with no end line")
                raw = lines[n]
                n += 1
                while not quoted and odd_backslashes(raw) and n < len(lines):
                    raw = raw[:-1] + "\n" + lines[n]
                    n += 1
                body = raw.replace("\n", "")
                if dash:
                    # bash joins and then drops the tabs; zsh drops the
                    # first line's tabs and then joins
                    first, _, rest = raw.partition("\n")
                    zsh = first.lstrip("\t") + rest.replace("\n", "")
                    body = body.lstrip("\t")
                    if (body == word) != (zsh == word):
                        raise ValueError("a <<- body line that bash and zsh end differently")
                if body == word:
                    break
    return "\n".join(out)


def normalize(cmd):
    """Joins backslash line breaks and drops heredoc bodies, as sh reads
    them (strip_heredocs, which raises ValueError for a heredoc word it
    can't read)."""
    return strip_heredocs(cmd)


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


GLUED_WORD = re.compile(r"#[^ \t;&|<>()'\"`\\$]*")


def words_after_glued_hash(tail):
    """For tail, the rest of a line from a # written right after a ): true
    when anything but blanks follows the #'s own word, its plain characters
    up to a blank or an operator. Bash reads x=(a)#b, <(true)#b and
    $(true)#b as one word, so the words after it run; after a subshell's
    (true)#b they are a comment. The gates don't tell the forms apart, so
    they refuse such a line as unparsed. A quote, backslash, backquote or
    $ ends the own word too, so it counts as what follows: a quote there
    runs on to the next line in the shell."""
    return bool(tail[GLUED_WORD.match(tail).end():].strip())


ARITHMETIC = ("((", "$((", "a(", "$[", "a[")


def glued_hash(line, stack=None):
    """Returns where line's comment starts: the first # that starts a
    word (after a blank, an operator or the line's start, but not after
    an escaped blank or operator, as in a\\ #x), outside quotes,
    backquotes, ${...} and arithmetic, not escaped; len(line) when it
    has none. stack, a list, holds the quotes and groups open where the
    line starts (commands() passes what the line before left open), and
    is left holding those open where the line ends, or where its comment
    starts: the comment ends at the line's end, and they stay open for
    the next line. Read as bash 3.2 and zsh read it:

    - a "$(...)", "${...}" or "`...`" starts new quoting inside the "...";
    - in backquotes a comment (also a # right after the opening
      backquote) ends at the closing backquote, and its quotes are
      text, so it is no comment of the line;
    - in ${...} and in arithmetic, ((...)), $((...)) and $[...] (to
      its ], counting the [...] in it), also inside its parentheses, a
      # is no comment (`${#x}`, `(( (1 > #x) ))`, zsh's `$((#x))`, and
      `$[ #x ]`, old arithmetic that bash and zsh read; zsh reads
      `$$[...]` as a subscript of $$, with no comment in it either);
    - a (( or $(( closed by a lone ) is two groups, a ( or $( with a
      subshell in it, and the outer one is still open;
    - in $(...) a comment runs to the line's end, so it is the line's.

    Every ) counts as an operator, also the one closing $(...) or x=(a),
    where bash reads a # right after it as part of the word: cutting
    there is harmless, since a # glued to a ) with words after it raises
    first. Raises ValueError when a # right after a ), at or before the
    comment's start, outside quotes, backquotes, ${...} and arithmetic,
    and not after an escaped \\), has anything but blanks after its own
    word (words_after_glued_hash); and where bash 3.2 and zsh read the
    rest of the line apart: at a ' in arithmetic or in a ${...} directly
    inside "..." or arithmetic (not inside a "$(...)" there), which bash
    reads as a quote and zsh as text, and at a { in a ${...}, which zsh
    counts and bash does not.

    Not read: a ) that closes no group, as in a case pattern inside
    $(...), which still closes one, as in strip_heredocs
    (docs/TOOLING.md, "Gate and hook parsing bugs"); gh_calls also walks commands()' whole reading,
    and its reading with no stack carried. Nor is $'...': gh_calls
    reads it in a reading of its own (ansi_c_quotes)."""
    # stack: the open quotes and groups, innermost last: ' and " (quotes),
    # ` (backquotes), $( (command substitution), ( (any other group), ${
    # (parameter expansion), ((, $(( and $[ (arithmetic), a( and a[ (a
    # group or a [...] inside arithmetic)
    stack = [] if stack is None else stack
    escaped, i, n = -1, 0, len(line)
    while i < n:
        c, top = line[i], stack[-1] if stack else ""
        if top == "'":
            if c == "'":
                stack.pop()
        elif c == "\\":
            escaped = i + 1
            i += 2
            continue
        elif line.startswith("$((", i):
            stack.append("$((")
            i += 3
            continue
        elif line.startswith("$(", i):
            stack.append("$(")
            i += 2
            continue
        elif line.startswith("${", i):
            stack.append("${")
            i += 2
            continue
        elif line.startswith("$[", i):
            stack.append("$[")
            i += 2
            continue
        elif c == "`":
            if top == "`":
                stack.pop()
            else:
                stack.append("`")
        elif top == '"':
            if c == '"':
                stack.pop()
        elif c == '"':
            stack.append('"')
        elif c == "'":
            if top == "${" and next((f for f in reversed(stack) if f != "${"), "") in ('"',) + ARITHMETIC:
                raise ValueError("a ' in a quoted ${...} or one in arithmetic, which bash reads as a quote and zsh as text")
            if top in ARITHMETIC:
                raise ValueError("a ' in arithmetic, which bash reads as a quote and zsh as text")
            stack.append("'")
        elif top == "${":
            if c == "}":
                stack.pop()
            elif c == "{":
                raise ValueError("a { in ${...}, which zsh counts and bash does not")
        elif top in ("$[", "a["):
            if c == "[":
                stack.append("a[")
            elif c == "]":
                stack.pop()
        elif top in ARITHMETIC:
            if c == "(":
                stack.append("a(")
            elif top == "a(":
                if c == ")":
                    stack.pop()
            elif line.startswith("))", i):
                stack.pop()
                i += 2
                continue
            elif c == ")":
                # a lone ): bash and zsh read the (( as two groups, and
                # the outer one is still open
                stack[-1] = top[:-1]
        elif line.startswith("((", i):
            stack.append("((")
            i += 2
            continue
        elif c == "(":
            stack.append("(")
        elif c == ")":
            if top in ("$(", "("):
                stack.pop()
        elif c == "#":
            word_start = i == 0 or line[i - 1] in " \t;&|()<>" and escaped != i - 1
            # right after the opening backquote, a # starts a comment too
            word_start = word_start or top == "`" and line[i - 1] == "`" and escaped != i - 1
            if top == "`":
                if word_start:
                    # a comment in backquotes: to the closing backquote
                    j = i
                    while j < n and line[j] != "`":
                        j += 2 if line[j] == "\\" else 1
                    i = j
                    continue
            else:
                glued = i > 0 and line[i - 1] == ")" and escaped != i - 1
                if glued and words_after_glued_hash(line[i:]):
                    raise ValueError("words after a # glued to a ), which bash may run")
                if word_start:
                    return i  # a comment
        i += 1
    return n


# The escapes of one character after the \ (a letter, \, ', " or ?) that
# bash and zsh both decode in $'...'.
ANSI_C_LETTERS = {"a": "\a", "b": "\b", "e": "\x1b", "E": "\x1b", "f": "\f", "n": "\n",
                  "r": "\r", "t": "\t", "v": "\v", "\\": "\\", "'": "'", '"': '"', "?": "?"}
# \x, \u and \U: the most hex digits each takes.
ANSI_C_HEX = {"x": 2, "u": 4, "U": 8}


def ansi_c_unit(text, i, zsh, nul=None):
    r"""Decodes the escape or character of a $'...' quote's text (between
    its quotes) at i, as bash (bash 5: \U decoded) or zsh decodes it;
    returns (decoded, next index). Both: the one-letter escapes
    (ANSI_C_LETTERS), \NNN (1 to 3 octal digits, the value cut to 8
    bits), \xHH, \uHHHH and \UHHHHHHHH (1 to 2, 4 or 8 hex digits).
    bash: \cX is the control character of X (a \\ after it is one \);
    any other escape, and \x, \u or \U with no digit, keeps its \. zsh:
    \C-X or \CX the control character of X (its meta bit kept), \M-X or
    \MX X with its top bit set (X a character or an escape, nothing at
    the end, or after another \C or \M nothing); any other
    escape is the character without its \, and \x, \u or \U with no
    digit a NUL. Raises ValueError at a decoded NUL (bash ends the quote's
    text there, zsh keeps it and a program it runs gets the word cut at
    it), or with nul given returns nul for it; and past Unicode's last
    code point, or with nul given returns nul there too. Raises nothing
    else, and with nul given nothing at all: a gate's look (unquoted)
    must read every quote."""
    n = len(text)
    if text[i] != "\\" or i + 1 == n:
        return text[i], i + 1
    c, j = text[i + 1], i + 2
    if c in ANSI_C_LETTERS:
        return ANSI_C_LETTERS[c], j
    if c in "01234567":
        k = j
        while k < n and k < j + 2 and text[k] in "01234567":
            k += 1
        v = int(text[i + 1:k], 8) & 0xFF
    elif c in ANSI_C_HEX:
        k = j
        while k < n and k < j + ANSI_C_HEX[c] and text[k] in "0123456789abcdefABCDEF":
            k += 1
        if k == j and not zsh:
            return "\\" + c, j
        v = int(text[j:k], 16) if k > j else 0
        if v > 0x10FFFF:
            if nul is not None:
                return nul, k
            raise ValueError("a $'...' escape past Unicode")
    elif not zsh and c == "c" and j < n:
        k = j + 2 if text.startswith("\\\\", j) else j + 1
        # one character: an upper-cased ß is SS
        x = text[j].upper() if text[j].isascii() else text[j]
        v = 0x7F if x == "?" else ord(x) & 0x1F
    elif zsh and c in "CM":
        if text.startswith("-", j):
            j += 1
        if j == n:
            return "", j
        x, k = ansi_c_unit(text, j, zsh, nul)
        if x == nul or not x:  # a NUL, or \C or \M at the end
            return x, k
        if c == "M":
            v = ord(x) | 0x80
        else:  # the meta bit kept: \C-\M-a is 0x81
            v = 0x7F if x == "?" else ord(x) & 0x9F
    else:
        return (c if zsh else "\\" + c), j
    if v == 0:
        if nul is not None:
            return nul, k
        raise ValueError("a NUL in $'...', where bash ends the quote and zsh the word")
    return chr(v), k


def ansi_c_quotes(cmd, zsh=False, nul=None):
    """cmd with each $'...' outside other quotes and comments written as
    a '...' quote of the same text, read as bash and zsh read it: in
    $'...' a backslash escapes the next character, so $'\\'' is one quoted
    '. glued_hash, shlex and push-gate's clean() read only '...' and
    "...", where $'\\'' closes at \\' and opens a new quote at the next ',
    hiding the rest of the line; the gates read cmd both ways (gh_calls,
    push-gate's readings). The escapes are decoded as bash decodes them,
    or with zsh as zsh does (ansi_c_unit), so $'\\x67it' reads as git; a
    decoded line break is written as a blank, which is part of the word
    as the line break is, since commands() reads line by line. A # that
    starts a word outside quotes (after a blank, an operator or the
    start, not after an escaped one) starts a comment, to the end of its
    line, whose text is kept as it is.

    Raises ValueError at a $'...' left open; at a quote after $$ or a
    longer run of $, which bash reads as the pid $$ and a '...' quote and
    zsh as the pid and a $'...' quote; at a $' after a $( in "...",
    or in backquotes, which this reading doesn't follow: a "$(...)"
    starts new quoting (with no $( before it, a $' in "..." is text, kept
    as it is), and in backquotes \\\\ and \\$ lose their \\ first; and where
    ansi_c_unit raises (with nul given, a decoded NUL is written as nul
    instead)."""
    out, i, n, quote, escaped, opened = [], 0, len(cmd), None, -1, 0
    while i < n:
        c = cmd[i]
        if quote == "'":
            if c == "'":
                quote = None
        elif c == "\\":
            out.append(cmd[i:i + 2])
            escaped = i + 1
            i += 2
            continue
        elif c == "`":
            j = i + 1
            while j < n and cmd[j] != "`":
                j += 2 if cmd[j] == "\\" else 1
            if "$'" in cmd[i:j]:
                raise ValueError("a $' in backquotes, where \\\\ and \\$ change before it is read")
            out.append(cmd[i:j + 1])
            i = j + 1
            continue
        elif quote == '"':
            if c == '"':
                quote = None
            elif cmd.startswith("$'", i) and "$(" in cmd[opened:i]:
                raise ValueError("a $' in \"...\", which a \"$(...)\" in it may read as a quote")
        elif c in "'\"":
            quote, opened = c, i
        elif c == "#" and (i == 0 or cmd[i - 1] in " \t\n;&|()<>" and escaped != i - 1):
            end = cmd.find("\n", i)
            end = n if end < 0 else end
            out.append(cmd[i:end])
            i = end
            continue
        elif c == "$":
            j = i
            while j < n and cmd[j] == "$":
                j += 1
            if j < n and cmd[j] == "'":
                if j - i > 1:
                    raise ValueError("a quote after $$, which bash and zsh read differently")
                start, j = j + 1, j + 1
                while j < n and cmd[j] != "'":
                    j += 2 if cmd[j] == "\\" else 1
                if j >= n:
                    raise ValueError("a $'...' quote left open")
                raw, text, k = cmd[start:j], [], 0
                while k < len(raw):
                    unit, k = ansi_c_unit(raw, k, zsh, nul)
                    text.append(unit)
                text = "".join(text).replace("\n", " ")
                out.append("'" + text.replace("'", "'\\''") + "'")
                i = j + 1
                continue
            out.append(cmd[i:j])
            i = j
            continue
        out.append(c)
        i += 1
    return "".join(out)


# A $'...' quote wherever it stands, for unquoted's reading that ignores
# the quoting around it.
ANSI_C_ANYWHERE = re.compile(r"\$'((?:\\[\s\S]|[^'\\])*)'")


def ansi_c_text(text, zsh, nul):
    """The text of a $'...' quote (between its quotes) decoded
    (ansi_c_unit)."""
    out, k = [], 0
    while k < len(text):
        unit, k = ansi_c_unit(text, k, zsh, nul)
        out.append(unit)
    return "".join(out)


def unquoted(cmd):
    """cmd's texts as the shell reads its words, for a gate's look for the
    words it guards (mentions). Backslash line breaks are joined (an
    escaped backslash before one is kept). Then, as bash and as zsh decode
    $'...': cmd with its quotes read (ansi_c_quotes); and, since that
    reading follows the quoting around a $'...' and fails at some forms
    the shells run ($$', a $' in backquotes), cmd with every $'...'
    decoded wherever it stands, once as written and once with \\ read as
    \\: a script in "..." for sh -c or eval holds a $'...' its own shell
    decodes, and hook input that isn't JSON holds the command with its
    backslashes doubled; and cmd undecoded, also once as written and once
    with \\\\ read as \\, since the reading that ignores quoting takes a
    '$' quote for the start of a $'...' and would decode a plain gi\\t
    there as gi and a tab. In each, the $ before a quote and then every
    quote and backslash are taken out, so gi''t, g\\it, $'\\x67it' and
    $'\\g\\i't (zsh) each read as git, and a decoded NUL, where the word's
    text ends for a program it runs, or an escape past Unicode, as a
    blank. Wider than the shell, never narrower: a quote or backslash
    that the shell keeps is taken out too."""
    joined = re.sub(r"(?<!\\)((?:\\\\)*)\\\n", r"\1", cmd)
    texts = [joined, joined.replace("\\\\", "\\")]
    for zsh in (False, True):
        try:
            texts.append(ansi_c_quotes(joined, zsh, nul=" "))
        except ValueError:
            pass  # the reading below decodes each $'...' all the same
        for t in (joined, joined.replace("\\\\", "\\")):
            texts.append(ANSI_C_ANYWHERE.sub(lambda m: ansi_c_text(m.group(1), zsh, " "), t))
    return list(dict.fromkeys(re.sub(r"[\"'\\]", "", re.sub(r"\$+(?=[\"'])", "", t)) for t in texts))


def mentions(pattern, cmd):
    """Whether pattern matches cmd as written or as the shell reads its
    words (unquoted). A bug in that reading counts as a match: the gates'
    fallbacks call this, and a gate fails closed for what it guards."""
    try:
        texts = unquoted(cmd)
    except Exception:
        return True
    return any(pattern.search(t) for t in (cmd, *texts))


def shell_words(line):
    """shlex's tokens of line, operators apart, with no comments: raises
    ValueError on a quote left open."""
    lex = shlex.shlex(line, posix=True, punctuation_chars=";&|()")
    lex.whitespace_split = True
    lex.commenters = ""
    return lex


def line_commands(line, stop_at_hash):
    """line's simple commands (lists of words), split by shlex; with
    stop_at_hash, a token starting with # ends the line."""
    out, cur = [], []
    for tok in shell_words(line):
        if stop_at_hash and tok.startswith("#"):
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


def commands(cmd, cut=True, carry=True):
    """Splits cmd into simple commands (lists of words). A # at the start
    of a word, outside quotes and not escaped, starts a comment, to the
    end of its line, as in sh: the line is cut there (glued_hash) before
    shlex, which takes the quotes and escapes out of \\#x and ""#x and
    can't tell those words from a comment. With cut false, each line is
    read whole instead, ending at a token starting with #, as before the
    cut: glued_hash misreads $'...' (which gh_calls also reads through
    ansi_c_quotes) and a ) that closes no group, where the whole reading
    may read on (gh_calls walks it too). The cut reading carries
    glued_hash's stack from one line to the next, so a quote, group or
    arithmetic that runs onto the next line ("$(..., ((..., `..., $[...)
    keeps a # at that line's start out of the comment; cmd comes with
    its heredoc bodies dropped (normalize), so their text opens nothing.
    With carry false, each line is cut from an empty stack instead, as
    before the carry: in the carried reading, what glued_hash misreads
    on one line (a ) that closes no group) is carried on and can cut a
    later line where the shell reads text, so gh_calls walks both. Raises
    ValueError for a line with words after a # glued to a ), or a ' or {
    that bash and zsh read apart (glued_hash), or one shlex can't
    split."""
    out, stack = [], []
    for line in cmd.split("\n"):
        end = glued_hash(line, stack if carry else [])
        out += line_commands(line[:end], False) if cut else line_commands(line, True)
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
    """Blocks unless the marker in checkout d names sha (default: HEAD).

    When HEAD is marked and only sha (the PR's head on GitHub) differs,
    and sha is an older commit of HEAD's branch, the message says why:
    HEAD is not pushed yet (a push in the same command runs after the
    gate), or GitHub still shows the old head for a few seconds after
    the push. Pushed or not is read from the local refs: the upstream,
    or origin/<branch> for a branch pushed without -u (a slice's claim,
    rebase.py's push). Any other sha (another branch's PR, a head ahead
    of HEAD) gets the plain refusal. With pushed, HEAD must also be its
    upstream's commit."""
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
    if dirty:
        block("%s has uncommitted changes; commit them and run .claude/hooks/mark-ready.sh again." % top)
    up = rev(top, "@{upstream}")
    if marked == head and sha != head and behind(top, sha, head):
        # HEAD is marked; only the PR's head on GitHub is behind it
        branch = rev(top, "--abbrev-ref", "HEAD") or "<branch>"
        if (up or rev(top, "refs/remotes/origin/" + branch)) != head:
            block(
                "HEAD %s is marked but not pushed (%s is %s): run git push origin %s "
                "in a command of its own (the gate runs before any part of a command), "
                "then retry." % (head[:12], what, sha[:12], branch)
            )
        block(
            "HEAD %s is marked and pushed, but GitHub still shows the old head (%s is "
            "%s). Wait until gh pr view --json headRefOid gives %s, then retry."
            % (head[:12], what, sha[:12], head[:12])
        )
    if marked != sha or sha != head:
        block(
            "%s %s has not passed .claude/hooks/mark-ready.sh in %s (marked: %s, HEAD: %s). "
            "Finish the pr-ready skill (hand check, make check, conformance, reviews, "
            "fixups folded in), then run the mark script in that worktree."
            % (what, sha[:12], top, marked[:12] or "none", head[:12])
        )
    if pushed and up != head:
        block(
            "push %s first (git push -u origin <branch>), in a command of its own: "
            "the PR is made from the pushed branch." % head[:12]
        )


def rev(top, *args):
    """git rev-parse args in top, or "" when it fails (no such ref)."""
    try:
        return git(top, "rev-parse", *args)
    except Exception:
        return ""


def behind(top, sha, head):
    """True when sha is a commit before head on head's history; False
    when it is not, or is not known here (never fetched)."""
    try:
        git(top, "merge-base", "--is-ancestor", sha, head)
        return True
    except Exception:
        return False


def has_flag(args, *names):
    for a in args:
        if a in names:
            return True
        for n in names:
            if n.startswith("--") and a.startswith(n + "="):
                return a.split("=", 1)[1].lower() in ("true", "t", "1")
    return False


def asks_help(args):
    """Whether gh would print the command's usage and act on nothing:
    -h, --help or --help=<bool> before any `--`, the last one winning.
    gh takes the word after a flag that wants a value as that value,
    even one that starts with a dash (`--title --help`), so a help word
    counts only after a word that is no flag or that holds its own
    value (`--title=x`); after a flag with no value (`--fill --help`)
    it is refused too, which costs only a usage text. A false
    --help=<bool> turns help off wherever it stands."""
    end = args.index("--") if "--" in args else len(args)
    want = False
    for i, a in enumerate(args[:end]):
        on = a in ("-h", "--help")
        if a.startswith("--help="):
            on = a.split("=", 1)[1].lower() in ("true", "t", "1")
            if not on:
                # turns help off even where it may be a value
                want = False
        prev = args[i - 1] if i else ""
        if on and not (prev.startswith("-") and "=" not in prev):
            want = True
    return want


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
        if has_flag(rest, "-d", "--draft") or asks_help(rest):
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
        if has_flag(rest, "--undo") or asks_help(rest):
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


def gh_calls(cmd, start):
    """Yields (directory, args) for each gh command in cmd, walking its
    cd commands from start, in each of commands()' three readings (cut
    with the stack carried, cut line by line, whole), and when cmd holds
    a $', in each again of cmd with its $'...' quotes read, as bash
    and as zsh decode them where the two differ (ansi_c_quotes): each
    reading on its own, so a cd runs once in each.
    Raises ValueError, before yielding anything, when any reading can't
    split cmd."""
    readings = [commands(cmd, True), commands(cmd, True, False), commands(cmd, False)]
    if "$'" in cmd:
        for ansi in dict.fromkeys(ansi_c_quotes(cmd, zsh) for zsh in (False, True)):
            readings += [commands(ansi, True), commands(ansi, True, False), commands(ansi, False)]
    seen = set()
    for cmds in readings:
        d = start
        for words in cmds:
            words = strip_env(words)
            if not words:
                continue
            if words[0] == "cd":
                target = os.path.expanduser(words[1]) if len(words) > 1 else os.path.expanduser("~")
                d = os.path.normpath(os.path.join(d, target))
            elif os.path.basename(words[0]) == "gh" and (d, tuple(words)) not in seen:
                seen.add((d, tuple(words)))
                yield d, words[1:]


def main():
    raw = sys.stdin.read()
    try:
        data = json.loads(raw)
        cmd = data.get("tool_input", {}).get("command", "") or ""
        d = data.get("cwd") or os.getcwd()
    except Exception:
        if mentions(MENTION, raw):
            block("could not read the hook input; refusing a command that may open or ready a PR.")
        return
    # as written and as the shell reads its words: a backslash line break
    # joined, Rea''dy, \x46orReview in $'...'

    mutation_in_command = mentions(re.compile(READY_MUTATION, re.IGNORECASE), cmd)
    try:
        cmd = normalize(cmd)
    except ValueError as e:
        # the raw text, and every line break joined with nothing between, as
        # push-gate does: the join shows a word split by one (`gh pr rea\`
        # then `dy`), the raw text a line after a comment's `\`, which joins
        # nothing (`# x\` then `gh pr ready` would read `xgh`)
        joined = re.sub(r"(?<!\\)((?:\\\\)*)\\\n", r"\1", cmd)
        if mentions(MENTION, cmd) or mentions(MENTION, joined):
            block("could not parse the command (%s); refusing a command that may open or ready a PR." % e)
        return
    # as written and as the shell reads its words: g''h, gh pr rea''dy and
    # gh pr $'\x72eady' are gh pr ready
    if not mentions(MENTION, cmd):
        return
    try:
        calls = list(gh_calls(cmd, d))
    except ValueError:
        block("could not parse the command; refusing a command that may open or ready a PR.")
    for d, words in calls:
        gate_gh(d, words, mutation_in_command)


if __name__ == "__main__":
    try:
        main()
    except SystemExit:
        raise
    except Exception as e:
        block("internal error (%s); refusing a command that may open or ready a PR." % e)

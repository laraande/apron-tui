"""Tests for push-gate.py: each refusal once, and what must pass.

Run by `make check` (make hooktest). Each case runs push-gate.sh as
Claude Code does, with the hook's JSON on stdin, in a scratch repository
whose origin is a bare repository beside it.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest

# git here runs on the tests' own scratch repositories. A GIT_DIR (and the
# like) inherited from the caller, as `git rebase --exec` sets in a linked
# worktree, would point every command at the caller's repository instead.
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "push-gate.sh")


def load_pr_gate():
    import importlib.util

    spec = importlib.util.spec_from_file_location("pr_gate", os.path.join(os.path.dirname(HOOK), "pr-gate.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def sh(d, *args):
    subprocess.run(args, cwd=d, check=True, capture_output=True, text=True)


class PushGateTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        root = cls.tmp.name
        origin = os.path.join(root, "origin.git")
        cls.repo = os.path.join(root, "repo")
        sh(root, "git", "init", "-q", "--bare", "-b", "main", origin)
        sh(root, "git", "clone", "-q", origin, cls.repo)
        r = cls.repo
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(r, "git", "config", k, v)
        sh(r, "git", "switch", "-q", "-c", "main")
        with open(os.path.join(r, "README.md"), "w") as f:
            f.write("x\n")
        os.makedirs(os.path.join(r, ".claude"))
        with open(os.path.join(r, ".claude", "keep.json"), "w") as f:
            f.write("{}\n")
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "init")
        sh(r, "git", "push", "-q", "origin", "main")
        # m2/ok changes only code (and its own scenario); the rest each
        # change one protected path (docs/PROCESS.md, "Protected paths").
        for branch, path in (
            ("m2/ok", "main.go"),
            ("m2/hc", "handcheck/m2.hc"),
            ("m2/bad", ".claude/x.json"),
            ("m2/bad2", "CLAUDE.md"),
            ("m2/nested", "internal/CLAUDE.md"),
            ("m2/local", "CLAUDE.local.md"),
            ("m2/mcp", ".mcp.json"),
            ("fix/make", "Makefile"),
            ("m2/tools", "tools/x/main.go"),
            ("m2/hcconf", "handcheck/handcheck.conf"),
            ("m2/ci", ".github/workflows/ci.yml"),
            ("m2/gomod", "go.mod"),
            ("m2/gosum", "go.sum"),
            ("m2/proto", "protocol"),
            # git quotes a path with a non-ASCII byte unless -z.
            ("m2/quoted", ".github/workflows/\u00e9.yml"),
            ("m2/quoted2", "dir \u00e9/CLAUDE.md"),
        ):
            sh(r, "git", "switch", "-q", "-c", branch, "main")
            os.makedirs(os.path.dirname(os.path.join(r, path)), exist_ok=True)
            with open(os.path.join(r, path), "w") as f:
                f.write("y\n")
            sh(r, "git", "add", ".")
            sh(r, "git", "commit", "-q", "-m", branch)
        # Branches the result check refuses for something not protected.
        sh(r, "git", "switch", "-q", "-c", "m2/attrs", "main")
        with open(os.path.join(r, ".gitattributes"), "w") as f:
            f.write("*.go -diff\n")
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "m2/attrs")
        sh(r, "git", "switch", "-q", "-c", "m2/exec", "main")
        with open(os.path.join(r, "tool.sh"), "w") as f:
            f.write("#!/bin/sh\n")
        os.chmod(os.path.join(r, "tool.sh"), 0o755)
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "m2/exec")
        sh(r, "git", "switch", "-q", "-c", "m2/lintmod", "main")
        os.makedirs(os.path.join(r, "lint"))
        with open(os.path.join(r, "lint", "go.mod"), "w") as f:
            f.write("module lint\n")
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "m2/lintmod")
        # m2/moved renames a protected file out of its folder: a diff
        # with rename detection names only the new path.
        sh(r, "git", "switch", "-q", "-c", "m2/moved", "main")
        sh(r, "git", "mv", ".claude/keep.json", "keep.json")
        sh(r, "git", "commit", "-q", "-m", "m2/moved")
        # m2/merged merged a main that moved on after it left, with a
        # protected change of main's own: main's change isn't the branch's.
        sh(r, "git", "switch", "-q", "-c", "m2/merged", "main")
        with open(os.path.join(r, "merged.go"), "w") as f:
            f.write("package m\n")
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "m2/merged")
        sh(r, "git", "switch", "-q", "main")
        with open(os.path.join(r, ".claude", "keep.json"), "w") as f:
            f.write("{\"v\": 2}\n")
        sh(r, "git", "commit", "-q", "-am", "main moves on")
        sh(r, "git", "push", "-q", "origin", "main")
        sh(r, "git", "switch", "-q", "m2/merged")
        sh(r, "git", "merge", "-q", "--no-edit", "main")
        # m2/onbad adds plain code on top of m2/bad's protected change:
        # measured from m2/bad, it passes.
        sh(r, "git", "switch", "-q", "-c", "m2/onbad", "m2/bad")
        with open(os.path.join(r, "onbad.go"), "w") as f:
            f.write("package m\n")
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "m2/onbad")
        sh(r, "git", "switch", "-q", "-c", "chore/x", "main")

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def run_hook(self, payload, cwd=None, branch="chore/x", chain=False):
        sh(self.repo, "git", "switch", "-q", branch)
        data = {"cwd": cwd or self.repo}
        data.update(payload)
        env = {k: v for k, v in os.environ.items() if k != "APRON_CHAIN"}
        if chain:
            env["APRON_CHAIN"] = "1"
        return subprocess.run([HOOK], input=json.dumps(data), capture_output=True, text=True, env=env)

    def bash(self, command, **kw):
        return self.run_hook({"tool_name": "Bash", "tool_input": {"command": command}}, **kw)

    def assertRefused(self, r, cmd):
        self.assertEqual(r.returncode, 2, "not refused: %s\n%s" % (cmd, r.stderr))
        self.assertIn("push-gate:", r.stderr)

    def assertAllowed(self, r, cmd):
        self.assertEqual(r.returncode, 0, "refused: %s\n%s" % (cmd, r.stderr))

    def test_refuses_push_to_main(self):
        for cmd in (
            "git push origin main",
            "git push origin HEAD:main",
            "git push origin chore/x:refs/heads/main",
            "git push --all origin",
            "git push --mirror origin",
            "git -C %s push origin main" % self.repo,
            "cd %s && git push origin main" % self.repo,
            "GIT_TRACE=0 git push origin main",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        self.assertRefused(self.bash("git push", branch="main"), "git push on main")
        self.assertRefused(self.bash("git push origin HEAD", branch="main"), "git push origin HEAD on main")

    def test_refuses_push_to_main_in_shell_forms(self):
        # Redirections, keywords and wrappers an agent writes by habit.
        for cmd in (
            "git push origin main 2>&1",
            "git push origin main >/dev/null",
            "if true; then git push origin main; fi",
            "for b in a; do git push origin main; done",
            "{ git push origin main; }",
            "sudo git push origin main",
            "xargs -n1 git push origin main",
            "sh -c 'git push origin main'",
            "bash -lc 'cd /tmp && git push origin main'",
            "eval git push origin main",
            "git push origin @:main",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in ("git push origin 2>&1", "git push origin 2>&1 | tail -3", "git push 2> log", "git push origin @"):
            self.assertRefused(self.bash(cmd, branch="main"), cmd + " on main")

    def test_refuses_push_to_main_around_substitutions(self):
        # Words after $(...), `...` or <(...) still count, and git inside
        # one is checked too.
        for cmd in (
            "git -C $(pwd) push origin main",
            "git -C \"$(git rev-parse --show-toplevel)\" push origin main",
            "git push origin $(echo x) main",
            "git push origin `echo x` main",
            "git push origin <(true) HEAD:main",
            "echo $(git push origin main)",
            "echo \"$(gh pr merge 5)\"",
            "git push --repo origin main",
            "git push --repo=origin main",
            "git push origin ma\\\nin",
            "gh pr -R o/r merge 1",
            "gh pr --repo=o/r merge 1",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            'git push -u origin "$(git branch --show-current)"',
            "git push origin $(git branch --show-current):$(git branch --show-current)",
        ):
            self.assertRefused(self.bash(cmd, branch="main"), cmd + " on main")
        for cmd in (
            "echo `echo \\`gh pr merge 1\\``",
            "echo \\\\\ngit push origin main",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            'git commit -m "fix(push-gate): handle <( inside quotes"',
            'git commit -m "push-gate: a=>(b"',
            'git commit -m "see <(git push origin main)"',
        ):
            self.assertAllowed(self.bash(cmd), cmd)
        for cmd in ("echo $(git rev-parse HEAD)", "git log -1 --format=%s $(git rev-parse HEAD)", "git push origin \"$(git branch --show-current)\""):
            self.assertAllowed(self.bash(cmd), cmd)

    # The gate does not expand a variable or run a substitution; it keeps
    # refusing such a push where the value matters, and the message names
    # the way past it.
    UNREAD = (
        'git push -u origin "$b"',
        "git push origin HEAD:$b",
        'git push -u origin "$(git branch --show-current)"',
    )

    def assertNamesWayPast(self, r, cmd):
        self.assertRefused(r, cmd)
        self.assertIn("write the branch name out", r.stderr, cmd)
        self.assertIn("cd into the branch's worktree", r.stderr, cmd)

    def test_unread_destination_on_main_names_the_way_past(self):
        for cmd in self.UNREAD:
            self.assertNamesWayPast(self.bash(cmd, branch="main"), cmd + " on main")
            self.assertNamesWayPast(self.bash(cmd, branch="main", chain=True), cmd + " on main, chain")
        # a destination written out keeps the plain message
        r = self.bash("git push origin main")
        self.assertRefused(r, "git push origin main")
        self.assertNotIn("write the branch name out", r.stderr)

    def test_unread_source_in_chain_names_the_way_past(self):
        # The protected-path check diffs the source, which it cannot read.
        for cmd in (self.UNREAD[0], self.UNREAD[2]):
            r = self.bash(cmd, chain=True)
            self.assertNamesWayPast(r, cmd + " in the chain")
            self.assertIn("git push -u origin HEAD", r.stderr, cmd)
        # HEAD:$b pushes a known source, but the result check must see
        # that the destination is the same branch.
        self.assertNamesWayPast(self.bash(self.UNREAD[1], branch="m2/ok", chain=True),
                                self.UNREAD[1] + " in the chain")
        # outside the chain, off main, nothing needs the value
        for cmd in self.UNREAD:
            self.assertAllowed(self.bash(cmd), cmd)

    def test_allows_multiline_quoted_text(self):
        for cmd in (
            'git commit -m "feat: x\n\nthe push gate refuses merges"',
            'gh pr create --draft --title t --body "line one\nmerge later"',
            "git commit -m 'a\n# not a comment\ngit push origin main'",
        ):
            self.assertAllowed(self.bash(cmd), cmd)
        self.assertRefused(self.bash("echo 'a\nb'\ngit push origin main"), "push after a multi-line string")

    FORCE = (
            "git push --force origin chore/x",
            "git push -f origin chore/x",
            "git push -fu origin chore/x",
            "git push --force-with-lease origin chore/x",
            "git push --force-with-lease=chore/x origin chore/x",
            "git push --force-if-includes origin chore/x",
            "git push origin +chore/x",
    )

    def test_refuses_force_push_in_chain(self):
        for cmd in self.FORCE:
            self.assertRefused(self.bash(cmd, chain=True), cmd)

    def test_allows_force_push_outside_chain(self):
        # A draft mockup PR's pushed commits get review fixes folded in.
        for cmd in self.FORCE:
            self.assertAllowed(self.bash(cmd), cmd)

    def test_refuses_forced_push_to_main_outside_chain(self):
        for cmd in ("git push --force origin main", "git push origin +main", "git push origin +HEAD:main"):
            self.assertRefused(self.bash(cmd), cmd)

    def test_refuses_remote_branch_deletion(self):
        for cmd in (
            "git push --delete origin chore/x",
            "git push -d origin chore/x",
            "git push origin :chore/x",
            "git push --prune origin",
            "gh api -X DELETE repos/o/r/git/refs/heads/chore/x",
        ):
            self.assertRefused(self.bash(cmd), cmd)

    def test_refuses_merge(self):
        for cmd in (
            "gh pr merge 5",
            "gh pr merge --auto --squash 5",
            "gh api -X PUT repos/o/r/pulls/5/merge",
            "gh api repos/o/r/merges -f base=main -f head=x",
            "gh api graphql -f query='mutation { mergePullRequest(input: {}) { clientMutationId } }'",
            "gh api graphql -f query='mutation { enablePullRequestAutoMerge(input: {}) { clientMutationId } }'",
            "gh api -X PATCH repos/o/r -F allow_auto_merge=true",
            "gh repo edit --enable-auto-merge",
        ):
            self.assertRefused(self.bash(cmd), cmd)

    def test_sees_commands_after_a_heredoc_opener(self):
        for cmd in (
            "cat <<EOF | gh pr merge 5\nx\nEOF",
            "cat <<'EOF' | git push origin HEAD:main\nx\nEOF",
            "git commit -q -F - <<EOF && git push origin HEAD:main\nmsg\nEOF",
        ):
            self.assertRefused(self.bash(cmd), cmd)

    def test_reads_an_ansi_c_quote(self):
        # in $'...' a backslash escapes the next character, so $'\'' is one
        # quoted ': a reader that closes the quote at \' opens a new one at
        # the next ', hiding the rest of the line
        for cmd in (
            "echo $'\\''; git push origin HEAD:main #'",
            "echo $'a\\'b'; git push origin HEAD:main #'",
            "echo $(echo $'\\'' ); git push origin HEAD:main #')",
            "echo `echo $'\\''`; git push origin HEAD:main #'",
            # bash reads $$' as the pid and a '...' quote, zsh as the pid
            # and a $'...' quote: refused as unparsed
            "echo $$'\\''; git push origin HEAD:main #'",
            "echo $$$'\\''; git push origin HEAD:main #'",
            # after an escaped $ the ' starts a '...' quote
            "echo \\$'\\'; git push origin HEAD:main #'",
            # a redirect target: a \ there escapes the next character too
            "echo hi >$'\\''; git push origin HEAD:main #'",
            "cat <<<$'\\''; git push origin HEAD:main #'",
            "echo hi >\\'; git push origin HEAD:main #'",
            # in "$(...)" a $' is refused as unparsed
            "x=\"$(echo $'\\'' ')' ; git push origin HEAD:main)\"",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            "git log -1 --format=$'%h\\t%s'",
            "git log -1 --format=$'%h\\'s' # it's a comment",
            "echo hi >$'out\\'s'",
            # in "..." with no $( before it, a $' is text
            "git commit -m \"fix: refuse a $' in quotes\"",
            "echo \"$'\" '; git push origin HEAD:main #'",
        ):
            self.assertAllowed(self.bash(cmd), cmd)

    def test_reads_a_word_with_quotes_or_escapes_in_it(self):
        # the shell takes the quotes and backslashes out of a word and
        # decodes the escapes of $'...' (as bash, and as zsh, the Bash
        # tool's shell, which drops the \ of an escape it doesn't know)
        for cmd in (
            "gi''t push origin HEAD:main",
            "g\\it push origin HEAD:main",
            "\"git\" pu''sh origin HEAD:main",
            "$'\\x67it' push origin HEAD:main",
            "git $'pu\\x73h' origin HEAD:main",
            "$'\\147\\151t' push origin HEAD:main",
            "$'\\g\\i't push origin HEAD:main",
            "git push origin $'HEAD:\\u006dain'",
            "$'\\x67h' pr merge 5",
            # a NUL: bash ends the quote there, zsh the word
            "git push origin $'HEAD:main\\0x'",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            "gi''t status",
            "$'\\x67it' log -1 --format=$'%h\\t%s'",
            "echo $'\\x67it push origin HEAD:main'",
        ):
            self.assertAllowed(self.bash(cmd), cmd)

    def test_refuses_an_escape_beside_one_it_cannot_decode(self):
        # a $'...' the look can't decode must not hide a decoded word
        # elsewhere in the command, nor send a crash to the last-resort
        # check that reads only the text as written
        for cmd in ("echo $'\\U00110000'; $'\\x67it' push origin HEAD:main",
                    "echo $'\\c\u00df' $'\\C\\C'; $'\\x67it' push origin HEAD:main",
                    "echo $'\\c\u00df' $'\\C\\C'; git $'pu\\x73h' origin HEAD:main",
                    "echo $$'x'; $'\\x67it' push origin HEAD:main"):
            self.assertRefused(self.bash(cmd), cmd)

    def test_reads_escapes_in_a_script_and_after_an_escaped_backslash(self):
        # a $'...' in "..." that a shell or eval runs, and an escaped
        # backslash before a line break, which joins nothing
        for cmd in ("zsh -c \"$'\\x67it' push origin HEAD:main\"",
                    "eval \"$'\\x67it' push origin HEAD:main\"",
                    "echo \\\\\n$'\\x67it' push origin HEAD:main"):
            self.assertRefused(self.bash(cmd), cmd)
        self.assertAllowed(self.bash("zsh -c \"$'\\x67it' status\""), "zsh -c git status")

    def test_reads_an_escaped_word_where_a_quote_reads_as_dollar_quote(self):
        # where the quoted reading fails ($$', backquotes), a '$' quote
        # read as the start of a $'...' must not hide a plain gi\t
        for cmd in ("echo $$'a'; echo '$'; gi\\t push origin main; echo 'b'",
                    "echo `echo $'x'` '$' ; gi\\t push; : 'x'"):
            self.assertRefused(self.bash(cmd), cmd)

    def test_refuses_input_it_cannot_read_that_names_an_escaped_git(self):
        # not JSON: the command's backslashes are doubled in it; push is
        # not a word there, so the escaped git must be seen
        raw = '{"tool_input": {"command": "$\'\\\\x67it\' $\'pu\\\\x73h\' origin HEAD:main"'
        r = subprocess.run([HOOK], input=raw, capture_output=True, text=True)
        self.assertEqual(r.returncode, 2, "%r passed: %s" % (raw, r.stderr))

    def test_refuses_words_after_a_hash_glued_to_a_paren(self):
        # bash reads x=(a)#b and <(true)#b as one word, so the words after
        # it run; a reader that takes the # as a comment would skip them
        for cmd in (
            "x=(a)#b; git push origin HEAD:main",
            "diff <(true) <(true)#b; git push origin HEAD:main",
            "echo $(true)#b && git push origin HEAD:main",
            "(true)#b | git push origin HEAD:main",
            "cat >(true)#b; git push origin HEAD:main",
            "echo $((1))#b; git push origin HEAD:main",
            # guarded commands without the word push or merge
            "x=(a)#b; gh api -X DELETE repos/o/r/git/refs/heads/feature",
            # a quote in the #'s own word runs on to the next line in the
            # shell, so the words of that line run
            "echo $(true)#'\n'; git push origin HEAD:main; echo $(true)#'\necho $(true)#'",
            "echo $(true)#\"\n\"; git push origin HEAD:main #\"",
            "echo $((1))#\"\n\"; git push origin HEAD:main #\"",
            "echo \\)#\"\n\"; git push origin HEAD:main #\"",
            # an escaped blank or operator ends no word: the # is in one
            "echo \\;#x; git push origin HEAD:main",
            "echo \\ #x; git push origin HEAD:main",
            "echo \\\t#x; git push origin HEAD:main",
            "echo \\&#x; git push origin HEAD:main",
            "echo \\|#x; git push origin HEAD:main",
            "echo \\(#x; git push origin HEAD:main",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        # with nothing after its own word, the # reads the same either way;
        # after an escaped \) it is part of a word
        for cmd in (
            "echo \\)#x; git push origin HEAD:feature",
            "x=(a) #b; git push origin HEAD:main",
            "x=(a)#b\ngit status",
            "diff <(true) <(true)#b\ngit status",
        ):
            self.assertAllowed(self.bash(cmd), cmd)

    def test_reads_heredoc_ends_as_bash_does(self):
        # The end word is the whole word, its quotes taken out; a body ends
        # only at a line equal to it (after tabs for <<-). A word the gate
        # can't read exactly (quoted in part, $, a digit) is refused, as a
        # command it can't parse. it's: a quote that, read as commands,
        # would swallow the push after the real end.
        for cmd in (
            'cat <<A"B"\nx\nAB\ngit push origin HEAD:main\nA',
            'cat <<"A"B\nx\nAB\ngit push origin HEAD:main\nA',
            "cat <<A\\B\nx\nAB\ngit push origin HEAD:main\nA",
            "cat <<'A'B\nx\nAB\ngit push origin HEAD:main\nA",
            "cat <<A$B\nx\ngit push origin HEAD:main\nA",
            "cat <<2\nx\n2\ngit push origin HEAD:main",
            "cat <<EOF\n EOF\nit's\nEOF\ngit push origin HEAD:main\n'",
            "cat <<EOF\nEOF \nit's\nEOF\ngit push origin HEAD:main\n'",
            "cat <<-EOF\n  EOF\nit's\n\tEOF\ngit push origin HEAD:main\n'",
            "cat <<A <<B\nA\nit's\nB\ngit push origin HEAD:main\n'",
            "cat <<EOF;git push origin HEAD:main\nx\nEOF",
            "cat <<EOF\nEOF\ngit push origin HEAD:main\nEOF",
            # A quote in a comment opens nothing: the heredoc is still read.
            "# don't\ncat <<EOF\nit's\nEOF\ngit push origin HEAD:main\necho '",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            "cat <<EOF\nx\nEOF \ngit push --force origin main\nEOF",
            "cat <<-EOF\n\tgit push --force origin main\n\tEOF",
            "cat <<A <<B\nx\nA\ngit push --force origin main\nB",
            "echo 'a <<b' && cat <<\"EOF\"\ngit push --force origin main\nEOF",
            "cat << 'EOF' # see <<A\"B\"\ngit push --force origin main\nEOF",
            "cat <<- EOF\n\tgit push --force origin main\n\t\tEOF",
        ):
            self.assertAllowed(self.bash(cmd), cmd)

    def test_joins_backslash_line_breaks_as_bash_does(self):
        # In a quoted heredoc's body a backslash joins nothing; in an
        # unquoted one's it joins with nothing between, and the joined
        # line ends the body when it equals the word. A comment's
        # backslash joins nothing.
        for cmd in (
            "cat <<'EOF'\nx\\\nEOF\ngit push origin HEAD:main\nEOF",
            'cat <<"EOF"\nx\\\nEOF\ngit push origin HEAD:main\nEOF',
            "cat <<\\EOF\nx\\\nEOF\ngit push origin HEAD:main\nEOF",
            "cat <<EOF\nE\\\nOF\ngit push origin HEAD:main\nEOF",
            "cat <<-EOF\n\tE\\\nOF\ngit push origin HEAD:main\nEOF",
            "cat <<EOF\nx\\\\\nEOF\ngit push origin HEAD:main\nEOF",
            "# note \\\ngit push origin HEAD:main",
            "git push origin HEAD:ma\\\nin",
            # a join read before the line: it completes an opener or a $(
            "cat <<EO\\\nF\nbody\nEOF\ngit push origin HEAD:main",
            "x=$\\\n(git push origin HEAD:main)",
            # <<-: bash joins and then drops the tabs, zsh drops the first
            # line's tabs and then joins; where they end it differently
            # the command is refused as unparsed
            "cat <<-EOF\n\\\n\tEOF\ngit push origin HEAD:main\nEOF",
            "cat <<-EOF\n\t\\\n\tEOF\ngit push origin HEAD:main\nEOF",
            "bash -c 'cat <<-EOF\n\\\n\tEOF\ngit push --force origin main\nEOF'",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            "cat <<EOF\nx\\\nEOF\ngit push --force origin main\nEOF",
            "cat <<-EOF\n\tE\\\n\tOF\ngit push --force origin main\nEOF",
            "echo 'a\\\nb' && cat <<EOF\ngit push --force origin main\nEOF",
            "cat <<EO\\\nF\ngit push --force origin main\nEOF",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(self.bash(cmd), cmd)

    def test_bounds_the_work_of_many_backslash_line_breaks(self):
        # Each join reads its line again, so past MAX_JOINS the command is
        # read as unparsed (one linear join) instead of N*N work.
        pr_gate = load_pr_gate()
        many = "echo a \\\n" * (pr_gate.MAX_JOINS + 1)
        with self.assertRaises(ValueError):
            pr_gate.strip_heredocs(many + "true")
        self.assertEqual(pr_gate.strip_heredocs("echo a \\\n" * 3 + "true"), "echo a echo a echo a true")
        self.assertRefused(self.bash(many + "git push origin HEAD:main"), "many joins, then a push")
        self.assertAllowed(self.bash(many + "true"), "many joins")

    def test_refuses_a_heredoc_it_cannot_end(self):
        # No end line (a << in arithmetic, `EOF)` that bash ends in $()),
        # an opening line a quote, $( or ` carries on, $'...' quoting,
        # and a # inside a word: refused, or read as bash reads them.
        for cmd in (
            "n=$((1 << k))\ngit push origin HEAD:main",
            "(( a<<b ))\ngit push origin HEAD:main",
            "x=$(cat <<EOF\nx\nEOF)\ngit push origin HEAD:main",
            "cat <<EOF $(\ngit push origin HEAD:main\n)\nEOF",
            "cat <<EOF `\ngit push origin HEAD:main\n`\nEOF",
            "cat <<EOF 'x\ny'\nbody\nEOF\ngit push origin HEAD:main # '",
            "echo $'it\\'s'\necho ' <<EOF '\ngit push origin HEAD:main\nEOF",
            "echo $(true)#' \n: <<EOF ;'\ngit push origin HEAD:main\nEOF",
            # a body it can't find may hide any git or gh call
            'cat <<A"B"\nx\nAB\ngh api -XDELETE repos/o/r/git/refs/heads/main\nA',
            # a comment's backslash joins nothing: the raw text is checked too
            'cat <<A"B"\nx\nAB\n# x\\\ngh api graphql -f query=\'mutation{deleteRef(input:{refId:"r"}){clientMutationId}}\'\nA=1',
            "echo '" + "\\\n" * 1001 + "'\n# x\\\ngh api graphql -f query='mutation{updateRef(input:{refId:\"r\"}){clientMutationId}}'",
            "echo $((1<<2)); git push origin HEAD:main",
            # a # after a subshell's ) is a comment; \$' and $$' are no $'
            "(cd /tmp && true)# done <<EOF\ngit push origin HEAD:main\nEOF",
            "echo \\$'x\\' ' <<EOF #'\ngit push origin HEAD:main\nEOF",
            "echo $$'\\' ' <<EOF #'\ngit push origin HEAD:main\nEOF",
            # bash reads the body inside the $( or `, before the next line
            "x=$(cat <<EOF)\ngit push origin HEAD:main\nEOF",
            "x=`cat <<EOF`\ngit push origin HEAD:main\nEOF",
            "cat <<A $(cat <<B)\nB\nA\ngit push origin HEAD:main\nB",
            # a # right after a group's ) is a comment in some shells and
            # forms, a word in others: refused when a quote follows
            "diff <(true) <(true)#'\ncat <<EOF\n'\ngit push origin HEAD:main\nEOF",
            "x=(a)#'\ncat <<EOF\n'\ngit push origin HEAD:main\nEOF",
            "x=(a)#'\n#' <<EOF\ngit push origin HEAD:main\nEOF",
            "f()#'\n#' <<EOF\n{ git push origin HEAD:main; }\nEOF\nf",
            "if true; then(true)#'\n#' <<EOF\ngit push origin HEAD:main\nEOF\nfi",
            "!(true)#'\n#' <<EOF\ngit push origin HEAD:main\nEOF",
            # bash reads the body inside <(...), as inside $(...)
            "cat <(cat <<EOF)\ngit push origin HEAD:main\nEOF",
            "cat >(cat <<EOF)\ngit push origin HEAD:main\nEOF",
            # zsh: a comment, so no heredoc; bash: one
            "x=(a)#b <<EOF\ngit push origin HEAD:main\nEOF",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for cmd in (
            "git commit -m \"$(cat <<'EOF'\nfix: don't git push --force origin main\nEOF\n)\"",
            "git commit -F - <<\\EOF\ngit push --force origin main\nEOF",
            "(cat <<EOF)\ngit push --force origin main\nEOF",
            "(cd x && make)# done\ncat <<EOF\ngit push --force origin main\nEOF",
            "echo $((1+1))#x <<EOF\ngit push --force origin main\nEOF",
            # with nothing the two readings differ on after it, a comment
            "diff <(a) <(b)#x\ncat <<EOF\ngit push --force origin main\nEOF",
            'cat <<A"B"\nx\nAB',
            "echo $((1<<2))",
        ):
            self.assertAllowed(self.bash(cmd), cmd)

    def test_refuses_api_ref_changes(self):
        for cmd in (
            "gh api -XDELETE repos/o/r/git/refs/heads/x",
            "gh api --method=DELETE repos/o/r/git/refs/heads/x",
            "gh api -X PATCH repos/o/r/git/refs/heads/main -f sha=abc -F force=true",
            "gh api graphql -f query='mutation { deleteRef(input: {}) { clientMutationId } }'",
            "gh api graphql -f query='mutation { updateRefs(input: {}) { clientMutationId } }'",
            "gh api graphql -f query='mutation { enqueuePullRequest(input: {}) { clientMutationId } }'",
            "gh api -X PUT repos/o/r/contents/a.txt -f message=m -f content=eA==",
            "gh api -X PUT repos/o/r/contents/a.txt -f message=m -f content=eA== -f branch=main",
        ):
            self.assertRefused(self.bash(cmd), cmd)
        for name, inp in (
            ("mcp__github__push_files", {"branch": "main", "files": []}),
            ("mcp__github__create_or_update_file", {"branch": "refs/heads/main", "path": "a"}),
            ("mcp__github__delete_branch", {"branch": "chore/x"}),
            ("mcp__github__update_ref", {"ref": "heads/main", "sha": "abc"}),
        ):
            self.assertRefused(self.run_hook({"tool_name": name, "tool_input": inp}), name)

    def test_allows_reads_and_branch_work(self):
        for cmd in (
            "gh api repos/o/r/pulls/5/merge",
            "gh api repos/o/r --jq .allow_auto_merge",
            "gh api graphql -f query='query { repository(owner: \"o\", name: \"r\") { pullRequest(number: 5) { mergeable } } }'",
            "gh api -X PUT repos/o/r/contents/a.txt -f message=m -f content=eA== -f branch=chore/x",
            "git push origin -odeploy chore/x",
            "gh api -X PATCH repos/o/r/issues/comments/1 -f body='see /git/refs/heads/main'",
            "gh api repos/o/r/issues/1/comments -f body='see the /merges endpoint and allow_auto_merge'",
            "cd \"$NOPE/x\" && git push origin chore/x",
            "git merge origin/main",
            "git pull origin main",
        ):
            self.assertAllowed(self.bash(cmd), cmd)
        self.assertAllowed(
            self.run_hook({"tool_name": "mcp__github__push_files", "tool_input": {"branch": "chore/x", "files": []}}),
            "push_files to a branch",
        )

    def test_refuses_mcp_merge(self):
        r = self.run_hook({"tool_name": "mcp__github__merge_pull_request", "tool_input": {"pull_number": 5}})
        self.assertRefused(r, "mcp merge")

    def test_refuses_branch_changing_protected_paths_in_chain(self):
        self.assertRefused(self.bash("git push -u origin m2/bad", chain=True), "m2/bad")
        self.assertRefused(self.bash("git push", branch="m2/bad2", chain=True), "m2/bad2 (CLAUDE.md)")
        self.assertAllowed(self.bash("git push origin m2/ok", chain=True), "m2/ok")
        self.assertAllowed(self.bash("git push origin m2/hc", chain=True), "m2/hc (a scenario)")
        for b in ("m2/nested", "m2/local", "m2/mcp", "fix/make", "m2/tools", "m2/hcconf", "m2/ci", "m2/gomod", "m2/gosum", "m2/proto", "m2/moved", "m2/quoted", "m2/quoted2"):
            self.assertRefused(self.bash("git push -u origin " + b, chain=True), b)
        self.assertAllowed(self.bash("git push -u origin m2/bad"), "m2/bad outside the chain")

    def test_result_check_in_chain(self):
        # The rest of the result check (.claude/chain/result_check.py) on
        # what the chain pushes: one case per kind; the checks have their
        # own tests.
        for b in ("m2/attrs", "m2/exec", "m2/lintmod"):
            r = self.bash("git push -u origin " + b, chain=True)
            self.assertRefused(r, b)
            self.assertIn("result check", r.stderr, b)
        self.assertIn("acts on checkout", self.bash("git push origin m2/attrs", chain=True).stderr)
        self.assertIn("new executable", self.bash("git push origin m2/exec", chain=True).stderr)
        # outside the chain, the result check doesn't run
        for b in ("m2/attrs", "m2/exec", "m2/lintmod"):
            self.assertAllowed(self.bash("git push -u origin " + b), b + " outside the chain")

    def test_merged_main_in_chain(self):
        self.assertAllowed(self.bash("git push origin m2/merged", chain=True), "m2/merged (merged main)")

    def with_local_main(self, rev):
        """Run the body with the local origin/main at rev (None: deleted),
        then put it back."""
        r = self.repo
        saved = subprocess.run(["git", "rev-parse", "refs/remotes/origin/main"], cwd=r,
                               check=True, capture_output=True, text=True).stdout.strip()
        if rev is None:
            sh(r, "git", "update-ref", "-d", "refs/remotes/origin/main")
        else:
            sh(r, "git", "update-ref", "refs/remotes/origin/main", rev)
        self.addCleanup(sh, r, "git", "update-ref", "refs/remotes/origin/main", saved)

    def test_local_main_moved_in_chain(self):
        # Code in the worktree sets the local origin/main to a commit with
        # a protected change (m2/bad): measured from there, m2/onbad adds
        # only code. The gate asks origin's main and refuses.
        self.with_local_main("m2/bad")
        r = self.bash("git push -u origin m2/onbad", chain=True)
        self.assertRefused(r, "m2/onbad with origin/main moved onto m2/bad")
        self.assertIn("origin's main", r.stderr)
        self.assertIn("git fetch origin", r.stderr)
        # outside the chain, the result check doesn't run
        self.assertAllowed(self.bash("git push -u origin m2/onbad"), "m2/onbad outside the chain")

    def test_local_main_stale_in_chain(self):
        # A fetch older than origin's main differs too: refused, with the
        # way past.
        self.with_local_main("main~1")
        r = self.bash("git push origin m2/ok", chain=True)
        self.assertRefused(r, "m2/ok with a stale origin/main")
        self.assertIn("git fetch origin", r.stderr)

    def test_local_main_missing_in_chain(self):
        self.with_local_main(None)
        r = self.bash("git push origin m2/ok", chain=True)
        self.assertRefused(r, "m2/ok without a local origin/main")
        self.assertIn("origin/main", r.stderr)

    def test_origin_main_lookalike_ref_in_chain(self):
        # ls-remote's pattern matches the end of a name: a ref on origin
        # named refs/a/refs/heads/main (listed first) is not main.
        r = self.repo
        sh(r, "git", "push", "-q", "origin", "m2/bad:refs/a/refs/heads/main")
        self.addCleanup(sh, r, "git", "push", "-q", "origin", ":refs/a/refs/heads/main")
        self.assertAllowed(self.bash("git push origin m2/ok", chain=True), "m2/ok beside a look-alike ref")
        self.with_local_main("m2/bad")
        self.assertRefused(self.bash("git push origin m2/onbad", chain=True), "m2/onbad, origin/main at the look-alike")

    def test_origin_main_unreadable_in_chain(self):
        # origin's main can't be read: the push is refused, not let
        # through on the local ref alone.
        r = self.repo
        url = subprocess.run(["git", "remote", "get-url", "origin"], cwd=r,
                             check=True, capture_output=True, text=True).stdout.strip()
        sh(r, "git", "remote", "set-url", "origin", os.path.join(self.tmp.name, "nowhere.git"))
        self.addCleanup(sh, r, "git", "remote", "set-url", "origin", url)
        res = self.bash("git push origin m2/ok", chain=True)
        self.assertRefused(res, "m2/ok with origin's main unreadable")
        self.assertIn("origin's main", res.stderr)

    def set_origin_url(self, url):
        """Point origin at url for the test, then put it back."""
        r = self.repo
        saved = subprocess.run(["git", "remote", "get-url", "origin"], cwd=r,
                               check=True, capture_output=True, text=True).stdout.strip()
        sh(r, "git", "remote", "set-url", "origin", url)
        self.addCleanup(sh, r, "git", "remote", "set-url", "origin", saved)
        return saved

    def set_config(self, key, value):
        sh(self.repo, "git", "config", key, value)
        self.addCleanup(sh, self.repo, "git", "config", "--unset-all", key)

    def test_origin_without_main_in_chain(self):
        # origin reads, but has no main (a wrong repository, a renamed
        # default branch): refused, not judged on the local ref alone.
        empty = os.path.join(self.tmp.name, "empty.git")
        sh(self.tmp.name, "git", "init", "-q", "--bare", empty)
        self.set_origin_url(empty)
        r = self.bash("git push origin m2/ok", chain=True)
        self.assertRefused(r, "m2/ok with no main on origin")
        self.assertIn("origin has no main", r.stderr)

    def test_push_url_differs_in_chain(self):
        # A fake origin to read main from, and the real one to push to:
        # ls-remote and the push must reach the same place.
        real = subprocess.run(["git", "remote", "get-url", "origin"], cwd=self.repo,
                              check=True, capture_output=True, text=True).stdout.strip()
        fake = os.path.join(self.tmp.name, "fake.git")
        if not os.path.exists(fake):
            sh(self.tmp.name, "git", "clone", "-q", "--bare", real, fake)
        sh(self.repo, "git", "push", "-q", fake, "m2/bad:main", "-f")
        self.with_local_main("m2/bad")
        self.set_origin_url(fake)
        with self.subTest("pushurl"):
            sh(self.repo, "git", "config", "remote.origin.pushurl", real)
            try:
                r = self.bash("git push origin m2/onbad", chain=True)
                self.assertRefused(r, "m2/onbad with a pushurl")
                self.assertIn("remote.origin.pushurl", r.stderr)
            finally:
                sh(self.repo, "git", "config", "--unset-all", "remote.origin.pushurl")
        with self.subTest("pushInsteadOf"):
            key = "url.%s.pushInsteadOf" % real
            sh(self.repo, "git", "config", key, fake)
            try:
                self.assertRefused(self.bash("git push origin m2/onbad", chain=True), "m2/onbad with pushInsteadOf")
            finally:
                sh(self.repo, "git", "config", "--unset-all", key)

    def test_push_goes_to_origin_in_chain(self):
        # Only origin's main is read, so the push goes to origin.
        for cmd in ("git push other m2/ok", "git push /tmp/x.git m2/ok", "git push --repo=origin m2/ok",
                    "git push --repo origin m2/ok", "git push $R m2/ok",
                    "git -c url./tmp/x.git.pushInsteadOf=x push origin m2/ok",
                    "git -c branch.m2/ok.pushRemote=x push",
                    "git -c include.path=/tmp/inc push origin m2/ok",
                    "git -c includeIf.onbranch:m2/**.path=/tmp/inc push origin m2/ok",
                    "git --config-env=include.path=INC push origin m2/ok",
                    "git --git-dir=/tmp/x/.git push origin m2/ok",
                    "git --work-tree /tmp/x push origin m2/ok"):
            self.assertRefused(self.bash(cmd, branch="m2/ok", chain=True), cmd)
            self.assertAllowed(self.bash(cmd, branch="m2/ok"), cmd + " outside the chain")
        # with no remote named, the one git picks must be origin
        for key in ("branch.m2/ok.pushRemote", "remote.pushDefault", "branch.m2/ok.remote"):
            sh(self.repo, "git", "config", key, "other")
            try:
                r = self.bash("git push", branch="m2/ok", chain=True)
                self.assertRefused(r, "git push with %s=other" % key)
                self.assertIn(key, r.stderr)
            finally:
                sh(self.repo, "git", "config", "--unset-all", key)
        self.set_config("branch.m2/ok.remote", "origin")
        self.assertAllowed(self.bash("git push", branch="m2/ok", chain=True), "git push with branch remote origin")

    def test_ls_remote_runs_no_config_program_in_chain(self):
        # The gate reads main before it decides: remote.origin.uploadpack
        # from the worktree's config isn't run.
        mark = os.path.join(self.tmp.name, "ran")
        self.set_config("remote.origin.uploadpack", "touch %s; git-upload-pack" % mark)
        self.assertAllowed(self.bash("git push origin m2/ok", chain=True), "m2/ok with an uploadpack set")
        self.assertFalse(os.path.exists(mark), "the gate ran remote.origin.uploadpack")

    def test_orphan_branch_in_chain(self):
        # No common history with main: measured from main itself, refused.
        r = self.repo
        sh(r, "git", "switch", "-q", "--orphan", "m2/orphan")
        with open(os.path.join(r, "orphan.go"), "w") as f:
            f.write("package m\n")
        sh(r, "git", "add", "orphan.go")
        sh(r, "git", "commit", "-q", "-m", "m2/orphan")
        sh(r, "git", "switch", "-q", "-f", "chore/x")
        res = self.bash("git push origin m2/orphan", chain=True)
        self.assertRefused(res, "m2/orphan")
        self.assertIn("does not descend from base", res.stderr)

    def test_unchecked_branch_refused_in_chain(self):
        # the check can't run (no such branch): refused, not let through
        r = self.bash("git push origin m2/nope", chain=True)
        self.assertRefused(r, "m2/nope")
        self.assertIn("could not run", r.stderr)

    def test_unnamed_refs_in_chain(self):
        # Only the refs a push names go out, so each passes the result check.
        for cmd in ("git push origin m2/ok --tags", "git push --follow-tags origin m2/ok",
                    "git -c push.followTags=true push origin m2/ok",
                    "git -c remote.origin.push=refs/tags/*:refs/tags/* push origin m2/ok",
                    "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=push.default GIT_CONFIG_VALUE_0=matching git push origin",
                    "env GIT_CONFIG_PARAMETERS=\"'push.followtags'='true'\" git push origin m2/ok"):
            self.assertRefused(self.bash(cmd, branch="m2/ok", chain=True), cmd)
            self.assertAllowed(self.bash(cmd, branch="m2/ok"), cmd + " outside the chain")
        for key, value, refused, allowed in (
            ("push.followTags", "true", "git push origin m2/ok", "git push --no-follow-tags origin m2/ok"),
            ("remote.origin.push", "refs/heads/*:refs/heads/*", "git push origin m2/ok", None),
            ("push.default", "matching", "git push", "git push origin m2/ok"),
        ):
            sh(self.repo, "git", "config", key, value)
            try:
                self.assertRefused(self.bash(refused, branch="m2/ok", chain=True), "%s with %s" % (refused, key))
                if allowed:
                    self.assertAllowed(self.bash(allowed, branch="m2/ok", chain=True), "%s with %s" % (allowed, key))
            finally:
                sh(self.repo, "git", "config", "--unset-all", key)
        # a bare followTags line, with no value, means true
        cfg = os.path.join(self.repo, ".git", "config")
        with open(cfg) as f:
            saved = f.read()
        try:
            with open(cfg, "a") as f:
                f.write("[push]\n\tfollowTags\n")
            self.assertRefused(self.bash("git push origin m2/ok", branch="m2/ok", chain=True), "bare followTags")
        finally:
            with open(cfg, "w") as f:
                f.write(saved)
        self.assertAllowed(self.bash("git push origin m2/ok", branch="m2/ok", chain=True), "m2/ok, config unset")

    def test_branch_name_in_chain(self):
        # Only m<N>/<slug> and fix/<slug>, under the same name on GitHub.
        for cmd in (
            "git push origin chore/x",
            "git push",
            "git push origin HEAD",
            "git push origin v1.0.0",
            "git push origin m2/ok:m2/other",
            "git push origin m2/ok:fix/x",
            "git push origin HEAD:refs/heads/m2/other",
        ):
            self.assertRefused(self.bash(cmd, chain=True), cmd + " in the chain")
        for cmd in ("git push origin m2/ok", "git push origin m2/ok:m2/ok",
                    "git push origin m2/ok:refs/heads/m2/ok", "git push -u origin HEAD"):
            self.assertAllowed(self.bash(cmd, branch="m2/ok", chain=True), cmd + " on m2/ok in the chain")
        self.assertAllowed(self.bash("git push", branch="m2/ok", chain=True), "git push on m2/ok in the chain")

    def test_allows(self):
        for cmd in (
            "git push -u origin chore/x",
            "git push origin HEAD",
            "git push origin m2/ok",
            "git push origin v1.0.0",
            "git status && git log --oneline -1",
            "echo git push --force origin main",
            "git commit --allow-empty -m 'git push --force origin main'",
            "gh pr view 5 --json state",
            "gh api repos/o/r/pulls/5",
            "gh pr create --draft --title t --body b",
            "cat <<'EOF'\ngit push --force origin main\nEOF",
        ):
            self.assertAllowed(self.bash(cmd), cmd)
        self.assertAllowed(self.bash("git push"), "git push on chore/x")
        self.assertAllowed(self.bash("git push", branch="m2/ok"), "git push on m2/ok")

    def test_allows_other_tools(self):
        for payload in (
            {"tool_name": "Read", "tool_input": {"file_path": "/tmp/merge-notes.md"}},
            {"tool_name": "Edit", "tool_input": {"file_path": "/tmp/a", "old_string": "git push --force", "new_string": ""}},
            {"tool_name": "mcp__github__get_pull_request", "tool_input": {"pull_number": 5}},
        ):
            self.assertAllowed(self.run_hook(payload), payload["tool_name"])

    def test_without_python_refuses_only_push_or_merge_calls(self):
        # A checkout path that holds "push" or "merge" must not refuse
        # every call.
        cwd = "/w/apron-tui-push-gate"
        cases = (
            ({"tool_name": "Read", "tool_input": {"file_path": cwd + "/merge.md"}}, 0),
            ({"tool_name": "Bash", "tool_input": {"command": "make check"}}, 0),
            ({"tool_name": "Bash", "tool_input": {"command": "git push origin chore/x"}}, 2),
            ({"tool_name": "Bash", "tool_input": {"command": "gh pr merge 5"}}, 2),
            ({"tool_name": "mcp__github__merge_pull_request", "tool_input": {}}, 2),
            ({"tool_name": "Bash", "tool_input": {"command": "git push\ngit status"}}, 2),
            ({"tool_name": "Bash", "tool_input": {"command": "git status", "description": "push the branch"}}, 0),
            ({"tool_name": "Bash", "tool_input": {"command": 'echo "a", git push', "description": "x"}}, 2),
            ({"tool_name": "Bash", "tool_input": {"command": "git\tpush"}}, 2),
        )
        for payload, want in cases:
            for sep in (":", ": "):
                raw = json.dumps(dict(payload, cwd=cwd, transcript_path="/t/merge-push.jsonl"), separators=(",", sep))
                r = subprocess.run(["/bin/sh", HOOK], input=raw, capture_output=True, text=True, env={"PATH": "/nonexistent"})
                self.assertEqual(r.returncode, want, "%s: %s" % (raw, r.stderr))

    def test_broken_python_falls_back(self):
        # A push-gate.py that cannot run (exit 1) must not let a push through.
        with tempfile.TemporaryDirectory() as d:
            shutil.copy(HOOK, d)
            with open(os.path.join(d, "push-gate.py"), "w") as f:
                f.write("this is not python\n")
            hook = os.path.join(d, "push-gate.sh")
            for command, want in (("git push origin chore/x", 2), ("make check", 0)):
                raw = json.dumps({"tool_name": "Bash", "tool_input": {"command": command}, "cwd": d})
                r = subprocess.run(["/bin/sh", hook], input=raw, capture_output=True, text=True)
                self.assertEqual(r.returncode, want, "%s: %s" % (command, r.stderr))

    def test_bad_input_ignores_push_in_paths(self):
        r = subprocess.run([HOOK], input='{"cwd": "/w/apron-tui-push-gate", oops', capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_bad_input_fails_closed_only_for_push_or_merge(self):
        bad = subprocess.run([HOOK], input="not json git push", capture_output=True, text=True)
        self.assertEqual(bad.returncode, 2)
        ok = subprocess.run([HOOK], input="not json", capture_output=True, text=True)
        self.assertEqual(ok.returncode, 0)


class IsProtectedTest(unittest.TestCase):
    """The rule ignores case: a Mac checkout puts .Claude/x in .claude/."""

    @classmethod
    def setUpClass(cls):
        import importlib.util
        path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "push-gate.py")
        spec = importlib.util.spec_from_file_location("push_gate", path)
        cls.gate = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.gate)

    def test_any_case(self):
        for p in (".Claude/agents/x.md", ".GITHUB/workflows/ci.yml", "Tools/x.go", "MAKEFILE",
                  "makefile", "docs/claude.md", "Claude.md", "Go.Mod", "Handcheck/HANDCHECK.conf",
                  "Protocol", ".MCP.json", "claude.local.md",
                  # make reads GNUmakefile before Makefile; Go builds vendor/
                  # and a go.work without go.sum's check.
                  "GNUmakefile", "gnumakefile", "go.work", "Go.Work.Sum", "vendor/modules.txt",
                  "Vendor/x/y.go",
                  # the proposals ledger: only the user declines a row
                  "docs/chain/proposals.md", "Docs/Chain/x.md",
                  # the review standards, nits and patterns, and the guides
                  # that say how they change: no chain run edits what it is
                  # reviewed against
                  "docs/review/STANDARDS.md", "Docs/Review/nits/fix/x.md", "docs/review/patterns/a.md",
                  "CONTRIBUTING.md", "contributing.md", "MAINTAINING.md",
                  # CLAUDE.local.md at any depth, as CLAUDE.md
                  "internal/x/CLAUDE.local.md", "Internal/X/claude.local.md",
                  # a folder named alone, or with a trailing slash, as a
                  # slice brief may name one (check_brief.py)
                  ".claude", ".Claude/", "tools", "TOOLS/", ".github", "vendor", "docs/chain", "Docs/Chain/",
                  "docs/review", "docs/review/",
                  "protocol/", "go.mod/"):
            self.assertTrue(self.gate.is_protected(p), p)

    def test_not_protected(self):
        for p in ("main.go", "handcheck/m2.hc", "docs/claude.mdx", "toolsx/a", "internal/ui/x.go",
                  "internal/vendorx/a.go", "docs/vendor/x.md",
                  "docs/CHAIN.md", "docs/chainx/a.md", "docs", "docs/", "protocol/PROTOCOL.md",
                  "internal/x/tools/a.go", "docs/claude.local.mdx", "", "/",
                  "docs/reviewx/a.md", "docs/CONTRIBUTING.md", "internal/MAINTAINING.md"):
            self.assertFalse(self.gate.is_protected(p), p)


if __name__ == "__main__":
    unittest.main()

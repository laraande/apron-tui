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
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "init")
        sh(r, "git", "push", "-q", "origin", "main")
        # m2/ok: a slice branch with one commit of its own.
        sh(r, "git", "switch", "-q", "-c", "m2/ok", "main")
        with open(os.path.join(r, "main.go"), "w") as f:
            f.write("y\n")
        sh(r, "git", "add", ".")
        sh(r, "git", "commit", "-q", "-m", "m2/ok")
        # Branches whose commit messages carry a session link: one in a
        # trailer, one in the body, and one already on origin.
        for branch, message in (
            ("docs/trailer", "docs(backlog): x\n\nClaude-Session: https://example.com/s"),
            ("docs/link", "docs(backlog): y\n\nsee https://claude.ai/code/session_x"),
            ("docs/pushed", "docs(backlog): z\n\nclaude-session: abc"),
        ):
            sh(r, "git", "switch", "-q", "-c", branch, "main")
            sh(r, "git", "commit", "-q", "--allow-empty", "-m", message)
        sh(r, "git", "push", "-q", "origin", "docs/pushed")
        # docs/pushed2: the pushed link, then a clean commit not yet pushed
        sh(r, "git", "switch", "-q", "-c", "docs/pushed2", "docs/pushed")
        sh(r, "git", "commit", "-q", "--allow-empty", "-m", "docs(backlog): clean")
        # docs/orphan: a history unrelated to main
        sh(r, "git", "switch", "-q", "--orphan", "docs/orphan")
        sh(r, "git", "commit", "-q", "--allow-empty", "-m", "docs(backlog): orphan")
        sh(r, "git", "switch", "-q", "-c", "chore/x", "main")

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def run_hook(self, payload, cwd=None, branch="chore/x", env=None):
        sh(self.repo, "git", "switch", "-q", branch)
        data = {"cwd": cwd or self.repo}
        data.update(payload)
        return subprocess.run([HOOK], input=json.dumps(data), capture_output=True, text=True,
                              env=dict(os.environ, **(env or {})))

    def bash(self, command, **kw):
        return self.run_hook({"tool_name": "Bash", "tool_input": {"command": command}}, **kw)

    def assertRefused(self, r, cmd):
        self.assertEqual(r.returncode, 2, "not refused: %s\n%s" % (cmd, r.stderr))
        self.assertIn("push-gate:", r.stderr)

    def assertAllowed(self, r, cmd):
        self.assertEqual(r.returncode, 0, "refused: %s\n%s" % (cmd, r.stderr))

    def assertNamesLink(self, r, cmd):
        self.assertRefused(r, cmd)
        self.assertIn("session link", r.stderr, cmd)
        self.assertIn("docs(backlog)", r.stderr, cmd)  # the commit's subject

    def test_refuses_push_of_a_session_link(self):
        # the commits the push adds: the branch's, or a refspec's source
        for cmd, branch in (
            ("git push -u origin docs/trailer", "docs/trailer"),
            ("git push", "docs/trailer"),
            ("git push origin HEAD", "docs/link"),
            ("git push origin @:docs/link", "docs/link"),
            ("git push origin docs/link", "chore/x"),
            ("git push origin +docs/trailer:refs/heads/other", "chore/x"),
            ("git -C %s push origin docs/link" % self.repo, "chore/x"),
            ("git push --force-with-lease origin docs/trailer", "docs/trailer"),
        ):
            self.assertNamesLink(self.bash(cmd, branch=branch), "%s on %s" % (cmd, branch))

    def test_push_checks_only_commits_on_no_remote(self):
        # a link already pushed is not the new push's: it passes, so one
        # pushed link does not stop every later push of the branch
        for cmd, branch in (
            ("git push origin docs/pushed", "chore/x"),
            ("git push", "docs/pushed2"),
            ("git push -u origin chore/x", "chore/x"),
            ("git push origin m2/ok", "chore/x"),
            # a source git can't resolve is git's to refuse
            ("git push origin no-such-branch", "chore/x"),
            # a source the gate does not expand is not read
            ("git push origin \"$b\"", "chore/x"),
        ):
            self.assertAllowed(self.bash(cmd, branch=branch), "%s on %s" % (cmd, branch))

    def test_refuses_pr_create_of_a_session_link(self):
        # every commit of the branch since main, pushed or not
        for cmd, branch in (
            ("gh pr create --draft --fill", "docs/trailer"),
            ("gh pr create --draft --fill", "docs/pushed2"),
            ("gh pr create -d --title t --body b", "docs/link"),
            ("gh pr create --draft --head docs/link --fill", "chore/x"),
            ("gh pr create --draft -H laraande:docs/trailer --fill", "chore/x"),
            ("gh pr create --draft --head=docs/link --fill", "chore/x"),
            ("gh pr create --fill", "docs/link"),
            ("gh pr new --draft --fill", "docs/trailer"),
            # --head as pflag reads it: in a bundle, attached, with =
            ("gh pr create -dH docs/link --fill", "chore/x"),
            ("gh pr create -dHdocs/link --fill", "chore/x"),
            ("gh pr create -H=docs/link --fill", "chore/x"),
            # a value that looks like a flag is the value
            ("gh pr create --draft --title -H --head docs/link --fill", "chore/x"),
            ("gh pr create --draft --title -h --fill", "docs/trailer"),
        ):
            self.assertNamesLink(self.bash(cmd, branch=branch), "%s on %s" % (cmd, branch))

    def test_pr_create_refuses_a_head_with_no_merge_base(self):
        cmd = "gh pr create --draft --head docs/orphan --fill"
        r = self.bash(cmd, branch="chore/x")
        self.assertRefused(r, cmd)
        self.assertIn("leaves origin/main", r.stderr)

    def test_refuses_commit_with_a_session_link(self):
        msg = os.path.join(self.tmp.name, "msg-link.txt")
        with open(msg, "w") as f:
            f.write("docs(backlog): x\n\nClaude-Session: abc\n")
        for cmd in (
            "git commit -m 'docs(backlog): x' -m 'Claude-Session: abc' && git push -u origin chore/x",
            "git commit -am 'Claude-Session: abc'",
            "git commit --message='see https://claude.ai/code/session_x'",
            "git commit -m x --trailer 'Claude-Session: abc'",
            "git commit -F %s" % msg,
            "git commit --file=%s" % msg,
            "git commit -F - <<'EOF'\nx\n\nClaude-Session: abc\nEOF",
            "git commit -m \"$(cat <<'EOF'\nx\n\nClaude-Session: abc\nEOF\n)\"",
            "bash -c \"git commit -m 'Claude-Session: abc'\"",
            "git commit -m x -m 'Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>'",
            "git commit -m x --trailer 'co-authored-by: Claude Sonnet 5.5 <noreply@anthropic.com>'",
            "git commit -F - <<'EOF'\nx\n\nCo-Authored-By: Claude <noreply@anthropic.com>\nEOF",
            # git also takes '=' between a --trailer value's key and value.
            "git commit -m x --trailer 'Co-authored-by=Claude Opus 5.5 <noreply@anthropic.com>'",
            "git commit -m x --trailer='Co-authored-by = Claude Opus 5.5'",
        ):
            r = self.bash(cmd, branch="chore/x")
            self.assertRefused(r, cmd)
            self.assertIn("session link", r.stderr, cmd)

    def test_allows_commit_without_a_session_link(self):
        msg = os.path.join(self.tmp.name, "msg-clean.txt")
        with open(msg, "w") as f:
            f.write("docs(backlog): x\n\nCo-Authored-By: someone\n")
        for cmd in (
            "git commit -m 'fix(hooks): the gate reads a Claude-Session: trailer'",
            "git commit -F %s" % msg,
            "git commit -F /no/such/file",
            "git commit --amend --no-edit",
            "git commit -m x -m 'Co-Authored-By: Ada Lovelace <ada@example.com>'",
            "git commit -m x --trailer 'Co-authored-by=Ada Lovelace <ada@example.com>'",
            "git commit -m 'docs: a commit may not add a Co-Authored-By: Claude line'",
        ):
            self.assertAllowed(self.bash(cmd, branch="chore/x"), cmd)

    def test_allows_pr_create_without_a_session_link(self):
        for cmd, branch in (
            ("gh pr create --draft --fill", "m2/ok"),
            ("gh pr create --draft --fill", "chore/x"),
            ("gh pr create --draft --head no-such-branch --fill", "chore/x"),
            ("gh pr create --help", "docs/link"),
            ("gh pr create --draft --head \"$b\" --fill", "docs/link"),
            ("gh pr list --head docs/link", "docs/link"),
        ):
            self.assertAllowed(self.bash(cmd, branch=branch), "%s on %s" % (cmd, branch))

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
            # a git option with a value before `push` is not the subcommand
            "git -c a=b push origin main",
            "git --config-env=a=B push origin main",
            "git --git-dir=.git push origin main",
            "git --work-tree . push origin main",
            "env X=1 git push origin main",
            # git reads heads/main as refs/heads/main, and a * as every branch
            "git push origin heads/main",
            "git push origin HEAD:heads/main",
            "git push origin 'refs/heads/*:refs/heads/*'",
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
        # a destination written out keeps the plain message
        r = self.bash("git push origin main")
        self.assertRefused(r, "git push origin main")
        self.assertNotIn("write the branch name out", r.stderr)

    def test_unread_push_off_main_is_allowed(self):
        # off main, nothing needs the value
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

    def test_allows_force_push_off_main(self):
        # A draft mockup PR's pushed commits get review fixes folded in.
        for cmd in self.FORCE:
            self.assertAllowed(self.bash(cmd), cmd)

    def test_refuses_forced_push_to_main(self):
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

    def test_reads_a_comment_or_quote_in_the_first_column(self):
        # nothing is before a line's first character: a # there starts a
        # comment, not the word after a ), a ' there is a plain quote, not
        # a $', and a $' there is one, so the heredoc after either is text
        # and hides no push
        for cmd in (
            "git log --oneline -2\n# real case: #566's commit\ngit fetch -q origin pull/566/head",
            "# a ` b\ngit fetch -q origin",
        ):
            self.assertAllowed(self.bash(cmd), cmd)
        for cmd in (
            "x=(\n'a\\' ' <<EOF #'\n)\ngit push origin HEAD:main\nEOF",
            "x=(\n$'a\\' <<EOF #'\n)\ngit push origin HEAD:main\nEOF",
            "# don't\ngit push origin HEAD:main",
        ):
            r = self.bash(cmd)
            self.assertRefused(r, cmd)
            self.assertNotIn("could not parse", r.stderr, cmd)
        # inside a group left open it is no comment to the line's end:
        # refused as unparsed, not read past
        for cmd in (
            "x=`echo\n# b`; cat <<'EOF'\n'\nEOF\ngit push origin HEAD:main #'",
            "echo ${x:-\n#'\n: <<EOF #'}\ngit push origin HEAD:main\nEOF",
            "[[ a =~ (\n#'\n: <<EOF #') ]]\ngit push origin HEAD:main\nEOF",
        ):
            self.assertRefused(self.bash(cmd), cmd)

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

    def test_apron_chain_in_the_environment_changes_nothing(self):
        # The variable marked a session of the removed slice-build chain,
        # which had checks of its own; the gate no longer reads it.
        for cmd in self.FORCE + ("git push origin chore/x", "git push", "git push --tags origin chore/x",
                                 "git push origin chore/x:chore/y", "git -c push.default=matching push"):
            self.assertAllowed(self.bash(cmd, env={"APRON_CHAIN": "1"}), cmd + " with APRON_CHAIN=1")
        self.assertRefused(self.bash("git push origin main", env={"APRON_CHAIN": "1"}), "git push origin main with APRON_CHAIN=1")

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
                  # that say how they change: no builder edits what it is
                  # reviewed against
                  "docs/review/STANDARDS.md", "Docs/Review/nits/fix/x.md", "docs/review/patterns/a.md",
                  "CONTRIBUTING.md", "contributing.md", "MAINTAINING.md",
                  # the rules a builder is built under
                  "docs/PROCESS.md", "Docs/Process.md",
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
                  "docs/reviewx/a.md", "docs/CONTRIBUTING.md", "internal/MAINTAINING.md",
                  "PROCESS.md", "internal/PROCESS.md", "docs/PROCESSES.md"):
            self.assertFalse(self.gate.is_protected(p), p)


if __name__ == "__main__":
    unittest.main()

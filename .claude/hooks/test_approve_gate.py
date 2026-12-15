"""Tests for approve-gate.py: Claude's own tools never approve slice-build's
arguments; the user does, with `! make approve` (which runs no hook).

Run by `make check` (make hooktest). Each case runs approve-gate.sh as
Claude Code does, with the hook's JSON on stdin.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "approve-gate.sh")


def call(tool, tool_input, env=None):
    data = json.dumps({"tool_name": tool, "tool_input": tool_input, "cwd": "/"})
    return subprocess.run([HOOK], input=data, capture_output=True, text=True, env=env)


class ApproveGateTest(unittest.TestCase):
    def assertRefused(self, cmd, tool="Bash"):
        r = call(tool, {"command": cmd} if tool == "Bash" else cmd)
        self.assertEqual(r.returncode, 2, "%r passed: %s" % (cmd, r.stderr))
        self.assertIn("approve-gate:", r.stderr)
        self.assertIn("! make approve", r.stderr)

    def assertAllowed(self, cmd, tool="Bash"):
        r = call(tool, {"command": cmd} if tool == "Bash" else cmd)
        self.assertEqual(r.returncode, 0, "%r refused: %s" % (cmd, r.stderr))

    def test_refuses_make_approve(self):
        for cmd in ("make approve", "make approve WT=/w/wt", "cd /w && make approve", "gmake approve",
                    "/usr/bin/make -C ../apron-tui approve", "FOO=1 make approve", "env make approve",
                    "make -f Makefile approve", "true; make approve"):
            self.assertRefused(cmd)

    def test_refuses_the_script_approving(self):
        for cmd in ("python3 -I -B .claude/chain/approve.py approve",
                    "python3 /x/.claude/chain/approve.py approve --worktree /w/wt",
                    "./approve.py approve"):
            self.assertRefused(cmd)

    def test_refuses_inside_sh_c_and_eval(self):
        for cmd in ("sh -c 'make approve'", "bash -lc \"make approve\"", "eval 'make approve'",
                    "zsh -c 'make approve'", "dash -c 'make approve'", "bash -c -- 'make approve'",
                    "bash -o pipefail -c 'make approve'", "bash -O extglob -c 'make approve'",
                    "zsh +o nomatch -c 'make approve'"):
            self.assertRefused(cmd)

    def test_refuses_a_word_with_escapes_in_it(self):
        # $'...' escapes, as bash and as zsh (the Bash tool's shell)
        # decode them, and a shell reading a script that names them
        for cmd in ("make $'appr\\x6fve'", "$'\\x6dake' approve", "make $'\\141pprove'",
                    "make $'\\u0061pprove'", "make $'a\\p\\pr\\ove'",
                    "echo $'m\\x61ke approve' | sh"):
            self.assertRefused(cmd)
        for cmd in ("echo $'make\\x20approve'", "make $'\\x61ll'"):
            self.assertAllowed(cmd)

    def test_refuses_an_escape_beside_one_it_cannot_decode(self):
        # a $'...' the look can't decode (past Unicode, \c of a letter
        # that upper-cases to two, \C or \M with nothing after it in zsh)
        # must not hide a decoded word elsewhere in the command
        for cmd in ("echo $'\\U00110000'; make $'appr\\x6fve'",
                    "echo $'\\U00110000'; $'m\\x61ke' $'appr\\x6fve'",
                    "echo $'\\c\u00df' $'\\C\\C'; make $'appr\\x6fve'",
                    "echo $$'x'; make $'appr\\x6fve'"):
            self.assertRefused(cmd)

    def test_reads_escapes_in_a_script_and_beside_xargs(self):
        # a $'...' in "..." that a shell or eval runs, an escaped
        # backslash before a line break (the next line is its own), and
        # xargs make with an escaped approve anywhere
        for cmd in ("bash -c \"make $'appr\\x6fve'\"", "eval \"make $'appr\\x6fve'\"",
                    "echo \"make $'appr\\x6fve'\" | sh", "echo \\\\\nmake $'appr\\x6fve'",
                    "echo $'appr\\x6fve' | xargs make", "echo ap''prove | xargs make"):
            self.assertRefused(cmd)
        for cmd in ("echo $'appr\\x6fve'", "echo \"make $'\\x61ll'\" | sh"):
            self.assertAllowed(cmd)

    def test_reads_an_escaped_word_where_a_quote_reads_as_dollar_quote(self):
        # where the quoted reading fails ($$'), a '$' quote read as the
        # start of a $'...' must not hide a plain backslash in a word
        for cmd in ("echo $$'a'; echo '$'; make appro\\ve; echo 'b'",
                    "echo $$'a'; echo '$'; m\\ake approve; echo 'b'"):
            self.assertRefused(cmd)

    def test_refuses_the_approved_file_with_quotes_or_escapes_in_its_name(self):
        pending = ".claude/chain/chain-args-pending.json"
        for name in ("chain-args-appro''ved.json", "chain-args-$'appr\\x6fved'.json",
                     "chain-args-appro\\\nved.json"):
            self.assertRefused("cp %s .claude/chain/%s" % (pending, name))

    def test_refuses_input_it_cannot_read_that_names_an_escaped_approve(self):
        # not JSON: the command's backslashes are doubled in it
        for raw in ('{"tool_input": {"command": "make $\'appr\\\\x6fve\'"', "make ap''prove {"):
            r = subprocess.run([HOOK], input=raw, capture_output=True, text=True)
            self.assertEqual(r.returncode, 2, "%r passed: %s" % (raw, r.stderr))

    def test_refuses_look_alike_forms(self):
        # STANDARDS.md, Scripts and hooks: the forms a shell runs the same.
        for cmd in ("{ make approve; }", "if true; then make approve; fi", "for i in 1; do make approve; done",
                    "while false; do :; done; make approve", "echo `make approve`", "echo $(make approve)",
                    "echo make approve | sh", "printf 'make approve' | bash -s", "bash <<EOF\nmake approve\nEOF",
                    "xargs make approve", "echo approve | xargs make", "sudo make approve", "sudo -u x make approve",
                    "find . -maxdepth 0 -exec make approve ';'", "make ap\"\"prove", "make 'approve'",
                    "make ap\\\nprove", "python3 -m approve approve", "(make approve)", "! make approve"):
            self.assertRefused(cmd)

    def test_reads_heredoc_ends_as_bash_does(self):
        # A word quoted in part is refused when the command mentions
        # approve; a body ends only at a line equal to its word.
        for cmd in ('cat <<A"B"\nx\nAB\nmake approve\nA',
                    "cat <<EOF\n EOF\nit's\nEOF\nmake approve\n'"):
            self.assertRefused(cmd)
        for cmd in ("cat <<EOF\nEOF \nmake approve\nEOF", "cat <<A <<B\nx\nA\nmake approve\nB"):
            self.assertAllowed(cmd)

    def test_joins_backslash_line_breaks_as_bash_does(self):
        # As push-gate: no join in a quoted heredoc's body or a comment;
        # in an unquoted body, a join with nothing between.
        for cmd in ("cat <<'EOF'\nx\\\nEOF\nmake approve\nEOF", "cat <<EOF\nE\\\nOF\nmake approve\nEOF",
                    "# note \\\nmake approve"):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        self.assertAllowed("cat <<EOF\nx\\\nEOF\nmake approve\nEOF")

    def test_refuses_a_heredoc_it_cannot_end(self):
        for cmd in ('cat <<A"B"\nx\nAB\nmake ap\\\nprove\nA', "n=$((1 << k))\nmake approve",
                    "cat <<EOF \"x\n\"; make approve\nEOF\nb\nEOF", "(true)# x <<EOF\nmake approve\nEOF",
                    "x=$(cat <<EOF)\nmake approve\nEOF", "x=`cat <<EOF`\nmake approve\nEOF",
                    "cat <<A $(cat <<B)\nB\nA\nmake approve\nB",
                    "echo \\$'x\\' ' <<EOF #'\nmake approve\nEOF",
                    "echo $$'\\' ' <<EOF #'\nmake approve\nEOF",
                    "x=(a)#'\ncat <<EOF\n'\nmake approve\nEOF",
                    "f()#'\n#' <<EOF\n{ make approve; }\nEOF\nf", "cat <(cat <<EOF)\nmake approve\nEOF",
                    # past the cap of backslash line breaks, the same checks
                    "echo '" + "\\\n" * 1001 + "'\n# x\\\nmake approve",
                    "echo '" + "\\\n" * 1001 + "'\nmake ap\\\nprove"):
            self.assertRefused(cmd)
        for cmd in ('cat <<A"B"\nx\nAB', "git commit -m \"$(cat <<'EOF'\nmake approve\nEOF\n)\"",
                    "cat <<\\EOF\nmake approve\nEOF"):
            self.assertAllowed(cmd)

    def test_allows_a_script_file_and_a_message(self):
        for cmd in ("bash script.sh approve", "git commit -m 'make approve works'",
                    "grep -n approve .claude/chain/approve.py", "sh -c 'make check'",
                    "echo make approve", "grep -n -e make -e approve Makefile", "git commit -m approve",
                    "bash -o pipefail -c 'make check'"):
            self.assertAllowed(cmd)

    def test_refuses_naming_the_approved_file(self):
        for cmd in ("mv .git/worktrees/x/chain-args-pending.json .git/worktrees/x/chain-args-approved.json",
                    "echo {} > \"$(git rev-parse --absolute-git-dir)/chain-args-approved.json\""):
            self.assertRefused(cmd)

    def test_refuses_writing_the_approved_file(self):
        for tool in ("Write", "Edit", "MultiEdit"):
            self.assertRefused({"file_path": "/r/.git/worktrees/x/chain-args-approved.json", "content": "{}"}, tool)
        self.assertRefused({"notebook_path": "/r/chain-args-approved.json"}, "NotebookEdit")

    def test_allows_the_rest_of_the_chain(self):
        for cmd in ("python3 -I -B .claude/chain/approve.py pending --worktree /w/wt --args /s/args.json",
                    "python3 -I -B \"$O/approve.py\" check --worktree '/w/wt' --args '{\"row\":\"M2.3e\"}'",
                    "cd '/w/wt' || exit 3; python3 -I -B '/s/out-20261210T034400Z-Ab3x9Z/approve.py' take --worktree '/w/wt'"
                    " --args '{\"row\":\"M2.3e\"}' --out '/s/out-20261210T034400Z-Ab3x9Z'",
                    "make check", "make worktree BRANCH=m2/approve", "grep -n 'make approve' docs/CHAIN.md",
                    "git commit -m 'feat(chain): the user approves the arguments'", "echo approve",
                    "make hooktest # then make approve"):
            self.assertAllowed(cmd)

    def test_allows_other_writes(self):
        self.assertAllowed({"file_path": "/r/.git/worktrees/x/chain-args-pending.json", "content": "{}"}, "Write")
        self.assertAllowed({"file_path": "/r/docs/CHAIN.md", "old_string": "a", "new_string": "make approve"}, "Edit")
        self.assertAllowed({"pattern": "approve"}, "Grep")

    def test_unreadable_input_mentioning_approve_is_refused(self):
        r = subprocess.run([HOOK], input='{"tool_name": "Bash", "tool_input": {"command": "make approve"', capture_output=True, text=True)
        self.assertEqual(r.returncode, 2)

    def test_reads_an_ansi_c_quote(self):
        # in $'...' a backslash escapes the next character, so $'\'' is one
        # quoted ': a reader that closes it at \' hides the rest of the line
        for cmd in ("echo $'\\''; make approve #'", "echo $(echo $'\\'' ); make approve #')",
                    "echo $$'\\''; make approve #'", "echo hi >$'\\''; make approve #'",
                    # in "$(...)" a $' is refused as unparsed
                    "x=\"$(echo $'\\'' ')' ; make approve)\""):
            self.assertRefused(cmd)
        # in "..." with no $( before it, a $' is text
        for cmd in ("make test MSG=$'approve\\t'", "git commit -m \"approve a $' in quotes\"",
                    "echo \"$'\" '; make approve #'"):
            self.assertAllowed(cmd)

    def test_refuses_words_after_a_hash_glued_to_a_paren(self):
        # bash reads x=(a)#b as one word, and a quote in it runs on to the
        # next line, so the words after it run
        for cmd in ("x=(a)#b; make approve", "echo $(true)#\"\n\"; make approve #\""):
            self.assertRefused(cmd)

    def test_unparsable_command_mentioning_approve_is_refused(self):
        self.assertRefused("make approve 'unclosed")

    def broken(self, py):
        """approve-gate.sh in a directory whose approve-gate.py is py (None: missing)."""
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d)
        shutil.copy(HOOK, d)
        if py is not None:
            with open(os.path.join(d, "approve-gate.py"), "w") as f:
                f.write(py)
        return os.path.join(d, "approve-gate.sh")

    def test_a_failing_gate_refuses_only_a_mention(self):
        for py in ("import sys; sys.exit(1)\n", None):
            hook = self.broken(py)
            run = lambda c: subprocess.run([hook], input=json.dumps({"tool_name": "Bash", "tool_input": {"command": c}}),
                                           capture_output=True, text=True)
            r = run("make approve")
            self.assertEqual(r.returncode, 2, py)
            self.assertIn("approve-gate:", r.stderr)
            self.assertEqual(run("ls").returncode, 0, py)

    def test_without_python3_refuses_a_mention(self):
        env = {"PATH": "/nonexistent"}
        r = call("Bash", {"command": "make approve"}, env)
        self.assertEqual(r.returncode, 2)
        self.assertEqual(call("Bash", {"command": "ls"}, env).returncode, 0)


if __name__ == "__main__":
    unittest.main()

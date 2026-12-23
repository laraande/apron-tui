"""Tests for pr-gate.py: its gh api checks, and the help forms of gh pr
create and gh pr ready that it lets through.

Run by `make check` (make hooktest). Each case runs pr-gate.sh as Claude
Code does, with the hook's JSON on stdin. The gh api checks refuse
before looking at any checkout, so the working directory is a plain
scratch directory.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "pr-gate.sh")
MUTATION = 'mutation { markPullRequestReadyForReview(input: {pullRequestId: \\"PR_x\\"}) { clientMutationId } }'


class PrGateApiTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def bash(self, command):
        data = {"cwd": self.tmp.name, "tool_name": "Bash", "tool_input": {"command": command}}
        return subprocess.run([HOOK], input=json.dumps(data), capture_output=True, text=True)

    def assertRefused(self, cmd):
        r = self.bash(cmd)
        self.assertEqual(r.returncode, 2, "not refused: %s\n%s" % (cmd, r.stderr))
        self.assertIn("pr-gate:", r.stderr)

    def assertAllowed(self, cmd):
        r = self.bash(cmd)
        self.assertEqual(r.returncode, 0, "refused: %s\n%s" % (cmd, r.stderr))

    def test_allows_reads_mentioning_ready_for_review(self):
        for cmd in (
            "gh api repos/o/r/issues/1/timeline --jq '.[] | select(.event==\"ready_for_review\")'",
            "gh api -X GET repos/o/r/issues/1/events -q 'map(select(.event == \"ready_for_review\"))'",
            "gh api --method=get repos/o/r/issues/1/events --jq .[].event | grep ready_for_review",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_refuses_writes_mentioning_ready_for_review(self):
        for cmd in (
            "gh api -X PATCH repos/o/r/pulls/1 -f ready_for_review=true",
            "gh api repos/o/r/pulls/1 -F ready_for_review=true",
            "gh api --method POST repos/o/r/pulls/1 --input body.json --jq ready_for_review",
            "gh api -XPATCH repos/o/r/pulls/1 --input=- <<< '{\"ready_for_review\": true}'",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_refuses_mutation_name_whatever_the_method(self):
        for cmd in (
            "gh api graphql -f query='%s'" % MUTATION,
            "gh api -X GET graphql -f query='%s'" % MUTATION,
            "gh api graphql --input - <<< '{\"query\": \"%s\"}'" % MUTATION,
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_refuses_mutation_in_heredoc(self):
        body = '{"query": "%s"}' % MUTATION
        for cmd in (
            "gh api graphql --input - <<EOF\n%s\nEOF" % body,
            "gh api graphql --input - <<'EOF'\n%s\nEOF" % body,
            "gh api graphql --input - <<-EOF\n\t%s\n\tEOF" % body,
            "gh api graphql --input - <<EOF | jq .\n%s\nEOF" % body,
            "cat <<EOF | gh api graphql --input -\n%s\nEOF" % body,
            # Delimiter forms the heredoc pattern doesn't parse.
            "gh api graphql --input - <<\\EOF\n%s\nEOF" % body,
            "gh api graphql --input - <<EOF-1\n%s\nEOF-1" % body,
            "gh api graphql --input - <<\"E O F\"\n%s\nE O F" % body,
            # A second heredoc on the line, and a body line that looks
            # like an indented terminator.
            "cat <<A <<B | gh api graphql --input -\nx\nA\n%s\nB" % body,
            "gh api graphql --input - <<EOF\n\n EOF\n%s\nEOF" % body,
            # The name split by a backslash-newline, which sh joins.
            "gh api graphql -f query=\"mutation { markPullRequest\\\nReadyForReview(input: {}) { x } }\"",
            "gh api graphql --input - <<EOF\nmutation { markPullRequest\\\nReadyForReview(input: {}) { x } }\nEOF",
            # The mutation in a variable of the same command.
            "Q='%s'; gh api graphql -f query=\"$Q\"" % MUTATION.replace('\\"', '"'),
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_sees_gh_after_a_heredoc_opener(self):
        # The scratch directory is no checkout, so a gh pr create that is
        # seen is refused ("cannot check").
        self.assertRefused("cat <<EOF | gh pr create --body-file -\nbody\nEOF")
        self.assertRefused("cat <<'EOF' | gh pr create --body-file - && echo done\nbody\nEOF")

    def test_reads_heredoc_ends_as_bash_does(self):
        # A word quoted in part is refused; a body ends only at a line
        # equal to its word, so gh after the real end is seen, and gh
        # before it is body.
        for cmd in (
            'cat <<A"B"\nx\nAB\ngh pr create --title t --body b\nA',
            "cat <<EOF\n EOF\nit's\nEOF\ngh pr ready\n'",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        for cmd in (
            "cat <<EOF\nEOF \ngh pr ready\nEOF",
            "cat <<A <<B\nx\nA\ngh pr ready\nB",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_joins_backslash_line_breaks_as_bash_does(self):
        # As push-gate: no join in a quoted heredoc's body or a comment;
        # in an unquoted body and in commands, a join with nothing between.
        for cmd in (
            "cat <<'EOF'\nx\\\nEOF\ngh pr ready\nEOF",
            "cat <<EOF\nE\\\nOF\ngh pr ready\nEOF",
            "# note \\\ngh pr ready",
            "gh pr cre\\\nate --fill",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        self.assertAllowed("cat <<EOF\nx\\\nEOF\ngh pr ready\nEOF")

    def test_refuses_a_heredoc_it_cannot_end(self):
        for cmd in (
            'cat <<A"B"\nx\nAB\ngh \\\npr create --title t --body b\nA',
            # an unreadable command joins its line breaks with nothing
            # between before the wider check, so a split word is seen
            'cat <<A"B"\nx\nAB\ngh pr cre\\\nate --fill\nA',
            'cat <<A"B"\nx\nAB\ngh pr rea\\\ndy\nA',
            'cat <<A"B"\nx\nAB\ng\\\nh pr ready\nA',
            'gh pr rea\\\ndy; cat <<A"B"\nx\nA',
            # a comment's backslash joins nothing: the raw text is checked too
            'cat <<A"B"\nx\nAB\n# x\\\ngh pr ready\nA=1',
            # past the cap of backslash line breaks, the same checks
            "echo '" + "\\\n" * 1001 + "'\n# x\\\ngh pr ready",
            "echo '" + "\\\n" * 1001 + "'\ngh pr rea\\\ndy",
            "n=$((1 << k))\ngh pr ready",
            "cat <<EOF $(\ngh pr ready\n)\nEOF",
            "cat <<EOF 'x\ny'\nbody\nEOF\ngh pr ready # '",
            "(true)# x <<EOF\ngh pr ready\nEOF",
            "x=$(cat <<EOF)\ngh pr ready\nEOF",
            "x=`cat <<EOF`\ngh pr ready\nEOF",
            "cat <<A $(cat <<B)\nB\nA\ngh pr ready\nB",
            "echo \\$'x\\' ' <<EOF #'\ngh pr ready\nEOF",
            "echo $$'\\' ' <<EOF #'\ngh pr ready\nEOF",
            "x=(a)#'\ncat <<EOF\n'\ngh pr ready\nEOF",
            "f()#'\n#' <<EOF\n{ gh pr ready; }\nEOF\nf",
            "cat <(cat <<EOF)\ngh pr ready\nEOF",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        for cmd in (
            'cat <<A"B"\nx\nAB',
            "git commit -m \"$(cat <<'EOF'\nfix: don't gh pr ready\nEOF\n)\"",
            "git commit -F - <<\\EOF\ngh pr ready\nEOF",
            "echo $'it\\'s' <<EOF\ngh pr ready\nEOF",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_allows_heredoc_mentions_without_gh_api(self):
        for cmd in (
            "git commit -q -F - <<EOF\nfix: refuse markPullRequestReadyForReview in a heredoc\nEOF",
            "gh api graphql --input - <<EOF\n{\"query\": \"{ viewer { login } }\"}\nEOF",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_refuses_words_after_a_hash_glued_to_a_paren(self):
        # bash reads x=(a)#b and <(true)#b as one word, so the words after
        # it run; a reader that takes the # as a comment would skip them
        api = "gh api -X PATCH repos/o/r/pulls/1 -f ready_for_review=true"
        for cmd in (
            "x=(a)#b; " + api,
            "diff <(true) <(true)#b; " + api,
            "echo $(true)#b && " + api,
            "(true)#b | " + api,
            "cat >(true)#b; " + api,
            "echo $((1))#b; " + api,
            "echo \\)#x; x=(a)#b; " + api,
            # a quote in the #'s own word runs on to the next line in the
            # shell, so the words of that line run
            "echo $(true)#'\n'; " + api + "; echo $(true)#'\necho $(true)#'",
            # a quote ends the #'s own word
            "echo $(true)#'a'; " + api,
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        # with nothing after its own word, the # reads the same either way;
        # after an escaped \) it is part of a word
        for cmd in (
            "echo \\)#x; gh api repos/o/r/pulls/1",
            "x=(a) #b; " + api,
            "x=(a)#b\n" + api.replace("-X PATCH ", "").replace(" -f ready_for_review=true", ""),
            "diff <(true) <(true)#b",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_reads_an_ansi_c_quote(self):
        # in $'...' a backslash escapes the next character, so $'\'' is one
        # quoted ': a reader that closes the quote at \' opens a new one at
        # the next ', hiding the rest of the line
        api = "gh api -X PATCH repos/o/r/pulls/1 -f ready_for_review=true"
        for cmd in (
            "echo $'\\''; " + api + " #'",
            "echo $'a\\'b'; " + api + " #'",
            "echo x$'\\''#; " + api + " #'",
            # in a $(...) the quote is read alike
            "echo $(echo $'\\'' ); " + api + " #')",
            # bash reads $$' as the pid and a '...' quote, zsh as the pid
            # and a $'...' quote: refused as unparsed, as is a longer run of $
            "echo $$'\\''; " + api + " #'",
            "echo $$$'\\''; " + api + " #'",
            # in "..." a $' is text: the gh after it is read
            "echo \"$'\"; " + api + " #'\"",
            # after an escaped $ the ' starts a '...' quote
            "echo \\$'\\'; " + api + " #'",
            # the gate reads the line both ways: where the reading without
            # $'...' leaves a quote open, the line is refused as unparsed
            "gh api repos/o/r/pulls/1 -q $'it\\'s'",
            # in backquotes the shell takes out the \ of \\ and \$ before it
            # reads $'...': a $' there is refused as unparsed
            "echo `echo $'\\\\''`; gh pr ready 5 #'",
            "echo `echo \\$'\\''`; gh pr create --fill #'",
            # after a $( in "..." a $' is refused as unparsed
            "gh api repos/o/r/pulls/1 -q \"$(echo $'\\'' ')' ; " + api + ")\"",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        for cmd in (
            "gh api repos/o/r/pulls/1 -q $'.title\\n'",
            "gh api repos/o/r/pulls/1 -q $'.a\\'b' # it's a comment",
            # in "..." with no $( before it, a $' is text
            "gh pr create --draft --title \"a $' b\" --body x",
            "gh api repos/o/r/pulls/1 -q \"$'\" '; " + api + " #'",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_reads_a_word_with_quotes_or_escapes_in_it(self):
        # the shell takes the quotes and backslashes out of a word and
        # decodes the escapes of $'...': the gate looks for gh pr create,
        # gh pr ready and gh api in that reading too, not only as written
        for cmd in (
            "g''h pr create --fill",
            "gh pr cre\"\"ate --fill",
            "g\\h pr create --fill",
            "gh pr rea''dy",
            "gh a''pi -X PATCH repos/o/r/pulls/1 -f ready_for_review=true",
            "$'\\x67h' pr create --fill",
            "gh pr $'cre\\x61te' --fill",
            "gh pr $'\\162eady'",
            "gh $'\\u0061pi' -X PATCH repos/o/r/pulls/1 -f ready_for_review=true",
            "gh pr $'\\U00000063reate' --fill",
            # zsh, the Bash tool's shell, drops the \ of an escape it
            # doesn't know: $'\\g'h is gh there, \\gh in bash
            "$'\\g'h pr create --fill",
            "gh pr $'\\x72ea\\dy'",
            # a decoded NUL: refused as unparsed
            "gh pr $'create\\0x' --fill",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        for cmd in (
            "g''h pr view 5",
            "gh pr $'vi\\x65w' 5",
            "gh api repos/o/r/pulls/1 -q $'.title\\n.body'",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_refuses_an_escape_beside_one_it_cannot_decode(self):
        # a $'...' the look can't decode must not hide a decoded word
        # elsewhere in the command
        for cmd in ("echo $'\\U00110000'; gh pr $'\\x72eady' 5",
                    "echo $'\\c\u00df' $'\\C\\C'; gh pr $'\\x72eady' 5",
                    "echo $'\\M\\M'; $'\\x67h' pr create --fill",
                    "echo $$'x'; gh pr $'\\x72eady' 5"):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_reads_escapes_after_an_escaped_backslash_and_in_the_mutation(self):
        # an escaped backslash before a line break, which joins nothing;
        # the ready mutation spelled with quotes or escapes, in a variable
        # (gh in sh -c or eval is not looked at: the docstring)
        for cmd in (
            "echo \\\\\n$'\\x67h' pr create --fill",
            "q=$'mutation{markPullRequestReady\\x46orReview(input:{pullRequestId:\"x\"}){clientMutationId}}';"
            " gh api graphql -f query=\"$q\"",
            "q='mutation{markPullRequestRea''dyForReview}'; gh api graphql -f query=\"$q\"",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        self.assertAllowed("echo \\\\\n$'\\x67h' pr view 5")

    def test_reads_an_escaped_word_where_a_quote_reads_as_dollar_quote(self):
        # where the quoted reading fails ($$'), a '$' quote read as the
        # start of a $'...' must not hide a plain backslash in a word
        for cmd in ("echo $$'a'; echo '$'; gh pr cr\\eate; echo 'b'",
                    "echo $$'a'; echo '$'; gh p\\r create; echo 'b'",
                    "echo $$'a'; echo '$'; gh pr \\ready 5; echo 'b'"):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_refuses_input_it_cannot_read_that_names_an_escaped_gh(self):
        # not JSON: the command's backslashes are doubled in it
        for raw in ('{"tool_input": {"command": "gh pr $\'\\\\x72eady\' 5"', "g''h pr ready {"):
            with self.subTest(raw=raw):
                r = subprocess.run([HOOK], input=raw, capture_output=True, text=True)
                self.assertEqual(r.returncode, 2, "%r passed: %s" % (raw, r.stderr))

    def test_reads_a_quoted_or_escaped_hash_as_part_of_a_word(self):
        # shlex takes the quotes and escapes out, leaving a word that
        # starts with #; bash and zsh read each as the word #x and run
        # the rest of the line
        api = "gh api -X PATCH repos/o/r/pulls/1 -f ready_for_review=true"
        for cmd in (
            "echo \\#x; " + api,
            'echo ""#x; ' + api,
            "echo ''#x; " + api,
            'echo "#x"; ' + api,
            "echo \\#x # a comment\n" + api,
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        # an escaped blank or a carriage return is no word start: bash
        # reads the words a #x and x\r#x
        for cmd in ("echo a\\ #x; " + api, "echo x\r#x; " + api):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        # a # at the start of a word, outside quotes, still starts a
        # comment, after such a word too
        for cmd in (
            "echo x #" + api,
            "echo \\#x #" + api,
            'echo ""#x; #' + api,
            "true;#" + api,
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)
        # a # right after a redirection: the cut reading takes it for a
        # comment, the whole reading sees the gh, and both count; bash
        # and zsh stop at a syntax error there, so refusing costs nothing
        for cmd in ("echo >#x; " + api, "cat <#x; " + api):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_reads_misread_quoting_as_main_did(self):
        # glued_hash misreads $'\'', so it may cut where the shell reads
        # on; each line is also read whole, as before the cut, and the
        # first two cases leave a quote open there and are refused as
        # unparsed. The rest, which glued_hash misread before it read
        # backquotes, "$(...)", "${...}" and arithmetic, stay refused
        api = "gh api -X PATCH repos/o/r/pulls/1 -f ready_for_review=true"
        for cmd in (
            "echo $'\\' #'; " + api,
            "echo $'it\\'s #1'; " + api,
            "echo \"$(echo \" #'\")\"; " + api,
            "echo \"${x#\"} #'\"}\"; " + api,
            "echo \"$(echo \" >#\")\"; " + api,
            "echo \"$(echo \" <#\")\"; " + api,
            "echo `true >#`; " + api,
            "(( 1 >#x )); " + api,
            "(( 1 <#x )); " + api,
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        # a comment with balanced quotes is still cut
        self.assertAllowed("echo hi # 'quoted' #" + api)

    def test_reads_comments_in_backquotes_substitutions_and_arithmetic(self):
        # each checked with bash 3.2 and zsh: the gh after the # runs (in
        # zsh only where marked), and neither reading of the line saw it
        # before glued_hash read these
        for cmd in (
            # a comment in backquotes ends at the closing backquote
            "echo `true #x`; gh pr ready 1",
            # and its quotes are text
            "echo `true # it's`; gh pr ready 1",
            # "$(...)", "${...}" and "`...`" start new quoting
            'echo "$(echo " #")"; gh pr ready 1',
            'echo "${x#"} #"}"; gh pr ready 1',
            'echo "`echo " #"`"; gh pr ready 1',
            'echo "$(echo "$(echo " #")")"; gh pr ready 1',
            # a # right after the opening backquote starts a comment too
            "echo `#it's`; gh pr ready 1 #'",
            # in arithmetic a # is no comment, also inside its parentheses
            "x=1; (( 1 > #x )); gh pr ready 1",
            "x=1; (( (1 > #x) )); gh pr ready 1",
            "echo $((#x)); gh pr ready 1",  # zsh
            "a=1; (( ##a )); gh pr ready 1",
            # a $(( closed by a lone ) is a $( holding a subshell
            'echo "$((true); echo " #")"; gh pr ready 1',
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)

    def test_reads_quotes_and_groups_across_lines(self):
        # each checked with bash 3.2 and zsh: a quote, group or arithmetic
        # that runs onto the next line leaves that line's # inside it, no
        # comment, so the gh after it runs
        for cmd in (
            'echo "$(echo "\n#")"; gh pr ready 1',
            "x=1; (( 1 >\n#x )); gh pr ready 1",
            "echo `true\n #x`; gh pr ready 1",
            "echo ${x:-\n#}; gh pr ready 1",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        # once the forms close, a # that starts a word is a comment again
        self.assertAllowed('echo "$(echo "\n")"\n# gh pr ready 1')

    def test_keeps_the_per_line_reading(self):
        # glued_hash closes the $( at the case pattern's ), so the stack
        # it carries holds a backquote where zsh is in a "..."; the
        # carried reading cuts line 2 at its " #", which zsh reads as
        # text, and zsh runs the gh: the per-line reading, which main
        # had, still finds it
        self.assertRefused('echo "$(case a in a) echo "`\n'
                           "` #'\"\\'; gh pr ready 1;; esac)'\"\\'")

    def test_reads_dollar_bracket_as_arithmetic(self):
        # bash and zsh read $[...] as arithmetic, to its ], also across
        # lines and around [...] in it: a # in it is no comment, and zsh
        # runs the gh (bash stops at the # with an arithmetic error)
        for cmd in (
            "x=1; echo $[ #x ]; gh pr ready 1",
            "x=1; echo $[\n#x ]; gh pr ready 1",
            "a=(1 2); echo $[ a[#a] ]; gh pr ready 1",
            # zsh reads $$[...] as a subscript of $$, where a # is no
            # comment either, and runs the gh; bash reads $$ and a [
            "echo $$[ 1 + #x ]; gh pr ready 1",
        ):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd)
        # after its ], a # that starts a word is a comment
        self.assertAllowed("echo $[ 1 ] # gh pr ready 1")

    def test_carries_no_quote_from_a_heredoc_body(self):
        # the bodies are dropped before the lines are read, so a quote or
        # $( in one opens nothing: the # line after the end is a comment
        pr = load("pr_gate", "pr-gate.py")
        cmd = pr.normalize("cat <<'EOF'\n\"$(\nEOF\n#x; gh pr ready 1")
        self.assertEqual(list(pr.gh_calls(cmd, "/r")), [])
        self.assertAllowed("cat <<'EOF'\n\"$( `\nEOF\n#x; gh pr ready 1")

    def test_refuses_a_quote_in_a_quoted_parameter_expansion(self):
        # in "${x#'...'}" bash reads the ' as a quote and zsh as text, so
        # the two close the expansion in different places
        self.assertRefused("echo \"${x#'} #'}\"; gh pr ready 1")

    def test_reads_a_command_whose_comment_holds_an_apostrophe(self):
        # cut before shlex, the comment's ' is never read as a quote
        pr = load("pr_gate", "pr-gate.py")
        for cmd, want in (
            ("gh pr ready 1 # it's done", [["gh", "pr", "ready", "1"]]),
            ("echo x # it's\ngh pr ready 1", [["echo", "x"], ["gh", "pr", "ready", "1"]]),
        ):
            with self.subTest(cmd=cmd):
                self.assertEqual(pr.commands(cmd), want)

    # A line's first character has nothing before it on its line. Outside
    # quotes and groups (or in a $(...)), a # there starts a comment,
    # whatever it holds; a ' there is a plain quote (its \\ is text), and a
    # $' an ANSI-C one. Each runs its echo RUN.
    FIRST_COLUMN = (
        "# it's checked\necho RUN",
        "echo a\n# don't\necho RUN",
        "# say \"x\necho RUN",
        "# a ` b\necho RUN",
        "# a $( b\necho RUN",
        "# a <<EOF\necho RUN",
        "(echo a)\n# don't\necho RUN",
        "echo $(echo a\n# don't\n)\necho RUN",
        "x=(\n'a\\' ' <<EOF #'\n)\necho RUN\nEOF",
        "x=(\n$'a\\' <<EOF #'\n)\necho RUN\nEOF",
    )

    def test_reads_a_comment_or_quote_in_the_first_column(self):
        pr = load("pr_gate", "pr-gate.py")
        for cmd in self.FIRST_COLUMN:
            with self.subTest(cmd=cmd):
                self.assertEqual(pr.normalize(cmd), cmd)
        for cmd in ("# it's checked\ngh pr ready --help", "echo a\n# a ` b\ngh pr view 1"):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)
        # a ) joined to the # by a backslash line break is right before it
        with self.assertRaises(ValueError):
            pr.normalize("(echo a)\\\n# don't\necho RUN")
        # the misread quote hid the gh command in a heredoc
        for cmd in ("x=(\n'a\\' ' <<EOF #'\n)\n%s\nEOF", "x=(\n$'a\\' <<EOF #'\n)\n%s\nEOF"):
            with self.subTest(cmd=cmd):
                self.assertRefused(cmd % "gh pr ready 1")

    # A # in the first column that is no comment to the line's end: each
    # runs its last command, which reading it as one would hide.
    OPEN_GROUP = (
        "x=`echo\n# b`; cat <<'EOF'\n'\nEOF\n%s #'",
        "x=`echo\n# b`; cat <<EOF\nit's\nEOF\n%s #'",
        "echo ${x:-\n#'\n: <<EOF #'}\n%s\nEOF",
        "echo a\n# it's\necho ${x:-\n#'\n: <<EOF #'}\n%s\nEOF",
        "[[ a =~ (\n#'\n: <<EOF #') ]]\n%s\nEOF",
    )

    def test_refuses_a_first_column_hash_inside_a_group(self):
        pr = load("pr_gate", "pr-gate.py")
        arithmetic = ('echo $((1+\n#"\n: <<EOF #"))\n%s\nEOF', 'echo $[1+\n#"\n: <<EOF #"]\n%s\nEOF')
        for cmd in self.OPEN_GROUP + arithmetic:
            with self.subTest(cmd=cmd):
                with self.assertRaises(ValueError):
                    pr.normalize(cmd % "echo RUN")
                self.assertRefused(cmd % "gh pr ready 1")
        # nothing in the comment to misread
        self.assertEqual(pr.normalize("(\n# plain\necho RUN)"), "(\n# plain\necho RUN)")

    def test_shells_run_what_follows_a_hash_inside_a_group(self):
        for shell in [s for s in ("bash", "zsh") if shutil.which(s)]:
            for cmd in self.OPEN_GROUP:
                with self.subTest(shell=shell, cmd=cmd):
                    r = subprocess.run([shell, "-c", cmd % "echo RUN"], capture_output=True, text=True)
                    self.assertIn("RUN", r.stdout.split(), r.stderr)

    def test_shells_read_the_first_column_so(self):
        shells = [s for s in ("bash", "zsh") if shutil.which(s)]
        self.assertIn("bash", shells)
        for shell in shells:
            for cmd in self.FIRST_COLUMN:
                with self.subTest(shell=shell, cmd=cmd):
                    # the leftover EOF line is a command not found
                    r = subprocess.run([shell, "-c", cmd], capture_output=True, text=True)
                    self.assertIn("RUN", r.stdout.split(), r.stderr)

    def test_walks_each_reading_from_the_start(self):
        # the cut and whole readings differ on line 1 (\\#x, or "#1" in
        # quotes); each is walked on its own, so a cd runs once in each
        # and the gh on line 2 is checked where each reading leaves it
        pr = load("pr_gate", "pr-gate.py")
        for cmd, want in (
            ("cd ..; echo \\#x\ngh pr ready 1", {"/r/n"}),
            ('cd sub && grep "#1" f # find it\ngh pr ready 1', {"/r/n/sub/sub"}),
            # only the cut reading reaches the cd: the gh is checked in
            # both directories
            ("echo \\#x; cd ..\ngh pr ready 1", {"/r/n", "/r/n/sub"}),
        ):
            with self.subTest(cmd=cmd):
                self.assertEqual({d for d, _ in pr.gh_calls(cmd, "/r/n/sub")}, want)

    def test_allows_help_for_create_and_ready(self):
        # gh prints the usage and acts on nothing: the scratch directory
        # is no checkout, so anything the gate checked would be refused
        for cmd in (
            "gh pr create --help",
            "gh pr create -h",
            "gh pr new --help",
            "gh pr create --title x --help",
            "gh pr create --help=true",
            "gh pr ready --help",
            "gh pr ready -h",
            "gh pr ready 12 --help",
            "gh pr ready -R o/r -h",
        ):
            with self.subTest(cmd=cmd):
                self.assertAllowed(cmd)

    def test_refuses_help_that_is_no_flag(self):
        # after `--` the word is an argument, and --help=false asks for
        # none; the scratch directory is no checkout, so the create
        # checks refuse with "cannot check"
        for cmd in (
            "gh pr create -- --help",
            "gh pr create --help=false",
            "gh pr create --title --help --fill",
        ):
            with self.subTest(cmd=cmd):
                r = self.bash(cmd)
                self.assertEqual(r.returncode, 2, r.stderr)
                self.assertIn("cannot check", r.stderr)

    def test_asks_help_only_for_a_help_flag(self):
        # gh's flag parser takes the word after a flag that wants a
        # value as that value, even when it starts with a dash, and the
        # last --help=<bool> wins
        pr = load("pr_gate", "pr-gate.py")
        for args, want in (
            (["--help"], True),
            (["-h"], True),
            (["--help=true"], True),
            (["--title", "x", "--help"], True),
            (["--title=x", "-h"], True),
            (["12", "--help"], True),
            (["-R", "o/r", "-h"], True),
            (["--", "--help"], False),
            (["-h=true"], False),
            (["--help=false"], False),
            (["--title", "--help", "--fill"], False),
            (["-t", "-h", "--fill"], False),
            (["-b", "-h"], False),
            (["-H", "--help"], False),
            (["-R", "-h"], False),
            (["--repo", "--help"], False),
            (["-fb", "--help"], False),
            (["--help=true", "--help=false", "--fill"], False),
            (["--help", "--help=false"], False),
            (["--help=false", "--help"], True),
        ):
            with self.subTest(args=args):
                self.assertEqual(pr.asks_help(args), want)


def load(name, file):
    import importlib.util

    spec = importlib.util.spec_from_file_location(name, os.path.join(os.path.dirname(HOOK), file))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class GluedHashTest(unittest.TestCase):
    """glued_hash finds where a line's comment starts, as bash and zsh do."""

    @classmethod
    def setUpClass(cls):
        cls.pr = load("pr_gate", "pr-gate.py")

    def test_no_comment_in_nested_forms(self):
        for line in (
            "echo `true #x`; gh",
            "echo `true # it's`; gh",
            "echo `echo \\` #\\``; gh",
            'echo "$(echo " #")"; gh',
            'echo "${x#"} #"}"; gh',
            'echo "`echo " #"`"; gh',
            'echo "$(echo "$(echo " #")")"; gh',
            "x=1; (( 1 > #x )); gh",
            "echo $((#x)); gh",
            "a=1; (( ##a )); gh",
            "echo $(( (1)#2 )); gh",
            "x=1; (( (1 > #x) )); gh",
            "echo $(( (#x) )); gh",
            'echo "$((true); echo " #")"; gh',
            "echo ${x#y} ${#x}; gh",
            # "$(...)" starts new quoting: a ' in its ${...} is a quote in
            # both shells
            "echo \"$(echo ${x#'a'})\"; gh",
            "echo \"$(echo ${y:-${x#'a'}})\"; gh",
        ):
            with self.subTest(line=line):
                self.assertEqual(self.pr.glued_hash(line), len(line))

    def test_comment_after_nested_forms(self):
        # where the forms close, a # that starts a word is a comment again;
        # in $(...) a comment runs to the line's end, as in bash and zsh
        for line, want in (
            ("echo `true #x` #c", 15),
            ('echo "$(echo " #")" #c', 20),
            ("(( 1 > 2 )) #c", 12),
            ("echo $((1)) #c", 12),
            ("echo $(true #c); gh", 12),
            ('echo "$(true #c )"; gh', 13),
            ("( true #c ); gh", 7),
            # a # right after the opening backquote starts its comment
            ("echo `#it's`; gh #'", 17),
            # a (( closed by a lone ) is two groups; in them # starts one
            ("((true); echo #c); gh", 14),
        ):
            with self.subTest(line=line):
                self.assertEqual(self.pr.glued_hash(line), want)

    def test_carries_the_stack_to_the_next_line(self):
        # stack holds what is open at the line's end, and the next line is
        # read from it (want: where the comment starts, None for none)
        for lines, want in (
            (['echo "$(echo "', '#")"; gh'], [None, None]),
            (["(( 1 >", "#x )) #c"], [None, 6]),
            (["echo `true", "#x`; gh #c"], [None, 8]),
            (["echo $(true", "#c ); gh", "); gh"], [None, 0, None]),
            (["echo $[", "#x ] #c"], [None, 5]),
            (["echo ${x:-", "#}; gh #c"], [None, 7]),
        ):
            with self.subTest(lines=lines):
                stack = []
                for line, end in zip(lines, want):
                    got = self.pr.glued_hash(line, stack)
                    self.assertEqual(got, len(line) if end is None else end)
                self.assertEqual(stack, [])

    def test_dollar_bracket_is_arithmetic(self):
        for line, want in (
            ("echo $[ #x ]; gh", None),
            ("echo $[ a[#a] ]; gh", None),
            ("echo $[ (1) #x ]; gh", None),
            ("echo $[ a[1] #x ]; gh", None),
            ("echo $[ (1) ] #c", 14),
            ("echo $[ 1 ] #c", 12),
        ):
            with self.subTest(line=line):
                self.assertEqual(self.pr.glued_hash(line), len(line) if want is None else want)
        with self.assertRaises(ValueError):
            self.pr.glued_hash("echo $[ ' ]; gh #'")

    def test_refuses_a_quote_in_quoted_braces(self):
        for line in ("echo \"${x#'} #'}\"; gh", "echo \"$(echo \"${x#'a'}\")\""):
            with self.subTest(line=line):
                with self.assertRaises(ValueError):
                    self.pr.glued_hash(line)

    def test_refuses_where_bash_and_zsh_part(self):
        # each read one way by bash 3.2 and another by zsh: a { in ${...}
        # (zsh counts nested braces, bash closes at the first }) and a '
        # in arithmetic (bash reads a quote, zsh text)
        for line in (
            "echo ${x:-{a} #}; gh",
            "(( 1 ' )); gh; # '",
            "echo $(( 1 ' )); gh #'",
            "echo \"$(( ${x#'} ))\"; gh; : \"'} ))\"",
        ):
            with self.subTest(line=line):
                with self.assertRaises(ValueError):
                    self.pr.glued_hash(line)


class AnsiCQuotesTest(unittest.TestCase):
    """ansi_c_quotes writes each $'...' as a '...' quote of its text."""

    def test_rewrite(self):
        pr = load("pr_gate", "pr-gate.py")
        for cmd, want in (
            ("echo $'\\''; gh #'", "echo ''\\'''; gh #'"),
            # the escapes are decoded as bash decodes them
            ("echo $'a\\tb'", "echo 'a\tb'"),
            ("echo $'\\x67it \\x6' $'\\147\\0151t'", "echo 'git \x06' 'g\r1t'"),
            ("echo $'\\u0067\\U00000069\\u00e9t'", "echo 'giét'"),
            ("echo $'\\a\\b\\e\\E\\f\\r\\v\\cA\\ca'", "echo '\a\b\x1b\x1b\f\r\v\x01\x01'"),
            ("echo $'\\\"\\?\\\\'", "echo '\"?\\'"),
            # an escape bash does not know keeps its \, as does \x, \u or
            # \U with no digit after it
            ("echo $'\\q\\x\\uz\\U'", "echo '\\q\\x\\uz\\U'"),
            # a line break is read as a blank in the quote (commands()
            # reads line by line): it is part of the word either way
            ("echo $'a\\nb'", "echo 'a b'"),
            ("echo x$'\\\\'y", "echo x'\\'y"),
            # in '...' and a comment, and after an escaped $, a $' is left
            # as it is
            ("echo '$'\\''x' \\$'\\' # it's $'", "echo '$'\\''x' \\$'\\' # it's $'"),
            # a backquote without $' in it is kept as it is
            ("echo `echo '\\'`", "echo `echo '\\'`"),
            # in "..." with no $( before it, a $' is text
            ("echo \"a $'b\" $'c'", "echo \"a $'b\" 'c'"),
            # a # inside a word starts no comment
            ("echo a#$'\\''", "echo a#''\\'''"),
            ("echo $(echo $'\\'' )", "echo $(echo ''\\''' )"),
        ):
            with self.subTest(cmd=cmd):
                self.assertEqual(pr.ansi_c_quotes(cmd), want)

    def test_raises_only_value_error(self):
        # a gate's fallbacks catch ValueError: \c of a letter that
        # upper-cases to two (bash) and \C or \M with nothing after it
        # (zsh) are decoded, never a TypeError
        pr = load("pr_gate", "pr-gate.py")
        for cmd in ("echo $'\\c\u00df'", "echo $'\\C\\C'", "echo $'\\M\\M'", "echo $'\\M-\\C-'"):
            for zsh in (False, True):
                with self.subTest(cmd=cmd, zsh=zsh):
                    try:
                        pr.ansi_c_quotes(cmd, zsh)
                    except ValueError:
                        pass

    def test_refuses(self):
        pr = load("pr_gate", "pr-gate.py")
        for cmd in ("echo $'abc", "echo $'\\'", "echo $'\\", "echo $$'x'", "echo $$$'x'",
                    "echo \"$(echo $'x')\"", "echo `echo $'x'`", "echo `echo \\$'x'`",
                    # a decoded NUL: bash ends the quote's text there, zsh
                    # keeps it and a program gets the word cut at it
                    "echo $'ab\\0cd'", "echo $'x\\x00y'", "echo $'\\c@z'", "echo $'\\400'"):
            with self.subTest(cmd=cmd):
                with self.assertRaises(ValueError):
                    pr.ansi_c_quotes(cmd)


class MarkedHeadTest(unittest.TestCase):
    """check() names the case where the marked commit is HEAD and only the
    push, or GitHub's view of it, is behind (pull requests #308, #318,
    #326, #328 and #332)."""

    @classmethod
    def setUpClass(cls):
        cls.pr = load("pr_gate", "pr-gate.py")
        # the hook's git reads os.environ: clear GIT_* (a hook or rebase
        # --exec exports GIT_DIR) and the user's git config, restored
        # even when setUpClass fails
        saved = dict(os.environ)

        def restore():
            os.environ.clear()
            os.environ.update(saved)

        cls.addClassCleanup(restore)
        for k in [k for k in os.environ if k.startswith("GIT_")]:
            del os.environ[k]
        os.environ["GIT_CONFIG_GLOBAL"] = os.devnull
        os.environ["GIT_CONFIG_NOSYSTEM"] = "1"
        cls.tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(cls.tmp.cleanup)
        origin = os.path.join(cls.tmp.name, "origin.git")
        cls.repo = os.path.join(cls.tmp.name, "repo")
        subprocess.run(["git", "init", "-q", "--bare", origin], check=True)
        subprocess.run(["git", "init", "-q", "-b", "b", cls.repo], check=True)

        def g(*args):
            return subprocess.run(["git", "-C", cls.repo, *args], check=True,
                                  capture_output=True, text=True).stdout.strip()

        cls.g = staticmethod(g)
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            g("config", k, v)
        g("remote", "add", "origin", origin)
        g("commit", "-q", "--allow-empty", "-m", "one")
        cls.old = g("rev-parse", "HEAD")
        g("push", "-q", "-u", "origin", "b")
        g("commit", "-q", "--allow-empty", "-m", "two")
        cls.new = g("rev-parse", "HEAD")
        # a commit on another branch: another PR's head
        g("checkout", "-q", "-b", "other", cls.old)
        g("commit", "-q", "--allow-empty", "-m", "other")
        cls.other = g("rev-parse", "HEAD")
        g("checkout", "-q", "b")
        cls.marker = g("rev-parse", "--path-format=absolute", "--git-path", "claude-pr-ready")

    def mark(self, sha):
        with open(self.marker, "w") as f:
            f.write(sha + "\n")

    def pushed(self, sha):
        self.g("push", "-q", "-f", "origin", sha + ":refs/heads/b")
        self.g("fetch", "-q", "origin")

    def refusal(self, *args, **kw):
        import contextlib
        import io

        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            try:
                self.pr.check(self.repo, *args, **kw)
            except SystemExit as e:
                self.assertEqual(e.code, 2)
                return err.getvalue()
        return None

    def test_ready_before_the_push_ran(self):
        # git push and gh pr ready in one command: the gate runs first
        self.mark(self.new)
        self.pushed(self.old)
        msg = self.refusal(self.old, "PR 1's head")
        self.assertIn("is marked but not pushed", msg)
        self.assertIn("in a command of its own", msg)
        self.assertNotIn("Finish the pr-ready skill", msg)

    def test_ready_while_github_shows_the_old_head(self):
        self.mark(self.new)
        self.pushed(self.new)
        msg = self.refusal(self.old, "PR 1's head")
        self.assertIn("GitHub still shows", msg)
        self.assertIn("gh pr view --json headRefOid", msg)
        self.assertNotIn("Finish the pr-ready skill", msg)

    def test_ready_pushed_without_upstream(self):
        # a slice's claim and rebase.py's push set no upstream: the
        # pushed branch is origin/<branch>
        self.mark(self.new)
        self.pushed(self.new)
        self.g("branch", "-q", "--unset-upstream")
        try:
            msg = self.refusal(self.old, "PR 1's head")
            self.assertIn("GitHub still shows", msg)
            self.pushed(self.old)
            msg = self.refusal(self.old, "PR 1's head")
            self.assertIn("run git push origin b in a command of its own", msg)
        finally:
            self.g("branch", "-q", "-u", "origin/b")

    def test_another_branchs_head_gets_the_plain_refusal(self):
        # gh pr ready <n> for another branch's PR, a head ahead of HEAD,
        # or one never fetched: no push or wait gets past it
        self.mark(self.new)
        self.pushed(self.new)
        for sha in (self.other, "0" * 40):
            with self.subTest(sha=sha):
                msg = self.refusal(sha, "PR 2's head")
                self.assertIn("has not passed .claude/hooks/mark-ready.sh", msg)
                self.assertNotIn("GitHub still shows", msg)

    def test_dirty_tree_is_named_first(self):
        self.mark(self.new)
        self.pushed(self.old)
        path = os.path.join(self.repo, "f")
        with open(path, "w") as f:
            f.write("x")
        self.g("add", "f")
        try:
            self.assertIn("uncommitted changes", self.refusal(self.old, "PR 1's head"))
        finally:
            self.g("rm", "-q", "-f", "--cached", "f")
            os.remove(path)

    def test_unmarked_head_still_says_finish_pr_ready(self):
        self.mark(self.old)
        self.pushed(self.new)
        self.assertIn("Finish the pr-ready skill", self.refusal(self.new, "PR 1's head"))
        self.assertIn("Finish the pr-ready skill", self.refusal())

    def test_create_before_the_push_ran(self):
        self.mark(self.new)
        self.pushed(self.old)
        msg = self.refusal(pushed=True)
        self.assertIn("push %s first" % self.new[:12], msg)
        self.assertIn("in a command of its own", msg)

    def test_passes_when_all_agree(self):
        self.mark(self.new)
        self.pushed(self.new)
        self.assertIsNone(self.refusal(self.new, "PR 1's head"))
        self.assertIsNone(self.refusal(pushed=True))


class ApiMethodInStepTest(unittest.TestCase):
    """pr-gate.py copies push-gate.py's api_method: they must agree."""

    def test_same_method(self):
        pr, push = load("pr_gate", "pr-gate.py"), load("push_gate", "push-gate.py")
        for args in (
            ["repos/o/r/pulls/1"],
            ["-X", "patch", "repos/o/r/pulls/1"],
            ["-XDELETE", "repos/o/r/x"],
            ["--method=get", "repos/o/r/x"],
            ["--method", "PUT", "repos/o/r/x"],
            ["graphql", "-f", "query=q"],
            ["graphql", "-Fquery=q"],
            ["graphql", "--raw-field=query=q"],
            ["graphql", "--input", "-"],
            ["graphql", "--input=body.json"],
            ["-X", "GET", "graphql", "-f", "query=q"],
        ):
            with self.subTest(args=args):
                self.assertEqual(pr.api_method(args), push.api_method(args))


if __name__ == "__main__":
    unittest.main()

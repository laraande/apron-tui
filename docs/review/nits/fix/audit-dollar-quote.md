# Nits: fix/audit-dollar-quote

- 1 dropped [warning-from-reading-another-reads]: a command with a $'\'' still gets "did not parse" from the shlex reading, though the ansi_c_quotes reading reads it
- 2 fixed [exception-not-named-with-rule]: docs/CHAIN.md's audit table didn't name the new "a $'...' quote not read" flag
- 3 fixed [doc-states-shell-reading-untested]: _dollar_quote said its odd-run rule is how bash and zsh read $'; zsh reads $$'x' as the pid and a $'...' quote
- 4 fixed [list-names-rule-reads-complete]: bash_read's list of the $' forms the rewrite can't follow left out ones ansi_c_quotes refuses ($$$', backquoted text)
- 5 fixed [regression-test-comment-names-case]: the escaped-$ lift test's comment described a different input from the one it builds
- 6 fixed [code-branch-no-test-fails-without]: the $'...' reading in _close had no test that fails without it

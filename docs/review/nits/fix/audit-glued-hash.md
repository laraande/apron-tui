# Nits: fix/audit-glued-hash

- 1 fixed [audit-check-misreads-shell-builtin]: a case arm's a)# note and ((i++))#b c are flagged like a subshell's (true)#b c, but neither the docstring nor a test named them
- 2 dropped [audit-flag-quote-hides-cause]: at a bash 3.2 heredoc closer line, the flag quotes only the text from the closer on
- 3 fixed [user-doc-keeps-claim-change]: CHAIN.md's command row didn't list the new glued-# flag
- 4 fixed [exception-not-named-with-rule]: the docstring's list of misreads didn't name the # after an escaped blank or operator
- 5 fixed [audit-gap-filed-against-tripwire-rule]: the BACKLOG entry for a # after an escaped blank or operator, a gap never seen in a run; declined in CHAIN.md instead
- 6 dropped [audit-flag-quote-hides-cause]: on a joined line over 120 characters, the cut quote can end before the )#
- 7 dropped [reworded-sentence-left-ungrammatical]: the docstring's "; and, declined (docs/CHAIN.md), ..." reads awkwardly after the list it ends

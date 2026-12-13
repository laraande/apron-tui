# Nits: fix/gates-heredoc-ends

- 1 fixed [case-fix-newly-reaches-test]: no test that an unparsed heredoc with nothing guarded is still allowed
- 2 fixed [user-doc-simpler-than-rule]: pr-gate's docstring said an unplain heredoc is refused with no condition
- 3 fixed [reflowed-paragraph-left-over-long]: edited docstring lines and the raise message past the file's width
- 4 dropped [audit-check-misreads-shell-builtin]: a CRLF heredoc, or an end word with `-` or `.`, is refused when the command mentions what the gate guards
- 5 fixed [case-fix-newly-reaches-test]: the shared reader's new cases tested in push-gate only, not pr-gate or approve-gate
- 6 dropped [audit-check-misreads-shell-builtin]: `git log -n $((1<<4))` is refused by push-gate as unparsed
- 7 fixed [doc-comment-updated-behavior-change]: closes_group's error message and the reader's docstring left out <(
- 8 fixed [case-fix-newly-reaches-test]: no test for >(, for a `<` alone after `x=(a)#`, or for a plain comment after <(...)
- 9 dropped [audit-check-misreads-shell-builtin]: `(cd x && make test)# it's fine` with no blank before the # is refused as unparsed
- 10 dropped [reworded-sentence-left-ungrammatical]: the test comment "with nothing the two readings differ on after it, a comment" is hard to parse

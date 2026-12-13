# Nits: fix/gates-heredoc-ends

- 1 fixed [case-fix-newly-reaches-test]: no test that an unparsed heredoc with nothing guarded is still allowed
- 2 fixed [user-doc-simpler-than-rule]: pr-gate's docstring said an unplain heredoc is refused with no condition
- 3 fixed [reflowed-paragraph-left-over-long]: edited docstring lines and the raise message past the file's width
- 4 dropped [audit-check-misreads-shell-builtin]: a CRLF heredoc, or an end word with `-` or `.`, is refused when the command mentions what the gate guards

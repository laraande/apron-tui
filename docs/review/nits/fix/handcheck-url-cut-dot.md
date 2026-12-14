# Nits: fix/handcheck-url-cut-dot

- 1 fixed [doc-generalizes-over-list-some]: rowBreak's comment and a test comment said a step's quoted "\r" puts a \r before a line break; a step shows it quoted and the comment's text has \r\n made \n
- 2 fixed [exception-not-named-with-rule]: HANDCHECK.md said an email address cut next to a dot is read by its cut part too; one with no dot of its own has no cut part to read
- 3 fixed [case-fix-newly-reaches-test]: no test for an email domain ending with a dot at a row's end, a URL cut after a dot with \r\n, or the machine-name search's joined form with a tab and \r\n
- 4 dropped [user-doc-keeps-claim-change]: HANDCHECK.md defines a row's end under Addresses only, not where the paths and machine-name checks speak of wrapped rows
- 5 fixed [reflowed-paragraph-left-over-long]: the Addresses paragraph and the problems docstring were reflowed only in part
- 6 fixed [regression-test-comment-names-case]: TestProblemsHostCutAtRowEnd's comment named URL cuts only, while the table also pins email domains and row ends with tabs and \r
- 7 dropped [tracked-items-removed-without-revisit]: the BACKLOG entry is removed whole while a cut next to a dot is still refused; the entry kept that case on purpose and HANDCHECK.md states it
- 8 fixed [case-fix-newly-reaches-test]: no test for a bracketed IPv6 host, an internationalized host or a Kelvin sign in the cut part at a row's end, which the punctuation check newly reaches
- 9 fixed [case-fix-newly-reaches-test]: no test of two email addresses one character apart, which the emphasis fix's pattern newly reads past
- 10 fixed [regression-test-comment-names-case]: a URL-in-emphasis case ended its host at a /, so it never reached the _ trimming its comment names

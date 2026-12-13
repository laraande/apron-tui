# Nits: fix/handcheck-common-word

- 1 fixed [doc-comment-updated-behavior-change]: checkPublic's docstring and HANDCHECK.md didn't say the comment's check now also reads the text with rows joined
- 2 fixed [case-fix-newly-reaches-test]: no test skipped the placeholder after an escape or in an unescaped page, or found a name split next to it
- 3 fixed [placeholder-skipped-before-normalizing]: replacing HOST by a space before the row join glued the words around it into a name (`my HOST` then `box` read as mybox)
- 4 fixed [reflowed-paragraph-left-over-long]: the HANDCHECK.md paragraph was reflowed in part, leaving a short line in its middle
- 5 fixed [doc-names-wrong-keeper-of-data]: the deferred BACKLOG entry said the check for other hosts reads only URLs and email addresses; it reads IPv4 addresses too
- 6 fixed [test-literal-raw-invisible-char]: a test case held a raw U+200B instead of its escape

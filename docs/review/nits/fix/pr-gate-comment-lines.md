# Nits: fix/pr-gate-comment-lines

- 1 fixed [test-condition-cannot-fail]: the backquote and ${ cases of test_reads_quotes_and_groups_across_lines were refused without the fix, for other reasons
- 2 fixed [code-branch-no-test-fails-without]: the a[ frame and the ( inside $[...] could be removed with every test passing (a[ now tested; the ( clause, which changed no result, dropped)
- 3 fixed [doc-states-shell-reading-untested]: the docstring and a test called $[...] zsh's, where bash 3.2 reads it as arithmetic too
- 4 fixed [edited-docstring-left-unwrapped]: glued_hash's "Not read" line ran to 96 columns after a clause was cut
- 5 fixed [edited-docstring-left-unwrapped]: commands()' new carry paragraph ran to 96 columns

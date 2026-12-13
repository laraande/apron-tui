# Nits: fix/pr-gate-shlex-hash

- 1 fixed [exception-not-named-with-rule]: glued_hash's docstring leaves out the escaped blank and the ) of $(...) or x=(a)
- 2 fixed [doc-comment-updated-behavior-change]: glued_hash's docstring says "before" the comment's start where the code also raises at it
- 3 fixed [regression-test-comment-names-case]: the escaped-blank case sat under a comment about words that start with #
- 4 fixed [case-fix-newly-reaches-test]: no test for a comment with an open quote, or a carriage return before #
- 5 fixed [regression-test-comment-names-case]: two open-quote cases put the gh on the next line, where the gate refuses them anyway
- 6 fixed [doc-comment-updated-behavior-change]: commands()'s docstring claimed the whole-line check covers every misread
- 7 fixed [exception-not-named-with-rule]: glued_hash's not-read list left out the quotes inside "${...}"
- 8 fixed [python-top-level-blank-lines]: one blank line, not two, before the module-level def load
- 9 fixed [regression-test-comment-names-case]: four misread-quoting cases are refused as unparsed, not by the whole reading's gh, as the comment said
- 10 fixed [user-doc-keeps-claim-change]: the BACKLOG entry gave x=$((1 #2)) as a bash bypass; bash 3.2 runs nothing there
- 11 fixed [case-fix-newly-reaches-test]: no test of the two readings checking one gh in two directories
- 12 fixed [regression-test-comment-names-case]: the walk test's comment named only \#x, not the quoted "#1" case

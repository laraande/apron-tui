# Nits: fix/gates-glued-hash

- 1 fixed [fix-covers-some-sibling-forms]: pr-gate skipped an escaped `\)` before a glued `#`, push-gate's `clean()` didn't, and the commit message said both did
- 2 fixed [regression-test-comment-names-case]: the escaped-`\)` test case was refused because of the `x=(a)#b` after it, so the escape was never tested alone
- 3 fixed [case-fix-newly-reaches-test]: no test for `>(true)#b`, `$((1))#b`, or a glued word whose quote runs on to the next line
- 4 fixed [case-fix-newly-reaches-test]: the approve gate shares push-gate's `clean()` but had no glued-`#` test
- 5 fixed [error-names-one-cause-of-several]: push-gate's unparsed refusal said "may push or merge" for any git or gh command, behind a push-or-merge test that could no longer decide anything
- 6 fixed [regression-test-comment-names-case]: a pr-gate case whose quote closes on its line sat under the "runs on to the next line" comment
- 7 fixed [doc-comment-updated-behavior-change]: glued_hash's docstring still said "more words" after a lone quote or `$` began to count

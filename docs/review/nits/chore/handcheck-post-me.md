# Nits: chore/handcheck-post-me

- 1 fixed [list-names-rule-reads-complete]: the README's `me guest` row listed `with me`, `post me` and `by me` but not `mention me`
- 2 fixed [error-names-one-cause-of-several]: `post me` with no `me` line blamed a guest account, and three errors worded one missing `me email` differently
- 3 fixed [step-fails-after-side-effect]: a `me email` whose token couldn't be stored left its `me` actor registered and open
- 4 fixed [case-fix-newly-reaches-test]: no test of a failed token store, nor of `post me … mention me`
- 5 dropped [validate-accepts-redundant-form]: `room X by me with me` sends a needless join for the creator (aprond takes it; `by bob with bob` did the same before)
- 6 fixed [regression-test-comment-names-case]: the failed-store test's comment said the connection is closed, which the test doesn't check

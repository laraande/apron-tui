# Nits: fix/audit-cd-wrapper

- 1 fixed [exception-not-named-with-rule]: docs/CHAIN.md's audit paragraph didn't name the cd-under-a-wrapper exception
- 2 fixed [reason-given-group-items-fits]: the docstring called a cd under any followed construct a program, true only for the external wrappers
- 3 fixed [reason-given-group-items-fits]: the EXTERNAL_WRAPPERS comment called exec a program
- 4 fixed [case-fix-newly-reaches-test]: exec and xargs, in EXTERNAL_WRAPPERS, had no test case
- 5 fixed [test-comment-cites-removed-entry]: the new test's comment cited the BACKLOG entry its own commit removes
- 6 dropped [fix-covers-some-sibling-forms]: popd and pushd -n under an external wrapper still lose the cwd (a false flag, the safe direction)

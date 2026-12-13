# Nits: fix/handcheck-include-local

- 1 fixed [user-doc-keeps-claim-change]: "the scenarios folder" meant the scenario's own folder in HANDCHECK.md and the script.go comment
- 2 fixed [fix-covers-some-sibling-forms]: the scenario itself was still read with os.ReadFile, so a symlinked scenario led out
- 3 fixed [planned-mark-never-cleared]: HANDCHECK.md's status header didn't name the built include check
- 4 fixed [exception-not-named-with-rule]: a symlink inside the folder must be relative, unsaid in HANDCHECK.md and the README row
- 5 fixed [case-fix-newly-reaches-test]: no test that a relative symlink inside the folder still includes
- 6 dropped [case-fix-newly-reaches-test]: no test of a scenario named from outside the scenarios folder (the fallback root)
- 7 dropped [error-names-one-cause-of-several]: in the fallback, the include refusal still says "the scenarios folder"
- 8 dropped [regression-test-comment-names-case]: the scenario-symlink test builds only an absolute link, not a relative one climbing out

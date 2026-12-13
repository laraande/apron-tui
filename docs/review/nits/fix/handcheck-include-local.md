# Nits: fix/handcheck-include-local

- 1 fixed [user-doc-keeps-claim-change]: "the scenarios folder" meant the scenario's own folder in HANDCHECK.md and the script.go comment
- 2 fixed [fix-covers-some-sibling-forms]: the scenario itself was still read with os.ReadFile, so a symlinked scenario led out
- 3 fixed [planned-mark-never-cleared]: HANDCHECK.md's status header didn't name the built include check
- 4 fixed [exception-not-named-with-rule]: a symlink inside the folder must be relative, unsaid in HANDCHECK.md and the README row
- 5 fixed [case-fix-newly-reaches-test]: no test that a relative symlink inside the folder still includes
- 6 dropped [case-fix-newly-reaches-test]: no test of a scenario named from outside the scenarios folder (the fallback root)
- 7 dropped [error-names-one-cause-of-several]: in the fallback, the include refusal still says "the scenarios folder"
- 8 dropped [regression-test-comment-names-case]: the scenario-symlink test builds only an absolute link, not a relative one climbing out
- 9 fixed [fix-covers-some-sibling-forms]: the report read the scenario again with os.ReadFile, not the bytes read through the root
- 10 fixed [doc-generalizes-over-list-some]: "a parse error never quotes another file's contents" also covered includes inside the folder
- 11 fixed [exception-not-named-with-rule]: the README's include row didn't name the root of a scenario named from outside handcheck/
- 12 dropped [fallback-refuses-case-it-is-for]: with -client another checkout, a subfolder scenario named from this one falls back to its own folder
- 13 dropped [case-fix-newly-reaches-test]: no run-level test that a -pr run sets the scenarios root to the pull request's copy
- 14 fixed [case-fix-newly-reaches-test]: the include-escape cases ran only with the root on the scenario's own folder
- 15 fixed [doc-generalizes-over-list-some]: "a pull request's run drops symlinks" also covered a PR run with HC=, which reads this checkout's folder

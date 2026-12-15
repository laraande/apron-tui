# Nits: chore/slice-build-runner-stdout

- 1 dropped [cli-change-breaks-other-version]: approve.py's check and take don't accept the old workflow's --out, nor origin/main's the new take; the mismatch fails closed, and the PR says to pull the main checkout after the merge
- 2 fixed [exception-not-named-with-rule]: approve-gate.py's docstring and test named approve.py check but not take
- 3 fixed [agent-field-word-for-nothing]: a runner's `ignored` of "None" or "N/A" was reported as a request
- 4 fixed [ledger-row-marked-applied-in-part]: R162 marked applied with only the runners' part done
- 5 fixed [list-names-rule-reads-complete]: CHAIN.md's result fields and chain-retro's Outcome left out `ignored`
- 6 fixed [doc-generalizes-over-list-some]: CHAIN.md said any OUT line of the run's form leads to a reread; a mismatched relay without a header OUT line ran the preflight again
- 7 fixed [code-branch-no-test-fails-without]: the ignored words nothing and null had no test
- 8 dropped [fallback-refuses-case-it-is-for]: a resumed take is refused while different arguments are approved for another run; it fails closed and keeps that approval

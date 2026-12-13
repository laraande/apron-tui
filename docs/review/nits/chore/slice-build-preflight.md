# Nits: chore/slice-build-preflight

- 1 fixed [test-reads-doc-not-coupled]: test_check_brief.py and test_runlog.py read docs/CHAIN.md, which docs-coupled.txt didn't list
- 2 fixed [doc-generalizes-over-list-some]: "rex only when the run needs a hand check" while a brief's `hc` item on an unchanged scenario asks for it too
- 3 fixed [skill-template-hard-codes-one-case]: slice-brief's brief-change step named an amend its commands don't serve
- 4 fixed [list-names-rule-reads-complete]: CHAIN.md's list of the preflight's checks left out `gates.py --check-env`
- 5 fixed [error-names-one-cause-of-several]: gates.py's docstring named an unreadable brief as the only exit 2 of `--check-env`
- 6 dropped [ledger-row-marked-applied-in-part]: R102 asks for every runner, the PR covers the preflight, where the lost line was seen
- 7 dropped [results-merged-across-agent-reruns]: after a resume whose preflight relays whole, an earlier "preflight again" stays counted in runlog (display only) (re-check)

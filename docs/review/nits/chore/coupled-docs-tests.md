# Nits: chore/coupled-docs-tests

- 1 fixed [first-match-list-shadows-catch-all]: Markdown test data under docs/chain/ or docs/review/ matched the planning line before the `full` test-data line
- 2 fixed [doc-generalizes-over-list-some]: "each command once" while docs/PLAN.md's command and docs/health/*'s share the pages-index tests
- 3 fixed [user-doc-keeps-claim-change]: the BACKLOG docs-that-tests-read entry still said a docs-only PR runs archtest alone
- 4 fixed [user-doc-simpler-than-rule]: docs-coupled.txt's header read as if unlisted Markdown sends a PR to the full CI
- 5 fixed [test-loop-skips-length-check]: TestCoupledPatterns compared the parsed lines without checking their count
- 6 dropped [local-copy-remote-state-taken]: mark-ready reads the branch's list, CI the default branch's (alike after pr-ready's rebase)
- 7 dropped [check-accepts-keyword-typo]: TestCoupledCommands takes a typo such as `Full` as a command (the docs job then fails loudly)
- 8 dropped [reworded-sentence-left-ungrammatical]: docs-coupled.txt's header "whose Markdown is each unlisted" reads awkwardly (re-check)
- 9 dropped [list-names-rule-reads-complete]: the BACKLOG entry names test_check_validation.py for the M2.3d2 brief only, not for docs/PLAN.md (re-check)

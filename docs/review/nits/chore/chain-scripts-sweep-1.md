# Nits: chore/chain-scripts-sweep-1

- 1 fixed [list-names-rule-reads-complete]: the audit's git archive check flagged --remote, --exec and --output, and missed --add-file and --add-virtual-file, which put any file in the archive
- 2 fixed [rule-held-only-by-prompt]: the rule that an accepted limit is never fixed by prose was only in the fixer's prompt; the script took a reopened finding fixed as records, or a question without its test
- 3 fixed [prompt-permits-what-check-refuses]: the fixer's prompt let any finding with reopens be a question, while the script accepted only an id the re-check was given, and its stop blamed "a bug a fix added"
- 4 fixed [audit-check-misreads-shell-builtin]: the protocol link check resolved a relative ln source from the cwd, not from the link's directory as ln does
- 5 fixed [skill-template-hard-codes-one-case]: the validator quote error message always named v1, though the last passing validation may be v1b or a retry
- 6 fixed [setup-read-failure-misreported]: the cite check ignored its runner's exit code, so a failed git diff was reported as findings that cite no changed line
- 7 deferred [fallback-refuses-case-it-is-for]: a review without its head fails the cite check on one pre-existing finding in an unchanged file; kept strict (the user, 2026-12-12), noted in CHAIN.md
- 8 fixed [per-item-lookup-rereads-files]: locate() read every changed file again for each misplaced quote, with no cache
- 9 dropped [check-runs-before-parts-written]: the proposals ledger rows were still open at review time; pr-ready writes them once the PR has its number
- 10 fixed [audit-check-misreads-shell-builtin]: a one-operand ln of protocol/ with a relative source was resolved from the cwd's parent too, and refused
- 11 fixed [audit-check-misreads-shell-builtin]: tar -x without -C counted as a write to the cwd even with -O, which writes to stdout

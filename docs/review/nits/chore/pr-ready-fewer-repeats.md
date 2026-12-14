# Nits: chore/pr-ready-fewer-repeats

- 1 dropped [prompt-line-sent-agent-lacks-input]: the code review target names `main...HEAD`, which the skill's own read-in-place rules may resolve in the main checkout
- 2 fixed [prompt-line-sent-agent-lacks-input]: the code review agent kept only the shortstat, not HEAD, yet must report its own HEAD when it falls back
- 3 fixed [guide-restates-rule-claude-md]: the code review brief didn't say to wait for the skill's result or ask once for a missing line, as slice-build's does
- 4 fixed [doc-generalizes-over-list-some]: "repeats its checks but two" was wrong on the docs fast path, where step 2.1 runs no coverage
- 5 fixed [prompt-line-sent-agent-lacks-input]: the fallback review's "same criteria" named none
- 6 dropped [tracked-items-removed-without-revisit]: the BACKLOG entry was removed before its Done when (one PR through the changed steps) was shown; this PR's description shows it
- 7 fixed [check-repeats-same-input-per-reading]: step 4's agent reran conform and coverage when HEAD was the commit step 2.1 had checked
- 8 fixed [prompt-line-sent-agent-lacks-input]: step 4 skipped its agent when HEAD matched step 2.1's, but step 2.1's checks agent didn't return its HEAD
- 9 fixed [doc-generalizes-over-list-some]: "where step 2.1 runs neither" on the docs fast path, where `make conform` runs as a no-op
- 10 fixed [guide-restates-rule-claude-md]: a line still missing after the one ask had no rule, where slice-build's has one
- 11 fixed [guide-restates-rule-claude-md]: the claims list said it restates slice-build's `CLAIMS` but differs, and `CLAIMS` didn't name pr-ready

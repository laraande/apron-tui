# Nits: chore/slice-pr-number-claim

- 2 fixed [prompt-line-sent-agent-lacks-input]: the fixer of a missing plan item had no PR number
- 3 fixed [procedure-prose-gains-step-command]: the claim said "up to the brief's" while its push sends the whole branch
- 4 fixed [user-doc-simpler-than-rule]: CHAIN.md didn't say a gates rerun needs `pr` too
- 5 fixed [user-doc-keeps-claim-change]: the loop diagram had no claim step, and publish no `gh pr edit`
- 6 dropped [test-two-copies-stay-alike]: no test pins approve.py and the workflow writing an integer argument alike
- 7 fixed [skill-template-hard-codes-one-case]: the claim step's `gh pr create` for a branch whose mockup is already a draft PR
- 8 dropped [run-argument-unchecked-against-remote]: nothing checks that `pr` is the branch's own draft PR

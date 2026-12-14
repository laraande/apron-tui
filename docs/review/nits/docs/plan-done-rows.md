# Nits: docs/plan-done-rows

- 1 dropped [record-date-later-than-its-commit]: the merge dates of #225 to #293 read 2026-12-13 and 14, UTC; #225 merged 2026-12-12 local time
- 2 fixed [proposal-names-one-caller-of-shared-step]: the PR-number chore named pr-ready and slice-brief only, not validator.md, CHAIN.md and the check_brief fixture that say the same
- 3 fixed [proposal-names-one-caller-of-shared-step]: the done-row chore quoted slice-brief only, not validator.md's `plan` evidence
- 4 fixed [bug-write-up-names-cause]: the done-row chore said the Design coverage lines go stale after the merge; the slice PRs skipped the existing rule to update them
- 5 fixed [proposal-conflicts-unnamed-rule]: the done-row chore's step puts other slices' rows in a slice's PR, which CLAUDE.md doesn't allow, unnamed
- 6 fixed [record-calls-commit-a-pr]: "the last such PR was `f9be1a24`", a commit merged through #209
- 7 fixed [fallback-refuses-case-it-is-for]: "at the latest when the row is set to `in review`" had no owner: the builder sets it and the validator refuses the number
- 8 fixed [reworded-sentence-left-ungrammatical]: item 29's rewrap fused "for a day" with "swipe and tap", which lost its own status

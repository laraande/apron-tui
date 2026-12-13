# Nits: chore/backlog-merge-driver

- 1 fixed [list-names-rule-reads-complete]: docs/CHAIN.md and the docstring listed some of the cases that fall back to git's merge, and said they all stop with markers
- 2 fixed [help-line-splits-command-options]: `make help` put `DIR=<dir>` under `make merge-drivers`
- 3 fixed [user-doc-keeps-claim-change]: tools-session, docs/CHAIN.md and rebase.py's refusal said to merge main in without the `check` after it
- 4 fixed [side-effect-before-arguments-checked]: `make worktree` with no BRANCH set up the driver before its usage error
- 5 fixed [fallback-labels-own-view]: the fallback's conflict markers said "ours" and "theirs" instead of git's labels
- 6 dropped [error-names-one-cause-of-several]: `check`'s "both changed it; read the merged entry" line also covers one side removing an entry the other changed, where "holds both changes" doesn't fit
- 7 dropped [fix-covers-some-sibling-forms]: `replaying()` reads the sequencer of a range revert as a replay, so a range revert orders new entries the other way
- 8 dropped [user-doc-simpler-than-rule]: docs/CHAIN.md says a merge in the main checkout runs its own copy; a rebase there does too

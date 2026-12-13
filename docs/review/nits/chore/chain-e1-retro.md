# Nits: chore/chain-e1-retro

- 1 fixed [refusal-path-untested]: no test reached gates.py --on-base's new error path (no local copy, the URL failing: exit 2, scratch worktree removed)
- 2 fixed [doc-generalizes-over-list-some]: the head-first stop named a gates-<check>.log for every failed check, though unchanged and a check that ran no command write none
- 3 fixed [guide-restates-rule-claude-md]: docs/CHAIN.md's fixer row said it fixes what lint finds, the prompt only what its fixups broke
- 4 fixed [guide-restates-rule-claude-md]: chain-retro counted its size figure another way than the builder's count, and didn't say a run started from the gates has no size
- 5 fixed [doc-generalizes-over-list-some]: slice-brief's checklist intro named decisions only, though the new server item checks by-hand items
- 6 fixed [doc-generalizes-over-list-some]: gates.py's docstring said no network unless the copy lacks the commit, leaving out the case of no copy at all
- 7 fixed [case-fix-newly-reaches-test]: no test had a stale local copy listed first, so the pick of the copy that holds the commit went unchecked
- 8 fixed [message-states-wrong-measure]: the deadline BACKLOG entry said a later run fails on the left-over scratch path, though each run gets a new out directory

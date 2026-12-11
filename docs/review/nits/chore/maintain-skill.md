# Nits: chore/maintain-skill

- 1 fixed [result-limit-cuts-silently]: lists 1, 2 and 5 said nothing when `gh pr list` reached its limit
- 2 dropped [two-parts-compute-same-path]: the docs-only tag reads gh's file list, which drops a rename's old path, unlike docs-only.sh
- 3 dropped [error-blames-input-limit-tool]: a --rev without one of the snapshot paths says "run git fetch" and reports nothing
- 4 dropped [script-entry-point-untested]: main() and snapshot() have no test (and `filter="data"` needs Python 3.12)
- 5 fixed [lookup-misses-place-doc-allows]: a deferred item's entry in an open backlog PR showed as "no entry found"
- 6 fixed [local-copy-remote-state-taken]: a fork PR's branch name read this repo's branch of the same name
- 7 dropped [entry-built-over-pushed-commits]: the worktree-script entry spans four pushed docs(backlog) commits
- 8 dropped [case-fix-newly-reaches-test]: a Deferred intro line ("These stay open:") now prints as an item with no entry
- 9 fixed [local-copy-remote-state-taken]: list 5 let a fork's open PR with our branch's name hide that branch's closed PR
- 10 fixed [retry-loop-over-external-command]: list 5 kept asking the activity for every old branch after the first call failed

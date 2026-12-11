# Nits: chore/maintain-skill

- 1 fixed [result-limit-cuts-silently]: lists 1, 2 and 5 said nothing when `gh pr list` reached its limit
- 2 dropped [two-parts-compute-same-path]: the docs-only tag reads gh's file list, which drops a rename's old path, unlike docs-only.sh
- 3 dropped [error-blames-input-limit-tool]: a --rev without one of the snapshot paths says "run git fetch" and reports nothing
- 4 dropped [script-entry-point-untested]: main() and snapshot() have no test (and `filter="data"` needs Python 3.12)
- 5 fixed [lookup-misses-place-doc-allows]: a deferred item's entry in an open backlog PR showed as "no entry found"
- 6 fixed [local-copy-remote-state-taken]: a fork PR's branch name read this repo's branch of the same name
- 7 dropped [entry-built-over-pushed-commits]: the worktree-script entry spans four pushed docs(backlog) commits

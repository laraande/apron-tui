#!/bin/sh
# Records that this worktree's HEAD passed `make check` with a clean tree,
# so the pr-gate hook lets `gh pr create` and `gh pr ready` through.
# Run by the pr-ready skill after the reviews' fixes are folded in.
set -eu
cd "$(git rev-parse --show-toplevel)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	echo "mark-ready: the tree has uncommitted changes; commit them first" >&2
	exit 1
fi
head=$(git rev-parse HEAD)
make check
if [ "$(uname -s)" = Darwin ]; then
	GOOS=linux go vet ./...
fi
if [ "$(git rev-parse HEAD)" != "$head" ] || [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	echo "mark-ready: the tree changed while make check ran; run it again" >&2
	exit 1
fi
echo "$head" > "$(git rev-parse --git-path claude-pr-ready)"
echo "mark-ready: $head passed make check"

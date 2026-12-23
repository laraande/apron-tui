#!/bin/sh
# Records that this worktree's HEAD passed `make check` (on a docs-only
# branch, go test -count=1 ./internal/archtest and the commands docs-coupled.txt
# gives the planning files it changes) and the line-length check of
# added .md lines (md_line_length.py, on both paths) and the check that
# no commit message carries a session link or a Claude co-author line
# (commit_trailers.py, both paths) and the check that no NOTES.md number
# the branch adds is taken on main or in a ready pull request, or
# stands on two entries (notes_numbers.py, both paths; it asks origin and gh only when the
# branch adds one) and the check that a changed HISTORY.md has each
# entry in the week its change landed (history_weeks.py, both paths)
# with a clean tree,
# so the pr-gate hook lets `gh pr create` and `gh pr ready` through.
# make check's output (its stderr merged into stdout) is kept in
# claude-mark-ready.log in the git dir (`git rev-parse --git-path`),
# its first line naming the commit; a red make check ends with the
# log's path, then the failed tests' lines or a line saying none was
# named. The other checks keep no log. Run by the pr-ready skill after
# the reviews' fixes are folded in.
set -eu
cd "$(git rev-parse --show-toplevel)"
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	echo "mark-ready: the tree has uncommitted changes; commit them first" >&2
	exit 1
fi
head=$(git rev-parse HEAD)
# Here for both paths, as the docs path skips make check (which runs it
# too); no CI step runs it.
echo "mark-ready: added .md lines within 80 columns"
python3 -I -B .claude/hooks/md_line_length.py origin/main
# The user's instructions forbid a session link or a Claude co-author
# line in a commit, which an agent's attribution note may add
# (docs/PROCESS.md, "The builder agent and its limits").
echo "mark-ready: no session link or Claude co-author line in the branch's commit messages"
python3 -I -B .claude/hooks/commit_trailers.py origin/main
# Two branches each take the next free number of their own NOTES.md.
echo "mark-ready: no NOTES.md number of the branch is taken elsewhere or used twice"
python3 -I -B .claude/scripts/notes_numbers.py check
# The nightly job put four entries a week too low, and nothing said so (#593).
echo "mark-ready: a changed HISTORY.md has each entry in the week it landed"
python3 -I -B .claude/hooks/history_weeks.py origin/main
# A docs-only branch (.github/scripts/docs-only.sh against origin/main:
# `true`, then the test commands of the planning files it changes) runs
# what CI's docs job runs; anything else, or a classifier error, runs
# make check.
out=$(.github/scripts/docs-only.sh origin/main HEAD 2>/dev/null || true)
if [ "$(printf '%s\n' "$out" | sed -n 1p)" = true ]; then
	echo "mark-ready: docs-only branch: go test -count=1 ./internal/archtest (CI's docs job leaves out -count=1: its cache starts empty)"
	# Uncached: archtest lists its files with git ls-files, which the test
	# cache does not track, and this branch changes only non-Go files.
	go test -count=1 ./internal/archtest
	# Each command without stdin, so none reads the list's lines.
	while IFS= read -r cmd; do
		if [ -n "$cmd" ]; then
			echo "mark-ready: $cmd"
			sh -c "$cmd" </dev/null
		fi
	done <<EOF
$(printf '%s\n' "$out" | sed 1d)
EOF
	what="go test -count=1 ./internal/archtest and the tests of the changed docs (docs-only)"
else
	# The output is long, and a reader that keeps only its tail lost the
	# name of a hook test that failed once (docs/TOOLING.md had it as an
	# entry): it is kept in a log, and on a red run the failed tests'
	# lines come last: unittest's FAIL: and ERROR: (on stderr, hence
	# 2>&1), go test's --- FAIL: (indented for a subtest), a package's
	# FAIL<tab> line (a build failure) and panic: (a timeout).
	log=$(git rev-parse --path-format=absolute --git-path claude-mark-ready.log)
	# The exit status crosses the pipe in a file of this run's own.
	rcf=$(mktemp "$log.rc.XXXXXX")
	trap 'rm -f "$rcf"' EXIT
	echo "mark-ready: make check on $head" >"$log"
	{ if make check 2>&1; then rc=0; else rc=$?; fi; echo "$rc" >"$rcf"; } | tee -a "$log"
	rc=$(cat "$rcf")
	if [ "$rc" != 0 ]; then
		echo "mark-ready: make check failed (exit $rc); its output is in $log" >&2
		tab=$(printf '\t')
		# -a: a NUL byte in a test's output must not turn the log binary.
		grep -a -E "^(FAIL: |ERROR: | *--- FAIL: |FAIL$tab|panic: )" "$log" >&2 ||
			echo "mark-ready: no failed test named in it; read the log" >&2
		exit 1
	fi
	if [ "$(uname -s)" = Darwin ]; then
		GOOS=linux go vet ./...
	fi
	what="make check"
fi
if [ "$(git rev-parse HEAD)" != "$head" ] || [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	echo "mark-ready: the tree changed while the checks ran; run it again" >&2
	exit 1
fi
echo "$head" > "$(git rev-parse --git-path claude-pr-ready)"
echo "mark-ready: $head passed $what"

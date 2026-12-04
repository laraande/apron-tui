#!/usr/bin/env bash
# Measures the repository's health the way docs/health/README.md says, and
# writes one day's numbers as JSON.
#
#   health-measure.sh <out.json> [<commit>]
#
# Run from a checkout of the repository. It measures <commit> (default
# HEAD) from an export of it (git archive, so the spec submodule and
# untracked files are left out), with the pinned dupl, gocyclo and
# gocognit, built into a temporary directory. The day is today in
# PAGES_ZONE (default UTC): the same day the journal uses.
set -euo pipefail

[ $# -ge 1 ] && [ $# -le 2 ] || { echo "usage: $0 <out.json> [<commit>]" >&2; exit 2; }
out=$1
commit=$(git rev-parse --verify "${2:-HEAD}^{commit}")
day=$(TZ=${PAGES_ZONE:-UTC} date +%F)

# The versions docs/health/README.md names.
dupl=github.com/mibk/dupl@v1.0.0
gocyclo=github.com/fzipp/gocyclo/cmd/gocyclo@v0.6.0
gocognit=github.com/uudashr/gocognit/cmd/gocognit@v1.2.0

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/src" "$work/bin"
git archive "$commit" | tar -x -C "$work/src"
for t in "$dupl" "$gocyclo" "$gocognit"; do
	GOBIN="$work/bin" go install "$t"
done
# The tool of the commit measured: its rules are that commit's README's.
(cd "$work/src" && go build -o "$work/bin/repo-health" ./tools/repo-health)

"$work/bin/repo-health" -root "$work/src" -list > "$work/prod.txt"
prod=()
while IFS= read -r f; do prod+=("$f"); done < "$work/prod.txt" # bash 3.2: no mapfile
(
	cd "$work/src"
	"$work/bin/dupl" -files -t 60 < "$work/prod.txt" > "$work/dupl.txt"
	"$work/bin/gocyclo" -avg ${prod[@]+"${prod[@]}"} > "$work/cyclo.txt" # bash 3.2: an empty array is unset
	# gocognit exits 1 when it lists a function over 40: that is the answer.
	# It also exits 1 on an error, with nothing listed: that is a failure,
	# not a day without hot functions.
	"$work/bin/gocognit" -over 40 ${prod[@]+"${prod[@]}"} > "$work/cognit.txt" ||
		{ [ $? -eq 1 ] && [ -s "$work/cognit.txt" ]; }
)
"$work/bin/repo-health" -root "$work/src" -date "$day" -commit "$commit" \
	-dupl "$work/dupl.txt" -cyclo "$work/cyclo.txt" -cognit "$work/cognit.txt" > "$out"
echo "health: $day ${commit:0:7} -> $out"

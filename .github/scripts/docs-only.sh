#!/bin/sh
# docs-only.sh BASE HEAD: prints `true` when the change from the merge
# base of BASE and HEAD to HEAD is docs-only, `false` otherwise, and
# exits 0; on a usage or git error it exits 2.
#
# Docs-only: at least one file changed, and every changed path (both
# sides of a rename) ends in .md and matches no pattern of
# docs-coupled.txt (next to this script). Such a pull request runs only
# internal/archtest: ci.yml's docs job, CodeQL skipped, and
# .claude/hooks/mark-ready.sh locally.
set -eu
if [ $# -ne 2 ]; then
	echo "usage: docs-only.sh BASE HEAD" >&2
	exit 2
fi
patterns="$(dirname "$0")/docs-coupled.txt"
if [ ! -r "$patterns" ]; then
	echo "docs-only.sh: cannot read $patterns" >&2
	exit 2
fi
# core.quotePath: a name with a control character comes out quoted
# ("a\nb.md"), so it ends in `"`, never `.md`, and counts as not docs.
if ! files=$(git -c core.quotePath=true diff --no-renames --name-only "$1...$2" --); then
	echo "docs-only.sh: git diff $1...$2 failed" >&2
	exit 2
fi
if [ -z "$files" ]; then
	echo false
	exit 0
fi
# Read the patterns once; set -f keeps the unquoted $pat below a case
# pattern and stops the loops from globbing.
set -f
pats=$(sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' -e '/^#/d' -e '/^$/d' "$patterns")
nl='
'
IFS=$nl
for f in $files; do
	case "$f" in
	*.md) ;;
	*)
		echo false
		exit 0
		;;
	esac
	for pat in $pats; do
		# shellcheck disable=SC2254 # $pat is a pattern on purpose
		case "$f" in
		$pat)
			echo false
			exit 0
			;;
		esac
	done
done
echo true

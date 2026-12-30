#!/bin/sh
# docs-only.sh BASE HEAD: prints `true` when the change from the merge
# base of BASE and HEAD to HEAD is docs-only, then the test commands it
# needs, one a line; otherwise `false`. It exits 0; on a usage or git
# error it exits 2.
#
# Docs-only: at least one file changed, and every changed path (both
# sides of a rename) ends in .md and is either on no line of
# docs-coupled.txt (next to this script) or on one whose command is not
# `full` (the first line that matches it counts; a line with no command
# is `full`). Such a pull request runs internal/archtest and those
# distinct commands, each once, in the order of the files: ci.yml's docs job,
# CodeQL skipped, and .claude/hooks/mark-ready.sh locally.
# .claude/scripts/rebase.py asks it about one commit at a time (BASE its
# parent) and runs the same tests on it.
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
# Read the list once; set -f keeps the unquoted $pat below a case
# pattern and stops the loops from globbing.
set -f
lines=$(sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' -e '/^#/d' -e '/^$/d' "$patterns")
nl='
'
tab=$(printf '\t')
IFS=$nl
cmds=
for f in $files; do
	case "$f" in
	*.md) ;;
	*)
		echo false
		exit 0
		;;
	esac
	for line in $lines; do
		# The pattern ends at the first space or tab; the command is
		# the rest, trimmed.
		pat=${line%%[ "$tab"]*}
		cmd=${line#"$pat"}
		cmd=${cmd#"${cmd%%[! "$tab"]*}"}
		# shellcheck disable=SC2254 # $pat is a pattern on purpose
		case "$f" in
		$pat)
			if [ -z "$cmd" ] || [ "$cmd" = full ]; then
				echo false
				exit 0
			fi
			case "$nl$cmds$nl" in
			*"$nl$cmd$nl"*) ;;
			*) cmds=$cmds$nl$cmd ;;
			esac
			break
			;;
		esac
	done
done
echo true
if [ -n "$cmds" ]; then
	printf '%s\n' "${cmds#"$nl"}"
fi

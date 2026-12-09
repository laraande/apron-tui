#!/bin/sh
# PreToolUse hook (every tool): runs push-gate.py, isolated (-I) so nothing
# in the working directory can shadow Python's standard library. Without
# python3, or when push-gate.py fails (any exit but 0 or 2, which Claude
# Code would take as "allow"), a call that may push or merge is refused
# rather than let through (shell built-ins only, so a bare PATH cannot turn
# the gate off).
case $0 in */*) here=${0%/*} ;; *) here=. ;; esac
# cat when there is one: dash's read takes a byte at a time, slow on a
# large Write. The read loop is the built-in fallback.
if command -v cat >/dev/null 2>&1; then
	input=$(cat)
else
	input=
	while IFS= read -r line || [ -n "$line" ]; do input="$input$line
"; done
fi
why="python3 not found"
if command -v python3 >/dev/null 2>&1; then
	printf '%s' "$input" | python3 -I -B "$here/push-gate.py"
	status=$?
	case $status in 0 | 2) exit $status ;; esac
	why="push-gate.py failed (exit $status)"
fi
# The tool's name, from "tool_name":"X" (spaces around the colon allowed).
name=${input#*\"tool_name\"}
name=${name#*:}
name=${name#"${name%%[! ]*}"}
name=${name#\"}
name=${name%%\"*}
refuse() {
	echo "push-gate: $why; refusing a call that may push or merge." >&2
	exit 2
}
case $name in
mcp__*[Mm]erge* | mcp__*push* | mcp__*delete_branch* | mcp__*_ref*) refuse ;;
Bash)
	# The command alone: from "command" to the next key in tool_input
	# (description). A JSON string can't hold "," or ", " (its quotes are
	# \"), so the cut can't fall inside the command.
	cmd=${input#*\"command\"}
	cmd=${cmd%%'","'*}
	cmd=${cmd%%'", "'*}
	# push or merge as a word (not inside a path such as apron-tui-push-gate);
	# \n or \t in the JSON ends a word too
	case "$cmd" in
	*[\ \"\;\'/\(]push[\ \"\;\'\)\\]* | *[\ \"\;\'/\(]push | *[\ \"\;\'/\(]merge[\ \"\;\'\)\\]* | *[\ \"\;\'/\(]merge | *\\[nt]push* | *\\[nt]merge* | *PullRequest* | *[Aa]uto[Mm]erge*) refuse ;;
	esac ;;
esac
exit 0

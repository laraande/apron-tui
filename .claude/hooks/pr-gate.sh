#!/bin/sh
# PreToolUse hook (Bash): runs pr-gate.py, isolated (-I) so nothing in the
# working directory can shadow Python's standard library. Without python3,
# a command that may open or ready a PR is refused rather than let through
# (shell built-ins only, so a bare PATH cannot turn the gate off).
case $0 in */*) here=${0%/*} ;; *) here=. ;; esac
if command -v python3 >/dev/null 2>&1; then
	exec python3 -I -B "$here/pr-gate.py"
fi
input=
while IFS= read -r line || [ -n "$line" ]; do input="$input$line "; done
case "$input" in
*"pr create"* | *"pr new"* | *"pr ready"* | *ready_for_review* | *[Mm]ark[Pp]ull[Rr]equest[Rr]eady*)
	echo "pr-gate: python3 not found; refusing a command that may open or ready a PR." >&2
	exit 2 ;;
esac
exit 0

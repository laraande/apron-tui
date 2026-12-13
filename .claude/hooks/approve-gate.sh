#!/bin/sh
# PreToolUse hook (every tool): runs approve-gate.py, isolated (-I) so
# nothing in the working directory can shadow Python's standard library.
# Without python3 or approve-gate.py, or when approve-gate.py fails (any exit but 0 or 2,
# which Claude Code would take as "allow"), a call that mentions approve
# beside make or approve.py, or names the approved file, is refused rather
# than let through (shell built-ins only, so a bare PATH cannot turn the
# gate off).
case $0 in */*) here=${0%/*} ;; *) here=. ;; esac
# cat when there is one: dash's read takes a byte at a time, slow on a
# large Write (push-gate.sh). The read loop is the built-in fallback.
if command -v cat >/dev/null 2>&1; then
	input=$(cat)
else
	input=
	while IFS= read -r line || [ -n "$line" ]; do input="$input$line
"; done
fi
why="python3 not found"
if [ ! -f "$here/approve-gate.py" ]; then
	# python3 exits 2 on a missing script, which would refuse every call
	why="approve-gate.py not found"
elif command -v python3 >/dev/null 2>&1; then
	printf '%s' "$input" | python3 -I -B "$here/approve-gate.py"
	status=$?
	case $status in 0 | 2) exit $status ;; esac
	why="approve-gate.py failed (exit $status)"
fi
case "$input" in
*chain-args-approved* | *make*approve* | *approve.py*approve*)
	echo "approve-gate: $why; refusing a call that may approve slice-build's arguments: only the user does, by typing ! make approve" >&2
	exit 2 ;;
esac
exit 0

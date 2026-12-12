# Git output parsed as text handles plain paths and text hunks only (a path with a space, a binary or mode-only change)

- T-number: T27
- Prevented by: a script rule: take paths from git's `-z` output, and test each parser with a space, a binary and a mode change
- Status: open
- Seen before the move: #175, #180

# A hook's text match misses a form sh rewrites before it runs (a name split by a backslash-newline)

- T-number: T17
- Prevented by: a line in the hooks' docstrings: match against the text after sh's own rewrites (line continuations joined with nothing between), with a test per form
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #171

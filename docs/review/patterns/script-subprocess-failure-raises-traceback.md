# A script's subprocess failure raises a traceback where its sibling calls return a problem line (`git diff --cached` with `check=True` beside a checked `rev-parse`)

- T-number: T61
- Prevented by: a script rule: every subprocess call in a checker reports a failure the same way, as a problem line
- Status: open
- Seen before the move: #186

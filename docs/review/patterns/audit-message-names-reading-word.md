# An audit message names one reading of a word that has two (an unread env name that may be a command: `env "$GIT" push`)

- T-number: T57
- Prevented by: a line in `.claude/chain/audit_run.py`'s docstring: a warn for an ambiguous word names each reading
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #183

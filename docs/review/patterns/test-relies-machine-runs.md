# A test relies on the machine it runs on (no repository above the temp folder, a git new enough for a flag)

- T-number: T32
- Prevented by: a test rule: a test builds or names what it needs (a path that doesn't exist, its own repository) and skips with the reason when the tool can't
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #176

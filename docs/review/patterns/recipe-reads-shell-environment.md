# A Makefile recipe reads its parameter from the shell environment, so an unrelated export changes it (DIR in make worktree)

- Prevented by: a Makefile rule: a recipe takes a parameter only when $(origin) is "command line", and passes it through a target-specific export
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

# A command makes a side effect before it checks its arguments (make worktree wrote git config, then stopped on a missing BRANCH)

- Prevented by: a script and Makefile rule: check the arguments first, then write anything
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

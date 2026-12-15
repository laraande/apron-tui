# A guard is released before the check that decides whether it may go (a worktree unlocked before the command that checks it can be removed)

- Prevented by: the checking command releases the guard itself, only once its checks pass
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

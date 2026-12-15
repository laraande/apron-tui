# A step that creates a branch checks only the local name, so one of the same name on origin is shadowed (worktree.py add over a claimed fix/foo)

- Prevented by: a script rule: a step that makes a branch refuses a name that exists under refs/remotes/origin too
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

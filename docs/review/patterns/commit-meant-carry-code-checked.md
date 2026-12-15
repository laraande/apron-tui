# A commit meant to carry no code (an `amend!` reword) is not checked to carry none

- T-number: T19
- Prevented by: a fold check that an `amend!` commit changes no file (now in slice-build)
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #173

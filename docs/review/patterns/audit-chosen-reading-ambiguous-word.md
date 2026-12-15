# The audit's chosen reading of an ambiguous word can give a false flag (`env "$RUNNER" git push` checked as git push, though only RUNNER ran)

- T-number: T58
- Prevented by: audit both readings and report a flag found only in the second as a warn
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #183

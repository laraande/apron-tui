# The audit's chosen reading of an ambiguous word can give a false flag (`env "$RUNNER" git push` checked as git push, though only RUNNER ran)

- T-number: T58
- Prevented by: audit both readings and report a flag found only in the second as a warn
- Status: open
- Seen before the move: #183

# A retry loop over an external command has no progress check (rebase --continue refused the same way each round)

- T-number: T25
- Prevented by: a script rule: a loop over an external command stops when a round changes nothing
- Status: open
- Seen before the move: #175

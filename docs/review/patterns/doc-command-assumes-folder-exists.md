# A doc's command assumes a folder exists (mktemp in a folder not made yet)

- T-number: T28
- Prevented by: a docs rule: a command that writes under a folder makes it first (`mkdir -p`)
- Status: open
- Seen before the move: #175

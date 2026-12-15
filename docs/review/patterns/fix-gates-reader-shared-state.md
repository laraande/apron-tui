# A fix gates one reader of shared state, not its sibling (the row's page, but not `loadStamp`)

- T-number: T16
- Prevented by: a fixer-prompt line: when gating a field, grep each of its readers
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #172

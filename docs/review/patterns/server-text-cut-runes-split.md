# Server text cut by runes, which can split a grapheme cluster

- T-number: T15
- Prevented by: an archtest: no `[]rune(` cut of text in `internal/ui`; cut with sanitize's cluster-aware helpers
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #172

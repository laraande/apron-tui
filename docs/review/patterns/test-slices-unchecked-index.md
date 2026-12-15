# A test slices a string at an index it never checked (strings.Index's -1 panics instead of failing)

- Prevented by: use strings.Cut in tests, or check the index first
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

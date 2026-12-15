# A test loosened for a new case stops guarding what it used to (at most one increment with slices, so no check left that a table isn't under both Now and Done)

- Prevented by: a review line: when a test's check is loosened, name the invariant it guarded and keep a check for it, in the test or the parser
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

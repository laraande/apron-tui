# A test leaves state in a fixture its class shares (a branch it made, in the repository every test reads)

- Prevented by: a test rule: what a test adds to a shared fixture is removed with addCleanup
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

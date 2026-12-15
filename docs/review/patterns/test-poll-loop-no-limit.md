# A test's polling loop has no time limit, so a setup failure hangs the suite instead of failing it

- Prevented by: a test rule: every wait loop in a test has a deadline and fails with what it waited for
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

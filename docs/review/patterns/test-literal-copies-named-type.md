# A test spells out a struct literal's type where the code has a named type for it (an anonymous struct matching `File`, field for field)

- Prevented by: a code-review line: when a change names a type that was anonymous, grep the tests for the old literal
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

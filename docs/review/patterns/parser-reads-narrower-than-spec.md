# A parser reads a server field narrower than the spec allows, so valid values fall to its default (`retry_after` read as whole seconds only)

- Prevented by: a test line in STANDARDS.md: a parser of a spec field is tested with each form the spec allows (fractions, huge values, missing)
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

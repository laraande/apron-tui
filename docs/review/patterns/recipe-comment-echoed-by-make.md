# A comment inside a make recipe is echoed as a command (a tab-indented `#` line in `check`)

- Prevented by: a hooktest that refuses tab-indented `#` lines without `@` in the Makefile's recipes
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

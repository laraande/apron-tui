# A fixed result limit cuts a list without saying so (`gh pr list --limit 100` read as every open PR)

- Prevented by: a code-review line: each `--limit` or page size is checked for being reached, and the output says when it is
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

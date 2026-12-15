# A type and a method share one name (`statusLeft` the struct and `(*Shell).statusLeft`), so a search or a read mixes them

- Prevented by: a Go line in STANDARDS.md: a type is named for what it holds, its maker for what it does
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

# The hook tests slow every `make check`

`make hooktest` runs its 927 tests one after another, uncached: 4 minutes of
each `make check`, also when a PR changes no tooling. Hits: 2 (#754, a slice:
about 16 of its 130 minutes, over four runs; #755). Fix sketch: run the test
files side by side (six at a time took 87 s, all passing); and let a local
`make check` skip them when every changed file is in `cmd/`, in `internal/`
but not `internal/archtest` or a `CLAUDE.md`, a `handcheck/*.hc`, or a doc
that `docs-only.sh` calls docs-only; in doubt, run them. CI keeps running them
on every PR that is not docs-only. Size: S.

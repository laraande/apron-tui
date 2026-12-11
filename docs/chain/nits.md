# Nit patterns: moved

The nit patterns moved to `docs/review/patterns/` on 2026-12-11, one
file per pattern, with their sightings; each PR now writes its nits to
`docs/review/nits/<branch>.md` (CONTRIBUTING.md, "Review standards and
nits"). Each pattern keeps its old number as its T-number field, so the
numbers merged PRs cite still lead somewhere:

```sh
python3 -I -B .claude/chain/nits.py find T12   # prints the pattern's file
make nits                                      # every pattern's sightings
```

Nothing writes here any more.

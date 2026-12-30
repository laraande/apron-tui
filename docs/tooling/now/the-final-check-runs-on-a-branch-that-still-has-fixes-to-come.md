# The final check runs on a branch that still has fixes to come

After its review fixes, `brief-to-pr` runs `make check` and `go test` on each
commit, also when its last reviews left findings. `pr-ready` then fixes some
and runs both again, so the first result counts for nothing. Hits: 1 (#754: 16
minutes, then two more fix rounds). Fix sketch: skip it when `left` is not
empty, and say so in `not_run`, which `pr-ready` already covers. The price: a
fold that fails shows up only in `pr-ready`. Size: S.

# A make target runs a step an earlier step of it already ran (archtest in `go test -race ./...` and again uncached)

- Prevented by: a comment that says the repeat is on purpose, or a package list that leaves the repeated one out
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

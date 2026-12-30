# A rebase runs every test on commits that change only docs

`rebase.py` runs `go test ./...` on every commit, docs-only ones too. Hits: 1
(#754: 4 minutes for five commits, three of them docs-only, and as long in the
rehearsal before it). Such a commit does fail at times, on a doc that names a
file or section not there yet, so it still needs the doc tests. Fix sketch: for
a commit `docs-only.sh` calls docs-only, the tests that CI's docs job runs;
all tests on the others and always on the last. Measure first: Go's test cache
may save most of it already. Size: S.

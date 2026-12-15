# A write-up cites a line, a range or a count that doesn't match the code (a range that runs into the next function, a closure count)

- T-number: T52
- Prevented by: a repo-health agent line: take each function's start and end lines from a tool's output (`gocognit`/`go/ast`), never by reading, and re-count each count before the commit
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #182, #185

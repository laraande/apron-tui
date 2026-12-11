# A CI proposal adds an event without saying how the workflow's matrix and concurrency group treat it (macOS skipped, a per-ref group that never cancels a queue run)

- T-number: T70
- Prevented by: a review line: a new workflow trigger names the matrix and concurrency outcome for that event, read from the workflow
- Status: open
- Seen before the move: #189

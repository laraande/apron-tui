# Nits: m2/read-gaps

- 1 fixed [wrap-edge-case-overflows]: the held hint's short form picked by a fixed 60-column cut, not the room left beside the badge and counts (slice-build run 2, C6)
- 2 fixed [hold-check-compares-item-not-bound]: the older row compares R with the oldest message item, recorded as N123 with its test (slice-build run 2, C3)
- 3 fixed [hold-check-compares-item-not-bound]: the same, from the spec review (slice-build run 2, P3)
- 4 fixed [count-taken-from-session-not-screen]: `/read all`'s count included rooms the UI doesn't list (slice-build run 2, P4)
- 5 dropped [command-clears-draft-before-noop]: `/read` on a server with no session cleared the draft and said nothing; later fixed as brief B12 (slice-build run 2, C4)
- 6 fixed [costly-check-before-cheap-guard]: heldInView scanned every item before checking the newest message is drawn (slice-build run 3, C2)
- 7 fixed [comment-cites-wrong-spec-rule]: three DESIGN references to its own §4.5 written as a bare §, which means the spec's (K3)
- 8 fixed [code-implementing-notes-interim-answer]: heldBack's failure-row check didn't cite N122 (spec nit)
- 9 fixed [notes-applies-spec-term-loosely]: N116 said `/read` will "match a request", though `activity` is a notification (spec nit)
- 10 fixed [plan-row-scope-status-left]: PLAN row b had no PR number (spec nit; added once the PR exists)
- 11 deferred [command-split-joins-lines]: a two-line draft `/read` + `all` runs as `/read all`, as `/set` does already; BACKLOG bug entry (K4)
- 12 fixed [mark-count-includes-unmarked]: `/read all` counted rooms whose R moved though they showed no mark; the user chose to count only rooms that showed one (K2)

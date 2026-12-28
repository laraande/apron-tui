# Hold back what a rate limit covers

- **Kind:** enhancement
- **What:** `ext:limits` adds to a `retry_after` error which requests
  the limit counts (`read`, `write` or `upload`). In apron-tui a refused
  write holds its own room's queue only, so the first write of each other
  room can be sent just to be refused, and a third refusal in a row fails
  a write (N113).
- **Proposal:** on an error with a category we know and that counts the
  refused request, hold until the wait ends what its row says: every
  request that `write` or `upload` counts, but for `read` only the
  refused method.
  Any other error is handled as now. The wait keeps its clamp (DESIGN
  §9.8).
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); today's wait works, only with more refusals. No server
  we use is known to list it.
- **Done when:** a fakeserver test queues writes in several rooms, refuses
  one with `write`, and sees none sent in any room before the wait ends;
  `command` is not held; an unknown category, and one that does not count
  the request, change nothing.

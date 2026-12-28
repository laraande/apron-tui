# The capability log line flaps on a server without `rooms`

- **Kind:** bug
- **What goes wrong:** the server log compares the capability set when a
  connection goes live and on each server frame while live (NOTES N19).
  A server without `rooms` goes live at the `auth` result, so if its
  frame before sign-in is reduced, its whole frame comes while live: the
  first connection logs `capabilities: added …`, and each reconnect logs
  `removed …` at going live and `added …` again after it.
- **Where seen:** the M2.4e3 spec review (S1, 2026-12-13), by reading
  the code; pinned as a known limit by
  `TestN19_RoomlessReducedFrameLogsEachConnection`. aprond and the demo
  don't do this (aprond's reduced frame keeps `rooms`).
- **Severity:** low: no server known to us sends such frames; two
  warning lines per connection when one does.
- **Fix:** with the support of servers without `rooms` (this
  section), once a server is seen doing it:
  a rule that compares like with like across connections, so that a
  change seen while live is not logged again after a reconnect; NOTES
  N19 and DESIGN 8.13 updated.

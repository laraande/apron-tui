# The `…` of a room stays after another account signs in on a server that dropped `rooms`

- **Kind:** bug
- **What goes wrong:** a server that listed `rooms` and `history` sends a
  frame without `rooms`, which keeps the sidebar's rows tracked. A `user`
  notification then moves the connection to another account:
  `changeIdentity` (`internal/client/identity.go`) stops tracking every
  room, but leaves the rows tracked, with the `…` that the new account
  brought back. No recovery runs, so the `…` stays, and hides the unread
  count, until the connection drops. A new `user_id` of the same account
  does the same to a room that is still catching up.
- **Where seen:** the code review of fix-sidebar-row-marks (2026-12-24), by
  reading the code; it was there before that fix.
- **Severity:** low: no server without `rooms` is in use, and a reconnect
  ends it.
- **Fix:** where `changeIdentity` stops tracking the rooms, mark the rows
  direct too (`sidebar.untrackAll`) and send them, with a test for each of
  the two cases; `RoomRules` follows.

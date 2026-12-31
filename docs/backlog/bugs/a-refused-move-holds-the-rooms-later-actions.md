# A refused move holds back the room's later actions, and nothing says so

- **Kind:** bug
- **What goes wrong:** a move the server refuses (`denied`) reads as an error
  message, but it is kept as unsent work: until it is discarded, nothing done
  later in that room is sent. A new thread waiting there has no row, and a
  waiting move, edit or deletion reads as if under way (`moving to…`,
  `saving…`, `deleting…`). `3 unsent · 1 failed` doesn't say that the others
  wait on the refused one.
- **Where seen:** a local aprond v11, 2026-12-30: after a refused move of
  another user's message, two new threads waited until `d` on the red row,
  then both were created at once. The user took the row for a notice. From the
  log and the code; no test yet.
- **Severity:** medium: ordinary use reaches it and later actions silently
  don't happen, but nothing is lost and `d` frees them.
- **Fix:** a move, deletion or reaction the server refuses ends there, and a
  box above the input says why until it is acknowledged (the user,
  2026-12-30). It holds nothing and isn't counted as unsent. A refused edit
  keeps its row and text but holds nothing. A refused message, and a write
  with no answer, stay as now. Whatever still waits says so, new threads
  included. The box is drawn in docs/mockups/refusal-notice.html, agreed
  2026-12-31: it says what didn't happen, to which message and why, and
  several show one by one. Refused joins, leaves, new rooms and threads,
  `/invite`, `/remove`, `/nick` and changes to a room's name or topic get
  the box too. DESIGN 5.4 and the guide change with it. Route: `fix-brief`.

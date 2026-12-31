# A refused move holds back the room's later actions, and nothing says so

- **Kind:** bug
- **What goes wrong:** a write with no answer, and a refused message or edit
  that may have been saved, still hold their room's later writes, and what
  waits behind them doesn't say so: a waiting move, edit or deletion reads as
  if under way (`moving to…`, `saving…`, `deleting…`), a new thread waiting
  there has no row, and `3 unsent · 1 failed` doesn't say that the others wait
  on the failed one.
- **Where seen:** a local aprond v11, 2026-12-30: two new threads waited behind
  a refused move until `d` on its row. Refusals end or hold nothing now
  (fix-refused-actions-end); the words of what still waits were not changed.
- **Severity:** low: it takes a write with no usable answer, or a refused
  message, and `d` frees what waits.
- **Fix:** steps 8 to 10 of docs/mockups/refusal-notice.html: the waiting
  rows' words, `moving to #ops: no reply yet`, and a row for a new thread that
  waits. Route: `fix-brief`.

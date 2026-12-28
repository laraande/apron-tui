# Earlier versions of an edited message

- **Kind:** feature
- **What:** a way to see what an edited message said before, from a
  message marked `(edited)`. (Asked on the M2.2d mockup, 2026-12-04.)
- **Proposal:** fetch the versions when they are asked for, not kept
  in the store. A message snapshot may carry `prev_log_id`, the
  previous snapshot of the same message, and `history` with `after`
  and `before` both set to it returns that one record (spec 4.3.1);
  after a move, `prev_room_id` names the room to ask. Walk the chain
  back from the current snapshot and show the texts in the `v` view
  overlay (M2.4) under the current text, newest first, each with its
  time from the record's `log_id`, sanitized like any message. The
  walk stops, and the list says so, where a snapshot has no
  `prev_log_id`, the server no longer has it (compaction keeps only
  the latest, spec 4.3.4), or it is in a room you can't read. A
  deleted message shows none: its earlier versions may be redacted
  (spec 4.4), and showing them would undo the author's delete. N7
  applies: not every later version is an edit (an upload finishing, a
  move), so the list shows the text changes only. (Asked again
  2026-12-21, with the request to keep what an edit didn't touch: the
  list shows what a save changed.)
- **Why later:** it waits for after M7, as this section does. The view overlay
  (#293) and M3.5's edits, which it needs, are in.
  A server that sets no `prev_log_id` gets no list: a NOTES.md
  question when the item is picked up.
- **Done when:** `v` on an edited message lists its earlier texts
  with their times, fetched on demand and not kept in the store; the
  list says why it ends early; a deleted message lists none; golden,
  fakeserver and hostile-data tests cover the list.

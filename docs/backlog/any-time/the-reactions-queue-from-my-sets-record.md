# The reaction's queue from my set's record

- **Kind:** enhancement
- **What:** M3.6a1's B6 puts a reaction in the queue of the room of its
  message, or, when only my set's record is held, of that record's room.
  `Session.React` takes the room from its caller, and the store's reader
  (`store.UserSet`) gives the record's room, but the session does not
  look it up itself: the store belongs to the session loop, and a write's
  queue is read on any goroutine under the outbox's lock. A caller that
  holds neither the message nor a room passes "" and the reaction waits
  in the queue of no room, shared with every write that names no room,
  and is written at once when nothing is ahead of it there. The check then
  runs before any room's recovery, so a reaction queued offline is built
  from my set as held before the recovery, not the current one (P-M2 not
  met for that caller).
- **Why later:** M3.6a2's picker always has the message's row, so it
  names the room; only the fixture runner and a future caller with a bare
  message_id are affected, and the runner looks the room up itself.
- **Done when:** `React` fills in the room from the store when the caller
  gives none (a request to the loop that fixes the queue before the entry
  is added), with a test of a reaction to an unheld message whose set's
  record is held, queued behind that room's unsent post.

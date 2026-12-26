# fix-recovery-byte-bound: waiting live records have no byte bound

Agreed: 2026-12-25
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The recovery buffer and the frame
queue have no byte bound".

One record can be 16 MiB (`ReadLimit`, N13). Two places hold what the server
sent until it is applied, and both are bounded by count only:

- the recovery buffers (`recovery.buf`, `internal/client/recover.go`): 10 000
  records for each room that waits for its recovery or runs it (`BufferMax`),
  outside the store's byte budget, and with no bound over all rooms;
- the queue from the connection's reader to the session loop (`loop.msgs`,
  `internal/client/session.go`): 256 frames, so up to 4 GiB.

A server that sends large records during a catch-up can run apron-tui out of
memory. It is then killed, and the posts not yet sent, which live only in
memory, are lost. Found by the reviews of the read-limit PR (2026-12-15), by
reading the code; severity low. The user lifted the hold on low bugs for this
one (2026-12-25).

What a frame keeps in memory is its decoded parts: `DecodeFrame` copies
`params`, `result` and `error` out of the frame, so a small record does not
hold a large frame.

## Reproducing test

Three tests in `internal/client/bytebound_test.go`, a new file, fail at the
brief commit:

- `TestRecoveryBufferBytesRestart`: one room catching up gets ten live
  messages of 7 MiB. The tenth passes 64 MiB: the buffer goes, C stays at 100,
  and the next request asks from 101 up to the tenth.
- `TestRecoveryBufferBytesAcrossRooms`: room a holds 42 MiB and room b gets
  28 MiB. The record that passes the bound is b's, but a restarts; b keeps its
  buffer, sends no request, and reaches its last record.
- `TestFrameQueueByteBound`: the loop is held in a command while the server
  sends nine messages of 7 MiB. At most 32 MiB may be queued; once the loop
  goes on, all nine are applied, in order.

```
bytebound_test.go:57: 73401230 bytes buffered, want at most 67108864
bytebound_test.go:89: 73401210 bytes buffered in all, want at most 67108864
bytebound_test.go:123: 66060288 bytes queued, want at most 33554432
```

The limits are written out in the test, so that a changed constant fails it.
The builder may reach the queue another way if its type changes, with the
same bound and frames.

## Intended behavior

The recovery buffers:

- **F1** The raw records in all recovery buffers of one session take at most
  64 MiB together (the user, 2026-12-25). The count limit of 10 000 records a
  room stays, and is checked first.
- **F2** When a record passes that bound, the room whose buffer holds the most
  bytes overflows, whichever room the record is for (the user, 2026-12-25);
  of two that hold the same, the one with the lower room id (planner,
  2026-12-25). One overflow is always enough: the largest buffer holds at
  least as much as the record that came.
- **F3** The overflow is the one of the count limit (`overflow`, V-P-4), in
  every state of the room: the buffer goes, H is at or above every dropped
  record, C stays, and it counts as one of the three restarts of the room's
  recovery. The fourth fails the room as today, with `too many changes arrive
  to catch up`. A recovery that starts after it, or after one that completed,
  counts from none again, as today, also on the same connection.
  The log line `recovery restarted` stays as it is.
- **F4** The bytes of a buffer count until it is applied or dropped, however
  that happens. The total is not worked out by a walk over every room for each
  record (planner, 2026-12-25).

The frame queue:

- **F5** The frames that wait for the loop take at most 32 MiB together (the
  user, 2026-12-25), beside the 256 of today. When the next one would pass it,
  the reader waits, and reads nothing more from the connection, until the
  loop has taken enough. No frame is dropped, and their order stays.
- **F6** A frame counts with every part of it that is kept: a notification's
  method, id and params, a reply's result, an error's message and data
  (planner, 2026-12-25). A frame larger than the bound can't happen
  (`ReadLimit` is 16 MiB), but would go in when nothing waits.
- **F7** Only the reader waits for the bytes. The messages the session posts
  to itself (timers, writes that ended, the lost connection) don't count, and
  wait only for a place, as today.
- **F8** The wait ends when the connection's context does, as a wait for a
  place does today, so that a quit, a sign-out or a reconnect never hangs.
- **F9** The reader waits for the bytes first, then for a place; its frame's
  bytes count from the end of the first wait. The queue and its count belong
  to one connection: the next starts with none (planner, 2026-12-25).

The room that overflows, its state against what comes next:

| State of the room | The overflow | Then a reply to its old request | Then the connection ends, or the identity changes |
|---|---|---|---|
| waiting for the room list or a slot (`PhasePending`) | the buffer goes; its recovery starts later, up to the dropped records (F3) | as today: a late one, from before a failure or an identity change, is dropped (`lateReply`, `Conn.resolve`) | as today: the recovery goes, with its bytes (F4; `endConnection`, `changeIdentity`) |
| joined while a server's wait holds it (`track.delay`) | the buffer goes; the recovery starts when the wait ends (`delayOver`) (F3) | as today: a late one is dropped | as today, with its bytes (F4) |
| a `history` request in flight | it is stopped, and a new one goes out as soon as a slot is free (F3) | as today: dropped (`stopRequest`) | as today, with its bytes (F4) |
| in a short `retry_after` wait (N65) | the buffer goes; the wait goes on, then a new request with a new id (F3) | as today: a late one is dropped | as today, with its bytes (F4) |
| that wait is over, waiting for a slot to ask again | the buffer goes; it moves to the front of the queue and asks once, with a new id (F3) | as today: a late one is dropped | as today, with its bytes (F4) |
| restarted, waiting for a slot again | the buffer goes; it stays in the queue, and starts once (F3) | as today: dropped (`stopRequest`) | as today, with its bytes (F4) |
| its fourth overflow, in any of these | the room fails, its buffer applies, C stays (F3) | as today: dropped (`stopRequest`) | as today: caught up on the next connection, or for the new identity on this one |
| `PhaseLive`, `PhaseFailed`, only read, or not tracked | can't happen: it has no buffer (`buffering`) | as today | as today |

After the fourth, on the same connection, as today: a room record frame, a
listing, `R`, or the end of a `track.delay` starts a new recovery. On a server
without `rooms`, an identity change applies the buffers and stops tracking the
rooms (`untrackAll`); their bytes stop counting (F4). An old reply above
`ReadLimit` closes the connection, as today: the overflow stopped its request,
so only the requests then in flight ask for smaller pages (N13).

The orders in which the bytes come and go:

| Order | What happens |
|---|---|
| a record passes the count limit and the byte bound at once | its room overflows once, by count; the bytes are then under the bound, or the largest buffer goes too (F1, F2) |
| the record is the first of its room, and passes the bound | the largest buffer goes, which may be its own (F2) |
| a move into a room that buffers passes the bound | the move is applied to the room it left first, as today (N66), then the overflow (F2) |
| a recovery completes or fails, then a record comes for another room | the applied buffer's bytes no longer count (F4) |
| a room is left, or stops being tracked, while it buffers | its bytes no longer count (F4) |
| every room gives way in turn | each has its own three restarts (F3) |

The reader, its state against its inputs:

| State | The next frame fits | The next frame passes the bound | The loop takes a frame | The loop takes a message of the session's own | The context ends |
|---|---|---|---|---|---|
| nothing waits | queued | queued: a frame alone always goes in (F6) | can't happen | as today | as today: queued or not, and nothing reads it |
| frames wait, under the bound | queued, once a place is free (F9) | the reader waits (F5) | its bytes are free (F5) | as today: a place is free | as today: queued or not, and nothing reads it |
| the reader waits for bytes | can't happen: it reads nothing | can't happen: it reads nothing | it goes on once its frame fits (F5) | it waits on: no bytes are free (F7) | the wait ends (F8) |
| the reader has its bytes and waits for a place (256) | can't happen: it reads nothing | can't happen: it reads nothing | as today: it goes on | as today: it goes on | as today: the wait ends |

While the reader waits it sees no pong and no close, as at 256 frames today.
The silence check (`wire.deadCheck`) and a close found late work as they do
there. So does a request's timeout: with the loop 30 s behind, it can reach
the loop before the reply that waits, and fails the request as today.

## Code

- `internal/client/live.go`: the constant beside `BufferMax`; `liveMessage`
  and `liveReactions` check both limits at their end; `overflow` as it is.
- `internal/client/loop.go`, `session.go`: `handler.Notification`, `Reply`
  and `ConnError` wait for the bytes; the loop gives them back when it takes
  the message, and `releaseAll` needs none.
- `docs/DESIGN.md`: the limits tables of §4.6 (a row for the buffers of one
  session, one for the frame queue, each with its constant and test, which
  `TestDesignLimitsNameConstants` checks) and the overflow bullet of §6.3.
- `docs/BACKLOG.md`: the entry goes. A new one comes at the end of Bugs,
  with the text Out of scope gives.
- `NOTES.md`: no answer changes. N13 says why a record may be 16 MiB, and may
  name the two bounds.
- Tests: `bytebound_test.go`. The tests named TestVP4 in `limits_test.go` stay
  as they are.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRecoveryBufferBytesRestart`, `TestRecoveryBufferBytesAcrossRooms` and `TestFrameQueueByteBound` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Buffers just under 64 MiB in all restart nothing; reactions records count as messages do | F1 | test |
| C3 | The largest buffer gives way, also when the record is another room's; of two equal ones the lower room id | F2 | test |
| C4 | An overflow by bytes of a room waiting for a slot, of one in a `retry_after` wait (a new id, N65), of one whose wait is over but has no slot, of one held by `track.delay`, and of one restarted and waiting again: each asks once, up to its dropped records | F3; N65 | test |
| C5 | A room without a position that starts at its head (N63) pages from its least dropped record after an overflow by bytes | F3; N63 | test |
| C6 | The fourth overflow by bytes fails the room, applies its buffer, keeps C, and sends no request on its own; overflows by count and by bytes add up; a room record frame then starts a recovery that counts from none | F3 | test |
| C7 | After each way a buffer ends (a completed and a failed recovery, a room left, a closed connection, an identity change with and without `rooms`) the bytes counted equal the bytes held, and the next record is judged by them | F4 | test |
| C8 | The rooms visited per buffered record do not grow with the number of rooms, counted, not timed | F4 | test |
| C9 | A move into a buffering room that passes the bound is applied to the room it left, whose C reaches it | F2; N66 | test |
| C10 | A queue of notifications, replies and errors together stays under 32 MiB, and nothing is lost or reordered | F5 | test |
| C11 | A large method, id, error message or error data counts | F6 | test |
| C12 | With the reader waiting for bytes, a timer's message still reaches the loop | F7 | test |
| C13 | With the reader waiting for bytes, stopping the session returns, with no goroutine left | F8 | test |
| C14 | With the 256 places taken by small frames and by the session's own messages, a frame that fits waits for a place, and one that passes the bound for both; the next connection starts with no bytes counted | F9 | test |
| C15 | The limits tables name both constants and their tests; §6.3 states the byte bound and which room gives way | F1; F5 | design |
| C16 | By hand against a local aprond: with the UI up in a room, stop aprond, start it, post 200 messages of 20 KB from a second client while the UI reconnects; every message shows once, and `debug.log` has no `recovery restarted` | F1; F5 | by-hand |

## Out of scope

- The events that wait for the UI: no fix here, but the builder adds a
  `docs/BACKLOG.md` entry at the end of Bugs (the user, 2026-12-25), titled
  "The events that wait for the UI have no byte bound". Kind: bug. What goes
  wrong: `relay` (`internal/ui/run.go`) holds up to 4 096 events (`relayCap`)
  while the shell takes none, as with an editor open from the Preferences,
  and a `MessageApplied` may hold a 16 MiB record, so a server sending large
  records can run apron-tui out of memory and lose the unsent posts. Where
  seen: while writing this brief, 2026-12-25, by reading the code; not
  reproduced. Severity: low. Fix: fix lane (`internal/ui`): a byte bound
  beside the count, past which the session waits, as it does past the count.
- The kept users' byte budget, which has a BACKLOG entry of its own.
- The store's own budget, `ReadLimit`, `BufferMax`, and halving a page (N13).
- A room whose dropped records then come in pages above `ReadLimit` fails by
  N13's rule, as such a room does today.

## Stop and ask

- Any new text on screen, or a change to the failure's text.
- A state of the room or the reader that the tables lack.

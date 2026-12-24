# fix-moved-save-room-check: a save checked before its message's room caught up

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A save can be checked against a
stale snapshot of a message moved away".

A save (an edit, a move or a delete) waits only for the recovery of the
room its message was in when the save was made: its queue
(`stepReady` and `stepHold`, `internal/client/outboxstep.go`). While this
client was offline, another connection may have moved the message to room
B and then edited it there. The queue's room A brings the move's
snapshot; the later edit is logged only in B (spec 4.3.1). When A is
ready before B, the save is checked and built from the move's snapshot:

- an edit passes `changed meanwhile` and overwrites the newer text;
- a move sends the body whole, so it overwrites the newer text too (found
  while writing this brief; the entry names only the edit).

`saveWrite.lost` (`internal/client/saves.go`) has the same hole on a
connection without `edit`: it looks for step 1 unless A's recovery failed,
also when B's did.

Found by the spec review of slice M3.5a1 (2026-12-20), by reading the
code. Severity low: it takes a move and an edit by another connection,
both while this client is offline with a save queued or unanswered. The
user lifted the hold on low bugs for this one (2026-12-23).

## Reproducing test

`TestMovedEditWaitsForItsRoom`, `TestMovedMoveWaitsForItsRoom` and
`TestN143_MovedSaveWaitsOnFailedRecovery`
(`internal/client/saves_moved_test.go`) fail at the brief commit, each on
a `message` written too early:

```
saves_moved_test.go:51: other still recovering: wrote {"method":"message",
  ... "room_id":"other","body":{"text":"mine", ...
saves_moved_test.go:69: other still recovering: wrote {"method":"message",
  ... "room_id":"third","body":{"text":"original", ...
saves_moved_test.go:87: other's recovery failed: wrote {"method":"message",
  ... "room_id":"other","body":{"text":"mine", ...
```

`movedOffline` queues the save offline, signs in again and answers only
the recovery of `general`, with the move at log 103. It checks that the
store then has the message in `other` at 103, so the save reaches the
check with the stale snapshot, and holds the recovery of `other`. The
first two tests then answer it with the edit at log 104; the third fails
it.

## Intended behavior

"The message's room" is the room of the latest snapshot held, looked up
at each step, so it follows a message that moves again. For a message
not held, it is the queue's room.

- **F1** A queued or unconfirmed save is checked, built and written only
  when both its queue's room and the message's room are ready. Until then
  it waits and holds its queue, as it does for its queue's room today.
  A move or a delete that the snapshot held shows done waits only for its
  queue's room, and is then done, as today (the user, 2026-12-23, after the
  reviews): nothing is left to send, and a new room whose recovery fails
  would hold the old one's queue for it. So a queued move is dropped as done
  when another connection made the same move, also if it then moved the
  message on.
- **F2** When the recovery of the message's room failed, the save waits as
  N143 says for the queue's room: until a later recovery of that room
  completes (the user, 2026-12-23). An unconfirmed one that waited while
  the recovery of either room was failed, and goes on past its 60 s, fails
  as expired unless its check finds it done or changed; that holds also
  when the other room was still recovering meanwhile.
- **F3** On a connection without `edit`, a save first waits while either
  room is pending or recovering (F1). Then, when the recovery of either
  room failed, it does not look for step 1: it fails `NoEdit`.
- **F4** Its row stays as it is while it waits: `saving…` with
  `x discard`. No new words.
- **F5** Posts, commands, reactions and the other writes wait as today.
- **F6** `R` on a save with no reply yet, whose message has a newer
  snapshot than it was built from: while either room is not ready, or its
  recovery failed, the save stays as it is, its request still waiting for
  its reply, which ends it as any reply does. Once both are ready it is
  checked and built again, as today; when its message is no longer held by
  then, it fails `Unavailable`. A wait on a failed recovery counts for the
  60 s as F2's does.

A save whose queue's room A is live, by the phase of the message's room B
(A and B differ):

| Save | B not tracked | B pending or recovering | B live | B failed |
|---|---|---|---|---|
| queued | as today: checked and sent (`ready`) | waits (F1) | checked and sent (F1) | waits (F2) |
| unconfirmed, signed in within 60 s | as today: checked and sent again (`ready`) | waits; the 60 s are not counted again, as for A today, unless B had failed meanwhile (F1, F2) | checked and sent again; `Expired` past 60 s if B had failed meanwhile (F1, F2) | waits; past 60 s it is `Expired` unless done or changed (F2) |
| unconfirmed, signed in after 60 s | as today: done, changed or `Expired` (`stepExpire`) | waits, then the same (F1) | the same (F1) | waits, then the same (F2) |
| any of these, no `edit` | as today: done or `NoEdit` (`lost`) | waits, then the same (F1) | done or `NoEdit` (F1) | `NoEdit` (F3) |
| no reply yet, then `R` | as today: written again, or checked when a newer snapshot came (`stepRewrite`) | written again as today; with a newer snapshot it stays until B is ready (F6) | as today (`stepRewrite`) | written again as today; with a newer snapshot it stays until B recovers (F6) |

With A pending or recovering, every save waits, as today; after `R` on one
with no reply yet, only when a newer snapshot came (F6), else it is written
again as today. With A failed:

| Save | B pending or recovering | B live or not tracked | B failed |
|---|---|---|---|
| with `edit` | waits, and the wait counts for the 60 s (F2) | as today: waits (`stepHold`) | waits (F2) |
| no `edit` | waits, then `NoEdit` (F3) | as today: `NoEdit` (`lost`) | `NoEdit` (F3) |
| no reply yet, then `R` | written again as today; with a newer snapshot it stays until both are ready (F6) | the same (F6) | the same (F6) |

A move or a delete that the snapshot held shows done goes by A's phase
alone in both tables (F1): done once A is ready, also without `edit`; with
A failed it waits, or is `NoEdit` without `edit`.

What can happen while it waits for B:

| Event | Outcome |
|---|---|
| B's recovery completes | the save is looked at in the same step of the loop (F1); if B must recover again at once (`complete`), it waits for that too |
| B's recovery fails | it goes on waiting (F2) |
| B's recovery shows the message moved on to C | it waits for C (F1) |
| B's recovery shows the message deleted | an edit or move fails `Changed`, a delete is done, as today (`check`) |
| A must recover again | it waits for both (F1) |
| B is left, or gone from the listing | its messages are dropped, so the save fails `Unavailable`, as today (`ResetRoom`, `check`), also one that waits after `R` (F6) |
| B is no longer tracked but keeps its messages (`untrackAll`) | checked and sent, as today (`ready`) |
| the first write's reply comes, after `R` | it ends the save, as any reply does (F6) |
| the message is no longer held | the queue's room alone counts; it fails `Unavailable`, as today (`check`) |
| the connection drops | it stays queued or unconfirmed, as today (`outboxLost`) |
| another user signs in | it fails as another user's, as today (`otherUser`) |
| `x` | it is discarded and its queue goes on, as today |

Two queues can't wait for each other: a save waits for a room's recovery,
never for another room's queue.

## Code

- `internal/client/outbox.go`: a small interface beside `snapshotWrite`
  for a write whose state is in another room than its queue, with its
  helper; `TestWriteEndsAreMethods` refuses a test of the write's type in
  the step.
- `internal/client/saves.go`: `saveWrite` implements it; `lost` (F3).
- `internal/client/outboxstep.go`: `stepReady` (F1), `stepHold` (F2),
  `stepRewrite` (F6).
- `internal/client/outboxreply.go`: `retryAfter`, whose answer says the
  write did not run, so the 60 s do not count for it (F6).
- `internal/client/saves_moved_test.go`: the reproducing tests;
  `internal/client/saves_moved_more_test.go`: those the checklist adds.
- docs/DESIGN.md section 5.4: the saves paragraph and "A room whose
  recovery failed" say which two rooms a save waits for.
- NOTES.md N143: its text, Tests list and Tracker row.
- docs/BACKLOG.md: the entry is removed.

Built by hand in the planner's session, not by the workflow (the user,
2026-12-23): the code change is small.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The three reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A queued edit and a queued move wait while the message's room recovers; then the edit fails `Changed` and the move carries the newer body | F1 | test |
| C3 | With nothing newer in the message's room, the edit is sent once that room is ready, and a post behind it in the queue goes after it, not before | F1 | test |
| C4 | An unconfirmed save waits the same way, and is not written before the message's room is ready | F1 | test |
| C5 | A message that the second room's recovery shows moved on to a third room: the save waits for the third too | F1 | test |
| C6 | After a failed recovery of the message's room the save waits, and goes on once a later recovery of it completes; an unconfirmed one past 60 s then fails `Expired` | F2 | test |
| C7 | Without `edit`, an unconfirmed save whose text the snapshot held already has fails `NoEdit`, maybe posted, when the message's room failed | F3 | test |
| C8 | An unconfirmed save that waited with its queue's room failed and the message's room recovering, and goes on past 60 s, fails `Expired` | F2 | test |
| C9 | A save `R` was pressed on, with a newer snapshot, while the message's room recovers: nothing is written, an error reply fails it with that error, and a `retry_after` is kept | F6 | test |
| C10 | A message moved to a room that is not tracked: the save is checked and sent, as today | F1 | test |
| C11 | A post in the queue of a ready room goes out while another room recovers, as today | F5 | test |
| C12 | A queued save that waits for the message's room is still `Queued` with no failure, which the row shows as `saving…` | F4 | test |
| C13 | N143's text, Tests list and Tracker row name `TestN143_MovedSaveWaitsOnFailedRecovery` | F2 | notes N143 |
| C14 | A move and a delete that the snapshot held shows done end once their queue's room is ready, with the message's room failed, also without `edit`, and the post behind goes out | F1 | test |
| C15 | A queued delete waits while the message's room recovers, then is written with that room | F1 | test |
| C16 | A save `R` was pressed on, with a newer snapshot, keeps an error reply while either room recovers or failed, moved or not; past the 60 s of a failed recovery it fails `Expired` | F6 | test |
| C17 | A save `R` was pressed on whose message's room is left while it waits fails `Unavailable`, not written; one that waited for nothing is written again under the same id, also with its message no longer held | F6 | test |

No `hc` item: nothing on screen changes (F4).

## Out of scope

- A message moved to a room this client does not track (left, or a thread
  never opened): it can't know of a later edit there.
- A later edit that the room's recovery does not load, because it lies in
  a gap.
- Reactions: their own rule covers a message that moved (N179).
- Two saves of one message in two queues: a move made offline in A, then an
  edit made in B while B recovers, now go out together, and the edit may
  put the message back in B. Today the move usually goes first. It needs a
  third change within the seconds of one recovery; not fixed, not filed.
- Words that say why a save waits (F4).

## Stop and ask

- Any change to what a post, a command or a reaction waits for.
- Any new words on screen.

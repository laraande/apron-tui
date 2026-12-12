# fix-thread-edit-unread: an edit in an unopened thread marks the whole thread unread

Agreed: 2026-12-11
Kind: fix

## Symptom

Found by hand on 2026-12-10 against apron-go/11. After a restart, a thread
the user had read before showed as unread in the sidebar. When opened, its
"new messages" divider was above the thread's first message, two days old,
so the whole thread looked new.

The cause is in `internal/client/unread.go`. A thread that is not open is a
*direct* room: it is not tracked, and it has no recovery. NOTES N96 starts
its `R` at 0, on the premise that a direct room "holds only what came live".
An edit breaks that premise. When someone edits a message from before the
start, the edited record arrives live (`log_id` greater than `message_id`,
spec §3.2 line 282: `log_id == message_id` marks the creation). The first
change in a direct room calls `newRead(room, 0, true)` from
`syncUnread`'s `TakeChanged`, and the edited message counts as unread.
When the user opens the thread, its first recovery ends and `settle` sees
`rs.count > 0`. It puts `R` just below the oldest counted message, which is
the edited one, so every message the recovery loaded above it counts as
unread too. The UI then places the divider at `R` (`divFor`,
`internal/ui/state.go`), above that message.

The same thing happens for a message moved into the thread (spec §4.4)
whose `message_id` predates the start.

There is a second route, without any live record: the first count after
a start (`"why":"direct-start"`, the `TakeChanged` loop in `syncUnread`).
The parent room's first recovery runs after the first Live, and its
history page holds the moved snapshots of messages moved into the thread
long ago (`room_id` the thread, `prev_room_id` the parent). The store
files them under the thread, `TakeChanged` reports the thread, and
`newRead(room, 0, true, "direct-start")` walks all the thread holds from
`R` 0, so the old moved messages count as unread. This happens at every
start, until the thread is opened in that run: seen 2026-12-11 (#208),
where the three messages a thread was started from, moved in days
earlier, counted at each start, and opening the thread put `R` just
below the oldest of them, so 62 messages showed as new. A later recovery
of the parent (a reconnect) can bring such snapshots too, and they reach
`update` in the same way.

Checkpoints (M3's first item) are saved but never resumed, so every
start begins from an empty store: the fix must not depend on them.

Severity: moderate. Nothing is lost, but the user sees old messages marked
unread and the divider in the wrong place. It is likely whenever someone
edits an older message in a thread you have not opened this run.

## Reproducing test

`TestN96_DirectRoomEditOfOlderMessageIsRead` and
`TestN96_DirectStartMovedOlderMessageIsRead`
(`internal/client/unread_test.go`) fail at the brief commit:

```
unread_test.go:588: unopened thread after an edit of an older message: {RoomID:t1 R:0 Count:1 ...}, want nothing unread
unread_test.go:596: opened: {RoomID:t1 R:89 Count:3 ...}, want R at 120 or above and nothing unread
unread_test.go:603: a new message and its edit: {RoomID:t1 R:89 Count:4 ...}, want 1 unread
unread_test.go:629: unopened thread after its parent's first recovery: {RoomID:t1 R:0 Count:1 ...}, want nothing unread
unread_test.go:641: opened: {RoomID:t1 R:49 Count:3 ...}, want R at 120 or above and nothing unread
unread_test.go:645: opened, a new message: {RoomID:t1 R:49 Count:4 ...}, want 1 unread
```

The test lists room `a` and thread `t1`, whose record says
`latest_log_id` 120, at the first listing. `t1` is not opened, so it stays
direct. bob then edits message 90 (`log_id` 131). The test checks that
nothing counts as unread. It opens `t1` (Watch, one history page holding 90,
110 and 120) and checks that `R` is at least 120 with nothing unread.
Last, a message created after the start (140) and its edit (141) must count
as one unread message. That last check is the guard: the fix must not stop
counting new messages in direct rooms.

The second test covers the direct-start route. It lists room `a` and
threads `t1` and `t2`, each with `latest_log_id` 120. `a`'s first
recovery, after the first Live, returns a page holding the moved
snapshot of message 50 (`log_id` 115, `room_id` `t1`, `prev_room_id`
`a`), so `t1`'s first change reaches `newRead` with `t1` direct and no
read state yet: the code under test is the direct-start count, not a
live update. It checks that `t1` has nothing unread. Then `t2`'s first
change is a new message (130). It must count as 1: this guards against
taking the start from the store's `RoomInfo.Head` or from `l.heads` at
the time of the first count. Both grow with each record applied, so by
then they already hold 130. It opens `t1` (one page: 50, 118, 120) and
checks that `R` is at least 120 with nothing unread, and that a new
message (140) counts as 1.

The builder may tighten the tests, never weaken them.

## Intended behavior

- **F1** A direct room listed in the first listing of the process counts
  only messages created after that listing as unread. A message whose
  `message_id` is at or below the room's `latest_log_id` from that listing
  is read, whether it arrives as an edit, as a message moved in, or as
  anything else, and whether it comes live, with another room's
  recovery after the first Live (the first count, `direct-start`), or
  with a later recovery. A direct room whose listing gave no
  `latest_log_id`, or a room joined while running (`joinedRead`), keeps
  today's start at 0. A change to another account keeps today's
  behavior (`resetReads`: the direct rooms start again at 0).
- **F2** When such a thread is opened, its first recovery's page counts as
  read: `R` goes to its newest message (or head), unless a message created
  after the start came live unread, as today
  (`TestN96_ThreadOpenedKeepsLiveUnread`).
- **F3** A message created after the start in a direct room still counts,
  and so does an edit of it while it is unread (one message, counted once).
- **F4** NOTES N96's interim answer says it: the direct room's `R` starts at
  its `latest_log_id` from the first listing, 0 without one; the Tracker row
  lists the new test.

## Code

- `internal/client/unread.go`: where a direct room's `R` starts
  (`newRead` from the `TakeChanged` loop in `syncUnread`, `settle`).
  The start is each room's `latest_log_id` as the account's first
  listing gave it, kept from when that listing is applied
  (`internal/client/recover.go`, where `readsListed` is set). It is not
  read later from `RoomInfo.Head` or `l.heads`, which grow with each
  record (the `t2` guard). How it is kept is the builder's choice,
  cited in a comment (`// N96: ...`).
- `internal/client/unread_test.go`: the two reproducing tests. Existing
  N96 tests must still pass unchanged, in particular
  `TestN96_DirectRoomCountsFromZero` (a thread joined while running, with
  no `latest_log_id`, counts from 0) and
  `TestN96_ThreadOpenedKeepsLiveUnread`.
- `internal/client/readlog_test.go`: `TestReadLogRecordsCursorDecisions`
  replays the edit route and expects the bug's lines: an `r-set` with
  `"why":"direct-start"` at `"r":0` and a `counted` line for message 90.
  The builder changes those expectations to the fixed behavior: the
  `direct-start` `r-set` at 120, and no `counted` line for 90. It is a
  log test, not an N96 rule, so this change is allowed.
- `NOTES.md`: the N96 entry (the interim, and the "Known bug" paragraph
  replaced by what the fix does) and its Tracker row, both naming the
  two new tests (F4), in the PR's `docs(notes)` commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN96_DirectRoomEditOfOlderMessageIsRead` and `TestN96_DirectStartMovedOlderMessageIsRead` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | An edit or a move-in of a message at or below the listing's `latest_log_id` counts as read in an unopened thread, before and after it is opened: live (reaches `update`), and as the thread's first change from the parent's recovery after the first Live (reaches the `direct-start` `newRead`) | F1, F2 | test |
| C3 | The start is the first listing's value, not the room's head at the first count: a thread whose first change is a new message counts it (`t2` in the second test) | F1, F3 | test |
| C4 | A thread with no `latest_log_id` in the listing, and a thread joined while running, still count from 0 (existing N96 tests unchanged and passing) | F1 | test |
| C5 | A new message in a direct room, and its edit, count as one unread message | F3 | test |
| C6 | NOTES N96 interim and Tracker row updated with both new tests' names | F4 | notes N96 |
| C7 | `TestReadLogRecordsCursorDecisions` expects the fixed log lines (`direct-start` at 120, no `counted` for 90), and nothing else in it changes | F1 | test |
| C8 | By hand in rex against a local aprond, two accounts: start apron-tui as ada with a thread that has older messages and is not opened; as bob in the web client, edit one of the thread's older messages. After the UI is up, the thread gets no unread mark in the sidebar; opening it shows no "new messages" divider | F1, F2 | by-hand |
| C9 | By hand in rex against a local aprond: as bob in the web client, move two older messages of a room into a new thread; quit apron-tui and start it again as ada, without opening the thread. After the UI is up, the thread has no unread mark; `reads.log` shows its `direct-start` `r-set` at the thread's `latest_log_id` and no `counted` line for the moved messages; opening it shows no "new messages" divider | F1, F2 | by-hand |

## Out of scope

- The wording of the "start of the history the server keeps" row in a
  thread (it is the start of the thread). That is a separate change; it goes
  to docs/BACKLOG.md or its own fix.
- Sharing read cursors across clients (`activity` `read_message_id`, spec
  §4.6): planned for M3.x ("read cursor sync").
- Tracked rooms: their `R` already compares by `message_id` (N99) and is
  not affected.
- Whether a membership change alone (a room record update, with no new
  message) should mark a thread changed: a question for the checkpoints
  slice (M3), not this fix.
- Anything that depends on checkpoints: they are saved, never resumed
  (M3's first item).

## Stop and ask

- If F1 needs the head from a source that is not set before the first
  change of a direct room arrives (a race between the listing and a live
  record), stop and say which order you see.
- If any existing N96 test, or any test other than the
  `TestReadLogRecordsCursorDecisions` lines named in Code, has to change
  its expectations, stop: that is a decision for the user, not the
  builder.
- If a move-in (spec §4.4) reaches the store in a way the head rule cannot
  tell apart from a new message, stop and describe it.

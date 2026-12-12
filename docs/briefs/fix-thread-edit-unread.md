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

A third route: a thread made while running from messages moved out of
its parent (how a thread is started from a conversation). It is not in
the first listing; it comes in a `room_update` `updated`, and its old
messages move in after it, live. It has no start, so they count from `R`
0. This is likely the 2026-12-10 sighting (two old messages moved into a
new thread, `"unread":2`).

The fix follows the web client (apron-chat/apron-web,
`src/lib/ui/unread.svelte.ts`): each room gets a *watermark* when the
page first sees it, the newest position it knows then (`latest_log_id`,
or the newest message held when that is greater), and only messages
above it are new arrivals. An edit or a move keeps the message's id, so
it stays below. Agreed with the user 2026-12-11, after the first run's
reviews (run wf_ec43242b-b60) showed that a start taken only from the
first listing leaves the third route open. The web client keeps a read
position per room too, but counts from it only where the server keeps
read cursors (spec 4.6); here that waits for M3's read cursor sync.

Checkpoints (M3's first item) are saved but never resumed, so every
start begins from an empty store: the fix must not depend on them, nor
on the saved `read` in state.json, which places the divider only (N96,
N101).

Severity: moderate. Nothing is lost, but the user sees old messages marked
unread and the divider in the wrong place. It is likely whenever someone
edits an older message in a thread you have not opened this run.

## Reproducing test

`TestN96_DirectRoomEditOfOlderMessageIsRead`,
`TestN96_DirectStartMovedOlderMessageIsRead` and
`TestN96_ThreadMadeWhileRunningMovedInIsRead`
(`internal/client/unread_test.go`) fail at the brief commit:

```
unread_test.go:588: unopened thread after an edit of an older message: {RoomID:t1 R:0 Count:1 ...}, want nothing unread
unread_test.go:596: opened: {RoomID:t1 R:89 Count:3 ...}, want R at 120 or above and nothing unread
unread_test.go:603: a new message and its edit: {RoomID:t1 R:89 Count:4 ...}, want 1 unread
unread_test.go:629: unopened thread after its parent's first recovery: {RoomID:t1 R:0 Count:1 ...}, want nothing unread
unread_test.go:641: opened: {RoomID:t1 R:49 Count:3 ...}, want R at 120 or above and nothing unread
unread_test.go:645: opened, a new message: {RoomID:t1 R:49 Count:4 ...}, want 1 unread
unread_test.go:665: thread made while running, old messages moved in: {RoomID:t2 R:0 Count:2 ...}, want nothing unread
unread_test.go:669: a new message: {RoomID:t2 R:0 Count:3 ...}, want 1 unread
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

The third test covers a thread made while running. After the first
recovery of `a`, a `room_update` `updated` names a new thread `t2` of
`a` (record `log_id` 150, `latest_log_id` 150: spec 4.2.3, a thread's
`latest_log_id` in `updated` is from its record). Then messages 50 and
60 move in live (`log_id` 152 and 153, `prev_room_id` `a`). It checks
that `t2` has nothing unread, then that a new message (160) counts as
1. `t2` is not joined, so it is not opened here: the first two tests
cover opening.

The builder may tighten the tests, never weaken them.

## Intended behavior

- **F1** A direct room's `R` starts at its *watermark*: the newest
  position known when the session first sees the room, the greater of
  its `latest_log_id` and the newest message the store holds for it
  then. A room in the account's first listing is first seen at that
  listing; a room first named later (a thread in a `room_update`
  `updated`, or in a later listing) when it is named. A message whose
  `message_id` is at or below the watermark is read, whether it comes as
  an edit, a move-in or anything else, live or with a recovery. The
  watermark is fixed when taken: records applied later do not raise it.
  With neither a `latest_log_id` nor a message held, it is 0.
- **F2** When such a thread is opened, its first recovery's page counts
  as read: `R` goes to its newest message (or head), unless a message
  created after the watermark came live unread, as today
  (`TestN96_ThreadOpenedKeepsLiveUnread`).
- **F3** A message created after the watermark in a direct room counts,
  and so does an edit of it while it is unread (one message, counted
  once). A message from another room with a `message_id` above the
  thread's watermark, moved in later, counts too, as in the web client
  (N96 says so).
- **F4** Unchanged: a room joined while running (`joinedRead`) counts
  all it holds, from 0. After a change to another account, a direct room
  the session held starts again at 0 (`resetReads`, N96 "on purpose");
  a room first seen after the change gets its watermark. N96 says both.
- **F5** A room's restart on another log (N3, `restartRead`) and leaving
  it (`leftRead`) forget its watermark; it is taken again when the room
  is next first seen.
- **F6** N99 edited mentions keep working in direct rooms, which the new
  start now sends down that path (`editMention` finds `id <= R`): an edit
  that adds a mention of you, as a direct room's first change, shows as
  an edited mention (`Edited`, `EditedMentions`) as well as ringing; and
  opening the thread keeps its edited mentions at or below the new `R`
  (`settle` must not drop `rs.edited`).
- **F7** The records say it: NOTES N96's interim (the watermark, as
  apron-web; F3's limit; counting from the saved `read` waits for M3
  read cursor sync) with its "Known bug" paragraph replaced, its Tracker
  row naming the new tests; N99 notes that a mention added by an edit
  of a message not held in an unopened thread no longer marks it;
  docs/DESIGN.md §4.5 and the comment in `recount` no longer say a
  direct room holds only what came live.

## Code

- `internal/client/unread.go`: where a direct room's `R` starts
  (`newRead` from the `TakeChanged` loop in `syncUnread`), `settle`
  (F2, F6), `editMention` (F6), `restartRead` and `leftRead` (F5),
  `resetReads` (F4). Where the watermark is taken
  (`internal/client/recover.go`: the first listing, `trackListed`; a
  room first named later, `liveRoomUpdate` and later listings) and how
  it is kept are the builder's choice, cited in a comment (`// N96:
  ...`). It is never read later from `RoomInfo.Head` or `l.heads`, which
  grow with each record (the `t2` guard of the second test).
- `internal/client/unread_test.go`: the three reproducing tests. Add
  tests for: a thread left and seen again; another account (both F4
  cases); a room in the first listing without `latest_log_id`; a restart
  on another log (F5); the two F6 cases (`TestN99_...`); a moved-in
  message above the watermark counts (F3). Each set up so it reaches the
  new code (removing the line it covers must fail it). Existing N96 and
  N99 tests must still pass unchanged, in particular
  `TestN96_DirectRoomCountsFromZero` and
  `TestN96_ThreadOpenedKeepsLiveUnread`.
- `internal/client/readlog_test.go`: `TestReadLogRecordsCursorDecisions`
  replays the edit route and expects the bug's lines: an `r-set` with
  `"why":"direct-start"` at `"r":0` and a `counted` line for message 90.
  The builder changes those to the fixed behavior (the `direct-start`
  `r-set` at 120, no `counted` line for 90), adds a message created
  after the start in the unopened thread and asserts its `counted` line
  (`message_id`, `"edit"`, `"moved"`, `"r":120`), and rewords the test's
  doc comment. It is a log test, not an N96 rule, so this is allowed.
- `NOTES.md` (N96, N99, Tracker rows) and `docs/DESIGN.md` §4.5 (F7),
  in the PR's `docs(notes)` commit for NOTES.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN96_DirectRoomEditOfOlderMessageIsRead`, `TestN96_DirectStartMovedOlderMessageIsRead` and `TestN96_ThreadMadeWhileRunningMovedInIsRead` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | An edit or a move-in of a message at or below the watermark counts as read in an unopened thread: live (reaches `update`), as the thread's first change from the parent's recovery (reaches the `direct-start` `newRead`), and in a thread first named while running; before and after opening where it can be opened | F1, F2 | test |
| C3 | The watermark is fixed when taken: a thread whose first change is a new message counts it (`t2` in the second test) | F1, F3 | test |
| C4 | A new message in a direct room, and its edit, count as one; a message moved in with a `message_id` above the watermark counts | F3 | test |
| C5 | A room joined while running counts from 0 (existing N96 tests unchanged and passing); after another account, a held direct room starts at 0 and a room first seen after it at its watermark; a room in the first listing without `latest_log_id` starts at 0 | F1, F4 | test |
| C6 | A restart on another log and leaving forget the watermark; each test fails with its forgetting line removed | F5 | test |
| C7 | An edit adding a mention, as a direct room's first change, shows as an edited mention; opening the thread keeps it (`TestN99_...`) | F6 | test |
| C8 | NOTES N96 interim and Tracker row name the new tests, the known bug paragraph replaced; N99 note | F7 | notes N96 |
| C9 | docs/DESIGN.md §4.5 and the `recount` comment state the watermark rule | F7 | design |
| C10 | `TestReadLogRecordsCursorDecisions` expects the fixed lines and a positive `counted` line, nothing else in it weakened | F1 | test |
| C11 | By hand in rex against a local aprond, two accounts: start apron-tui as ada with a thread that has older messages and is not opened; as bob in the web client, edit one of the thread's older messages. After the UI is up, the thread gets no unread mark in the sidebar; opening it shows no "new messages" divider | F1, F2 | by-hand |
| C12 | By hand in rex against a local aprond, apron-tui running as ada: as bob in the web client, start a new thread from two older messages of a room (moving them in). The new thread gets no unread mark; `reads.log` shows no `counted` line for the moved messages. Then quit apron-tui and start it again, without opening the thread: after the UI is up, still no mark, and its `direct-start` `r-set` is at the thread's watermark | F1 | by-hand |

## Out of scope

- The wording of the "start of the history the server keeps" row in a
  thread (it is the start of the thread). That is a separate change; it
  goes to docs/BACKLOG.md or its own fix.
- Counting from the saved `read` (state.json) or a server read cursor
  (`activity` `read_message_id`, spec 4.6): M3's read cursor sync, as
  the web client counts from a read position only with server cursors.
- Tracked rooms: their `R` already compares by `message_id` (N99) and is
  not affected.
- Whether a membership change alone (a room record update, with no new
  message) should mark a thread changed: a question for the checkpoints
  slice (M3), not this fix.
- Anything that depends on checkpoints: they are saved, never resumed
  (M3's first item).

## Stop and ask

- If a thread's moved-in records can reach the store before the session
  first sees the thread (before its `room_update` or listing), so its
  watermark would miss or wrongly include them, stop and say which order
  you see.
- If any existing N96 or N99 test, or any test other than the
  `TestReadLogRecordsCursorDecisions` lines named in Code, has to change
  its expectations, stop: that is a decision for the user, not the
  builder.
- If a move-in (spec 4.4) reaches the store in a way the watermark rule
  cannot tell apart from a new message, stop and describe it.

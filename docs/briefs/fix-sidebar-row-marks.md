# fix-sidebar-row-marks: a sidebar row's marks go stale or cost a whole list

Agreed: 2026-12-24
Kind: fix

## Symptom

Two low bugs, one PR (a batch, picked by the user on 2026-12-24). Both
are in how the session keeps the marks of the sidebar's rows (`Ready`,
`Failed`, `Changed`; `internal/client/roomlist.go`). Both were found by
the second code review of PR 380; neither was seen in use. It fixes these
`docs/BACKLOG.md` Bugs entries:

1. "A room tracked again keeps its old ready mark".
   When a server drops `history` and brings it back, the rooms catch up
   again, but `put` and `listing` copy the old `Ready` and `Failed`. So the
   sidebar shows no `…`, and a count that is not caught up looks final.
2. "A RoomList for each room that catches up".
   `complete` and `reportFailed` (`internal/client/recover.go`) send the
   whole `RoomList` for one changed mark. With n rooms a start sends n lists
   of n rows. The session builds, sorts and compares each one. The UI then
   names the people again and sorts the sidebar again for each (`sideRooms`,
   `internal/ui/events.go`), which the entry leaves out. While an editor
   blocks the shell, `relay` (`internal/ui/run.go`) can hold 4096 of them.
   Also, seven steps mark the list as changed when nothing did.

The entry offers two ways for bug 2: one list per loop turn, or one held list
in the relay. Neither is taken. At a first start each room completes in a turn
of its own, so the first still sends n lists; and the events between two lists
rely on the older one, so the second reorders them. Instead, a change of marks
alone is sent as those rows' marks (F3).

## Reproducing test

Each fails at the brief commit. The builder may tighten them, never weaken
them.

### Bug 1: "A room tracked again keeps its old ready mark"

`internal/client/readymark_test.go`:

- `TestReadyMarkResetWhenTrackedAgain`: a ready and a failed room lose their
  marks when they go from direct to tracked, by a listing and by a room
  record. It first checks that both keep them while tracked all along, and
  while direct, so a reset in the wrong place fails too.
- `TestReadyMarkHistoryBack`: the same through a session, over a server that
  drops `history` and brings it back.

### Bug 2: "A RoomList for each room that catches up"

`internal/client/roommarks_test.go`:

- `TestRoomMarksNoListPerRecovery`: 20 rooms recover after Live and no
  `RoomList` comes; today 20 come.
- `TestRoomListSameMarksStayClean`: steps that change nothing build no list.
  `checkClean` sets `sent` to something else first, so a list that is built
  is also sent: the comparison in `send` can't hide it.

## Intended behavior

- **F1** A row that goes from direct to tracked starts with `Ready` and
  `Failed` false, whether a full listing or a room record brings it. The
  sidebar shows `…` for it until its recovery ends. `Changed` is kept. A row
  that stays tracked, or is direct, keeps its marks, as today: a plain
  reconnect brings no `…` back. A room record makes a row tracked only while
  the latest server frame has `history` (`roomOf`), so no `…` shows on a
  server without it.
- **F2** No `…` stays for good. Each recovery that fails marks its row ready
  and failed, also one that is not reported again (`again` in
  `reportFailed`); and a tracked room that is not recovered on its own (N13,
  `tooLarge` in `trackJoined`) is marked so in the same list that shows it
  tracked, with no `…` before. The `RoomRecovery` events stay as they are
  today.
- **F3** When only marks changed since the last send, the session sends a new
  event, `RoomMarks`, with the marks of just the rows whose marks changed,
  sorted by `room_id`. It comes where the `RoomList` came: just before the
  event that changed them, if any. When a row came, went or changed
  otherwise, `Tracked` included, or `Listed` changed, the whole `RoomList`
  goes, with the marks in it, and no `RoomMarks` beside it.
- **F4** A step that changes no row and not `Listed` sends nothing and builds
  nothing. Sending marks visits only the rows marked since the last send,
  never all of them.
- **F5** The UI sets the marks of the rows named and nothing else: no order,
  names, titles or labels are worked out again. A row it does not have is
  ignored. The sidebar looks as it does today after each event.
- **F6** An event already sent never changes: a later mark does not write
  into the rows of a `RoomList` the UI holds.
- **F7** `Enter` on an Apron link to a message of the room in view that is
  catching up again waits for the recovery before it says that the message is
  not loaded (`lookForMessage`, `internal/ui/apronlink.go`), as for a room
  that catches up the first time. Today the old mark makes it say so at once.
  This follows from F1; its code does not change.

A tracked row against what can arrive:

| Row | Recovery completes | Recovery fails | `history` goes | Connection drops | Another account | Sign-out |
|---|---|---|---|---|---|---|
| Catching up, `…` | ready, `RoomMarks` (F3) | ready and failed, `RoomMarks` (F2, F3) | direct, marks kept, `RoomList` (F3) | marks kept; `RoomList` if `Listed` was true, else nothing: as today, `state` | `…` stays: as today, `newAccount` | rows go: as today, `state` |
| Ready | stays, nothing sent (F4) | failed, `RoomMarks` (F3) | direct, marks kept, `RoomList` (F3) | marks kept: as today, `state` | `…` again, `RoomMarks` (F3) | rows go: as today, `state` |
| Failed | ready, not failed, `RoomMarks` (F3) | stays, nothing sent for the row (F4) | direct, marks kept, `RoomList` (F3) | marks kept: as today, `state` | stays: as today, `newAccount` | rows go: as today, `state` |

Orders of events for `history` that goes and comes back:

| Order | Row |
|---|---|
| Goes and comes back while live, then the listing | `…` from the listing's `RoomList` until the recovery ends (F1) |
| Comes back, and the recovery fails | ready and failed, reported (F2): `untrack` dropped the old track |
| A new connection's first frame lacks `history`, a second before the listing has it | the track outlives it: `…` until the recovery ends, also when it fails as it did before (F2) |
| The same, for a room held back by N13 | ready and failed once tracked (F2) |
| Goes while the recovery is in flight | direct; the late reply is ignored: as today, `untrackAll` |
| Never comes back | direct, no `…`: as today, but a room record before the listing no longer makes it tracked (F1) |
| Comes back, and a room record or an opened thread tracks the room before the listing | `…` from that `RoomList` (F1); the listing finds it tracked and keeps its marks, also those of a recovery that ended meanwhile |

Two more orders:

| Order | Row |
|---|---|
| The connection closes on a frame above the read limit, and the room's request was at the least limit (`halve`, `halveLate`) | ready and failed, `RoomMarks` before the `RoomRecovery` (F3), then as a connection that drops |
| A listing again on a live connection is refused as `unsupported` (N62) | every row direct, marks kept, and one `RoomList` with `Listed` false before `Live`, also when all rows were direct already (`listingRefused` changes `Listed`, F3) |

## Code

- `internal/client/roomlist.go`: `put` and `listing` share the rule of F1;
  `send`, the changed marks since the last send, and change checks in
  `recovered`, `recoveryFailed`, `threadChanged`, `newAccount`, `untrackAll`,
  `state` and `listingRefused` (F3, F4, F6); the comments on `RoomRow`.
- `internal/client/names.go`: `roomOf` (F1).
- `internal/client/recover.go`, `internal/client/track.go`,
  `internal/client/listing.go`: F2.
- `internal/client/roomrules.go`: `RoomRules` gives the event the session
  sends, a `RoomList` or a `RoomMarks`; the UI tests' `feed`
  (`internal/ui/shell_test.go`) passes on either.
- `internal/ui/events.go`, `internal/ui/rooms.go`: the new event's case and
  its step (F5). `sideRooms` is not called for it.
- `internal/client/doc.go`, `docs/DESIGN.md` 3: the event beside `RoomList`;
  `docs/DESIGN.md` 5.6: the `history` appears row says that `…` comes back.
- Tests that expect a `RoomList` for a change of marks alone expect
  `RoomMarks` with the same marks at the same place: those in
  `internal/client/roomlist_test.go`, `internal/client/roomrules_test.go`,
  `internal/client/threadpos_test.go` and the UI's that feed one.
- `docs/BACKLOG.md`: the two entries go, each in its own bug's commit.
- Commits: bug 1 (F1, F2), then bug 2 (F3 to F6), each with its code, docs
  and BACKLOG entry.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The two tests of bug 1 and the two of bug 2 fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Direct to tracked resets `Ready` and `Failed` and keeps `Changed`, by a listing and by a room record; a reconnect that stays tracked keeps all three | F1 | test |
| C3 | A recovery that fails again without a report (same track, after a first frame without `history`) leaves the row ready and failed, and sends no second `RoomRecovery` | F2 | test |
| C4 | A room held back by N13 that is tracked again is ready and failed in the listing's `RoomList`, with no `…` before | F2 | test |
| C5 | A recovery, a failure, a thread's mark and another account each send one `RoomMarks` with only the rows changed, before the event that changed them | F3 | test |
| C6 | Marks and a row that came in one send give one `RoomList` with the marks, and no `RoomMarks` after it | F3 | test |
| C7 | With many rooms, sending one mark visits one row (a count, not a time) | F4 | test |
| C8 | A mark set and set back between two sends sends nothing | F4 | test |
| C9 | The UI applies marks with no reorder and no title worked out again; a row it lacks is ignored | F5 | test |
| C10 | Marks after a `RoomList` leave that event's rows as they were sent | F6 | test |
| C11 | `handcheck/closed-app-unread.hc` still passes: after a start the rooms leave `…` and one shows its unread mark | F5 | hc closed-app-unread.hc |
| C12 | A thread's `◦` comes and goes in the sidebar with `RoomMarks` | F5 | test |
| C13 | On a new connection whose first frame lacks `history`, a room record before the listing leaves the row direct | F1 | test |
| C14 | A room record that tracks a room before the relisting's reply resets it once: the listing keeps the marks of a recovery that ended meanwhile | F1 | test |
| C15 | A relisting refused as `unsupported` with every row direct already sends one `RoomList` with `Listed` false, before `Live` | F3 | test |
| C16 | A close on an oversized frame at the least limit sends the failed mark before its `RoomRecovery` | F3 | test |
| C17 | The Apron link's text waits for the recovery of a room that catches up again, and comes with its `RoomMarks` | F7 | test |
| C18 | DESIGN 3 names `RoomMarks` and when each event is sent; 5.6 says that `…` comes back with `history` | F3 | design |

## Out of scope

- The relay in `internal/ui/run.go`: with small events its cap is enough.
- `NotJoined` and `RoomThreads`, which have their own flags.
- Lists sent for rows that come or change one at a time (`room_update`,
  rooms learned from messages).
- A new hand-check scenario for bug 1: aprond never drops `history`.

## Stop and ask

- Any change to when a `RoomRecovery` is reported.
- An event that would have to come before the rooms or marks it relies on.
- A visible change other than F1, F2 and F7.

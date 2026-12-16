# fix-read-mark-generation: a Read or mark made before a restart or account switch applies after it

Agreed: 2026-12-16
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A read or mark made just before a
log restart or account switch can be saved wrong".

The UI tells the session "read up to here" (`Session.Read`, from
`(*Shell).read` in `internal/ui/unread.go`) and "mark read"
(`Session.MarkRead`, from `(*Shell).markRead` in
`internal/ui/markread.go`) from what it has drawn. The session applies
both at its next turn (`syncUnread` in `internal/client/unread.go`:
`applyRead` in `internal/client/saved.go`, `applyMarks`). Two windows
remain where it applies one made from a state that is gone:

- a room's log starts over on the server (a restart, N3) after the UI
  drew an old-log message: when the old id is at or below the new log's
  newest message, R moves there and the cursor is saved, so new-log
  messages up to it count as read. `applyRead` drops the Read only
  when the id is above the new log's newest;
- the connection switches to another account just before you mark a
  room or all rooms read: the mark applies to the new account's rooms
  and is saved under it. A Read names its user_id and is dropped
  (`readsAs`); a `MarkAsk` names none.

Found by the second code review of the session-positions refactor
(#361, 2026-12-16); not seen in use. Severity low: rare, and messages
may show as read that were not.

A first build (2026-12-16) gave each new read state a generation, sent
on `Unread`. It was set aside: the generation also changed where nothing
went stale (a direct room settling as tracked, a join), and the UI paired
it, from `Unread`, with message ids from `RoomView`, which can come up
to `ViewEvery` (33 ms) later, so an old-log id could go out with the new
generation. This brief ties the stamp to the log and the account instead,
and carries it on the view the ids come from. The design was reviewed by
the spec-architect before this brief (verdict: sound with changes, all
taken here).

What the code does today, which the fix keeps:

- `restartRead` (recover.go's N3 step) forgets the room's R and its saved
  cursor; `resetReads` (another account: `changeIdentity` without
  `same`, and a sign-in as another user_id) forgets every tracked room's
  R and makes each direct room's again.
- Message ids are `message_id`s (§2.1): a leave and rejoin, an eviction
  (N37), the loss of `history`, a moved message, the middle trim, a
  direct room's watermark (N96) and a same-account change of user_id
  (N70) keep them meaning the same thing.
- The views are throttled (`viewChanged`, `ViewEvery`) and skipped when
  their sum is unchanged (`viewSum`); `syncUnread` sends at once. So the
  UI may get the new Unread before the new view, or the reverse: no
  order between them can be relied on.

NOTES N3's interim answer says the read cursor is kept across a restart;
the code and N96 forget it. This PR corrects N3 and adds the epoch rule.

## Reproducing test

These fail at the brief commit (they do not build: the API they use
comes with the fix). With the new fields stubbed and no logic, each fails
where shown:

- `TestN3_ReadOfOldLogDroppedAfterRestart`
  (`internal/client/saved_test.go`): a direct room `d` with messages 10
  and 11; its log starts over (`store.ResetRoom`, `restartRead`) and
  holds 3 and 4. The Unreads carry a nonzero `Epoch`, and the one after
  the restart `Reset` and another `Epoch`. `Read("ada", "d", 3, <old>)`
  does not move R or save; at the current epoch it moves R to 3 and saves
  `read ada d 3`. Today the old Read applies.
  ```
  saved_test.go:443: no Unread with an epoch before the restart: [...]
  ```
- `TestN3_QueuedReadsOfTwoEpochsNotMerged` (same file): after the
  restart, a Read of 11 at the old epoch and one of 3 at the new are
  queued before the session's turn, in either order; only the new one
  applies (`read ada d 3`, R 3). A merge of the two by the larger id
  would pair 11 with the new epoch.
  ```
  saved_test.go:504: new first false: saved [], R 0, want [read ada d 3], R 3
  ```
- `TestN3_MarkOfOldLogDropped` (`internal/client/mark_test.go`): the same
  room and restart. A mark of `d` at the old epoch is answered by a
  `Marked` with `Dropped` and no rooms, and saves nothing; at the current
  epoch it marks `d` to 4 and saves it. Then another account (`bob`,
  `resetReads`): `/read all` made as `ada` is dropped the same way; made
  as `bob`, it marks `d` and saves under bob.
  ```
  mark_test.go:225: the epoch did not change at the restart: 0
  ```
- `TestMarkDroppedSaysMarkAgain` (`internal/ui/markread_test.go`): after
  an Unread and a RoomView of the current room with `Epoch: 7`, `/read`
  asks with `User: "u-ada"` (the UI's `youID`) and `Epoch: 7`;
  `/read all` with `User`. A `Marked` with `Dropped` is said (F5).
  ```
  markread_test.go:426: asks [{ID:1 Room:dm All:false User: Epoch:0}], want {... User:u-ada Epoch:7}
  ```

Also in the brief commit, passing on today's behavior once it builds,
and to stay passing: TestReadAtDirectEpochAppliesWhenSettled
(`saved_test.go`): a Read, and in a second case a mark, made while a room
is direct and taken in the turn it settles as tracked, apply (the user's
decision on 2026-12-16: a settle keeps the epoch). The builder may
tighten these tests, never weaken them.

## Intended behavior

- **F1** The session keeps a log epoch for each room, from one counter
  of the process, shared by every session, that only grows, starting at
  1 (0 means none and never matches). Answered 2026-12-16, in the PR: a
  counter of the session started again at 1 in a new session, whose
  epochs could then match ones the UI still held. A room's epoch is the
  larger of the account epoch and the room's restart epoch (a map of
  restarted rooms, entries never deleted while the session runs; it
  may replace `st.restarted`). It
  changes only:
  - in `restartRead`: that room's restart epoch takes a new value;
  - in `resetReads`: the account epoch takes a new value (every room);
  - when a session starts: its account epoch is new (every room).

  Nothing else changes it: not a settle, a join, a leave and rejoin, an
  eviction, a reconnect as the same user_id, a same-account change of
  user_id (N70), or the loss of `history`. A room never seen has the
  account epoch. A tokenless guest's reconnect gives a new user_id,
  which is another account: every epoch changes (answered 2026-12-16).
- **F2** `Unread.Epoch` and `RoomView.Epoch` carry the room's epoch.
  `viewSum` includes it, so a view whose rows are unchanged is sent when
  the epoch changed.
- **F3** `Session.Read(user, room string, id store.LogID, epoch
  uint64)`. The session drops a Read whose epoch is not the room's
  current one, at its turn and in `saveTaken`; `readsAs` stays as a
  second check. The restart check in `applyRead` (an id above the new
  log's newest) goes. Queued Reads of a room are kept per epoch, or a
  Read of a newer epoch replaces an older one and an older one is
  ignored; Reads of the same epoch take the larger id.
- **F4** `MarkAsk` gets `User` (the user_id the UI acts as) and `Epoch`
  (the room's; unused with `All`). A mark is dropped whole when `User`
  is not the current account's (`readsAs`). A one-room mark of a room
  with a read state is dropped when `Epoch` is not the room's epoch; a
  room with no read state (just restarted, not settled) marks nothing
  and is answered as today, not `Dropped`. A dropped mark marks and
  saves nothing, and is answered by a `Marked` with the new field
  `Dropped` set and no rooms, after the turn's Unread events as now.
- **F5** The UI keeps each view's epoch with the items built from it
  (the pane's layout or view), and each Unread's epoch with the room's
  read state. It sends a Read, and updates its read state optimistically,
  only when the pane's view epoch equals the room's last Unread epoch;
  the Read and the mark of the current room send the pane's view epoch
  (the last Unread's when the pane has no view yet); `/read all` sends
  `User`. The optimistic update keeps the epoch. For the answer to the
  latest ask with `Dropped`, the status bar says, plain (not warning),
  exactly:

  ```text
  not marked: the room changed; mark it again
  ```

  for a room, and for `/read all`:

  ```text
  not marked: the rooms changed; mark them again
  ```

  An earlier ask's dropped answer says nothing, as other earlier answers.
- **F6** Nothing else changes: an answer that is not dropped is said as
  now (`marked read`, `marked read: N rooms on …`, `nothing unread`);
  a Read in a room whose log did not start over holds though its
  message moved to another room (TestReadHoldsAfterItsMessageMoved);
  Reads and marks made as a former user_id of the same account apply
  (N70); a Read or mark made while a room is direct applies after it
  settles as tracked.

## Code

- `internal/client/unread.go` (or a new `epoch.go`): the counter, the
  account and restart epochs, the room's epoch; `Unread.Epoch`;
  `Read`'s new argument and the queued Reads by epoch (`readReq`,
  `takeReads`, `sortedReads`); `MarkAsk.User` and `.Epoch`,
  `Marked.Dropped`, the check in `applyMarks`; the bumps in
  `restartRead` and `resetReads`.
- `internal/client/view.go`: `RoomView.Epoch`, set where the view is
  built, and in `viewSum`.
- `internal/client/saved.go`: `applyRead` and `saveTaken` check the
  epoch; the restart check and its comment go.
- `internal/client/doc.go`, where it describes Read or MarkAsk.
- `internal/ui/unread.go`, `internal/ui/pane.go` (or where the view's
  items are kept), `internal/ui/markread.go`: F5. `readHook` takes the
  epoch.
- Tests: the reproducing tests and the settle guard. Tests that compare
  whole Unread or RoomView values, or call `Read` with three arguments,
  change only to add the new field or argument (a helper that clears
  `Epoch` before comparing is fine), never to drop what they check.
  TestReadOfOldLogNotSavedAfterRestart pins the restart check this fix
  replaces: it becomes a test of the epoch (an old-log Read above the
  new log's newest is still dropped), not deleted. A test of the order
  of the Unread events of several rooms never assumes one: they come in
  map order; only "the Marked comes after the turn's Unreads" is
  checked.
- NOTES.md: N3's interim corrected (the read cursor is forgotten on a
  restart, N96) and the epoch rule added, with its tests in the Tracker
  row; N101 gets one line: a dropped Read saves nothing.
- docs/DESIGN.md §4.5: two or three sentences on the epoch, its two
  events, and that it travels on the view.
- README.md: the two dropped-mark lines among `/read`'s answers.
- docs/BACKLOG.md: the entry removed.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN3_ReadOfOldLogDroppedAfterRestart`, `TestN3_QueuedReadsOfTwoEpochsNotMerged`, `TestN3_MarkOfOldLogDropped` and `TestMarkDroppedSaysMarkAgain` fail at the brief commit and pass at HEAD, not weakened; TestReadAtDirectEpochAppliesWhenSettled passes | Reproducing test | test |
| C2 | The epoch changes at a restart (that room only) and at another account (every room, a direct room's state made again and a tracked room settled again); it stays across a settle, a join, a leave and rejoin, a reconnect, and a same-account change of user_id | F1 | test |
| C3 | A view of the same rows is sent again when only the epoch changed (fakeserver or view test) | F2 | test |
| C4 | A Read at an old epoch is dropped in `saveTaken` too; a Read as a former user_id of the same account at the room's epoch applies (N70) | F3, F6 | test |
| C5 | An old-log Read above the new log's newest is still dropped (the old test, through the epoch) | F3 | test |
| C6 | A one-room mark of a room with no read state is answered not Dropped and marks nothing; one at an old epoch of a room with a read state is Dropped; the Marked comes after the turn's Unreads | F4 | test |
| C7 | The UI sends no Read and makes no optimistic update while its pane's view epoch differs from the last Unread's, and reads once they match; the optimistic update keeps the epoch, so a second Read and a mark before the session's next Unread carry it | F5 | test |
| C8 | The two dropped-mark lines, exactly, for the latest ask only | F5 | test |
| C9 | TestReadHoldsAfterItsMessageMoved, TestSessionReadOfAnotherAccountNotSaved, TestN70_FormerUserIDReadsApply and the mark tests pass with only the new argument or field added | F6 | test |
| C10 | N3's interim corrected with the epoch rule, and its Tracker row names `TestN3_ReadOfOldLogDroppedAfterRestart`, `TestN3_QueuedReadsOfTwoEpochsNotMerged` and `TestN3_MarkOfOldLogDropped`; N101's line | Code | notes N3 |
| C11 | `make handcheck HC=handcheck/m2.4b.hc` passes unchanged: `/read` says `marked read` and the count clears, `/read all` says `marked read: N rooms on <server>` | F6 | hc m2.4b.hc |
| C12 | DESIGN §4.5 on the epoch; README's `/read` answers | Code | design; readme |

## Out of scope

- The other `/read` Bugs entries ("`/read` can end with no status
  message when its mark is dropped", "A command draft with a line break
  runs as its words joined"): their own fixes.
- A restart the client cannot detect (the new log's head at or above
  the checkpoint, N3's known limit): no epoch change, as today.
- Applying queued marks in `saveTaken` (today's behavior: they are not).
- Sending the server's read cursor (M3, `activity`).
- `ReadEdited`: it names message ids only, and a restart clears the
  edited mentions with the read state.
- The flaky `TestPasteTap` under a loaded `go test -race ./...`: not
  this branch's.

## Stop and ask

- An event not in F1's list that the builder finds makes drawn ids
  stale (or one in the list that does not): leave F1 as written and
  return the event and why.
- A path where the pane's items and the epoch it sends could come from
  different views: return it.
- Any other status text, or a warning style for the dropped mark.

# fix-edited-mention-gone-view: an edited mention is read from a gone log

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "An edited mention can be read from
a view of a log that has gone".

A message that an edit made mention you, at or below the read cursor `R`,
counts as unread until it is drawn (N99). `readCurrent`
(`internal/ui/unread.go`) looks for the id the room's last `Unread` names
(`Edited`) among the pane's items and, once it is drawn, sends
`Session.ReadEdited`. The room's log epoch (N3) gates the Reads above that
step, not the step itself. When a room's log starts over, or the
connection changes to another account, the `Unread` of the new epoch can
come before its view (views are throttled, `ViewEvery`, 33 ms). A message
of the old view with the same id then counts as drawn: the mention is
cleared though the message that mentions you was never on screen.

`ReadEdited` has the same gap on the session's side: it carries no epoch,
unlike `Read` and `MarkRead`. When the UI is behind the session, one made
from an old view and its old `Unread` can reach the session after the
room's new log has an edited mention at that id, and clears it.

Found by the second code review of fix/read-mark-generation (2026-12-16),
whose brief put `ReadEdited` out of scope; not seen in use. Severity low:
rare, and one mention shows as read that was not.

## Reproducing test

- `TestN99_EditedMentionWaitsForTheViewOfTheUnreadsEpoch`
  (`internal/ui/state_test.go`): one room, its edited message drawn in
  view throughout (checked at each step, so that the epoch is all that
  can hold the mention). The `Unread` and the view of an epoch come in
  both orders, and after a read at an earlier epoch. The mention stays
  until the two agree, and goes then.

  ```text
  the Unread at 2: edited mention left 0, want 1796371200000
  ```

- `TestN99_EditedReadOfOldLogDropped`
  (`internal/client/editedepoch_test.go`): a direct room whose log starts
  over and holds the same ids; message 3 is read, then edited to mention
  you. `ReadEdited` at the old epoch, or at 0, leaves the mention; at the
  room's epoch it clears it, also queued beside an old one in either
  order. It does not build at the brief commit (`ReadEdited` takes no
  epoch), so no test of `internal/client` runs there.

  ```text
  too many arguments in call to s.ReadEdited
  ```

## Intended behavior

- **F1** `readCurrent` reads an edited mention (sends `ReadEdited` and
  clears `edited` in the room's read state) only when the pane's view has
  the epoch of the room's last `Unread`: the check the Reads above it
  make (`sameEpoch`). Until then the mention stays, and it is read at the
  update that brings the other of the two, if it is drawn then, else at
  the first later update that draws it in view, as today.
- **F2** `Session.ReadEdited(room string, id store.LogID, epoch uint64)`:
  the UI sends the epoch of the view the message was drawn from. The
  session ignores a call with epoch 0, and at its turn drops, without a
  word, one whose epoch is not the room's. It takes no user_id: the epoch
  changes with the account, and a new user_id of the same account clears
  the edited mentions itself (N70, `recount`).
- **F3** Nothing else changes: up to 64 waiting ids per room (those of an
  old epoch take a place until the session's turn), a mention read once
  drawn at one epoch, `R`, the counts, `/read` and `m`.

The orders the events of a new epoch can come in, with the message drawn:

| The pane's view | The last `Unread` | The edited mention |
|---|---|---|
| old | old | read, sent with the old epoch; the session drops it if the room has moved on |
| old | new | stays |
| new | old | stays |
| new | new | read, sent with the new epoch |
| none yet | any | stays (nothing is drawn) |
| any | none (the account changed, or a new session) | none is held; nothing is read (as today) |

## Code

- `internal/ui/unread.go`: F1 in `readCurrent`; its N99 comment.
- `internal/client/unread.go`, `internal/client/session.go`: F2
  (`ReadEdited`, `editReq`, `takeEdited`, `syncUnread`). `readAsk` holds
  an id and an epoch already.
- `internal/client/doc.go`: the line on `ReadEdited`.
- Tests: the two reproducing tests. The calls of `ReadEdited` in
  `internal/client/bell_test.go` and `internal/client/cursor_test.go`
  gain the room's epoch (`harness.epoch`), and change in nothing else.
- NOTES.md: N99 and N3 say that `ReadEdited` carries the epoch; N99's
  Tests list and Tracker row name both tests.
- docs/DESIGN.md §4.5, "The log epoch (N3)": an edited mention drawn is
  gated and dropped as a Read is.
- docs/BACKLOG.md: the entry removed.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN99_EditedMentionWaitsForTheViewOfTheUnreadsEpoch` and `TestN99_EditedReadOfOldLogDropped` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The UI keeps the mention while the epochs differ, in both orders, and reads it once they agree | F1 | test |
| C3 | The session drops a `ReadEdited` at an old epoch or at 0, and applies one at the room's epoch, in either order | F2 | test |
| C4 | The other N99 tests, and TestServerCursorEditedMention, pass with only the new argument added | F3 | test |
| C5 | N99's text, Tests list and Tracker row name both tests; N3's text says `ReadEdited` carries the epoch | Code | notes N99 |
| C6 | docs/DESIGN.md §4.5 says how the epoch holds for an edited mention | Code | design |
| C7 | `make handcheck HC=handcheck/m2.2f4.hc` passes unchanged: mentions count, and go once their room is opened and they are drawn | F3 | hc m2.2f4.hc |

The bug itself has no hand check: it needs a log restart or a change of
account, an edit of the same message id and a view that comes late, within
33 ms, and the runner has no step for another user's edit.

## Out of scope

- The bell's `editedOffScreen` (`internal/ui/bell.go`): `Notify` carries
  no epoch, so in the same 33 ms an old message drawn at that id can keep
  the bell quiet. The mention still shows as unread after this fix.
- A view of the same epoch from before the edit: the `Unread` can come up
  to 33 ms before the view with the new text (longer while an editor has
  the terminal), and the mention is read from the message's old text. The
  new text then takes its place on screen where you are looking. The same
  holds for an edit made after a new user_id of the same account (N70).
- Where a room opens (`edited` as the message to select): it picks a
  place in the view and reads nothing.

## Stop and ask

- If an existing test has to change what it expects, other than the new
  argument.

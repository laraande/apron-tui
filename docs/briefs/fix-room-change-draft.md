# fix-room-change-draft: the room under the input changes without you

Agreed: 2026-12-15
Kind: fix

## Symptom

This fix closes two docs/BACKLOG.md Bugs entries, both found by reading
the code in the M2 code review (2026-12-15, `ui`):

- "A room that appears while you type takes the view and the draft"
  (severity high). Typing in the first room, without a key that moves
  (`Ctrl+K`, `Ctrl+N`/`Ctrl+P`, a number, the cursor), does not count
  as choosing it: `m.moved` stays false. When a room you join, or a
  second server's listing, sorts before it, `reorder`
  (`internal/ui/rooms.go`) makes the new first row current, and
  `swapDraft` (`internal/ui/input.go`) parks the half-typed text under
  the old room. The text vanishes from the input, and the rest of what
  you type, Enter included, goes to the new room. The same happens at
  start, when a second server lists after you began typing. A paste
  that opens the "paste N lines as a code block? y/N" question changes
  no draft until it is answered, so it does not count either.
  `editEndsFollow` (`internal/ui/signin.go`, B13) already treats a
  draft change as the user's choice, for `/add-server` only.
- "A draft or a paste goes to the wrong room when the room changes"
  (severity medium), two cases:
  - On a server without `rooms` that has learned no room yet, text
    typed in the placeholder pane and not sent is parked under the
    room-less ref (`roomRef{i, ""}`) when the first room is learned,
    and can never be reached again. N6 (B16, `sideRooms` in
    `internal/ui/events.go`) moves the posts and the input history to
    the first room, not the draft.
  - A paste's y/N question still open when its room goes (left, or
    removed by the server) inserts the paste into the new current
    room's draft (`internal/ui/paste.go`). Ctrl+C's quit question
    carries the paste too (`quit`, `internal/ui/outbox.go`), and gives
    it back on no.

The user's decisions, 2026-12-15: text typed where there is no room
follows the view to whichever room becomes current; a paste whose room
goes is dropped with a notice and its question closes at once; a paste
that asks counts as choosing the room, as typing does.

## Reproducing test

Four tests in `internal/ui/roomchange_test.go` fail at the brief commit:

- `TestTypingKeepsRoomWhenRoomSortsFirst`: in the rooms' shell
  (`inputShell`), with no key that moves, types `hel` in the first
  room (the dm), joins `aardvark`, which sorts first, types `lo` and
  Enter. It expects the dm still current with `hel` in its input after
  the join, and one post, `hello`, to the dm.

  ```
  roomchange_test.go:28: after the join: current {0 aa}, draft ""; want {0 dm}, "hel"
  ```

- `TestN6_RoomlessDraftMovesToFirstRoom`: one server without `rooms`;
  types `half` in the placeholder pane, then a message in `lobby`
  arrives. It expects `lobby` current with `half` in its input.

  ```
  roomchange_test.go:52: lobby's draft "", want "half"; parked map[{0 }:{[104 97 108 102] 0}]
  ```

- `TestPasteQuestionKeepsRoomWhenRoomSortsFirst`: a 25-line paste in
  the first room opens the question; `aardvark` is joined. It expects
  the first room still current.

  ```
  roomchange_test.go:68: current {0 aa}, want {0 dm}
  ```

- `TestPasteDroppedWhenItsRoomGoes`: in `general`, chosen by a key, a
  25-line paste opens the question; the server reports `general` left.
  It expects the question closed, nothing in the new current room's
  input even after `y`, and the notice
  `paste dropped: its room is gone`.

  ```
  roomchange_test.go:87: the question is still open: true
  ```

Each case reaches the code under test: the first and third never press
a key that moves, so `m.moved` is false until the fix's change; the
second sends nothing, so the draft is the only thing left under the
room-less ref; the fourth's room goes while the question is on top.
The builder may tighten them, never weaken them.

## Intended behavior

- **F1** A key or a paste that changes the draft of a room in view
  (typed or deleted text, a recalled line, a send or a command run,
  which empty it) chooses that room, as a key that moves does
  (`m.moved`). So does a paste that opens the code-block question. A
  key that changes nothing (an arrow at the end of the input) does not
  count. From then on a room that is joined, listed or restored and
  sorts first never takes the view, and the room is saved as
  `active_room`, as for any room the user chose (DESIGN 8.4).
- **F2** Where there is no room (a placeholder pane, before any room is
  listed or learned), typing does not choose anything. When the view
  then moves to a room on its own, the draft typed there goes with it:
  the new current room's input holds it, with its cursor. This holds
  for the N6 case (the first room a server without `rooms` learns) and
  for a first listing at start, whichever server lists first.
- **F3** When the room of an open paste question goes, the question
  closes at once, the paste is dropped, nothing is inserted anywhere,
  and the status bar says:

  ```text
  paste dropped: its room is gone
  ```

  When Ctrl+C's quit question is open over such a paste, the quit
  question stays open, without the paste's dim preview, and its no
  brings no paste question back.
- **F4** Nothing else changes: a key that moves, a current room that
  goes (the first row becomes current), the `/add-server` follow (B8,
  B11, B13), decision 4B (a room made current on its own is not read
  until input), and drafts kept per room as today.

## Code

- `internal/ui/shell.go` (`Update`, beside `editEndsFollow`),
  `internal/ui/signin.go` or `internal/ui/rooms.go`: set `m.moved` on a
  draft change in a room (F1).
- `internal/ui/paste.go`: the paste that asks counts (F1); the
  question keeps its room and closes when it goes (F3);
  `internal/ui/outbox.go` (`quit`) for the quit question over it.
- `internal/ui/input.go` (`swapDraft`) or `internal/ui/events.go`
  (`sideRooms`): a draft typed where there is no room goes with the
  view (F2). How is the builder's choice.
- docs/DESIGN.md 8.4 (what counts as the user's move, the room-less
  draft) and 8.3 (the paste question when its room goes).
- NOTES.md N6: the draft moves too, with
  `TestN6_RoomlessDraftMovesToFirstRoom` in its text and its Tracker
  row, in the PR's `docs(notes)` commit.
- Tests: the reproducing tests; any existing test that pins the old
  behavior (typing that leaves `m.moved` false) changes only as the
  standing rule says.
- docs/BACKLOG.md: both Bugs entries are removed in the fix's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The four reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Each draft change chooses the room: typed text, Backspace, a recalled line, a send, a command run; a second server listing first after typing does not take the view | F1 | test |
| C3 | A key that leaves the draft as it was (an arrow at the end, Esc in input mode) does not choose the room: a room joined then that sorts first still takes the view | F1 | test |
| C4 | Typing in a room before the last run's `active_room` is listed keeps the typed-in room current, and that room is saved as `active_room` | F1 | test |
| C5 | Two servers, the first without `rooms` and roomless, typing in its placeholder: when the second server lists first, the draft is in that room's input; when the first learns a room first, in that one | F2 | test |
| C6 | N6: the placeholder draft goes with the posts and the input history to the first room learned; the NOTES N6 entry and its Tracker row name `TestN6_RoomlessDraftMovesToFirstRoom` | F2 | notes N6 |
| C7 | The quit question over a paste whose room goes: stays open, no preview; no brings no paste question back, nothing is inserted | F3 | test |
| C8 | A paste question whose room stays (no room change) inserts as today on y and on n | F4 | test |
| C9 | `TestN62_AddServerFollowsOnlyFirstList` and the other `/add-server` follow tests pass unchanged | F4 | test |
| C10 | A scenario `handcheck/room-change-draft.hc`: me in General and Random, `type hel` in the first room, then `room "Aardvark" by ada with me`; see the Aardvark row, the header still on the first room and `hel` in the input; `type lo`, `key enter`; the message `hello` shows in that room, not in Aardvark | F1 | hc room-change-draft.hc |
| C11 | Both Bugs entries are gone from docs/BACKLOG.md | Code | test |
| C12 | DESIGN 8.3 and 8.4 state the rules of F1 to F3 | Code | design |

## Out of scope

- The draft parked under a room that is left (not the placeholder):
  where it goes is not this fix.
- Other Bugs entries in `internal/ui`, among them "Return sent as
  `\r\n` in the switcher or history popup adds a line break".
- A hand-check scenario for F3: the runner has no step that leaves a
  room for you; the test covers it.

## Stop and ask

- If counting a draft change as a move changes what an existing test
  pins for a reason other than the old rule (a saved `active_room`, a
  read mark, the `/add-server` follow).
- If the room-less draft and a draft already parked in the room the
  view moves to would both have to be kept: how to join them is the
  user's choice.
- If the notice does not fit the status bar at 80 columns beside the
  mode and the key hints.

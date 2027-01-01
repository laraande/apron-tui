# fix-newer-row-hides-selection: a selected row stands above the newer row

Agreed: 2027-01-01 (planner)
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The newer-messages row can hide the
selected row until the next update". Severity: low. Found by a random test in
the review of #784's merge with main, 2026-12-30.

Scrolled back in selection mode with newer messages below, `j` can put the
selected row on the pane's last row, where `↓ 3 newer messages · G` is drawn
over it. No `▶` is in view, or a taller message lacks its last line, until
something else settles the view. With a running upload's row selected, the
status bar offers `d cancel` for a row that is not on the screen.

The cause, confirmed: `settle` (`internal/ui/select.go`) moves the view one row
down for the newer row only where `top < maxTop`. `viewLayout` gives it a cached
window that need hold only a page below the old view (`covers`), so after `j`
the view can end where that window ends, short of the room's end: `top` is
`maxTop`, and the row is not moved. Drawing then lays out a longer window, and
the newer row covers the last row. In 6000 random rooms this was the only
cause: laying the window out again there removed all 332 cases.

## Reproducing test

Both in `internal/ui/newerrow_test.go`, and both fail at the brief commit.

- `TestNewerRowLeavesTheSelectedRow`: one `j` from the top of a room, in three
  rooms: onto a message of one line, onto one as tall as the pane less its
  header (its last line is hidden), and onto a running upload's row. The mark is
  in view, and settling again changes nothing on the screen.
- `TestNewerRowLeavesTheSelectedRowProperty`: the same after each of 30 random
  `j`, `k`, `Space` and `b` in random rooms, wherever the newer row shows. It
  fails itself if fewer than 1000 such views came up.

```
newerrow_test.go:52: j: no ▶ in view:
    Example Chat  │ ▏ m0-7
    chat.example  │
    1 #general    │ alice  08:01
    ↓ 1 more      │                                  ↓ 3 newer messages · G
```

## Intended behavior

- **F1** After a key that moves the selection, the newer row covers no row of
  the selected message where the message and the newer row fit in the pane
  together: the view goes one row further down, at once, as it does today
  after the next update (planner, 2027-01-01). The rows above the room's first
  message (the day, and the "new messages" divider) do not count: where they
  and the message do not fit but the message does, they scroll off, as many
  rows as it takes (planner, 2027-01-01).
- **F2** The next update, with nothing changed, moves nothing.
- **F3** Unchanged: a message as tall as the pane or taller, whose last row the
  newer row may cover; a view at the room's end, which has no newer row; the row
  that an unfold holds in place (`foldBack`, `stay`) until the view moves; and a
  page's view, which goes one row down only where the newer row would cover its
  only marked row.
- **F4** A key lays out at most one window more than today, and only where the
  view ends where the window does and the room goes on. It never lays out the
  room (DESIGN 8.6).

## Code

- `internal/ui/select.go`, `settle`: where the view ends at the window's end and
  the room goes on (`c.end < len(items)`), keep the top row (`setTop`), lay the
  window out again around it, and take `top`, `maxTop` and the selected rows
  from the new window before the one-row move. All that follows in `settle`
  (`setTop`, `atBottom`, `sawRows`) uses the new window. `storeView` lays out
  the same longer window in the same way: one helper for both, if it stays
  simpler.
- The page's branch just above has the same `top < maxTop`. If a test can reach
  it at a window's end (a message that comes, then a page key, or the other way
  round), it gets the same treatment; if none can, a comment says why.
- `docs/backlog/bugs/the-newer-row-can-hide-the-selected-row.md` goes.
- `docs/backlog/bugs/a-message-moves-a-paged-view-on-an-upload-row.md` stays;
  its Fix gets the user's decision of 2027-01-01: where the new message pushes
  the upload's row out of view, the selection goes to a message in view, as
  `settle` does for a row that went (`carried`). Also that the fix needs
  `settle` as well as `keepSel`, which alone would scroll back to the row.
- DESIGN 8.5 and 8.6, and the guide: only if the fix makes a sentence false.
- NOTES.md: no spec question.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestNewerRowLeavesTheSelectedRow` and `TestNewerRowLeavesTheSelectedRowProperty` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Settling again changes nothing on the screen, in both tests | F2 | test |
| C3 | The page's branch at a window's end: a test that reaches it and keeps the mark in view, or a comment that says why none can, with the property test bringing messages between its keys too | F1; F3 | test |
| C4 | A message as tall as the pane, and a row held after an unfold, each with a newer row at a window's end, stay where they are today | F3 | test |
| C5 | `TestSelectionBigRoomBounded` passes unchanged, and in such a room, with newer messages, a `j` that lays the window out again stays within its bound | F4 | test |
| C6 | A new scenario: in a screen of 6 rows, with newer messages below, `j` onto a one-line message after a long one shows it with `▶` above the newer row | F1 | hc fix-newer-row-hides-selection.hc |
| C7 | The entry is gone, and the other entry has the decision | F1 | design |
| C8 | The room's first message under the "new messages" divider, with newer messages below: all of it stands above the newer row, and in a pane of 4 rows its mark is in view | F1 | test |
| C9 | The room's first message, held after an unfold, with the separator above it just filling the pane: its header keeps its screen row when newer messages come | F3 | test |

## Out of scope

- "A message that comes moves a view that Space left on an upload's row":
  another fix, later.
- How the newer row counts, looks and acts, and what a page selects.

## Stop and ask

- A case where the mark can be kept in view only by moving the view more than
  one row (but for the rows above the first message, F1), or by changing what
  is selected.
- More than about 60 lines of product code, comments included.

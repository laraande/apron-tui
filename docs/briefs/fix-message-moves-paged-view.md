# fix-message-moves-paged-view: a message slides the text a page shows

Agreed: 2027-01-01
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A message that comes moves a view that
Space left on an upload's row". Severity: low. Found by a random test in the
review of #784's merge with main, 2026-12-30.

An upload whose message is not loaded has its row, running or failed, at the
room's bottom, below every message. So has an unsent post or command of yours.
Where `Space` or `b` left the view off the bottom with such a row selected, a
message that comes goes above the row, and the row keeps its place on the
screen: the text being read above it slides up, by 2 to 10 rows, and can be
gone at once. A page's view is to stay (DESIGN 8.6).

The cause is in three places, each enough by itself:

- `keepSel` (`internal/ui/paging.go`) anchors the view on the selected row.
- `viewLayout` (`internal/ui/select.go`) moves the view to a selected row that
  the window laid out around the anchor does not hold, as with a message of
  several panes.
- `settle` (`internal/ui/select.go`) scrolls to a selected row that has no `▶`
  in the page's view.

The Bugs entry names the first and the last. A trial that changed only those
two still moved the view in 165 of 10750 random cases, all by `viewLayout`.

## Reproducing test

All in `internal/ui/pagedrow_test.go`, and all fail at the brief commit:

- `TestPagedViewStaysOnUploadRow`: `Space` from the top of a room onto an
  upload's row, then a message: a running row that stays in view, a running
  and a failed one that leave it, and a message of several panes. The rows
  above the upload's stay, a `▶` is in view, and the next update moves nothing.
  Where the row left, a message is selected.
- `TestPagedViewStaysOnUploadRowProperty`: the same in 600 random rooms, with
  `Space`, `b` and a message after each page that ends on such a row. It fails
  itself if fewer than 500 did.
- `TestPagedViewStaysOnUnsentPost`: the same with a failed post of yours.

```
pagedrow_test.go: a message came: the view moves:
      m1-1
      m1-2
      m1-3
      m1-4
    then
    ▏ new
    ▏ new
    ▏ new
    ▏ new

    ▶ ↑ shot.png  1 of 820 B
```

## Intended behavior

- **F1** While a page's view holds (`paneView.paged`) off the bottom with a row
  selected that stands at the room's bottom (an upload's, running or failed, or
  an unsent post's or command's), a new view of the room keeps the top row of
  the pane where it is. What comes above the selected row pushes that row down,
  not the text up (user, 2027-01-01, in the Bugs entry).
- **F2** Where the selected row still has a `▶` in view, it stays selected.
  Where it has none, the selection goes to the message that a page to this view
  selects (`pageSel`). For an upload's row (user, 2027-01-01, in the Bugs
  entry); for an unsent post's or command's too (user, 2027-01-01).
- **F3** The page's view holds on for the row that F2 selects: the next update
  moves nothing, nor does the next message.
- **F4** The selection of F2 came by itself, and is marked so (`cameSel`,
  `cameAt`), as where a selected row went. Where F2 or F5 selects another
  upload's or unsent row, a `d` just after does nothing (`discardHeld`), nor
  does an `Enter` that would try an unsent one again. On a message both do as
  today: `d` asks first and `Enter` opens the menu (planner, 2027-01-01).
- **F5** Where the message that comes is the upload's own, and its row moves
  under that message, the top row stays as in F1. The row that takes the
  selected one's place is selected if it has a `▶` in view, as today, else F2
  (planner, 2027-01-01). Where the pane's top row itself is the one that moves,
  there is no row to keep, and the view starts near it.
- **F6** Unchanged: where the newer row would cover the only `▶`, the view goes
  one row down (DESIGN 8.6's exception, in `settle`); a pane at its bottom,
  which follows; a view that no page left (after `j`, `k` or a tap), which keeps
  the selected row in place; a selected message, gap or older row; the view
  under the reaction picker; and a resize.
- **F7** DESIGN 8.6 says F1, F2, F8 and F9 in a few sentences.
- **F8** While the menu of the selected row is open, the row keeps its place on
  the screen and its selection, and the menu stays open, as today: a menu does
  not close under the user's finger (planner, 2027-01-01).
- **F9** Where the pane's top row is of an item that goes with the new view: a
  sent post's row gives its place to its message, the same line of text on top,
  whether or not the selected row moves under that message too. For any other
  (a message that left the room), the selected row keeps its place, as today
  (planner, 2027-01-01).
- **F10** All of it also holds under an overlay (the help) that hides a
  refusal's box: once it closes, the top row is the one from before (planner,
  2027-01-01).

No path here waits, asks or reads keys anew: the fix places the view when a
room's view arrives, so there are no state tables.

## Code

- `internal/ui/paging.go`, `keepSel`: a case for F1 before the anchor is taken.
  `holdUploadRows` (`internal/ui/uploadrow.go`) keeps the top row already, also
  where the top row is an upload's that goes. A trial called it there, then laid
  out with `layoutAtAnchor` and chose the selection at once, before anything
  calls `viewLayout`: that passed the three tests and the package's, with no
  change to `settle` or `viewLayout`. The rows of F1 have a key at or past
  `postBase` (`bottomRow`).
- `internal/ui/select.go`: only if the trial's way does not do.
- `docs/DESIGN.md`, 8.6 (F7). `docs/GUIDE.md`: only if the fix makes a sentence
  false.
- `docs/backlog/bugs/a-message-moves-a-paged-view-on-an-upload-row.md` goes.
- NOTES.md: no spec question.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestPagedViewStaysOnUploadRow`, `TestPagedViewStaysOnUploadRowProperty` and `TestPagedViewStaysOnUnsentPost` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | After the row left the view, a message in view is selected, and a second message that comes moves nothing either | F2; F3 | test |
| C3 | Where the selection goes to another upload's row by itself (C4's second row), a `d` at once cancels nothing, and one after `discardWait` cancels that upload | F4 | test |
| C4 | The upload's own message comes, with text above the row: the text stays, a `▶` is in view, and the next update moves nothing; once with a second upload's row in view to take its place, once with none | F5 | test |
| C5 | An upload's row selected with `j`, not by a page, keeps its screen row when a message comes, as today | F6 | test |
| C6 | Every existing test of `internal/ui` passes unchanged, its goldens among them | F6 | test |
| C7 | In a room of 3000 messages, a message that comes to a page's view on an upload's row lays out windows, never the room (`TestSelectionBigRoomBounded`'s bound) | F1 | test |
| C8 | `Space` and `b` past tall messages are as before | F6 | hc handcheck/fix-space-skips-tall-lines.hc |
| C9 | A failed upload's row, its menu and `d` are as before | F6 | hc handcheck/m4.2a7.hc |
| C10 | DESIGN 8.6 says F1, F2, F8 and F9; the Bugs entry's file is gone | F7 | design |
| C11 | A message comes while the menu of an upload's or unsent row is open: the menu, the selection and the row's place stay | F8 | test |
| C12 | A sent post's row is the top item and its message comes: the text stays, once with uploads of other messages and once with the selected row the post's own upload | F9 | test |
| C13 | The top item is a message that leaves the room: the selected row keeps its place | F9 | test |
| C14 | A message comes under the help, over a pane with a refusal's box: after the help closes, the top row is as before | F10 | test |
| C15 | `Space` stops on an unsent post's row held by the rate limit, a message from another user comes, and the text above stays | F1 | hc handcheck/fix-message-moves-paged-view.hc |

## Out of scope

- Rows that grow or shrink in a page's view for another reason (a picture
  shown, a failed upload's words), and what the newer row counts.
- An unsent post that is sent while its own row is the selected one.
- A scenario with an upload's row: aprond loads an upload's message at once, so
  its row is not at the bottom there. The tests draw the screen instead.

## Stop and ask

- Any change to an existing test or golden.
- A selected message (not a row of F1) that would lose the selection.
- More than about 90 lines of product code, comments included.

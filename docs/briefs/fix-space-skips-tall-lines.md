# fix-space-skips-tall-lines: `Space` skips lines, and `b` gets stuck

Agreed: 2026-12-30 (planner)
Kind: fix

## Symptom

Closes "`Space` can skip lines of a tall message" (docs/BACKLOG.md, Bugs).
Severity low.

In selection mode `page` (`internal/ui/select.go`) moves the view by the
pane's rows less two and selects the first message that starts there.
`settle` then scrolls on (`showRows`) until all of that message shows. When
the message does not fit in what is left of the page, that moves the view
down past rows that were never on the screen.

`b` runs the same code. There the same scroll takes back what the key moved:
with a message that starts in the page above and does not fit there, the view
goes back to where it was, and every further `b` does the same. So `b` cannot
get past it at all; only `k` or `g` can. The entry asked whether `b` has the
fault: it skips nothing, but this is worse. In a trial over 3,000 random rooms
`b` got stuck in 1,462.

Reachable in ordinary use: two messages in a row that are together taller
than the pane, so most often on a phone.

## Reproducing test

In `internal/ui/pagekeys_test.go`, these fail at the brief commit:

- `TestPageDownShowsStartOfTallMessage`: the entry's room (1, 13, 10 and 1
  lines, a pane of 13 rows). After `g`, `Space` shows from line 13 of the
  second message; it must show from line 7, with the third one selected.
- `TestPageUpPassesTallMessage`: from the newest message `b` must reach the
  oldest line, each press moving the view; today the second press moves
  nothing.
- `TestPageKeysProperty`: 300 random rooms in panes of 4 rows and more, some
  with messages that came meanwhile (the newer row covers a row) and with the
  rows of running uploads. `Space` down and `b` up put every line on the
  screen, each press moves the view, and a `▶` shows after each.

They read the drawn screen only. The builder may tighten them, never weaken
them.

## Intended behavior

- **F1** `Space` and `PgDn` in selection mode never move the view past a row
  that was not on the screen; a row under the newer row (`↓ 2 newer messages`)
  was not. The view moves the pane's rows less two, as DESIGN 8.6 says, and
  stays there: selecting a message does not scroll it further
  (planner, 2026-12-30).
- **F2** `b` and `PgUp` do the same upwards, so every press moves the view
  until the oldest row shows (planner, 2026-12-30: the entry asks for the
  same for `b`, and it is the same code).
- **F3** The selection goes to the first message that starts in the new view,
  as today, also when only its start fits. The next `Space` reads on through
  it (planner, 2026-12-30: DESIGN and `page` say so already; the entry's other
  way, keeping the selection on the message being read, scrolls back to that
  one's start where it fits the pane).
- **F4** The selected message always has a row with `▶` in view, one that the
  newer row does not cover. A header row has none: a message of which only
  the header would show is not selected; the one above it, whose rows are in
  view, is, and the view does not scroll back to its start. Where no message
  would have such a row in view (a day separator in a short pane), the view
  moves less, by as few rows as give one; where that would leave it in place
  (F2), more, by as few rows as give one, at most a pane's height past where
  it was, and past no row not seen but a blank one. Where none has one near
  (inside a command's echo taller than the pane, or among upload rows in a
  pane of a few rows), F1 and F2 win: the view moves the page and shows no `▶`
  (planner, 2026-12-30).
- **F5** The view stays so until the selection or the view moves or the pane's
  size changes, as `stayRow` holds a header today: a message that comes, or an
  upload's row, does not scroll it. One exception, as today: where the newer
  row that comes would cover the only row with `▶`, the view moves down one
  row. After a resize `settle` shows the selected message, as today
  (planner, 2026-12-30).
- **F6** At the pane's bottom all is as today: `Space` that reaches the newest
  row selects the newest message, the pane follows, and the rows of uploads
  after it show (`docs/briefs/M4.2a6.md`, B12). So are `j`, `k`, `g`, `G` and
  a tap: they show all of the message they select. One exception (planner,
  2026-12-30): where the newer row covers a row not read, the newest row is
  right under it and uploads' rows after that would push the unread one out,
  `Space` stops where both show, and the uploads show one `Space` later (F1).
- **F7** DESIGN 8.6 says F1 to F4 in a few sentences.
- **F8** The newest message counts as drawn, so that the room is read (N97),
  once a row of it other than its author line and a reply's quoted line (`↪`)
  is in view, in every mode: F1 can leave those alone on the last rows. In a
  pane of one row the author line and the quoted line count, as before (user,
  2026-12-30). The same holds for an edited message that mentions you (N99)
  (user, 2026-12-30).
- **F9** When the selected row goes while a page's view holds (a gap row that
  its page filled), the view holds for the row that is selected in its place,
  as F5 says: it does not scroll at that update nor at a later one (planner,
  2026-12-30).

A pane of fewer than 4 rows is as the code gives it: no promise.

No path here waits, asks or has work in flight, so there are no state tables.

## Code

- `internal/ui/select.go`: `page` (which message, how far), `settle` (its
  `held` case, F5) and `scroll`, whose deferred `letGo`
  (`internal/ui/previews.go`) clears `m.pv.stay` after `page` ran: what `page`
  holds must be set after it. `settle`'s `held` lets go when the message's
  first row is above the view, which F4 must not. A trial with `stayRow` and a
  search over the view's rows passed the three tests and the package's.
- `internal/ui/pane.go` (which rows take the `▶`), `internal/ui/commandline.go`
  (a cancelled command line gives the page's view back) and
  `internal/ui/unread.go` (`drawn`, F8); `internal/ui/paging.go` (`keepSel`
  keeps the top row while a page's view holds, F9).
- `docs/DESIGN.md`, 8.6 (F7) and 4.5 (F8); `NOTES.md`, N97 (F8).
  `docs/GUIDE.md` says nothing on paging the messages in selection mode; its
  two sentences on when a room and an edited mention are read say F8.
- The entry's file under `docs/backlog/bugs/` is deleted.
- Tests: the reproducing tests; C3 to C6. No existing test or golden needs to
  change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The three reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `TestPageKeysProperty` checks both directions with messages that came meanwhile and with upload rows | F1 | test |
| C3 | `PgDn` and `PgUp` in selection mode give the same screens as `Space` and `b` in the room of `TestPageUpPassesTallMessage` | F2 | test |
| C4 | Only a header would show at the view's end, and separately only the newer row would cover the first marked row: the message above stays selected, its `▶` in view, and the view has moved the full page | F4 | test |
| C5 | After a `Space` that shows only a message's start: a message that comes, and an upload's row that comes, leave the same text rows in view (but the last, for the newer row); where that one is the only row with `▶`, the view moves one row and it shows; a resize shows the selected message as today | F5 | test |
| C6 | After the same `Space`, `j` then `k` shows all of the message where it fits; `Space` on into the bottom selects the newest and follows a message that comes | F6 | test |
| C7 | Every existing test of `internal/ui` passes unchanged, its goldens among them | F6 | test |
| C8 | `handcheck/fix-space-skips-tall-lines.hc`, new: messages of numbered lines, two in a row that together are taller than the pane; `Space` shows the lines that follow, `b` goes back to the first | F1 | hc handcheck/fix-space-skips-tall-lines.hc |
| C9 | After each `Space` and `b` of the property test, off the bottom, the selected message is the first one that starts in the view and has a marked row there, else the one whose rows are in view | F3 | test |
| C10 | DESIGN 8.6 says F1 to F4; the BACKLOG entry's file is deleted | F7 | by-hand read the diff |
| C11 | With only the author line of the newest message in view, or that and its quoted line, the room stays unread; with a row of its own text, it is read; `TestN97_ReadOnlyWhenNewestDrawn` passes unchanged | F8 | test |
| C12 | `Space` onto a gap row whose page then fills it: the view does not scroll at the fill nor at the next update | F9 | test |

## Out of scope

- How far `Space` and `b` move, and the two lines that stay, but for F4.
- The wheel, taps, `j`, `k`, `g`, `G`, and paging from the input.
- Lists, menus and the text view, which page with code of their own.

## Stop and ask

- Any change to an existing test or golden.
- Any change to what `Space` does at the pane's bottom, but for F6's
  exception.

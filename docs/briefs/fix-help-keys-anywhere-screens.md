# fix-help-keys-anywhere-screens: keys listed as "Anywhere" that some screens ignore

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Help lists keys under "Anywhere"
that some screens ignore". Found by the M2 code review (2026-12-15,
`ui`), by reading the code. Severity: low; the key does nothing, and
`Esc` then the key again works. The worst case is the phone: a garbled
screen cannot be redrawn while a menu is up.

The help lists `Ctrl+L` (redraw), `Ctrl+T` (reconnect), `Ctrl+K` (the
switcher), `Shift+Up`/`Shift+Down` and `PgUp`/`PgDn` (scroll the pane)
under "Anywhere". Three screens ignore some of them:

- **Menus.** `menuKey` (`internal/ui/mute.go`) handles the mute menu
  (`m` in ROOMS), the status menu (`s` on a server heading) and the
  pause menu (`p` in the Preferences). It takes only `Ctrl+C` and
  `Ctrl+Y` of the anywhere keys, so `Ctrl+L`, `Ctrl+T` and `Ctrl+K` do
  nothing. The switcher, the history popup and the view all run
  `Ctrl+L` and `Ctrl+T`.
- **The input-history popup.** `historyKey`
  (`internal/ui/history_popup.go`) runs `Ctrl+C`, `Ctrl+L`, `Ctrl+T` and
  `Ctrl+Y`, but `Ctrl+K` does nothing. In the help, the Preferences and
  the server panel, `Ctrl+K` puts the switcher in the overlay's place.
- **The sidebar cursor (ROOMS).** `do` (`internal/ui/keymap.go`, the
  `actScrollUp, actScrollDown, actPageUp, actPageDown, actTop,
  actBottom` case) skips the scroll keys when `m.inRooms()`, so
  `Shift+Up`/`Down` and `PgUp`/`PgDn` do nothing there. The same guard
  keeps them from moving the selection under the help opened from ROOMS
  (TestCursorHelpKeepsSelection, the code review's finding), which stays.

The user decided both open choices on 2026-12-19: `Ctrl+K` in the
history popup and in a menu opens the switcher, and the scroll keys in
ROOMS scroll the pane.

## Reproducing test

`TestMenuKeysAnywhere`, `TestHistoryPopupCtrlKSwitcher` and
`TestCursorScrollsPane` (`internal/ui/anywhere_test.go`) fail at the
brief commit:

```
anywhere_test.go:46: Ctrl+L: redraw false, menu &{...}, stack INSERT>SELECT>ROOMS
anywhere_test.go:50: Ctrl+T: asked [], menu &{...}, stack INSERT>SELECT>ROOMS
anywhere_test.go:54: Ctrl+K: menu &{...}, stack INSERT>SELECT>ROOMS (want INSERT>SELECT>ROOMS>SWITCH), sent []
anywhere_test.go:73: Ctrl+K: stack INSERT>HISTORY, draft "my draft" at 7, sent []
anywhere_test.go:101: selection {...} at {...}+3, want {...} at {...}-1 (as in selection mode)
```

`TestMenuKeysAnywhere` opens each of the three menus in turn (mute in
ROOMS, status on server 0's heading, pause over the Preferences) and
presses `Ctrl+L` (wants the `tea.ClearScreen` command, the menu still
open, the stack unchanged), `Ctrl+T` (wants the reconnect hook asked for
servers 0 and 1, the menu still open), then `Ctrl+K` (wants the menu
closed, nothing sent, and the switcher open: over ROOMS for the mute and
status menus, in the Preferences' place for the pause menu, as `Ctrl+K`
from the Preferences does).

`TestHistoryPopupCtrlKSwitcher` types a draft, moves the cursor, opens
the popup with `Ctrl+R`, types a query and presses `Ctrl+K`: it wants
`INSERT>SWITCH`, the draft and its cursor as they were, and nothing
sent; `Esc` then leaves the input with the draft.

`TestCursorScrollsPane` puts the selection three rows up, then opens
ROOMS and moves its cursor to another room (`left`, `j`), and presses
each scroll key. It wants the stack still `INSERT>SELECT>ROOMS`, the
cursor on the same room, and the pane's selection and anchor the same
as the same key gives in selection mode from the same start. The cursor
is moved off the current room so that a fix which moves the cursor, or
switches room, is caught.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** In any menu (mute, status, pause), `Ctrl+L` redraws and
  `Ctrl+T` asks every server to reconnect now, as anywhere; the menu
  stays open with its `▶` where it was.
- **F2** In any menu, `Ctrl+K` closes the menu, sending nothing, then
  does what `Ctrl+K` does on the screen under it: the switcher opens
  over ROOMS (mute and status menus), or in the Preferences' place
  (pause menu).
- **F3** In the input-history popup, `Ctrl+K` closes the popup, the
  draft and its cursor as they were (as `Esc` leaves them), and opens
  the switcher in its place.
- **F4** In ROOMS, `Shift+Up`/`Shift+Down` and `PgUp`/`PgDn` scroll the
  pane exactly as in selection mode (the selection and the view move,
  a gap or older row reached loads as it does there); the stack stays
  `INSERT>SELECT>ROOMS`, and the cursor stays on its row. Under the
  help opened from ROOMS they still do nothing
  (TestCursorHelpKeepsSelection unchanged).
- **F5** Nothing else changes: the other anywhere keys a menu or the
  history popup ignores today (`F1`–`F3`, `Ctrl+N`/`Ctrl+P` outside
  the popup's own moves, `Alt+1`–`Alt+9`, the scroll keys) keep doing
  nothing there. No status-bar text and no help text changes: the help
  already lists these keys.
- **F6** docs/DESIGN.md says so: §8.2's mode table (the Input history
  row, and the menus where they are described) and §8.4's sidebar
  cursor paragraph name the new keys; comments on `menuKey`,
  `historyKey` and the scroll case in `do` match.

## Code

- `internal/ui/mute.go`: `menuKey` runs `actRedraw` and `actReconnect`
  through `do`, and on `Ctrl+K` closes the menu, then hands the key to
  the screen under it (F1, F2).
- `internal/ui/history_popup.go`: `historyKey` handles `actSwitcher` as
  `helpKey` does (F3).
- `internal/ui/keymap.go`: the scroll case in `do` skips only under the
  help opened from ROOMS, not in ROOMS itself (F4).
- `docs/DESIGN.md` §8.2, §8.4 (F6).
- Tests: the three reproducing tests. `TestCursorKeys`
  (`internal/ui/cursor_test.go`, the line "the pane's extras do
  nothing") changes: `space` stays a no-op there, `shift+up` and `pgup`
  move to the new behavior. The comment on the `shift+up` row of
  `TestLookup` (`internal/ui/bindings_test.go`, "the shell ignores it
  in ROOMS") changes with it.
- `handcheck/help-keys-anywhere.hc`: a new scenario (C8).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMenuKeysAnywhere`, `TestHistoryPopupCtrlKSwitcher` and `TestCursorScrollsPane` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Ctrl+L and Ctrl+T in each of the three menus: redraw, reconnect asked, menu open, `▶` kept | F1 | test |
| C3 | Ctrl+K in each menu: closed, nothing sent, the switcher over ROOMS or in the Preferences' place; Esc from that switcher goes back to ROOMS or the input | F2 | test |
| C4 | Ctrl+K in the history popup: the switcher, the draft and cursor kept, nothing sent; with an empty query and with a query typed | F3 | test |
| C5 | The four scroll keys in ROOMS move the pane as in selection mode, the cursor and stack unchanged; PgUp to the top of a room with an older row loads it, as in selection mode | F4 | test |
| C6 | Under the help opened from ROOMS the scroll keys still change nothing (TestCursorHelpKeepsSelection unchanged); F1–F3, Alt+2 and PgUp in a menu and in the history popup change nothing | F4, F5 | test |
| C7 | DESIGN §8.2 and §8.4 and the comments name the new keys | F6 | design |
| C8 | `handcheck/help-keys-anywhere.hc` passes with `make handcheck`: in ROOMS PgUp scrolls the pane, the cursor stays; `m` opens the mute menu and Ctrl+K opens the switcher; Ctrl+R then Ctrl+K opens the switcher with the draft kept | F2, F3, F4 | hc help-keys-anywhere.hc |
| C9 | By hand in rex against a local aprond, after the UI is up with a room open: `Left`, `m` to open the mute menu, `Ctrl+L`: the screen redraws, the menu still open; then stop aprond in its pane, press `Ctrl+T` with the menu open: the status bar shows the reconnect attempt, the menu still open | F1 | by-hand |

## Out of scope

- The other anywhere keys that overlays and popups ignore by design
  (F5): `F1`–`F3` over another overlay, `Ctrl+N`/`Ctrl+P` and the room
  digits behind an overlay, the view's agreed list (DESIGN §8.2, View
  row). Changing them, or adding a help note about them, is a new
  BACKLOG entry if wanted.
- The confirm question in the status bar (its keys are DESIGN's
  Confirm row).
- The completion popup, which already handles these keys (DESIGN §8.3,
  "While a popup is open").

## Stop and ask

- If any existing test other than `TestCursorKeys` and the
  `TestLookup` comment named in Code has to change what it expects,
  stop: that is a decision for the user.
- If scrolling in ROOMS cannot keep the sidebar cursor on its row (a
  scroll that loads a page re-sorts or moves it), stop and describe the
  case.
- If `Ctrl+K` from the pause menu cannot reach the Preferences' own
  `Ctrl+K` handling without opening a second overlay, stop.

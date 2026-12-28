# fix-menu-choice-four-rows: a menu or the popup shows no choice at 4 rows

Agreed: 2026-12-28
Kind: fix

## Symptom

Closes "A menu or the completion popup at 4 rows shows no choice"
(docs/BACKLOG.md, Bugs). Severity low; the user lifted the hold and the
"left so for now" of 2026-12-20 on 2026-12-27.

`overlayMenu` (`internal/ui/mute.go`) draws the whole box from its top
and cuts what does not fit above the status bar. The real menus (mute,
pause, status) have a row under the title that the old test's stand-in
lacked, so it is wider than the entry says:

- at 4 and 5 rows no choice shows;
- up to 8 rows (9 with five choices) the last choices are cut, and the
  cursor moves onto a choice that is not on the screen.

The completion popup (`/`, `#`, `@`, `:`; `internal/ui/completion.go`)
wants its two borders and a row in the pane. With two pane rows (4 rows;
5 while replying) `compRoom` is 0: it stays closed, and Enter sends the
draft as typed.

Under 60 columns there is no sidebar, so only the pause menu (`F2`, `p`)
opens there; the room's and the status menu get there by a resize. All
have the same form.

Agreed with the user on 2026-12-27, from drawn screens: the title in the
menu's top border and the choices under it; the popup's position in its
top border; the menu's short form wherever the full one would cut a
choice; the popup closed at 4 rows while replying.

## Reproducing test

In `internal/ui/short_choice_test.go` and `internal/ui/short_test.go`,
these fail at the brief commit:

- `TestShortScreenMenuChoices`: the five real menus at 44, 72 and 100
  columns and 4 to 14 rows. With the cursor on each choice in turn, that
  choice and the title show; min(choices, rows - 2) choices show; the
  count shows only while some do not.
- `TestShortScreenPauseMenu`: the pause menu's exact rows at 44 columns
  and 4 to 9 rows (F1, F2). 9 rows is as today.
- `TestShortScreenPopupPosition`: the popup's top border at 44×4 and
  30×4, and with one row in all (F3, F4).
- `TestShortScreenOtherOverlaysFit`: its menu and popup checks at 44×4
  now want a choice, as at 57×6.
- `TestShortScreenCompletionRoom`: at 4 rows the popup is open, Enter
  takes its row, Esc closes it. While replying: the short form at 5 rows;
  at 4 rows closed, Enter sends as typed and Esc ends the reply. The
  4-row reply case reaches `compRoom` with one pane row, where a row
  without its border would fit but is not drawn.

The builder may tighten them, never weaken them.

## Intended behavior

B is the rows above the status bar (the height less 1).

- **F1** The menu's short form is used where the full box would cut a
  choice: B is less than the top border, title, the rows under the title,
  the blank row and all choices together. Else every row is as today,
  also where the full box's keys row or bottom border is cut. The short
  form has the title in the top border, then the choices, no blank rows
  and no keys row. With spare rows it takes first the rows under the
  title (all or none), then the bottom border. At 44x4:

  ```text
  ┌─ Pause notifications ──────── 1–2 of 4 ─┐
  │ 1  For 1 hour      until 10:50          │
  │ 2  For 8 hours     until 17:50          │
   PREFS  live · Example Chat         Esc back
  ```

- **F2** Where not all choices fit, the window of choices keeps the
  cursor's in view (the last row once it moves down past the first
  window), and the top border's right end says which show, `1–2 of 4`
  (ASCII `1-2 of 4`); with all in view, no count. The box is as
  wide as the full box, or wider, up to the menu's usual maximum, where
  the title and the count need it (the user, 2026-12-28); it is placed as
  the full box is. A title too long even for that is cut with the
  ellipsis; the count stays whole. The keys are as today: a digit chooses
  its choice also when that is not in view.
- **F3** The completion popup with exactly two pane rows (4 rows; 5 with
  the reply bar or a bar in its place) opens with its top border and one
  row, without its bottom border: the row is on the pane's last row, and
  the bar and the input stay as they are. It is then a shown popup in
  every way: its keys, its hint. With one pane row (4 rows with the bar)
  it stays closed, as today. At 44x4:

  ```text
  ┌─ commands ───────── 1 of 23 · Esc close ─┐
  │▶ /keys            This help              │
  › /
   INSERT  live · Example Chat
  ```

- **F4** In that form the position the bottom border held goes in the
  top one, before `Esc close`: `1 of 23 · Esc close` (`1 of 200+` where
  more matched; the separator as elsewhere, ASCII too). With one row in
  all, only `Esc close`. Where both do not fit beside the title,
  `Esc close` gives way: at 30 columns `1 of 23` alone. Every other size
  is as today, `1–1 of 23` at the bottom included.
- **F5** The docs say F1 to F4.

## Code

- `internal/ui/mute.go`: `overlayMenu`, `menuBox`, `menuRows` (F1, F2).
- `internal/ui/completion.go`: `compRoom`, `compPlace`,
  `overlayComplete`, `compMore` (F3, F4). `compBox`'s own test stays as
  it is: a box in one row is refused at full height.
- `internal/ui/box.go`: `drawBox` stays the only function that draws a
  framed box (`internal/ui/onebox_test.go`). The menu's title holds a
  server's room name: it goes in the border through `sanitize`, cut by
  cells, never by bytes.
- `docs/DESIGN.md`: the `4–7 rows` row of §8.1 (its last sentence names
  the BACKLOG entry) and the menu's text in §8.14; `docs/GUIDE.md`,
  "Layouts by width". The entry removed from `docs/BACKLOG.md`.
- Tests: the reproducing tests; goldens (C4); a hostile title (C5).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The five reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Every existing golden is unchanged, the menus' and the popup's among them | F1 | test |
| C3 | A menu of one choice (a thread muted with its room) at 44×4 and 44×5 shows it, with the row under the title, at 44×5 the bottom border too, and no count | F1 | test |
| C4 | `TestShortScreenGolden` gains the pause menu, the room menu and the status menu (cursor on the last choice) and the `/` popup at 44×4, the pause menu at 44×4 in ASCII, the room menu at 72×4 | F2 | test |
| C5 | A room name with wide characters, ESC and a bidi override, longer than the box, in the short form at 30×4 and 44×4: the grid holds, no control is drawn, the count is whole | F2 | test |
| C6 | A menu and the popup opened at 100×30, resized to 44×4 and back: the cursor's choice shows at each size, the same one | F2 | test |
| C7 | The popup at 4 rows for each of `/`, `#`, `@` and `:`; at 5 rows with the reply bar and with the edit bar | F3 | test |
| C8 | `1 of 200+` at 44×4 and in ASCII; at 30×4 `Esc close` gives way for each kind and the grid holds | F4 | test |
| C9 | `handcheck/m2.2h3.hc` passes: at 100×30 the menus are as before | F1 | hc handcheck/m2.2h3.hc |
| C10 | By hand in rex, a local aprond running, empty `XDG_CONFIG_HOME` and `XDG_STATE_HOME` echoed in the pane: `stty rows 4 cols 44`, start apron-tui and open a room. `F2` `p`: two choices, `j` scrolls to the last, `Esc` closes. `/`: one command and its position; `↓` moves; `Enter` takes it | F3 | by-hand |
| C11 | DESIGN §8.1 and §8.14 and the GUIDE say F1 to F4; the BACKLOG entry removed | F5 | by-hand read the diff |
| C12 | A room name the full menu shows whole at 100×5, the count beside it, is whole in the short form too, in a wider box; one past the maximum width is cut there, the count whole; the grid holds, also at 44×4 and 72×4 | F2 | test |

## Out of scope

- Any overlay but these menus and the completion popup; the reaction
  picker keeps its own short-pane rule.
- What the full menu cuts at 9 to 11 rows (its keys row, its bottom
  border): no choice is lost.
- A way to open the room's or the status menu under 60 columns.
- The runner at another size than 100×30.

## Stop and ask

- Any change to what is drawn where the full menu shows every choice, or
  where the popup opens today.
- Any change to a test other than the five reproducing tests and
  `TestShortScreenGolden`'s new cases.

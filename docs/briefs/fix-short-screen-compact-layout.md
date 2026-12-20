# fix-short-screen-compact-layout: a short screen shows only "terminal too small"

Agreed: 2026-12-20
Kind: fix

## Symptom

Closes "Landscape on a phone with the keyboard up shows only "terminal
too small"" (docs/BACKLOG.md, Bugs). Severity medium.

Seen 2026-12-19 in rex on an iPhone in landscape: with the on-screen
keyboard up the pane is about 57 columns by 6 or 7 rows, under the
8-row minimum (`minHeight`, `internal/ui/view.go`; DESIGN §8.1), so
`Shell.lines` draws only `apron-tui: terminal too small`, and you can
neither read nor type in a room. The minimum predates phone use.

The entry's Fix left the layout to the user. Decided 2026-12-20:

- 4 to 7 rows is a compact layout: the pane, the input and the status
  bar. The room header (no sidebar) and the rule above the input are
  dropped.
- The minimum height is 4: below it, `terminal too small` as now.
- The sidebar keeps following the width table of DESIGN §8.1; with it,
  only the rule row goes.
- The input's "rows out of view" count (`inputMore`, drawn on the rule
  today) moves to the right of the status bar, in place of the key hint,
  while the draft has rows out of view.

From 8 rows up nothing changes.

Answered after the build, 2026-12-20 (the builder's questions):

- At 4 and 5 rows the sidebar keeps the current room in view and its
  server's title row may scroll out: the reproducing test checks the
  sidebar by its `│` and the host, not the title on row 0.
- Where the count and the server's name don't both fit, the count
  takes the name's place, never a reason's or `Ctrl+T now`'s (F3).
- At 4 rows a menu shows only its title and the completion popup stays
  closed; both stay so, with a BACKLOG Bugs entry.

## Reproducing test

In `internal/ui/short_test.go`, these fail at the brief commit, each
because the screen is `terminal too small` at 4 to 7 rows:

- `TestShortScreenCompactLayout`: at 30, 57, 72 and 100 columns and 4
  to 7 rows, the screen is h rows of w cells (checkGrid), the last row
  the status bar (`INSERT`), the one above it the input (`›`), no `─` or
  `┴` anywhere, no `#general ·` header below 60 columns, the sidebar
  from 60 (its `│` on row 0, `chat.example` shown), and from 57
  columns the newest message's last line (`evil.example`) shown. At 3
  rows: `terminal too small` still.
- `TestShortScreenInputMoreOnStatus`: at 57×6, a draft of three rows
  with the cursor at its end; the status bar holds `INSERT` and
  `↑ 2 more`.
- `TestShortScreenTapSelects`: at 57 and 100 columns, 4 to 7 rows, a
  tap on the row that shows `evil.example` selects that message (no
  header row to step over; taps are not refused for a short screen).
- `TestShortScreenOverlaysFit`: at 44, 57 and 100 columns, 4 to 7
  rows, help (`F1`), the switcher (`Ctrl+K`), Preferences (`F2`) and
  the view (`Esc v`) each draw h rows of w cells.

```
short_test.go:26: 57×6: want 6 rows of layout, got:
short_test.go:65: status bar "apron-tui: terminal too small    ...": want the badge and ↑ 2 more
```

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** `minHeight` is 4. Below 4 rows or 30 columns, the one line
  `apron-tui: terminal too small` (or `terminal too small`) as now.
- **F2** At 4 to 7 rows (a `compact` height, one place that decides
  it): no room header in the narrow layout and no rule in any layout;
  the pane gets those rows. The sidebar follows the width table; its
  `│` runs down to the input. The reply bar (M3.4a1) still takes its
  row while replying, above the input. The input keeps its limit of at
  most a third of the pane (`inputMax`), which is one row here. At 8
  rows and more, every screen is as it is today.
- **F3** In the compact layout, while the draft has rows out of view,
  the status bar's right side shows the count the rule shows today
  (`↑ 2 more · ↓ 1 more`, the same words and the warning style) in
  place of the key hint; the badge and the state keep their priority
  (DESIGN §8.1, status bar), and where the count and the server's name
  don't both fit, the count takes the name's place, never a reason's
  or `Ctrl+T now`'s. A question's keys and a notice keep theirs over
  it.
- **F4** Everything that maps rows does so in the compact layout:
  taps (`tapTarget`, `paneTarget`, `sideTarget`: no header row, the
  input's rows where they are drawn), the cursor's place, the pane's
  size (`paneSize`, `bodyHeight`), the sidebar window (`settleRooms`)
  and selection (`select.go`), and the mouse is no longer refused for
  4 to 7 rows (`mouseTakes`).
- **F5** Each overlay draws within a 4 to 7 row screen, the whole grid,
  and its keys work: help, the switcher, the history popup,
  Preferences, the server panel, the view, the menus, the completion
  popup and a question. Each keeps at least one row of its list, as
  far as its own fallback allows (help's whole-screen form).
- **F6** DESIGN §8.1 and README ("Layouts by width") say F1 to F3:
  the table's last rows become `4–7 rows | Compact: ...` and `< 30
  columns or < 4 rows | ... too small`.

## Code

- `internal/ui/view.go`: `minHeight = 4`; the compact height; the
  header and the rule left out in `shellLines`; the count on the status
  bar (F3; `status`, wherever it lives).
- `internal/ui/input.go` (`bodyHeight`, `inputMore`), `select.go`
  (`paneSize`), `mouse.go`, `cursor.go`: F4.
- The overlays' files, only where F5 needs them.
- `docs/DESIGN.md` §8.1, `README.md`: F6. The BACKLOG entry removed.
- Tests: the reproducing tests; new goldens in `TestShellGolden` (C3);
  `small30x7.golden` changes from too small to the compact layout. The
  loops that start at `minHeight` (help, history popup, Preferences,
  rooms, the fuzz test) now reach 4 rows and must pass there.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestShortScreenCompactLayout`, `TestShortScreenInputMoreOnStatus`, `TestShortScreenTapSelects` and `TestShortScreenOverlaysFit` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | 3 rows and 29 columns stay too small; at 8 rows every existing golden is unchanged (min30x8 and the rest) | F1 | test |
| C3 | `TestShellGolden` gains goldens at 57×6, 44×4, 30×4 and 72×5, and with the reply bar at 57×4; `small30x7` shows the compact layout | F2 | test |
| C4 | The count on the status bar at 44×5 for `↑ 1 more · ↓ 1 more` fits with the badge, in the warning style; a question's keys and a notice still win over it | F3 | test |
| C5 | Taps on a sidebar room and on the input at 100×5 and 57×5 act as they do at full height; the cursor sits in the input's row | F4 | test |
| C6 | The history popup, the server panel, a menu, the completion popup and a question each fit at 44×4 and 57×6 (checkGrid), with one list row at least | F5 | test |
| C7 | `handcheck/fix-short-screen-compact-layout.hc` passes with `make handcheck`: at the runner's 100×30 the rule and the sidebar are drawn as before (`see` the rule's `┴` row, `#General`) | F2 | hc handcheck/fix-short-screen-compact-layout.hc |
| C8 | By hand in rex, a local aprond running, empty `XDG_CONFIG_HOME` and `XDG_STATE_HOME` echoed in the apron-tui pane: after the UI is up in a room, split the window until `stty size` in a pane of the same height says about 6 rows by 57 columns (or turn the phone to landscape with the keyboard up): the messages, the input and the status bar show; type and send `hi`, it appears; a long draft shows `↑ N more` at the status bar's right | F2 | by-hand |
| C9 | DESIGN §8.1 and README say F1 to F3; the BACKLOG entry removed | F6 | by-hand read the diff |

The hand-check runner runs every scenario at one size, 100×30, and a
run with another `-size` can't be published, so no scenario can show
a short screen: C7 only checks that full height is unchanged, and C8
is by hand.

## Out of scope

- A room name on the status bar in place of the dropped header.
- Narrower than 30 columns.
- The overlays' own layouts beyond fitting (F5): no new compact forms.
- A runner `-size` per scenario: a TOOLING entry, from the planner.

## Stop and ask

- An overlay that can't keep a list row at 4 rows without a new layout
  of its own.
- Any change to what is drawn at 8 rows and more.
- Any change to a test other than the reproducing tests, the goldens
  named in C3 and the loops F5 reaches.

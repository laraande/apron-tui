# fix-one-box-overlays: one box for overlays and popups

Agreed: 2026-12-21
Kind: fix

## Symptom

A product chore, not a bug: it closes no docs/BACKLOG.md Bugs entry. It
is one of the three refactors of the BACKLOG chore
"Refactors at the start of three M3 slices" (in part), from the repo
health review of 2026-12-20 (docs/health/2026-12-20-m3.4.md, #4), due
before M3.6a2's build (docs/PLAN.md, M3.6, "Before a2"). The fix
removes that refactor's bullet from the entry; the entry stays for its
other two. Nothing a user sees changes.

Four functions in `internal/ui` draw a framed box over the shell's
lines, each with its own `over` closure, corners and geometry:

- `(*Shell).drawOverlay` (help.go) for the help, the Preferences
  (prefs.go) and the server panel (serverpanel.go), placed by
  `overlayGeom` into a `helpGeom`;
- `(*Shell).drawPopup` (switcher.go) for the switcher and the input
  history (history_popup.go), placed by `popupGeom` into a
  `switchGeom`; it is nearly the same code as `drawOverlay`;
- `(*Shell).overlayMenu` (mute.go), the room and status menus, with its
  geometry inline (`x`, `y`, `bw`, `bh`, `iw`) and rows cut to the area
  above the status bar;
- `(*Shell).overlayComplete` (completion.go, cognitive complexity 55),
  the `/`, `#`, `@` and `:` popup, placed by `compBoxAt` into a
  `compLayout`: faint borders, a title and `Esc close` in its top edge,
  the ` 1–8 of N` count in its bottom edge, which sits on the rule above
  the input, and no space between the border and a row.

M3.6a2's reaction picker is drawn as the completion popup, titled
`react to …` (docs/briefs/M3.6a2.md on `m3/react-picker`): after this
fix it takes the shared box, not a fifth copy.

## Reproducing test

`TestOneBoxDrawer` (`internal/ui/onebox_test.go`) fails at the brief
commit:

```
onebox_test.go:71: completion.go:(*Shell).overlayComplete draws a box (completion.go:826:13 lays a row with take)
onebox_test.go:71: help.go:(*Shell).drawOverlay draws a box (help.go:481:13 lays a row with take)
onebox_test.go:71: mute.go:(*Shell).overlayMenu draws a box (mute.go:601:14 lays a row with take)
onebox_test.go:71: switcher.go:(*Shell).drawPopup draws a box (switcher.go:732:13 lays a row with take)
onebox_test.go:73: 4 functions draw a framed box; want one, which the others call
```

It parses the package's non-test files and finds each top-level
function (with the closures inside it) that takes a corner from the
glyph set (a selector `tl`, `tr`, `bl` or `br`) or lays a row over a
line with `take`. It fails when more than one does, and when none does,
so a rename cannot make it pass by seeing nothing. The builder may
tighten it (go/types, to match the glyph set's type), never weaken it.

## Intended behavior

- **F1** Nothing a user sees changes: every existing test in the repo
  passes with its `_test.go` file and `testdata/` unchanged, among them
  the help, Preferences, server panel, switcher, input history, mute
  and status menu and completion goldens, at narrow widths and in
  ASCII, and the completion tests (`compBox`, the `asking` row, the
  look-alike column).
- **F2** One `box` type: where a box goes and its size, with its
  borders (left, top, width, height). The help's, the switcher's and
  the completion's geometry types keep what is their own (the content's
  width, the list's rows, the cursor's cell, the scroll) and hold a
  `box` for the place; the menu's inline geometry becomes a `box`.
- **F3** One draw step lays a box over the shell's lines: it takes the
  `box`, a title and a footer for the top and bottom edges (either may
  be empty), the rows, and what differs between today's boxes (the
  border's style, the space between the border and a row) as
  parameters or a small set of named styles, not as a branch per
  caller. It cuts rows outside the lines given, as the menu and the
  completion popup do now. The full-screen form under 60 columns
  (`drawOverlay`'s and `drawPopup`'s `!box` branch) is shared too, or
  stays one function both call.
- **F4** `overlayComplete` is split into its layout (the column, title
  and name-column cap per kind, and the box from `compBoxAt`), its row
  line (one row of the list, chosen or not, with its hint, description
  and faint ID), and the frame drawn by F3's step; each is at most
  cognitive complexity 30.
- **F5** No other function grows past cognitive complexity 30 in
  help.go, switcher.go, mute.go, completion.go, history_popup.go,
  prefs.go, serverpanel.go or the new box file.

## Code

- A new file for the box and its draw step (say `internal/ui/box.go`)
  (F2, F3).
- `internal/ui/help.go`: `helpGeom`, `overlayGeom`, `drawOverlay` (F2,
  F3); `prefs.go` and `serverpanel.go` only where their call changes.
- `internal/ui/switcher.go`: `switchGeom`, `popupGeom`, `drawPopup`;
  `history_popup.go` only where its call changes.
- `internal/ui/mute.go`: `overlayMenu`'s geometry and frame.
- `internal/ui/completion.go`: `compLayout`, `compBoxAt`,
  `overlayComplete` (F4).
- `docs/BACKLOG.md`: the 2026-12-20 #4 bullet removed from "Refactors
  at the start of three M3 slices"; the rest of the entry stays.
- Tests: the reproducing test only; no other `_test.go` file changes.
- No NOTES.md Tracker change is expected: no spec question, and the
  N-number and review comments (B4, B8, B12, B13) move with their code.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestOneBoxDrawer` fails at the brief commit and passes at HEAD, not weakened (it still fails with none found) | Reproducing test | test |
| C2 | `git diff <brief commit> HEAD --stat -- '*_test.go' '**/testdata/**'` lists only `onebox_test.go`, unchanged or tightened; `go test -race ./...` passes | F1 | test |
| C3 | The help, Preferences, server panel, switcher, input history, menu and completion golden tests pass by name with `-count=1`, each at its narrow width and in ASCII | F1 | test |
| C4 | One `box` type; `helpGeom`, `switchGeom` and `compLayout` hold it; `overlayMenu` has no inline place or size | F2 | test |
| C5 | One draw step with a title, a footer and the rows; no branch in it names a caller; rows outside the lines are cut | F3 | test |
| C6 | `overlayComplete` is split into layout, row line and frame | F4 | test |
| C7 | `gocognit -over 30` (v1.2.0, as docs/health/README.md) on the files of F5 lists none of `overlayComplete`, the functions split from it, the draw step, or anything not listed at the brief commit | F4, F5 | by-hand |
| C8 | `make handcheck HC=handcheck/help-filter.hc`, then the same for `crlf-enter-popups.hc` (the switcher and the input history), `m3.1b3.hc` (a room menu), `m3.1c2.hc` (`#`, drawn as `/` is) and `m3.3a2.hc` (`@`): each passes, its screens the same as at the brief commit (`m3.1c1.hc` and `m2.2h5.hc` are out of date at the base, filed in docs/TOOLING.md) | F1 | hc help-filter.hc; hc crlf-enter-popups.hc; hc m3.1b3.hc; hc m3.1c2.hc; hc m3.3a2.hc |

No new hand-check scenario: what the UI shows does not change.

## Out of scope

- The reaction picker: M3.6a2, built on this.
- The `#` popup's rows worked out several times per key (Bugs, "The `#`
  popup works out its rows several times per update"): not touched.
- The other two refactors of the same BACKLOG entry (`fitStatus`, the
  command row's fallback).
- Any change of what is drawn, however small or however clearly a bug:
  a bug found while refactoring goes to the run's findings, to be
  filed, not fixed here.

## Stop and ask

- If any golden or other existing test has to change, stop and name it
  and the cell that differs: changing a test is the user's decision.
- If one draw step cannot draw both the completion popup's edges and
  the other boxes' without a branch that names a caller, stop and name
  the difference.

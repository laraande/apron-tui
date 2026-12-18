# fix-tap-moved-row: a tap acts on a row that moved in under the finger

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A tap can act on a row that moved
under it between press and release". Found by the code review of slice
M2.4g (PR #296, 2026-12-14); not seen by hand. Severity: low. The window
is usually one redraw, a wrong selection is undone by a second tap, and
a stray page load is harmless.

A tap is a left-button press and its release in the same cell, with no
movement between (`(*Shell).mouse`, `internal/ui/mouse.go`). The press
keeps only the cell (`mousePress`); the hit test runs at the release
(`tap`, then `tapSide` or `tapPane`) against the layout at that moment.
When the rows move between the two, the release acts on whatever row
is now in the cell. In the pane: a message arrives in a room followed at
the bottom, the pane moves up, and the release selects the message
now under the finger, or a gap or older row now there asks for its
page. In the sidebar: a listing adds a room above, and the release
switches to the room now in the cell.

## Reproducing test

`TestMouseTapRowMovedUnderPress` and `TestMouseTapSideRowMovedUnderPress`
(`internal/ui/mouse_moved_test.go`) fail at the brief commit:

```
mouse_moved_test.go:32: 100: top 1, selected "one more": the release acted on the row now in the cell
mouse_moved_test.go:74: 100: room "a", top 0, rooms false: the release acted on the row now in the cell
```

The pane test (at 100, 72 and 44 columns) presses on the cell of
`No rollback` in the input, feeds a view with two more messages (the
room is followed at the bottom, so the pane moves up), checks that the
row really moved (else the test does not reach the case), then releases
in the same cell: the mode stays INSERT and nothing is selected. The
sidebar test (at 100 and 72) presses on `#general`, feeds a listing that
adds `#aardvark` above it, checks that `#general` moved, and releases:
the room stays `g` and the mode INSERT. It presses on `#general`, not on
`#ops`, because the cell `#ops` leaves holds `#general`, the room in
view, which a tap leaves as it is: that would pass without the fix.

In the same file, TestMouseTapRowStillUnderPress (passing now) feeds a
view that changes nothing on screen between the press and the release:
the tap selects the pressed row. It reaches the fix's new comparison on
the path that keeps today's behavior. The builder may tighten the tests,
never weaken them.

## Intended behavior

- **F1** The press records what is under it, read from the same layout
  the release's hit test reads (`sideLayout`, `paneWindow`): in the
  pane, the item's key and the row's part, or the newer row; in the
  sidebar, the room or the server heading; elsewhere (the input, the
  rule, blank rows), the region.
- **F2** At the release, in the same cell with no movement, the tap acts
  only when that cell still holds what the press recorded (F1). When it
  holds something else, the release does nothing: no selection, no
  mode change, no page asked, no room switched, and nothing in the
  status bar (agreed with the user, 2026-12-18).
- **F3** When nothing moved, every tap does what it does today: the
  existing tap tests (`mouse_tap_test.go`, `mouse_test.go`) pass
  unchanged, the second tap on the selected row still acts as Enter,
  and a press on a row that is the same item after a redraw (a view
  that changed nothing on screen) still acts.
- **F4** A quote tap whose target is not a row of the pane (N25) still
  selects the reply and says `quoted message not loaded`, and a gap row
  tapped at the memory limit still loads from above (N152): what the
  release does once the target matches is unchanged.
- **F5** docs/DESIGN.md §8.1 ("A tap is a release of the left button in
  the cell of its press") adds that the cell must still hold the row of
  the press: a row that moved in between is not acted on. The comment at
  the top of `mouse.go` and on `mousePress` say the same.

## Code

- `internal/ui/mouse.go`: `mousePress` keeps the target the press found
  (F1); the release compares it with the target at the release before
  `tap` acts (F2). Splitting `tapSide` and `tapPane` into a hit test
  and an action is the builder's choice.
- `docs/DESIGN.md` §8.1, the tap rules (F5).
- Tests: the reproducing tests and TestMouseTapRowStillUnderPress. No
  existing test changes what it expects.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMouseTapRowMovedUnderPress` and `TestMouseTapSideRowMovedUnderPress` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The press records the target from the layout the release reads: an item and part, the newer row, a sidebar room or heading | F1 | test |
| C3 | A gap or older row moved into the cell asks for no page; a heading moved into the cell does not take the cursor | F2 | test |
| C4 | A view that changes nothing on screen between press and release: the tap acts (TestMouseTapRowStillUnderPress) | F3 | test |
| C5 | Every existing tap test passes unchanged, the second-tap Enter included | F3 | test |
| C6 | N25: the quote tap on a snapshot target (TestN25_QuoteTapOnSnapshotSelectsReply) and N152: the gap tap at the limit (TestN152_LoadAheadFromBelowAtLimitTap) pass unchanged | F4 | test |
| C7 | `handcheck/m2.4g.hc` passes: taps still select, switch and open as before | F3 | hc m2.4g.hc |
| C8 | docs/DESIGN.md §8.1's tap rule and the comments in `mouse.go` state F2 | F5 | design |

No new hand-check scenario: the runner sends a press and its release
together, so it can't put a message between them; the unit tests
cover the moved case.

## Out of scope

- The wheel, which acts at once and has no release.
- Taps under overlays and menus (B7), unchanged.
- Holding the pane still while a finger is down (a different fix, not
  agreed).

## Stop and ask

- If any existing test has to change what it expects, stop: that is a
  decision for the user.
- If a target that F1 does not name turns out to act on a tap (a row
  kind with no item key, say), stop and describe it rather than choose
  how it compares.

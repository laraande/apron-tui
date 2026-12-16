# fix-ctrl-k-reads-at-once: a switch from the input reads a room's new messages

Agreed: 2026-12-15
Kind: fix

## Symptom

This fix closes the docs/BACKLOG.md Bugs entry "Ctrl+K to a room
visited earlier reads its new messages at once" (severity medium:
unread messages you haven't seen lose their mark and their divider;
nothing is lost from the room). Found in the M2.4h code review
(2026-12-11, deferred C3) and reproduced on `main`.

From the input, a switch (`Ctrl+K`, `Ctrl+N`/`Ctrl+P`, a number) to a
room you had open earlier in this run, with messages posted there
since, marks all of them read the moment they arrive, and the "new
messages" divider never shows. The session watches the current room
only, so the room's pane still holds its last view, from before the new
messages. `open` (`internal/ui/unread.go`) places the divider at `R` on
that old view, where no message follows it; the view that brings them
gets no placement in input mode, so the pane stays at the bottom and
every new message counts as read where you stand.

In selection mode, M2.4h already waits for that view: `paneView.late`
(`internal/ui/select.go`), set in `open` only when `pick` (selecting
and not moved), and acted on in `settle`; `waitsLate` decides how long
it waits (exact count: until a view brings the first unread; a lower
bound: the room's first view only).

## Reproducing test

`TestSwitchInInputPlacesLateDivider` (`internal/ui/switchlate_test.go`)
fails at the brief commit, in both subtests (`ctrl+n`, and `ctrl+k`
with `ops` typed and Enter):

```
switchlate_test.go:184: the divider is not in view:
switchlate_test.go:187: R 1796367632000, 0 unread; want the unread messages below the pane not read (R was 1796367602000)
```

It uses `staleOps` (#ops read to its third message and left, 30
messages counted unread that its pane does not hold), switches from
the input, checks the mode is still `INSERT`, then feeds the view with
all 33. It expects "new messages" on screen and the room still unread,
`R` not at the newest message. The builder may tighten it, never weaken
it.

## Intended behavior

- **F1** A room made current from the input whose pane does not yet
  hold its first unread message is placed when a view brings it, as
  `open` places a room: the divider after `R`, in the pane's upper
  third (DESIGN 4.5), the input keeping the keys. Only what that
  placement shows is read; the rest stays unread.
- **F2** It waits as the selection case does (`waitsLate`): with an
  exact count, through views that don't bring the message yet; with a
  lower bound, only the room's first view after the switch, so a
  message that arrives later does not move the pane.
- **F3** A pane the user moved after the switch (paged or scrolled it,
  `pv.moved`) is not placed again. Typing in the draft is not a move of
  the pane.
- **F4** An edited mention at or below `R` (N99) comes first, as in
  `open`. The divider after your own newest message (N128,
  `replaceDiv`) still applies.
- **F5** Nothing else changes: selection mode's late selection (M2.4h),
  a room opened with its unread messages already held, and a room with
  nothing unread.

## Code

- `internal/ui/unread.go` (`open`) and `internal/ui/select.go`
  (`settle`, `paneView.late`): the late placement for input mode beside
  the late selection, sharing `waitsLate`. How is the builder's choice.
- docs/DESIGN.md 4.5 ("Where a room opens"): a room whose pane does not
  hold its unread messages yet opens when the view that brings them
  comes, in either mode.
- Tests: the reproducing test; the existing late-selection tests pass
  unchanged.
- docs/BACKLOG.md: the Bugs entry is removed in the fix's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestSwitchInInputPlacesLateDivider` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Exact count: a first view without the unread messages (the store's view at the switch) does not end the wait; the next view that brings them places the divider | F2 | test |
| C3 | Lower bound (N98): the first view ends the wait; a message that arrives later does not move the pane | F2 | test |
| C4 | PgUp (or the wheel) after the switch, before the view comes: the pane stays where the user put it; typing in the draft does not stop the placement | F3 | test |
| C5 | N99: an edited mention at or below R is placed first, from the input as from selection | F4 | test |
| C6 | N128: a room whose newest own message is past R gets its divider after that message, through the late placement | F4 | test |
| C7 | The late-selection tests (`TestSwitchSelectsUnreadFromNewView`, `TestSwitchLateWaitsForUnread`, `TestSwitchLateUnreadShowsDivider`, the N99 ones) pass unchanged | F5 | test |
| C8 | A scenario `handcheck/ctrl-k-reads-at-once.hc`: me in #design and #ops, `ctrl+k` to #ops and back to #design, bob posts two messages in #ops, `ctrl+k` `ops` Enter: `see "new messages" above` the first of them, `INSERT` in the status bar | F1 | hc ctrl-k-reads-at-once.hc |
| C9 | DESIGN 4.5 says the rule for either mode | Code | design |
| C10 | The Bugs entry is gone from docs/BACKLOG.md | Code | test |

## Out of scope

- Selection mode's behavior (M2.4h), already right.
- Which room the session watches: switching still recovers the room as
  today; only the placement on the view that comes changes.

## Stop and ask

- If an existing test outside the late-selection tests pins the old
  input-mode behavior (reading a room's new messages at once after a
  switch) for a reason other than the bug.
- If placing the pane late moves it under a user who is already
  reading it, in a case F3 doesn't name.

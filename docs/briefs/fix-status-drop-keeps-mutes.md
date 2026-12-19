# fix-status-drop-keeps-mutes: a frame without `status` keeps the mutes

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A server frame without `status`
keeps a pause in force".

After you pause everything (or mute a room), a later `server` frame on
the same connection that drops the `status` capability clears your
chosen status but not your mutes (`applyServer`,
`internal/client/loop.go`). §3.1: a later server frame replaces the
last one whole, so without `status` there are no mutes. Today nothing
rings, the quiet mark stays on, a muted room keeps its mute mark, and
you cannot undo it: `SetMute` answers `NoMutes` (no `status` listed).
It lasts until the next sign-in, which drops the mutes (§4.5.4,
`internal/client/signin.go`).

Two parts of the cause:

- the branch that clears the status runs only when `statusKnown` is
  set, so with mutes and no status known it does nothing at all;
- the branch clears the status but never `sessionState.mutes`, and does
  not set `mutesChanged`, so `sendQuiet` and the RoomScope pass
  (`sendBare`, `internal/client/bell.go`) see nothing to send.

Found by the M2 code review (2026-12-15, `client`), by reading the
code. Severity low: it needs a server to drop `status` mid-connection;
no server known to us does.

## Reproducing test

`TestStatusDroppedClearsMutes` (`internal/client/status_test.go`)
fails at the brief commit:

```
status_test.go:497: quiet [{On:true ... Paused:true}], want one Quiet with nothing on
status_test.go:500: a's scope {...} (sent false), want sent again, not muted
status_test.go:505: after the drop: [], want [{RoomID:a Why:1 ...}]
```

Two cases: signed in with status `dnd`, and with no status in `you`
(so `statusKnown` is false and the code under test, not the existing
`statusKnown` branch, must clear the mutes). Each pauses everything
and mutes room `a` through `status` notifications, checks the pause
and `a`'s muted RoomScope arrived, then sends a server frame without
`status` on the same connection. It expects one `Quiet` with nothing
on, `a`'s RoomScope sent again with `Muted` false, and a mention in
`a` to ring unmuted. The builder may tighten it, never weaken it.

## Intended behavior

- **F1** A server frame without `status` clears the mutes (everything
  and each room) whenever any are kept, whether or not a status was
  known, and marks them changed, so the turn sends `Quiet` (paused off)
  and each muted room's `RoomScope` again, not muted. The chosen status
  is cleared as today (N112's "a frame without `status` drops it").
- **F2** A frame that keeps `status` changes neither the mutes nor the
  status (today's behavior, now next to the new code).
- **F3** N102: a frame without `status` that comes between the sign-in
  and Live clears the mutes, and the held `Quiet` and `RoomScope` go
  out at Live with the cleared state, not before.
- **F4** No new words on screen: the quiet mark and the rooms' mute
  marks go as for an unmute; Preferences shows no mutes, as it already
  does for a server without `status`.

## Code

- `internal/client/loop.go`: `applyServer`'s status branch clears
  `l.st.mutes` and sets `l.st.mutesChanged` (F1); its condition covers
  kept mutes as well as a known status. A small helper on
  `sessionState` is fine.
- docs/DESIGN.md §8.14, the line "Another account (§3.3.3), or a server
  frame without `status`, drops it": say the frame drops the mutes too.
- Tests: the reproducing test; F2 and F3 tests beside it. No existing
  test should change; `TestStatusDroppedWithCapability` stays as is.
- No hand-check scenario: no server we run (aprond, the demo) drops
  `status` mid-connection, and the UI already follows `Quiet` and
  `RoomScope`.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestStatusDroppedClearsMutes` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestStatusDroppedClearsMutes |
| C2 | Mutes clear with no status known; `Quiet` and the room's `RoomScope` sent again | F1 | test TestStatusDroppedClearsMutes |
| C3 | A later frame that keeps `status` leaves a pause, a room mute and the status as they were, with no `Quiet` or `RoomScope` sent | F2 | test |
| C4 | A frame without `status` before Live (N102 hold) sends no `Quiet`/`RoomScope` until Live, then the cleared state | F3 | test |
| C5 | DESIGN §8.14 says a frame without `status` drops the mutes as well as the status | F4 | design |

## Out of scope

- Mutes coming back when a later frame lists `status` again: the
  server sends its mutes at a sign-in (§4.5.4); until then none are
  known, as on any server without `status`.
- The other client-state bounds in the "Status notifications and
  `rooms` toggles grow client state without bound" entry: their own fix.
- The UI's handling of `Quiet` and `RoomScope`: unchanged.

## Stop and ask

- If clearing the mutes needs a change outside `internal/client` (other
  than the DESIGN line), or a new event type for the UI, stop and ask.
- If an existing test pins the mutes kept after a frame without
  `status`, do not change it: return the question.

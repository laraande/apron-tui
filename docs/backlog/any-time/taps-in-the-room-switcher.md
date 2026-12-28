# Taps in the room switcher

- **Kind:** enhancement
- **What:** a tap on a row of the room switcher (`Ctrl+K`) goes to that
  room, as `Enter` on it does; the wheel moves the switcher's selection.
  Today taps and the wheel do nothing while the switcher is open (slice
  M2.4g, docs/briefs/M2.4g.md, B7), as in the help, Preferences and the
  history popup. The completion popup (slice M3.1c1) takes none either
  (the user, 2026-12-17): a tap on one of its rows chooses it as
  `Enter` does, and the wheel moves its `▶`, with the same hit test.
- **Why later:** out of scope for M2.4g, which took the taps on the
  sidebar, the pane and the input (2026-12-14). Under 60 columns there
  is no sidebar, so on the phone the switcher is the only way to tap a
  room.
- **Proposal:** a hit test from the switcher's drawn rows, as the
  sidebar's reads the rows it draws (DESIGN §8.1: no second layout).
- **Done when:** a tap on a switcher row switches to its room and keeps
  the mode the switcher came from, a tap on a completion popup row
  chooses it, the wheel moves the selection of each, and tests at 100,
  72 and 44 columns pin both.

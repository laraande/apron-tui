# The held hint while not connected (the user decides)

- **Kind:** enhancement
- **What:** brief M2.4b's B9 puts the held hint (`unread messages above
  are not loaded · /read marks this room read`) in the status bar while
  the room in view is held back (N120), in the place of the state and
  the server's name, and lists a status message and `away`/`idle` as
  what takes its place. It does not say what happens when the server is
  not connected meanwhile; a room can stay held for long, so the hint
  hid `reconnecting in 5s · <server> · <reason>`, which under the
  sidebar width shows nowhere else. Found by the M2.4b code review (C2).
- **Interim (M2.4b), the user's answer for now (2026-12-12, brief
  M2.4b's B13):** (a). The hint shows only while the server is live,
  and not during the minute of `reconnected` (slice M2.4d, B12); while
  it is not connected the status bar shows its state, name and reason,
  not the hint (`heldHint`, `TestHeldHintGivesWayToState`).
- **Options:** (a) keep the interim; (b) show the hint after the state
  and name, cut first; (c) show it in the hints' slot on the right.
- **Done when:** the user picks one; DESIGN §4.5 and the test follow.

# Ghostty compatibility

- **Kind:** chore
- **What:** Ghostty, one of the terminals apron-tui means to support
  (DESIGN, TERMINALS.md), deferred until after M5 (user, 2026-12-11):
  slices from M2.4 on are checked by hand in rex only, and Ghostty's
  share of each hand check (M2.4a3's C15 among them) waits for this item.
- **Today:** the Ghostty 1.4.0 recording (#24) is still replayed in CI,
  so a key it decodes differently still fails a build. Slices up to
  M2.3 were checked by hand in Ghostty too; M2.4a1 and a2 were not.
- **Proposal:** record Ghostty again with `apron-tui keys --record` (with
  the steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`,
  `s`, `S` and `M`", so that item's Ghostty recording is this
  one),
  then hand-check the whole UI in it
  (paging and scrolling, selection, Alt+Up and Alt+Down as
  `handcheck/m4.1a1.hc` plays them, popups, the sign-in flow, embeds), filing
  what differs as Bugs; then add it back to the per-slice hand checks in
  PLAN.
- **Why later:** the user deferred it on 2026-12-11, to keep each slice's
  hand check to one terminal until the milestones are done.
- **Done when:** a new Ghostty recording is replayed in CI, the whole-UI
  hand check is done with what differs filed as Bugs, and PLAN's
  per-slice hand checks name Ghostty again.

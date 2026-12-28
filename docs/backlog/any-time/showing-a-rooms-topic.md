# Showing a room's topic

- **Kind:** feature
- **What:** a room's `description` (its topic, set by `/topic` from
  slice M3.2a3) shown where the room is read, not only in M4's member
  list overlay (PLAN, Design coverage M4 item 12): such as a line at
  the top of the pane, or the switcher's row. Until then `/topic`
  sets a topic that nothing here shows but its own `cleared the topic
  of #ops (was: …)`.
- **Why later:** M3.2 shows it nowhere (the user, 2026-12-18, at the
  increment's start); where it goes is a layout
  choice of its own, and a description is CommonMark that needs
  `internal/render`, as the server panel's does (M2.4e3).
- **Done when:** the room in view shows its topic in the place the
  user picks, rendered with no raw HTML, with a golden, a hand-check
  scenario and a hostile-data test; an update clears or replaces it.

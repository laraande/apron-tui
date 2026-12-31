# Showing a room's topic

- **Kind:** feature
- **What:** a room's `description` (its topic, set by `/topic` from
  slice M3.2a3) always shown where the room is read, such as a line at
  the top of the pane, or in the switcher's row. M4 shows it only when
  asked, by `/topic` alone (slice M4.4b1), and when you join (M4.4b2).
- **Why later:** the member list's mockup tried a line that is always
  there (`docs/mockups/m4.4-members.html`, decision 6), and showing the
  topic on joining was chosen instead (the user, 2026-12-31): a line takes
  a row of every room, on a phone too. Look again once that is in use.
- **Done when:** the room in view shows its topic in the place the
  user picks, rendered with no raw HTML, with a golden, a hand-check
  scenario and a hostile-data test; an update clears or replaces it.

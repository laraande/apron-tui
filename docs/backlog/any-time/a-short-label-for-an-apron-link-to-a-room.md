# A short label for an Apron link to a room not joined

- **Kind:** enhancement
- **What:** a message draws an Apron link to a joined room as a short
  label (`↗ #ops`); one to a room not joined is drawn as its whole
  address, though from slice M3.10j1 `Enter` in the `o` view opens a
  known one to read.
- **Proposal:** a label for a known room not joined too, with its title
  told apart from look-alikes as in the `o` view, and a sign that the
  room is not joined. The user decides how it looks.
- **Why later:** split off from slice M3.10j (the user, 2026-12-24):
  following the link comes first, and the label changes how messages
  are drawn, whose rules for look-alike titles are the hard part.
- **Done when:** goldens show the label for a room and a thread not
  joined, with the room's title changed, forgotten and like another
  room's; a link to a room not known, one with `token` and one to a
  server not listed keep the address; docs/DESIGN.md §9.3 and
  docs/GUIDE.md say so.

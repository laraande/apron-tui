# Review every key

- **Kind:** enhancement
- **What:** the keys were chosen one slice at a time, and together they are
  hard to remember. A solid set of keys is a condition for the first
  release (the user, 2026-12-28).
- **Research, done 2026-12-28:** before any key was proposed, what chat apps,
  terminal apps and the keyboard guidance of Apple, Microsoft, Nielsen Norman
  Group and WCAG do and say. The findings, their sources and the agreed table
  are in docs/KEYS.md.
- **Proposal:** one page with every key in every mode, from the binding
  table, checked for: a key that does something else in a shell or another
  chat client; a good key spent on a rare action (`Ctrl+T` reconnects;
  `Ctrl+Y` turned the mouse off until slice M4.1d1); keys for one thing
  spread over several letters (`o`, `v` and `p` on a message); one letter
  with different meanings in two modes; and keys that a terminal or a
  multiplexer takes.
  Each finding gets a proposed key, and the user decides on a mockup.
- **When:** slice M4.1a1 (docs/PLAN.md), which moves the first
  keys; M4.1d1 moves the last, and M4.1d2 closes this entry. The release
  waits for all of M4.1 (docs/BACKLOG.md, "Before the first release").
- **Done when:** the user has agreed the whole table and it is in
  docs/KEYS.md, with the keys that a later slice builds marked so; the keys that
  move have moved, in the help and docs/GUIDE.md too; and every key in the
  table was seen to arrive in rex on the Mac and the phone and in
  Terminal.app.

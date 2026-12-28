# Review every key

- **Kind:** enhancement
- **What:** the keys were chosen one slice at a time, and together they are
  hard to remember. A solid set of keys is a condition for the first
  release (the user, 2026-12-28).
- **Proposal:** one page with every key in every mode, from the binding
  table, checked for: a key that does something else in a shell or another
  chat client; a good key spent on a rare action (`Ctrl+T` reconnects,
  `Ctrl+Y` turns the mouse off); keys for one thing spread over several
  letters (`o`, `v` and `p` on a message); one letter with different
  meanings in two modes; and keys that a terminal or a multiplexer takes.
  Each finding gets a proposed key, and the user decides on a mockup.
- **When:** the start of slice M4.1a (docs/PLAN.md), which moves the keys.
- **Done when:** the user has agreed the whole table and it is in DESIGN
  §8.3, with the keys that a later slice builds marked so; the keys that
  move have moved, in the help and docs/GUIDE.md too; and every key in the
  table was seen to arrive in rex on the Mac and the phone and in
  Terminal.app.

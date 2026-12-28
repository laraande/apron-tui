# Command palette

- **Kind:** feature
- **What:** a palette of named commands, opened with one key, filtered as
  you type, as in Obsidian and Textual. It makes the things done now and
  then reachable, and easy to find, without a key binding to learn. It is
  aware of context: it lists what makes sense in the current mode, room,
  and selection. Each command shows its key binding when it has one, so
  the palette also teaches the keys. (Early feedback on the M2.2c
  switcher mockup, 2026-12-04.)
- **Proposal:** build it on the switcher (M2.2c): the same box, the same
  matching and ranking, the same keys (`Enter` runs, `Esc` closes). Its
  rows come from the binding table (docs/DESIGN.md §8.3), so the palette,
  the help, and the keys never disagree; it lists only commands that work
  (as the help does, TestHelpListsWorkingBindings), and the slash commands
  once they exist (M3.x). Which key opens it, and whether the switcher and
  the palette are one box with a prefix (as `>` in some editors), is
  decided on a mockup.
- **Why later:** it pays off once there are commands to run: the slash
  commands are in (M3.1b, M3.1c); the actions on a selected message come
  with M3.5 to M3.10. The switcher it builds on is M2.2c.
- **Done when:** the palette lists the commands that work in the current
  context with their bindings, runs one on `Enter`, has golden tests like
  the switcher's, and docs/GUIDE.md and the help list its key.

# The `/` list's rows with their hints and their own texts

- **Kind:** enhancement
- **What:** the completion popup's `/` rows (slice M3.1c1,
  docs/briefs/M3.1c1.md, B2) are the binding table's commands in the
  help's order, each with the help's text, so `/keys` comes before
  `/help`, `/nick`'s text repeats its hint (`Set your name: /nick
  <name>`), and no row has a hint column of its own. The M3.1c mockup
  shows the rows as `/help`, `/keys`, `/quit`, … with a hint
  (`<name>`, `cr|lf`, `online|dnd|invisible|none`) and a short text
  (`Set your name`) apart, which also leaves room for the server's
  commands in c4 (`name`, `hint`, `description`).
- **Why later:** c1 took the simplest source, the table's help text
  (the builder's interim answer, 2026-12-17), so the table stays the one
  list of commands; a hint and a text per command need a new field of the
  table's rows.
- **Proposal:** a `hint` and a `desc` on each command of a row that has
  a `run`, drawn as the mockup does, in the order the mockup has; the
  help's text unchanged.
- **Done when:** the `/` rows show each command's hint dim after its
  name, as the mockup does, with a test that every command of a working
  row that runs has both, and the goldens are updated.

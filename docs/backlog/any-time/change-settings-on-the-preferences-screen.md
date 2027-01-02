# Change settings on the Preferences screen (the user decides)

- **Kind:** feature
- **What:** slice h4 of M2.2, deferred by the user: change a setting in
  the Preferences overlay itself, and write it to `config.toml`, keeping
  the file's comments and unknown keys. Today Preferences shows each
  setting, `e` opens the file in the editor and applies it when the editor
  exits, and `r` applies an edit made somewhere else (M2.2h2).
- **Why later:** docs/DESIGN.md §7.1 says the program never rewrites
  `config.toml` (it may only create it, M2.2h6), and a write can lose a
  hand edit made meanwhile. To be decided once h2's `e` and `r` have
  been in use (the user's call, in the M2.2h slice list).
- **Done when:** decided with the user, with a mockup; if built, DESIGN
  §7.1 changes, and tests show a write keeps comments and unknown keys
  and refuses a file changed since it was read.

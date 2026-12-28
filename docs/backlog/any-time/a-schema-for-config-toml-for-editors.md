# A schema for `config.toml`, for editors

- **Kind:** feature
- **What:** a `#:schema <url>` line at the top of the starter
  `config.toml` (M2.2h6), and a JSON Schema at that URL on Pages, built
  from the same settings table as the file and the Preferences. Editors
  with the Taplo TOML language server (VS Code's Even Better TOML,
  Helix, Zed) then complete the keys, show what each does, and flag a
  wrong value or a typo as you type.
- **Why later:** the user wants it (2026-12-06, the M2.2h6 review), but
  it is its own piece: generating the schema, publishing it per version,
  and a test that the schema and the table agree. The URL should name
  the build's version once releases are tagged, so an older build's
  file is checked against the settings it knows.
- **Done when:** the starter file has the line, the schema is on Pages,
  a test checks it against the table, and an editor with Taplo
  completes and checks `config.toml` (checked by hand, in the PR).

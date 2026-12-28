# Gutter style as a setting

- **Kind:** enhancement
- **What:** the message gutter is a dim `▏` (ASCII `:`), fixed in
  `internal/render` (M2.2a).
- **Proposal:** a config option for the gutter glyph (and maybe its style),
  checked so that it stays different from the block quote mark `│` (S-M3).
- **Why later:** the user chose the thin bar for M2.2a and wants to revisit
  it as configuration once the pane is in use (2026-12-03).
- **Done when:** the option is in `config.toml`,
  docs/CONFIGURATION.md, and a golden test.

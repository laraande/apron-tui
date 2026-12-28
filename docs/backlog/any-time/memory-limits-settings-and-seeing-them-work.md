# Memory limits: settings, and seeing them work

- **Kind:** feature
- **What:** the store's memory limits are the `store.Limits` struct, set
  in code (`store.DefaultLimits`; docs/DESIGN.md §4.6): no setting
  changes them, and `input_history_mib` is the one limit with a config
  key. And the only way to see the limits act is
  `tail --debug`: its debug.log has an `evicted` line when records are
  trimmed and a `memory budget` line when the store stays over its
  budget. The UI shows neither. (Asked during the M2.2d hand checks,
  2026-12-04.)
- **Proposal:** a `[limits]` table in `config.toml` for the byte budget
  and the per-room counts, each checked against a floor and a ceiling so
  that a typo cannot make the store unusable; the UI's log (M2.4, with
  the server panel) carries the same two lines as `tail --debug`, and
  the server panel shows the store's size against its budget.
- **Why later:** the defaults are sized for the Pi and nobody has hit
  them; the UI log and the server panel it would use are in place
  (#254), so nothing blocks it.
- **Done when:** docs/CONFIGURATION.md lists the settings and their
  bounds; config tests
  for each setting, a value out of bounds, and a missing table (the
  defaults); a test that an eviction reaches the UI log.

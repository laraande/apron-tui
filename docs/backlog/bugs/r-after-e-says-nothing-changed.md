# `r` after `e` in the Preferences says nothing has changed

- **Kind:** bug
- **What goes wrong:** `e` in the Preferences applies `config.toml` when the
  editor exits, and says `Applied at 16:13: auto_pictures.` `r` right after it
  reads the same file, so that line becomes `Read again at 16:13: nothing has
  changed.` and the ✓ marks go: the edit looks lost, though it is in effect.
- **Where seen:** 2027-01-01, on a Mac, after `auto_pictures` was set with `e`
  (likely: the code does this; not reproduced).
- **Severity:** low: the setting is applied, only the message misleads.
- **Fix:** where `r` finds the file as it was last applied (`PrefsReload.Same`
  in `prefsReloaded`, `internal/ui/reload.go`), say that it is already in
  effect and since when, and keep the settings last applied and their ✓ marks,
  such as `Already in effect: auto_pictures, applied at 16:13.` Correct the
  `config.toml` row of docs/CONFIGURATION.md too: `e` edits and applies, `r`
  is for an edit made elsewhere. Route: `fix-brief`.

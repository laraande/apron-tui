# Browser settings for the sign-in from inside the UI

- **Kind:** feature
- **What:** `config.toml` settings for what `apron-tui login` takes as
  `--no-browser` and `--callback-port`, so a sign-in started from inside
  the UI (M2.3d2) need not start a browser, and can listen on a fixed
  port for an SSH port forward.
- **Why later:** the user's call (2026-12-09, the M2.3d2 trial's
  review): the UI's sign-in takes `login`'s defaults for now (any free
  port, a browser when one is on this machine), and a browser on another
  device still works through the pasted redirect URL.
- **Done when:** both settings are read and passed to the UI's
  sign-in, with tests; docs/CONFIGURATION.md lists them.

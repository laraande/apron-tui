# `apron-tui config init --print`

- **Kind:** enhancement
- **What:** write the starter `config.toml` to standard output, so it
  can be compared with your file after an upgrade (`apron-tui config
  init --print | diff - ~/.config/apron-tui/config.toml`) or put in a
  dotfiles repository.
- **Why later:** the user's call (2026-12-06, the M2.2h6 review): F2
  already lists every setting the running build knows.
- **Done when:** `--print` writes the template and touches no file, with
  a test; docs/COMMANDS.md's `apron-tui config` section has it.

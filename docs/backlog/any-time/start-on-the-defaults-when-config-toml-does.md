# Start on the defaults when `config.toml` does not load

- **Kind:** enhancement
- **What:** today a `config.toml` that does not load stops the UI at
  start, with the error. With the Preferences' `e` and `r` (M2.2h2), the
  UI could start on the defaults and open the Preferences on the error,
  so it is fixed in place.
- **Why later:** the user's call (2026-12-06, the M2.2h2 review): a
  typo should not put you on the defaults without your noticing, and
  the error at start is clear. Decide with a mockup of how the start
  says it.
- **Done when:** a test starts on a broken file and checks the defaults,
  the overlay and its error; docs/GUIDE.md says what happens.

# tmux as a tested terminal

- **Kind:** chore
- **What:** apron-tui is designed to work inside tmux (DESIGN §8.2 `Esc`
  delay, §8.3 keys that always arrive, §4.5 focus and recent input, §8.11
  `notify_passthrough = "tmux"`), but tmux is not one of the tested
  terminals in `docs/TERMINALS.md`.
- **Proposal:** a `keys --record` recording of tmux inside rex (the
  first pick was Ghostty, which waits until after M5: "Ghostty
  compatibility"),
  replayed in CI; a hand check of OSC 52 copy (`set-clipboard`), focus
  events (`focus-events`), extended keys (`extended-keys`), mouse, and
  notifications; setup lines for those options in docs/GUIDE.md;
  possibly detect
  `$TMUX` to wrap notifications without the setting.
- **Why later:** agreed 2026-12-03: rex comes first; tmux stays designed
  for but untested until then.
- **Done when:** the recording is in CI, TERMINALS.md lists tmux, and
  docs/GUIDE.md names the tmux options.

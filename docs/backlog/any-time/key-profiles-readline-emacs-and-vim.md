# Key profiles: readline/Emacs and vim

- **Kind:** feature
- **What:** the default bindings (docs/DESIGN.md §8.3) take keys that
  readline and Emacs users type without thinking: `Ctrl+K` with no text after
  the cursor (switcher; readline: nothing, or Emacs's join with the next line),
  `Ctrl+H`, `Ctrl+T`, `Ctrl+G` (Emacs's cancel; in the input it opens your
  editor, slice M4.1d2); `Ctrl+A`, `Ctrl+E` and `Ctrl+W` (slice M4.1b),
  `Ctrl+K` with text after the cursor, `Ctrl+U` and `Ctrl+Y` (slice M4.1d1),
  and `Ctrl+X` `Ctrl+E` (slice M4.1d2) work as in a shell. Bindings cannot be
  changed in the config yet (DESIGN §8.3 says they can: this item, or a smaller
  one before it, builds that, one binding at a time).
- **Proposal:** a named profile in the config, `keys = "default"`,
  `"emacs"` or `"vim"`, that sets the whole binding table at once: for
  `emacs`, readline editing in the input, `Ctrl+G` as a second `Esc` that
  only closes and cancels (rules 1 and 2 of the `Esc` rule, never entering
  selection mode) in place of the editor, which keeps `Ctrl+X` `Ctrl+E`, and
  the actions moved off those keys onto other keys or slash commands; for
  `vim`, today's table plus vim's habits in selection mode. A profile may also
  say whether the badge shows while typing (Emacs users expect no `WRITE`
  badge; asked on the M2.2b mockup, 2026-12-03). Single bindings in the config
  still override the profile.
- **Why later:** the user chose to backlog it during the M2.2b mockup
  review (2026-12-03). The default table (M2.2b, #47) and the input
  editing keys (M2.3, #116) it waited for are done; that choice alone
  holds it. The basics are for everyone
  (`Ctrl+A`, `Ctrl+E`, `Ctrl+W` and moving by a word built in slice M4.1b;
  `Ctrl+K`, `Ctrl+U` and `Ctrl+Y` in slice M4.1d1); this item keeps the
  profiles.
- **Done when:** each profile is a binding table that passes the binding
  table test (every action has a binding that always arrives, but the four
  that the test names) and the recording-script check; docs/GUIDE.md lists
  the profiles; a profile is chosen
  in `config.toml`. With bindings in the config comes the `^H` notice of
  DESIGN §8.3: `Ctrl+H` bound to something else, and `^H` arrives for
  Backspace, says so once (moved here from slice M2.3a, 2026-12-08).

# `xdg-open` may read `$BROWSER` for the sign-in

- **Kind:** enhancement
- **What:** the sign-in starts the system's opener, not `$BROWSER`
  (M3.10c), because the redirect to 127.0.0.1 would not come back from
  another device. On Linux `xdg-open` itself can fall back to `$BROWSER`
  where it finds no desktop environment, so with `DISPLAY` set and
  `BROWSER=rex-open` the sign-in page may open elsewhere. Found by
  knowing `xdg-open`, not tried. The interim leaves the opener's
  environment as it is, and docs/COMMANDS.md says it may.
- **Proposal:** if it happens, start the sign-in's opener without
  `BROWSER` in its environment.
- **Why later:** it needs a Linux desktop without a desktop environment;
  pasting the redirected address still signs in.
- **Done when:** it was tried on a Linux host with `DISPLAY` set, no
  desktop environment and `BROWSER=rex-open`; then either the sign-in's
  opener starts without `BROWSER`, with a test, or docs/COMMANDS.md
  gives the result in place of its "may".

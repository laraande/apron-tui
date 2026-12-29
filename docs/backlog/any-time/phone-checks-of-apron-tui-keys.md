# Phone checks of `apron-tui keys`

- **Kind:** chore
- **What:** the "by hand in rex" `keys` items of docs/DESIGN.md §12 M1
  that need the phone (PR #23 built the tool). On the phone in rex, run
  `apron-tui keys` and note:
  - whether Return on the phone keyboard sends `CR` or `LF` (if `LF`, the
    UI needs `return_key = "lf"` there);
  - whether a composed or swiped word arrives with its Return in one
    write (the summary's "text and its Return in one write");
  - whether the keyboard capitalizes by itself (the `text "..."` line);
  - whether a swipe arrives as `mouse wheelup`/`wheeldown`;
  - whether `focus out`/`focus in` arrive when the app goes to the
    background and comes back;
  - whether a paste arrives as `paste N bytes` (bracketed paste).
- **Why later:** with M4.1a, on the phone in rex against the Mac; the Pi is
  not needed (the user, 2026-12-28).
- **Done when:** the results are in DESIGN §8.3 (and any decision they
  change, such as the `return_key` default, is taken with the user), and
  the phone recording of the record-and-replay PR is in its test data.

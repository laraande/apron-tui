# A ready tab to try a PR by hand is set up from scratch each time

Before a merge the user tries a UI change in a running app, and a session
builds that by hand: a scenario, a changed `handcheck.conf`, a window, sample
files (3 hits: #776, #786, #816). Fix: `make try PR=<n>` (and `try-close`) on
the hand-check runner, with an optional setup file, and a `pr-ready` step that
opens it unasked; no skill of its own (the user, 2027-01-01). Size: M.

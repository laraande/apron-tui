# `TestRexPicturesFollowTheTerminal` has a data race

- **Kind:** chore
- **What:** on 2026-12-30 the race detector stopped the case "rex answers
  late" (`cmd/apron-tui`) in main's CI run after #785, on Linux arm64; the
  next run on main passed. Pull requests run without `-race`, so only
  main and the nightly run can show it.
- **Cause, from the report:** the test closes the pipe that it gives
  `ui.RunShell` as the keyboard (`defer r.Close()`), and the close races
  with a read of that pipe's descriptor by Bubble Tea's input reader
  (`cancelreader`, its Linux version). Not known yet: whether that reader
  can still be running after `RunShell` has returned.
- **Proposal:** find that out first. If it can, the test closes the pipe
  only once the reader has stopped, or leaves it open until the process
  ends. Look at the other tests that give `RunShell` a pipe too.
- **Why later:** seen once, and the report shows only the test's own close
  in the race, no code of the app.
- **Done when:** the test passes many runs in a row with `-race` on Linux.

# `TestRunShellStatus` reads between two writes

- **Kind:** chore
- **What:** the test (`internal/ui/record_test.go`) waits until the app has
  written its status query, then expects the query for the device
  attributes to be there too. When it reads between the two, it fails with
  "the query was not written". Seen once, in main's CI run after #810
  (2026-12-31, Linux arm64, with `-race`). The cause is read from the test
  and that run's output, not reproduced.
- **Proposal:** wait for both queries in the loop.
- **Why later:** seen once, and the app does nothing wrong.
- **Done when:** the test passes however the two writes are spaced.

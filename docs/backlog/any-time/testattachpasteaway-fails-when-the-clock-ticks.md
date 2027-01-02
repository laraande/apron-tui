# `TestAttachPasteAway` fails when the clock ticks

- **Kind:** chore
- **What:** the test (`internal/ui/attach_test.go`) builds two screens, one
  after the other, and expects them to be the same. The server panel shows
  the time of connecting to the second, so the test fails when a second
  passes between the two. Seen once, in main's CI run after #818
  (2027-01-01, Linux arm64, with `-race`): 22:12:07 against 22:12:08.
- **Proposal:** give both screens the same fixed clock.
- **Why later:** seen once, and the app does nothing wrong.
- **Done when:** the test passes whatever the time between the two screens.

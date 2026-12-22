# fix-interrupt-router-test-hang: a signal test can block for good

Agreed: 2026-12-22
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`TestInterruptRouterIgnore` can
hang the `cmd/apron-tui` tests".

The test (`cmd/apron-tui/signals_test.go`) sends signals to
`interruptRouter.route` over an unbuffered channel. A send returns when
`route` has received the signal, before it reads `quiet` and `to`. After
the end, the test sends two SIGINTs while the editor's ignore is on and
calls `undo()` at once: `route` can see the undo first, take the second
SIGINT as a kill and return. The test's next send then blocks for good,
and the package fails on the test timeout with no message of its own.

One more place in the same test has the same cause, and the test has a
second fault that waiting alone does not fix:

- Same cause: the first SIGINT, sent under `ignore`, can still be unread
  when the test sets its divert. It then goes to the divert and leaves a
  spare `cancelled`, so a later wait returns early and an `undoDivert`
  can race the signal it waited for.
- Second fault: a kill `route` should not make ends `route`, and the
  test sends again without looking for the kill, so it shows as a
  blocked send, not as the test's own message (F3).

Seen in CI on PR #505, 2026-12-20 (Linux arm64, `-race`). Reproduced on
2026-12-22 on a Mac: the test built with `-race` and run with
`-test.count=20000 -test.cpu 2` hangs in under 45 s, in `chan send`.

Severity low: a test fault only. The router is right (a real SIGINT
that races an undo may go either way), and the user, on 2026-12-22,
chose to work it before M3 ends.

## Reproducing test

`TestSendHandledWaitsForTheRoute` (`cmd/apron-tui/signals_test.go`)
fails at the brief commit:

```
signals_test.go:41: signal 1: sendHandled returned with 0 handled
```

The brief's commit adds the helper `sendHandled(sigs, s)` as the plain
send the tests use today, and this test of it. In a `testing/synctest`
bubble it diverts SIGINT to a handler that yields 1000 times and then
counts, sends 100 signals through the helper, and wants each one counted
when the helper returns. The handler never blocks, so a helper that
waits for the router to be idle must see the count. The hang itself
needs thousands of runs to show, so it is not the red test; the builder
may tighten this one, never weaken it.

## Intended behavior

- **F1** `sendHandled` returns only once `route` has handled the signal:
  after the send it calls `synctest.Wait`, so it is used only inside a
  `synctest.Test` bubble.
- **F2** `TestInterruptRouterIgnore` runs in a bubble, sends every
  signal through `sendHandled`, and ends its `route` goroutines before
  the bubble ends. Every behavior it checks today is still checked.
- **F3** If `route` kills on a SIGINT it should drop, the test fails at
  once with its own message (`... killed the process while the editor
  runs`): it checks `killed` after each such SIGINT, before it sends
  another signal.
- **F4** `cmd/apron-tui/signals.go` does not change.

No product path changes, so there is no table of states and inputs.

## Code

- `cmd/apron-tui/signals_test.go`: `sendHandled` (F1) and
  `TestInterruptRouterIgnore` (F2, F3), with the comment on "The second
  send returns once ..." rewritten to say what holds now.
- docs/BACKLOG.md: the entry is removed.
- A prototype of F1 and F2 passed 20000 runs under `-race` with
  `-test.cpu 2` and again with 8, on 2026-12-22.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestSendHandledWaitsForTheRoute` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | `sendHandled` waits with `synctest.Wait` after the send | F1 | test |
| C3 | `TestInterruptRouterIgnore`, built with `go test -race -c`, passes with `-test.count=20000` at `-test.cpu 2` and at 8 (under a minute, run side by side) | F2 | test |
| C4 | Each check of today's `TestInterruptRouterIgnore` is still there: ignore, divert during and after it, SIGTERM, the drop and the kill after the end, `quiet` 0, and the end after an undo | F2 | test |
| C5 | With `route`'s `quiet` case made to need `!ended` (tried in a scratch copy, not committed), the test fails in seconds with `killed the process while the editor runs`, not a deadlock or a timeout | F3 | test |
| C6 | The fix changes no Go file but `signals_test.go` | F4 | test |

## Out of scope

- `TestInterruptRouter` and `TestInterruptRouterHold`: neither has this
  race. The first waits for each signal to be handled before it changes
  the router's state. The second sets a divert right after a SIGTERM,
  which a divert never takes, and waits for a diverted SIGINT before
  its other changes. They stay as they are.
- Any change to `interruptRouter`, such as a hook for tests.

## Stop and ask

- A run of C3 that still hangs or fails: the cause is then something
  else. Leave the fix undone and return what failed.

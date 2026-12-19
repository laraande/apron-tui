# fix-signin-listener-idle-conn: another connection's close cuts off the page

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "The sign-in listener can cut off
the redirect's "go back" page". Found by the M2 code review
(2026-12-15), reading the code against net/http's idle-connection
rules. Severity low: the sign-in succeeds; only the browser's page is
lost.

The loopback listener (`internal/auth/listener.go`) counts connection
state changes in `connState`, not connections: `active` goes up on each
`StateActive` and down on each `StateIdle`, `StateClosed` or
`StateHijacked`, floored at 0. `Close` waits (at most `closeWait`) until
`active` is 0, so that the page of the redirect that ended the wait is
sent whole, then calls `http.Server.Close`, which resets every
connection.

The count goes wrong whenever another connection is open while the
redirect's page is being sent:

- **An idle keep-alive connection** (the browser made an earlier request
  on it, such as for `/favicon.ico`) was counted down already when it
  went from active to idle. `Close` calls `SetKeepAlivesEnabled(false)`,
  which closes idle connections; that `StateClosed` counts down a second
  time, takes the redirect's count to 0, and `Close` resets the redirect
  connection mid-reply.
- **A spare connection** that a browser opened and never used (it goes
  `StateNew` then `StateClosed`) counts down too, if it closes while the
  redirect's page is being sent.

The browser then shows a connection error in place of the page that
says to go back to the terminal. That page is what `closeWait` exists
for (docs/DESIGN.md §7, "The loopback listener", S-L1).

## Reproducing test

`TestListenerCloseWaitsPastOtherConnections`
(`internal/auth/listener_test.go`) fails at the brief commit, in both
subtests:

```
listener_test.go:299: Close returned while the page was still being sent
```

It calls `connState` by hand, with a distinct `net.Pipe` conn for each
connection, in the order net/http gives. The listener's own server has
no real connection, so none of its own state changes interfere and the
test does not depend on timing. One conn goes New, Active (the page
being sent). The other goes New, Active, Idle (subtest "idle
keep-alive") or only New (subtest "spare"). `Close` runs in a goroutine.
Then the other conn goes Closed, and `Close` must still be waiting
200 ms later. Then the page's conn goes Idle, and `Close` must return
promptly (under `closeWait/2`). The second half keeps a fix from passing
by waiting out `closeWait` every time. The builder may tighten the test,
never weaken it.

## Intended behavior

- **F1** `Close` waits for every connection that is serving a request
  when it starts, and only for those: each connection counts once,
  whatever states the others pass through (idle, closed unused, closed
  after idle, hijacked).
- **F2** Unchanged: a spare connection that never served a request does
  not hold up `Close` (TestListenerCloseIgnoresSpareConnection); the
  wait is still at most `closeWait`; the page's text and headers do not
  change.
- **F3** A connection that closes while active (a reset mid-request)
  ends its own wait, and counts once.

## Code

- `internal/auth/listener.go`: `connState` keeps each connection's
  state (a map keyed by the `net.Conn`, an entry removed on
  `StateClosed` and `StateHijacked`), and `active` is the number in
  `StateActive`; `Close`'s wait is unchanged in shape. The comments on
  `connState` and `Close` say so.
- Tests: the reproducing test; the existing listener tests unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestListenerCloseWaitsPastOtherConnections` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A connection active when `Close` starts and closed without going idle (`StateActive` then `StateClosed`) ends the wait promptly; so does one hijacked | F3 | test |
| C3 | A connection's repeated states (Active, Idle, Active again) count it once: `Close` waits for its second request and returns once it goes idle | F1 | test |
| C4 | TestListenerCloseIgnoresSpareConnection and TestListenerCloseFinishesPage unchanged and passing; the map holds no entry for a closed connection after `Close` | F2 | test |
| C5 | Over real connections: a client makes one request on a keep-alive connection (idle after it), then the redirect on a second; the listener closes as the redirect is delivered; the redirect gets the full page, over many rounds as TestListenerCloseFinishesPage runs, under `-race` | F1 | test |

## Out of scope

- The page's text, the timeouts, and `closeWait`'s value.
- Other sign-in paths (`internal/auth` beyond the listener,
  `cmd/apron-tui`).

## Stop and ask

- If the fix seems to need `http.Server.Shutdown`, or a change to the
  server's timeouts, to `Listen`'s signature or to what `Close` returns:
  leave it undone and return the question.

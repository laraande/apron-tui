# fix-retry-after-write-wait: a failed write inside a `retry_after` wait skips the wait

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A failed write inside a server's
`retry_after` wait skips the wait". Found by the re-check of #244's
fixes (2026-12-12), on code already in `main`; not seen in a real run.
Severity: low. It needs a write that fails within the wait, before the
read side reports the close, and it causes one early reconnect, which the
server refuses again.

A server at capacity sends an id-less `retry_after` error (`Server at
capacity`, 30 s) and then closes. The loop keeps the wait (`l.retry`,
`l.retryAt`, `l.retryWhy`, set in `connError`, `internal/client/loop.go`).
The close path (`handle`'s `lostMsg`) and the dead-connection path (`run`)
end with `RetryAfter: l.retryLeft()` and `Brief: l.retryBrief(...)`, so
the client waits for what is left and the status bar shows the server's
message with `Ctrl+T now` (B4 of slice M2.4d, N61). Three other ends,
where a request write fails, call `l.end(Closed, "connection lost", 0)`
instead: the auth write in `granted` (`internal/client/signin.go`), the
`room_list` write in `list` (`internal/client/listing.go`) and the
history probe write in `probe` (`internal/client/identity.go`). When the
write fails before the close is read, the connection ends with no wait
and no brief: the client reconnects at once and the status bar shows
`connection lost`.

Widened on 2026-12-18, after the PR's reviews, at the user's choice
(fold the two older bugs they found into this PR rather than file
them): it also fixes the docs/BACKLOG.md Bugs entries "A timeout,
invalid reply or error reply inside a server's `retry_after` wait
skips the wait" and "`tail` shows a server's `retry_after` wait to the
nanosecond", which that review filed (F4 to F8). The other ends of a
connection inside the wait still end with `l.end(Closed, ..., 0)`: no
reply to `auth` or `room_list` within `ReadTimeout` (`timeout`,
`internal/client/loop.go`); no server frame within `ServerTimeout`
(`run`); an invalid reply to `auth` (`authResult`, `signin.go`) or
`room_list` (`reply`, `loop.go`; `applyList`, `listing.go`); an
error reply to `auth` or `room_list` with a code the client has no
case for; and `auth.ErrLockBusy` (`granted`). An id'd `retry_after`
reply to `auth` (`authResult`) or `room_list` (`reply`) waits only its
own `clampedWait`, even when less is left of the id-less wait. And
`tail` (`cmd/apron-tui/tail.go`) prints the end's `RetryAfter` with
`Duration.String()`, so a wait's remainder shows as `29.869871234s`.

## Reproducing test

`TestN61_FailedWriteWithinRetryAfterWaits`
(`internal/client/retry_write_test.go`) fails at the brief commit:

```
retry_write_test.go:53: State disconnected, Reason "connection lost", Brief "", RetryAfter 0s; want Closed, Brief "Server at capacity", the wait left
```

once for each of its three cases (`auth`, `room_list`, `history probe`).
Each case builds a loop whose connection fails every write
(`failingTransport`), sets a 30 s `retry_after` received just now, and
calls the path under test directly: `granted` with a token grant on a
server that offers `token`, `list` on a server with `rooms`, `probe` on a
server with `history` and without `rooms` (otherwise `probe` returns nil
before it writes). Each expects an `*EndError` that is Closed, has the
`retry_after`'s message as its Brief, and has a RetryAfter above 0 and at
most 30 s.

TestN61_FailedWriteAfterRetryAfterExpired, in the same file, passes at
the brief commit and must still pass after the fix. It sets a
`retry_after` that came a minute ago, so its wait is over, and expects the
end as today: no wait, and a Brief that is empty or the Reason itself.
The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** A request write that fails in `granted`, `list` or `probe` ends
  the connection the way the close and dead-connection paths do: Reason
  `connection lost`, `RetryAfter: l.retryLeft()`, and
  `Brief: l.retryBrief(left, "connection lost")`. Within the wait of an
  id-less `retry_after`, the client waits for what is left of it and the
  status bar shows its message. That is the row N61 already gives a close
  inside the wait (`reconnecting in 30s · <title> · Server at capacity ·
  Ctrl+T now`); no new words.
- **F2** Outside such a wait (none received, or it is over, N61: it counts
  from when the error came) the end is unchanged: no wait, Reason and
  Brief `connection lost`. A `retry_after: 0` (N60) leaves no wait either.
  The session's planned-restart rule reads `l.retryNow` itself, so it is
  unchanged.
- **F3** `granted` still releases the grant before it ends, as now.
- **F4** Every other `Closed` end of a connection inside an id-less
  `retry_after` wait keeps what is left of it, as F1 does, each with
  its own Reason (the log's words, unchanged): the `auth` and
  `room_list` reply timeouts, the `ServerTimeout` end, the invalid
  `auth`, `room_list` and listing replies, and the `auth` and
  `room_list` error replies with a code the client has no case for.
  Within the wait the status bar shows the server's message, as for a
  close (`retryBrief`); outside it, each end is as today (F2's rule).
  The `SignedOut` ends and the dial failures are unchanged.
- **F5** An id'd `retry_after` reply to `auth` or `room_list` waits the
  longer of its own `clampedWait` and what is left of the id-less wait
  (the user's choice, 2026-12-18). The Brief is the message of the
  longer one: the reply's when its wait is the longer (or the same),
  the id-less error's otherwise. Reason stays the reply's own words.
- **F6** `auth.ErrLockBusy` in `granted` (another apron-tui is signing
  in to this server) also waits what is left of the id-less wait, but
  its Brief stays its own message, `another apron-tui process is
  signing in to this server`: that is what the user can act on (the
  user's choice, 2026-12-18). Outside a wait it is as today.
- **F7** `tail` prints the server's wait in whole seconds, the way it
  prints the delay beside it (`roundDelay`), on both lines that show
  it: `tail: reconnecting in 30s at 14:31:35: connection lost (the
  server asks to wait 30s)`.
- **F8** NOTES N61's interim answer says that every `Closed` end
  inside the wait keeps what is left of it, that an id'd `retry_after`
  then waits the longer of the two, and that a busy account lock keeps
  its own message; its Tests line and Tracker row name the new tests.

## Code

- `internal/client/signin.go`, `internal/client/listing.go`,
  `internal/client/identity.go`: the three write-failure ends (F1, F3).
  The builder may share one small helper with the close and dead paths
  (a loop method that ends with the wait left, given a Reason and a
  Brief), as long as those paths behave the same.
- `internal/client/loop.go` (`timeout`, `reply`, the `ServerTimeout`
  end), `internal/client/signin.go` (`granted`, `authResult`),
  `internal/client/listing.go` (`applyList`): F4 to F6. A helper that
  takes a Reason, a Brief and an own wait may serve them all.
- `cmd/apron-tui/tail.go`: F7.
- Tests: the two tests above. The tests named in N61's Tracker row stay
  as they are and pass. For F4 to F7, each fix starts with a test that
  fails without it, in the commit that fixes it.
- NOTES.md: N61's Tests line and Tracker row gain
  `TestN61_FailedWriteWithinRetryAfterWaits` and
  `TestN61_FailedWriteAfterRetryAfterExpired`, in the PR's
  `docs(notes)` commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN61_FailedWriteWithinRetryAfterWaits` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Each of the auth, `room_list` and probe write failures within a `retry_after` wait ends Closed with the wait left and the error's message as Brief | F1 | test |
| C3 | A write failure after the wait is over ends with no wait and Brief `connection lost` or empty (`TestN61_FailedWriteAfterRetryAfterExpired`) | F2 | test |
| C4 | A write failure after a `retry_after: 0` ends with no wait | F2 | test |
| C5 | The grant is released when the auth write fails (`granted` leaves `l.grant` nil) | F3 | test |
| C6 | N61's Tests line and Tracker row name the two new tests | Reproducing test | notes N61 |
| C7 | Each F4 end inside the wait ends Closed with the wait left, its own Reason and the server's message as Brief; outside a wait, as today; one case per end | F4 | test |
| C8 | An id'd `retry_after` to `auth` and to `room_list` waits the longer of the two waits, with the longer one's message, both ways round | F5 | test |
| C9 | `ErrLockBusy` inside the wait waits the rest with its own message as Brief; outside it, no wait | F6 | test |
| C10 | `tail` prints a fractional `RetryAfter` in whole seconds on both of its lines | F7 | test |
| C11 | N61's interim text, Tests line and Tracker row say what F8 says | F8 | notes N61 |
| C12 | The two BACKLOG entries F4 to F7 fix are removed | F4 | design |

No hand check: a local aprond can't make a write fail between its
`retry_after` and its close. The status bar draws the same row as for a
close within the wait, which `TestN61_RetryAfterWaitOffersSkip` covers.

## Out of scope

- The other request writes (`command_list`, `status`, `me`, mutes, the
  outbox, history pages): they don't end the connection when a write
  fails, and the read side reports the close.
- Whether `Ctrl+T` skips a wait: N61, as it is.
- The `SignedOut` ends and the dial failures: no wait of their own.

## Stop and ask

- If any existing test other than the two named here has to change what
  it expects, stop: that is a decision for the user.
- If another path ends the connection `Closed` with no wait that is
  not one named in F1 or F4, list it and stop rather than change it.

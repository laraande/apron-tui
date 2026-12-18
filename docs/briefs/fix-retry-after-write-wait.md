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

`TestN61_FailedWriteAfterRetryAfterExpired`, in the same file, passes at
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

## Code

- `internal/client/signin.go`, `internal/client/listing.go`,
  `internal/client/identity.go`: the three write-failure ends (F1, F3).
  The builder may share one small helper with the close and dead paths
  (a loop method that ends with the wait left, given a Reason and a
  Brief), as long as those paths behave the same.
- Tests: the two tests above. The tests named in N61's Tracker row stay
  as they are and pass.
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

No hand check: a local aprond can't make a write fail between its
`retry_after` and its close. The status bar draws the same row as for a
close within the wait, which `TestN61_RetryAfterWaitOffersSkip` covers.

## Out of scope

- The other request writes (`command_list`, `status`, `me`, mutes, the
  outbox, history pages): they don't end the connection when a write
  fails, and the read side reports the close.
- How long a `retry_after` applies, or whether `Ctrl+T` skips it: N61, as
  it is.

## Stop and ask

- If any existing test other than the two named here has to change what
  it expects, stop: that is a decision for the user.
- If another path ends the connection with a bare `"connection lost", 0`
  that is not one of these three, list it and stop rather than change it.

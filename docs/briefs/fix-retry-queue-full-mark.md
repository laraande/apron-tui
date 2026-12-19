# fix-retry-queue-full-mark: R on a full queue leaves the row stuck on "retrying"

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "R can stay on "retrying the
history" when the command queue is full". Found by the M2 design review
(docs/reviews/design-m2.md, "D-m4. UI-to-client commands come in three
shapes") and the `refactor/client-request` build, 2026-12-15, by reading
the code; never seen in use. Severity: low, but a stuck row has no way
out but a reconnect.

`Session.Retry` (`internal/client/recover.go`) puts its ask on the
session's command queue (16 deep) with a `select` and a `default`: when
16 commands already wait, the ask is dropped and the caller is not told.
`(*Shell).retry` (`internal/ui/states.go`) calls it and, when the server
is live, marks the pane `retrying` at once. The row then reads
"retrying the history…", and `selRetry` refuses R while that mark is
set, so R does nothing until the connection changes (N95: any change of
the connection clears the mark) or the room recovers another way.
`SetMute` and `SetStatus` answer `false` when the queue is full, and
their callers act on it; `Retry` returns nothing.

The UI tests build their shells with a zero `client.Session{}`
(`twoServers`, `internal/ui/shell_test.go`), whose queue is a nil
channel: every send to it takes the `default`, so today each R in those
tests is dropped and the mark is set anyway. Tests that press R and
expect "retrying" need a session whose queue has room once the fix
lands (see Code).

## Reproducing test

`TestRetryAnswersFalseWhenQueueFull` (`internal/client/recover_test.go`)
and `TestRetryQueueFullLeavesRowRetryable` (`internal/ui/states_test.go`)
fail at the brief commit:

```
internal/client/recover_test.go:1133:7: s.Retry("a") (no value) used as value
states_test.go:469: R with a full queue marked the row:
```

The first fails to build: `Retry` returns nothing yet. It makes a
session with `New` and never runs it, so nothing takes the queue: the
first 16 calls must answer true, the 17th false, and the queue must
still hold 16.

The second puts such a session (from `client.New`, never run) on the
shell's live server, fills its queue with 16 `Retry` calls, selects the
failure notice and presses R. The row must not read "retrying", R must
still be offered (`selRetry`), and the status bar must say the F3 line.
The queue is really full, so the shell's R reaches the dropped ask, not
an early return: the server is live and the session is not nil. The
builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** `Session.Retry` returns `bool`: `false` when the command queue
  is full and nothing was queued, `true` otherwise, as `SetMute` does.
  What the loop does with a queued ask is unchanged (between
  connections, before the listing, or for a room not failed, nothing).
- **F2** `(*Shell).retry` sets the pane's `retrying` mark only when
  `Retry` answered `true` and the server is live (N95 unchanged
  otherwise). When it answered `false`, the row keeps offering R.
- **F3** When `Retry` answers `false`, whatever the connection state,
  the status bar says, in the plain style, as `/read`'s "too busy" line
  does:

  ```text
  not retried: too busy; press R again
  ```

- **F4** `internal/client/doc.go`'s command shapes list `Retry` among
  the methods that answer `false` when the queue is full; `LoadOlder`,
  `LoadNewer` and `LoadGap` stay with those that drop the ask without a
  word. The comment on `Retry` says it answers `false`.

## Code

- `internal/client/recover.go`: `Retry` returns `bool` (F1), its
  comment (F4).
- `internal/client/doc.go`: the command shapes (F4).
- `internal/ui/states.go`: `retry` marks only on `true`, and returns the
  notice's command on `false` (F2, F3); its caller in the key handling
  passes that command on.
- `NOTES.md`: N95's interim adds that "retrying" shows only when the ask
  was queued, and its Tracker row names
  `TestRetryQueueFullLeavesRowRetryable` (in the PR's `docs(notes)`
  commit).
- Tests: the two reproducing tests. Tests that press R and expect
  "retrying" (`TestRetryOnFailureRow`, `TestN95_RetryNotStuck`, and the
  R cases in `internal/ui/historyloss_test.go`) get a session from
  `client.New`, never run, in place of the zero `client.Session{}`, so
  their R is queued; what they expect does not change. The client tests
  that call `h.s.Retry` (`limits_test.go`) may check that it answered
  `true`.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRetryAnswersFalseWhenQueueFull` and `TestRetryQueueFullLeavesRowRetryable` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `Retry` answers `true` with room in the queue and `false` when full, queuing nothing then | F1 | test |
| C3 | R with the queue full and the server live sets no `retrying` mark and the row still offers R; R with room in the queue and the server live still shows "retrying the history…" (`TestRetryOnFailureRow` passes, its expectations unchanged) | F2 | test |
| C4 | N95: R between connections, with room in the queue, still shows no "retrying" and no notice (`TestN95_RetryNotStuck` passes, its expectations unchanged) | F2 | test |
| C5 | R with the queue full says exactly `not retried: too busy; press R again` in the plain style, when live and when not live | F3 | test |
| C6 | The historyloss R cases pass with their expectations unchanged | F2 | test |
| C7 | N95's interim and its Tracker row name `TestRetryQueueFullLeavesRowRetryable` | F2 | notes N95 |
| C8 | `doc.go`'s command shapes and `Retry`'s comment say it answers `false` when full | F4 | design |
| C9 | `make handcheck HC=handcheck/m2.3b2.hc` passes unchanged: R in selection mode still reaches a failed post's retry, through the key handling F3 changes. The full queue and a history failure row can't be made against aprond (16 asks waiting on a busy loop; a recovery that fails): C3 and C5 cover them | F2, F3 | hc m2.3b2.hc |

## Out of scope

- `LoadOlder`, `LoadNewer` and `LoadGap`, which drop their ask the same
  way but set no mark: the next scroll or Enter asks again.
- A queued Retry that the loop then ignores (the room is no longer
  failed by the time it runs): the mark is cleared by the room's next
  RoomRecovery or by a change of the connection, as today.
- Other "asking…" marks left after a sign-out: BACKLOG "A status or
  mute asked as the session signs out stays "asking…"".

## Stop and ask

- If any existing test has to change what it expects (not only its
  session fixture, as Code says), stop: that is a decision for the user.
- If another caller of `Session.Retry` exists outside `internal/ui`
  whose behavior would change with the return value, stop and name it.

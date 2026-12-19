# fix-probe-read-limit-loop: an oversized probe reply loops reconnects

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A probe reply above the read
limit is asked for again on every reconnect". Found at the re-check of
the read-limit PR (2026-12-15) by reading the code; it predates that
PR. Severity: low. No server without `rooms` is known, and that path is
frozen (the M2 design review, decision 6). But an honest server can
cause it: 200 records at the 256 KiB frame size the spec allows come to
about 50 MiB, past the 16 MiB read limit.

On a server with `history` and without `rooms`, each sign-in sends one
`history` request without `room_id` (the probe, N6, `probe` in
`internal/client/identity.go`), always with `limit` `PageLimit` (200).
When the connection closes on a frame above the read limit,
`endConnection` (`internal/client/live.go`) halves the limit of each
room request pending (`byReq`, and the page loads in `holdLoads`), but
the probe (`probeID`) is in neither. The next connection asks for the
same 200 records again, gets the same reply and closes again: a
reconnect loop, slowed only by the backoff, that lasts until the
process ends.

The user's decisions (2026-12-18): the probe follows the room rule of
N13, halving down to `MinPageLimit` and giving up after a close at
`MinPageLimit`. Both the halved limit and the give-up last until the
process ends, as a room's halved limit does. A new sign-in, another
account or an identity change does not reset them.

## Reproducing test

`TestN6_OversizedProbeHalvesThenGivesUp`
(`internal/client/identity_test.go`) fails at the brief commit:

```
identity_test.go:530: probe limits [200 200 200 200 200 200 200]
```

It signs in to a `histOnly` server (history, no rooms), replies to each
connection's probe with a page above `ReadLimit` (`big`), and accepts
the reconnect, up to seven times. It expects the limits
`[200 100 50 25 12 10]`. After the close at 10, the next connection is
live and sends no `history` request at all, and a live message still
applies (its room is learned from it, as after `unsupported`). The
"no probe" case reaches the code under test only because the earlier
closes came while the probe was pending. The builder may tighten the
test, never weaken it.

## Intended behavior

- **F1** A connection that closes on a frame above the read limit
  (`websocket.ErrMessageTooBig`) while the probe is pending halves the
  probe's limit for the next probe, by the room rule (`nextLimit`):
  `max(sent/2, MinPageLimit)`. The close does not say which reply was
  too large, so the probe counts as a suspect like every other pending
  request (N13), and halving goes 200, 100, 50, 25, 12, 10.
- **F2** If the probe was sent at `MinPageLimit` when such a close
  comes, the probe is given up. No later probe is sent while the
  process runs, on this or any later connection, sign-in or identity
  change (N73's resend included), and when `history` appears again
  (`serverChanged`). The rooms are then learned from their messages,
  as after `unsupported` (N6). One Info log line says so:

  ```text
  history without room_id too large; rooms come from their messages
  ```

  Each halving logs one Info line too, like a room's (`history limit
  halved`), with no `room_id` and the new limit.
- **F3** The probe's page is validated against the limit it was sent
  with (`probeResult` uses `PageLimit` today): a page of at most the
  halved limit applies as before. Corrected (the user, 2026-12-18): no
  history page is checked for its record count (`store.ValidatePage`
  does not read `limit`), so a page with more records than the limit
  is not refused, before or after this fix; no such check is added
  here.
- **F4** Nothing else changes. A close for any other reason leaves
  the probe's limit as it is. A dropped probe (`dropProbe`, when
  `rooms` appears or `history` goes) is not pending, so it is not
  halved. Room requests and page loads halve as today. A probe that
  succeeds at a halved limit keeps that limit, as a room's completed
  recovery does (N13).

## Code

- `internal/client/loop.go` / `identity.go` / `recover.go`: the
  probe's limit and the "given up" mark live on `sessionState` (it
  outlives connections, as `limits` does); `probe` sends that limit
  and does nothing once the probe is given up.
- `internal/client/live.go`: `endConnection` halves or gives up the
  probe when `tooBig` and `probeID` is set, before it is cleared.
- `internal/client/identity.go`: `probeResult` validates against the
  sent limit (F3).
- Tests: the reproducing test pins N6 and N13. A second test for F3,
  with a halved probe whose page within the halved limit applies. A
  test that a close at a halved limit, for a
  reason other than an oversized frame, keeps that limit (F4), and one
  that `history` that goes and comes back after the give-up sends no
  probe (F2).
- `NOTES.md`: the N6 and N13 entries say the probe halves and then
  gives up, and the Tracker's N6 row names the new tests (in the PR's
  `docs(notes)` commit). `docs/DESIGN.md` §6.7, where the probe is
  described, says the same in one sentence.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN6_OversizedProbeHalvesThenGivesUp` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A close on an oversized frame with the probe pending halves the next probe's limit, down to `MinPageLimit` | F1 | test |
| C3 | After a close at `MinPageLimit`, no probe is sent on later connections, sign-ins or when `history` comes back; one Info line logs it | F2 | test |
| C4 | A probe page within the halved limit applies | F3 | test |
| C5 | A close for another reason keeps the probe's limit; a dropped probe is not halved; room halving unchanged | F4 | test |
| C6 | NOTES N6 and N13 say the probe halves and then gives up, and the Tracker N6 row names the new tests | F1 | notes N6 |
| C7 | DESIGN §6.7 says the probe halves and then gives up | F2 | design |

## Out of scope

- Resuming a known room after a reconnect on a server without `rooms`
  (`history {room_id, after}`): that is still in docs/BACKLOG.md.
- Anything on servers with `rooms`. The probe is never sent there.
- A hand check: no known server lacks `rooms` (aprond, apron-go/11 and
  the demo all have it), so the PR says it was not checked by hand.

## Stop and ask

- If giving up the probe needs a new event or UI text (none is
  intended: the rooms come from their messages, as after
  `unsupported`), stop and return the question.
- If a test that pins today's probe behavior has to change beyond
  the limit it expects, name it and why.

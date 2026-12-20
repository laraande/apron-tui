# fix-join-leave-signed-out: `/join` before Live and `/leave` after a sign-out

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes two BACKLOG Bugs entries: "`/join` while the room list syncs
skips the lookup" and "`/leave` after a sign-out queues into the ended
session". Both were found by the second code review of M3.1d3
(m3/join), 2026-12-18. Both are low severity.

**`/join` before Live.** `joinLine` (`internal/ui/join.go`) looks the
name up among the joined rooms and in the last listing. When neither
has it, `joinAsk` asks the session for the listing. The session's
`notJoinedCmd` (`internal/client/notjoined.go`) asks only when Live
and answers `NotSent: NotLive` otherwise. So a `/join` typed while the
connection is up but not live yet goes wrong. The states are
AwaitServer, SigningIn, and Listing (the bar's `syncing`), at start,
after a reconnect, or during a relist. `joinNoLookup` then queues a
name that is a valid room ID (`/join Ops`) as `room_id` `Ops`, and the
server answers not found, though the room titled Ops would have been
found a moment later. A name with spaces says
`could not look up #my room on <server>: not connected` while the bar
says syncing. The joined rooms are also incomplete before the room
list has come, so a room joined already may not be found yet.

**`/leave` after a sign-out.** `leaveLine` and `queueLeave`
(`internal/ui/localcmd.go`) decide "signed out" from
`s.session == nil` only, while the UI keeps the ended session after a
sign-out. `/join` and `/create` use `writeSignedOut` (`join.go`), which
also reads `s.signedOut` and a `Closed` state. A `/leave` typed after
the sign-out meets no room, because the server's rooms leave the
sidebar with it. What remains is a private room's
`leave 🔒 …? y/N` question still open when the session signs out:
`y` then says `leaving 🔒 ada, bob…` and queues into the dead
session's outbox. DESIGN §8.7's `/leave` row wants
`<server> is not signed in: nothing sent`.

## Reproducing test

`TestJoinWhileSyncingWaitsForLive` (`internal/ui/join_test.go`) fails
at the brief commit:

```
join_test.go:923: "/join Zed": asked while syncing
join_test.go:934: joins [{0 Zed}], waits []
join_test.go:941: bar "could not look up #my room on Example Chat: not connected", waits []
join_test.go:956: asks [0], joins [{0 Zed}], bar "joining #Zed…"
```

It uses `joinShell`, whose `askNotJoined` stub records the asks. An
ask made outside Live is answered with `NotJoined{NotSent: NotLive}`,
as the session does. The test checks four things:

- In each of AwaitServer, SigningIn and Listing, `/join Zed` asks
  nothing, keeps the line waiting with `looking for #Zed…`, asks once
  at `StateChanged{Live}`, and the answer that lists Zed (`zed-id`)
  queues `zed-id`, not `Zed`.
- In Listing, `/join my room` waits instead of saying `not connected`.
- A room `zed` that the room list brings during the wait is found at
  Live among the joined rooms, with no ask: `already in #Zed`.

`TestLeaveAnsweredAfterSignOut` (`internal/ui/leave_test.go`) fails
at the brief commit:

```
leave_test.go:528: y after the sign-out: leaves [{0 dm}], bar "leaving 🔒 ada, bob…"
```

It opens the private room `dm`'s question, sends
`StateChanged{SignedOut}`, and presses `y`. It wants no leave and the
bar `! Example Chat is not signed in: nothing sent`. The
`leaveRoom` stub stands in for the kept session, which is why the
gate must read `s.signedOut`, not only `s.session`.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** A `/join` whose name the joined rooms and the last listing
  don't have, typed while server i is AwaitServer, SigningIn or
  Listing, asks nothing. It waits in `s.joins` (Enter again on it
  waits with it, as today), with the bar `looking for #name…` as an
  ask's wait shows. The user decided the states (2026-12-20):
  connected but not live. Idle, Connecting and Backoff keep today's
  path (the ask, `NotLive`, `could not look up … : not connected`, a
  valid room ID queued as typed).
- **F2** At `StateChanged{Live}`, each line that waits for Live goes
  through the lookup again in order (B4 of M3.1d3, N44): the joined
  rooms by ID then by name, then the last listing by ID then by
  title, then one ask, as `joinLine` does. A hit ends the line as
  today (`already in`, queued, `matches N rooms`). Otherwise it waits
  for the ask's answer as today.
- **F3** A connection that ends while a line waits for Live (a state
  other than AwaitServer, SigningIn, Listing, Live, SignedOut or
  Closed) ends the line as an ask lost to the connection does today.
  The user decided this (2026-12-20). A name that is a valid room ID
  is queued as typed. Any other name says:

  ```text
  could not look up #my room on <server>: the connection ended before it answered
  ```

- **F4** A sign-out or a `Closed` session ends a line that waits for
  Live with the signed-out text, as it does for an ask's wait today
  (`dropJoins`). A new session drops it (`connect`). A sign-in as
  another account ends it with B13's words and queues nothing, a
  valid room ID included:

  ```text
  could not look up #name on <server>: you are signed in as another account now
  ```

  The session sends no `NotJoined` for a wait that never asked, so the
  UI ends such lines itself.
- **F5** `/join`'s follow (`joinfollow.go`, slice M3.1d4) starts at
  Enter and lasts while the line waits for Live, as it does over an
  ask's wait.
- **F6** `leaveLine` and `queueLeave` decide "signed out" with one
  helper shared with `/join` (`writeSignedOut`, or one named for
  both). It reads `s.signedOut`, a `Closed` state, and no session.
  When it is true, `/leave` and a private room's `y` send nothing and
  say:

  ```text
  <server> is not signed in: nothing sent
  ```

  The question stays open across the sign-out (the user, 2026-12-20).
  Only its `y` changes.

## Code

- `internal/ui/join.go`: in `joinLine` (or `joinAsk`), a line that
  meets F1's states waits with no ask (mark it, for example
  `forLive`, so that the NotJoined events of an earlier ask don't end
  it). In `joinState` (or the `StateChanged` path in `events.go`),
  Live reruns the lookup for those lines (F2), and a state that ends
  the connection ends them (F3). The `SignedIn` path with
  `AnotherAccount()` ends them (F4). Cite this brief and spec 4.2.1
  in comments where the waits are kept.
- `internal/ui/localcmd.go`: `leaveLine` and `queueLeave` use the
  shared helper (F6).
- `docs/DESIGN.md` §8.7: the `/join` row says a line typed while
  connected but not live waits for Live, then looks up. The `/leave`
  row's "signed out" gate says a session that ended before any
  sign-in counts too, as `/join`'s does.
- `docs/BACKLOG.md`: both entries removed.
- Tests: the two reproducing tests, plus tests for F3, F4, F5 and the
  unchanged states of F1. Existing tests should not change. If one
  must, Stop and ask.
- NOTES: N44's order is reached on the new path (F2), and N153's
  partial listing is reached after the Live ask. No interim answer
  changes, so no Tracker row changes, unless a test is named
  `TestN44_`/`TestN153_` (then its row lists it).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestJoinWhileSyncingWaitsForLive` and `TestLeaveAnsweredAfterSignOut` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | In Idle, Connecting and Backoff, `/join` keeps today's path: it asks; `NotLive` queues a valid room ID as typed and says `not connected` for a name with spaces | F1 | test |
| C3 | At Live a waiting line follows N44's order: a joined room's name wins over a listed room's ID; two matches say `matches 2 rooms: use the room_id` | F2 | test |
| C4 | Several lines that wait for Live make one ask at Live; Enter again on a waiting line waits once | F2 | test |
| C5 | Backoff during the wait: a valid room ID is queued as typed; a name with spaces says F3's text | F3 | test |
| C6 | A sign-out and a `Closed` session end a line that waits for Live with the signed-out text; a new session drops it | F4 | test |
| C7 | A sign-in as another account during the wait queues nothing (a valid room ID included) and says F4's text | F4 | test |
| C8 | The follow started at Enter opens the room after a wait for Live; an edit during the wait ends it | F5 | test |
| C9 | `/leave` and a private room's `y` send nothing after `StateChanged{SignedOut}` and after `StateChanged{Closed}`, with F6's text | F6 | test |
| C10 | The existing `/join` and `/leave` tests (TestJoinGates, TestJoinListingFails, TestJoinSignedOutEndsWaits, TestJoinClosedIsSignedOut, TestJoinFollowReconnect, TestLeaveGates, TestLeavePrivateQuestion) pass unchanged | F1 | test |
| C11 | `handcheck/m3.1d3.hc` and `handcheck/m3.1d2.hc` pass with `make handcheck`: a `/join` and a `/leave` against aprond once live still do what they did | F2 | hc handcheck/m3.1d3.hc |
| C12 | DESIGN §8.7's `/join` and `/leave` rows say F1 to F4 and F6; both BACKLOG entries removed | F6 | by-hand read the diff |
| C13 | The hostile name of a waiting line is drawn through `typedName` (sanitized), at Live and at F3's and F4's ends | F2 | test |

The states before Live last too short against a local aprond for the
hand-check runner to type a line in them, so the new waits are covered
by the UI tests. C11 checks only that the live path is unchanged.

## Out of scope

- Other gates that read `s.session == nil` alone (`/nick` in
  `localcmd.go`, sends in `input.go`, `markread.go`): file a BACKLOG
  bug for any that is reachable after a sign-out, and don't fix it
  here.
- Closing the `/leave` question at the sign-out (decided: it stays).
- The session asking for the listing outside Live (`notJoinedCmd`
  stays as it is).

## Stop and ask

- Any change to a test other than the reproducing tests and new ones.
- Any new or changed status-bar words beyond F1 to F6's.
- Waiting in states other than AwaitServer, SigningIn and Listing.

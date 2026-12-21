# fix-session-state-gate: one table of what each session state allows

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "`R` after a closed session retries into
the ended session". The code review of fix/signed-out-send-gates found
it on 2026-12-20. It has not been seen in use. Severity: low.

After `StateChanged{Closed}` the UI keeps the session, and the server's
rooms, their failed outbox rows and their failure rows stay in view.
Two keys decide from the session alone:

- `retryPost` (`internal/ui/outbox.go`): `R` on a failed post or
  command row hands the entry back to the ended session's outbox
  (`RetrySend`). No loop reads it, and the bar says nothing.
- `retry` (`internal/ui/states.go`): `R` on a failure row asks the
  ended session's `Retry`. Its queue takes the ask, no answer comes,
  and the bar says nothing.

A SignedOut takes the server's rooms out of view, so `R` reaches no
row there. The gate must still refuse it, for the walk test (F3).

The bug is one more of a kind: each command and key in `internal/ui`
checks the session's state for itself (`writeSignedOut` in
`internal/ui/join.go`, `statusGate`'s `!s.live` in
`internal/ui/localcmd.go`, `s.state == client.Live` in
`internal/ui/completion_server.go`, and others), and #437, #486, #498
and #509 each fixed one that forgot. The BACKLOG "Any time" chore
"One place that says what each session state allows" proposes one
table from the state to what may start in it, read by every action,
and a test that walks every action through every state. This fix is
that chore, and the PR removes the chore's entry.

The user agreed the table below on 2026-12-20. It records what the
code does today; the only change of behavior is F2.

| State | Writes | Requests | Retries | Sign-in |
|---|---|---|---|---|
| connecting | queued | refused | `R` asks | no |
| live | written | sent | `R` asks | no |
| reconnecting | queued | refused | `R` asks; `Ctrl+T` | no |
| ended | refused | refused | refused (F2) | no |
| signed out | refused | refused | refused (F2) | yes |
| not connected | refused | refused | nothing | yes |

- **connecting**: the client states Idle, Connecting, AwaitServer,
  SigningIn and Listing (the first listing and a re-list).
- **live**: Live. **reconnecting**: Backoff. **ended**: Closed.
- **signed out**: SignedOut, or no stored account (`s.signedOut`).
- **not connected**: no session, not signed out: N79's question waits
  or was answered no, or `Server.Problem` (`s.problem`,
  `s.askInsecure`).
- **Writes**: a message, a `//` line, a server command, `/nick`, the
  room writes (`/join`'s queue, the switcher's join, `/leave`,
  `/create`, `/create-private`, `/rename`, `/topic`, `/invite`,
  `/remove`), mark-read (`/read`, `/read all`, `m`). Refused with
  `<server> is not signed in: nothing sent`; mark-read with `not
  connected` (the user's word, 2026-12-20, fix-signed-out-send-gates).
- **Requests**, never queued: `/status`, `/mute`, `/unmute`, the `s`
  and `m` menus, pause (`pauseTargets`), the `/` command list
  (`askable`), the rooms-not-joined listing (`asksListing`,
  `listsNotJoined`). Refused while not live, each with its words
  today. `/join`'s lookup keeps its rules (DESIGN §8.7: in AwaitServer,
  SigningIn and Listing it waits for Live; in Idle, Connecting and
  Backoff it asks and says `not connected`).
- **Retries**: `R` on an outbox row (`retryPost`), `R` on a failure row
  (`retry`), `Ctrl+T` and `/reconnect` (Backoff only, as today).
- **Sign-in**: `Enter` on a signed-out row, `/add-server` (the N79
  question first for a ws:// address of another machine). Ended keeps
  no way back (`/add-server` says `already listed`), as today.
- Local commands (`/help` and the rest) keep their routing; `/help`'s
  "the server can take it" reads the table's Writes column.

## Reproducing test

`TestRetryPostAfterSessionEnds` (`internal/ui/sessiongate_test.go`)
fails at the brief commit:

```
sessiongate_test.go:33: R after disconnected retried [1]
sessiongate_test.go:37: notice "", want "! Example Chat is not signed in: nothing sent"
```

It uses `outShell`, feeds a failed post, selects its row and checks
that it offers `R`, then feeds `StateChanged{Closed}` and presses `R`.
It wants no `RetrySend` (the `retrySend` stub records none) and the
bar `! Example Chat is not signed in: nothing sent`.

`TestRetryFailureRowAfterSessionEnds`
(`internal/ui/sessiongate_test.go`) fails at the brief commit:

```
sessiongate_test.go:63: notice "", want "! Example Chat is not signed in: nothing sent"
```

It uses `statesShell` with a failed recovery, feeds
`StateChanged{Closed}`, checks that the failure notice is selected,
and presses `R`. It wants no `retrying` mark and the same bar text.
`statesShell`'s session is never run, so before the fix its queue
takes the `Retry` and nothing is said: the test reaches `retry`
because the row is still selectable after Closed (checked first).

Both run Closed only: after SignedOut no row is in view to press `R`
on (each test's setup fails there, so it would not reach the code).
The walk test (C4) covers SignedOut at the gate. The builder may
tighten these tests, never weaken them.

## Intended behavior

- **F1** One table in `internal/ui` maps a server's state (the six
  rows above, read from `s.state`, `s.signedOut`, `s.session`,
  `s.problem`, `s.askInsecure` and the test stubs) and an action's
  class to allowed, or refused with the words above. Every action
  listed in the Symptom asks it before it starts, in place of its own
  check: `writeSignedOut` and its wrappers (`joinSignedOut`,
  `createSignedOut`, `leaveSignedOut`), `statusGate`'s `!s.live`,
  `pauseTargets`, `askable`'s Live test, `listsNotJoined`,
  `helpToServer`, `markCheck`. Each refusal keeps its place in its
  gate order (DESIGN §8.7) and its words.
- **F2** `R` on an outbox row and on a failure row ask the table
  (Retries). Ended or signed out: nothing is retried or asked, the
  row keeps offering `R`, and the bar says, as a warning:

  ```text
  ! <server> is not signed in: nothing sent
  ```

  In the other states `R` does what it does today (N95's `not
  retried: too busy; press R again`, N113's wait, no `retrying` mark
  between connections).
- **F3** A test walks every action through every state and checks the
  table's answer; an action is one value of a closed set (a type with
  its list of values), so a new action without a row in the table
  fails the walk test.
- **F4** Nothing else changes: no other word, no other state's
  behavior. The outbox row's `queued` / `queued (offline)` stays a word
  about the connection, not a gate.

## Code

- `internal/ui`: a new file for the table and the action set
  (name it the builder's choice, for example `gate.go`); the callers
  in `join.go`, `create.go`, `localcmd.go`, `input.go`, `invite.go`,
  `rename.go`, `markread.go`, `mute.go`, `completion_server.go`,
  `switcher.go`, `outbox.go`, `states.go` ask it. No import changes
  (DESIGN §2); no change to `internal/client`.
- Tests: the two reproducing tests; the walk test; the existing gate
  tests pass unchanged.
- Docs: DESIGN §8.7 gets one sentence pointing at the table for which
  states refuse a write or a request (the words stay in each row);
  DESIGN §5.4 or §8.6 says `R` after the session ended refuses (F2).
  `docs/BACKLOG.md`: the Bugs entry and the "Any time" chore entry
  removed.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRetryPostAfterSessionEnds` and `TestRetryFailureRowAfterSessionEnds` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | After Closed, `R` on an outbox row and on a failure row keeps the row offering `R` | F2 | test |
| C3 | In Backoff, `R` on a failed post row still calls `RetrySend`, and on a failure row still asks `Retry` with no `retrying` mark (N95) | F2 | test |
| C4 | The walk test runs every action in every state, SignedOut and not connected included, and wants the table's answer | F3 | test |
| C5 | No action in `internal/ui` decides its state gate outside the table: no `writeSignedOut`, no `s.live` or `s.state == client.Live` test in an action's gate | F1 | by-hand read the diff |
| C6 | Every existing test passes unchanged, among them TestSendGatesAfterSignOut, TestHelpLocalAfterSignOut, TestMarkReadAfterClosed, TestRetryQueueFullLeavesRowRetryable, TestRetryOnFailureRow, TestOutboxKeys, TestCommandEditAndRetry and the `/join` wait tests of fix-join-leave-signed-out | F4 | test |
| C7 | N95: `R` with the session's queue full says `not retried: too busy; press R again`, live and in Backoff, after the gate | F2 | notes N95 |
| C8 | N113: `R` is not offered during a `retry_after` wait, and the gate does not change that | F4 | test |
| C9 | N79: a server not connected (N79's no, or a problem) refuses a message with `<server> is not signed in: nothing sent`, as today | F4 | test |
| C10 | N102: `/status` and the `m` menu still refuse before Live (`not connected: nothing sent.`), in Listing too | F4 | test |
| C11 | `handcheck/m3.1b3.hc` passes with `make handcheck`: a command, a `//` message and `/nick` against aprond, once live, still go out | F4 | hc handcheck/m3.1b3.hc |
| C12 | DESIGN §8.7 and §5.4 (or §8.6) as the Code section says; both BACKLOG entries removed | F1 | by-hand read the diff |

The runner cannot close a session mid-run against a local aprond, so
F2 is covered by the UI tests; C11 checks only that the live path is
unchanged.

## Out of scope

- The BACKLOG Bugs entry "A written command or `/nick` with no row and
  no answer can't be ended": it happens while live, not at a state
  gate; it stays for the fix lane.
- The read cursor (`Read`, `ReadEdited`): not an action the user
  starts; it stays as it is.
- A way back for an ended (Closed) server, and any change of the
  status bar's connection words.
- `internal/client`: the session's own checks stay.
- Any gate found that the table cannot express without a new word or
  a change of behavior: file it as a BACKLOG bug, don't change it.

## Stop and ask

- Any cell where the code today does something other than the table
  says: leave that action on its own check and return the question.
- Any new or changed status-bar words beyond F2's.
- Any change to a test other than the reproducing tests and new ones.
- Moving a gate to another place in its order.

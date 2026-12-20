# fix-signed-out-send-gates: `/nick`, sends and commands into an ended session

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "`/nick`, a `//` command and a send queue
into an ended session". The code review of fix/join-leave-signed-out
found it on 2026-12-20. It has not been seen in use. Severity: low. The
write never goes out, but the bar doesn't say so.

The UI keeps a server's session after it signs out or closes
(`StateChanged{SignedOut}` or `{Closed}`). Five gates decide "signed
out" from `s.session == nil` alone (or its test stub), so they let a
line through to the ended session:

- `nickLine` (`internal/ui/localcmd.go`): `/nick Ada`.
- The message send in `submit` (`internal/ui/input.go`): a message,
  and a `//` line sent as one.
- `serverCommand` (`internal/ui/input.go`): a server command, such as
  `/kick bob` or `/help kick`.
- `helpToServer` (`internal/ui/input.go`): a bare `/help` is sent to
  the server rather than opening the local help.
- `markCheck` (`internal/ui/markread.go`): `/read`, `/read all` and
  `m` are handed to the ended session. They wait for an answer that
  never comes, and the bar says nothing.

The room writes (`/join`, the switcher's join, `/create`, `/leave`,
`/rename`, `/topic`, `/invite`, `/remove`) already use
`writeSignedOut` (`internal/ui/join.go`), which also reads
`s.signedOut` and a `Closed` state. #498 moved `/leave` onto it. This
fix does the same for the five gates above.

After a sign-out, the server's rooms leave the view. A line reaches
that server only with no room in view, through `serverAt` (`/nick`)
or the view's server row (a message, a command). After a `Closed`
session, the rooms stay in view, so every line reaches it.

## Reproducing test

`TestSendGatesAfterSignOut` (`internal/ui/localcmd_test.go`) fails at
the brief commit:

```
localcmd_test.go:829: names ["Ada"], posts 0, commands []
localcmd_test.go:832: bar "› /nick Ada", draft "", history ["/nick Ada"]
localcmd_test.go:832: bar "! no room to send to yet: nothing sent", draft "hello", history []
localcmd_test.go:829: names [], posts 0, commands ["/kick bob"]
localcmd_test.go:829: names [], posts 1, commands []
```

For SignedOut and Closed, it types each of `/nick Ada`, `hello`,
`//me waves`, `/kick bob` and `/help kick`. It wants nothing sent, the
draft kept, the history unchanged, and the bar
`! Example Chat is not signed in: nothing sent`.

- **SignedOut** uses `soloShell`: one server with a session, live and
  signed in, its sends recorded by the `send`, `sendCmd` and
  `sendName` stubs. After the sign-out the view stays on that server
  with no room, so `serverAt` and the view's server are server 0. The
  test checks this first.
- **Closed** uses `localShell`. The test checks that `#general` stays
  in view.

The stubs stand in for the kept session. This is why each gate must
read `s.signedOut` and the state, not only whether there is a session
or a stub.

`TestHelpLocalAfterSignOut` (`internal/ui/localcmd_test.go`) fails at
the brief commit:

```
localcmd_test.go:855: stack INSERT, commands ["/help"], draft ""
```

After SignedOut (`soloShell`) and Closed (`localShell`), a bare
`/help` must open the local help overlay and send nothing.

`TestMarkReadAfterClosed` (`internal/ui/markread_test.go`) fails at
the brief commit:

```
markread_test.go:608: "/read": asks [{ID:1 Room:general All:false User: Epoch:0}], notice "", draft "", history []
```

After Closed, with `#general` in view and the `markHook` recording,
`/read` and `/read all` must ask nothing, say `not connected`, and
keep the draft.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** `nickLine`, the message send and `serverCommand` decide
  "signed out" through `writeSignedOut` (or a helper named for every
  write that it calls), with their test stub as its `stub`. When that
  helper is true, the line sends nothing and keeps the draft, unsaved.
  The bar says the text these gates already use (DESIGN §8.7):

  ```text
  <server> is not signed in: nothing sent
  ```

  Each gate stays where it is in its order. In the send, it comes
  before "no room to send to yet". In `serverCommand`, it comes after
  "this server has no commands". In `nickLine`, it comes before
  N142's "already" check.
- **F2** `helpToServer` uses the same helper: after a sign-out or a
  `Closed` session, a bare `/help` opens the local help overlay. It
  is saved, the draft clears, and nothing is sent, as with no session
  today (the user, 2026-12-16).
- **F3** `markCheck` uses the same helper with `markHook` as its stub.
  When it is true, `/read`, `/read all` and `m` say `not connected`,
  their word for no session today (B12, N79). The user decided to
  keep that word (2026-12-20). Nothing is asked, and the draft stays.
- **F4** Nothing else changes. While offline (Idle, Connecting,
  Backoff) or before the first sign-in (AwaitServer, SigningIn,
  Listing), with the session alive, these lines are still queued, as
  DESIGN §8.7 and D§5.4 say. A server with no session at all still
  gets the same refusal.

## Code

- `internal/ui/localcmd.go`: `nickLine` (F1).
- `internal/ui/input.go`: the send's gate in `submit`,
  `serverCommand` (F1), and `helpToServer` (F2).
- `internal/ui/markread.go`: `markCheck` (F3).
- `internal/ui/join.go`: `writeSignedOut`'s comment says it is every
  write's gate, not only a join's or a create's. Rename it only if
  the new name is clearer for all of them.
- `docs/DESIGN.md` §8.7: the `/nick` row's "Signed out", the `/help`
  row's "no session (signed out)", and the "Signed out" row of the
  table at line ~4698 say that a session that ended (`Closed`) counts
  too, as `/join`'s gate does. The `/read` row, if it names its
  gates, says the same.
- `docs/BACKLOG.md`: the entry is removed.
- Tests: the three reproducing tests, and tests for F4. Existing tests
  should not change. If one must, Stop and ask.
- NOTES: N142's check is reached only after the gate, and B12 and
  N79's `not connected` stays. No interim answer changes, so no
  Tracker row changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestSendGatesAfterSignOut`, `TestHelpLocalAfterSignOut` and `TestMarkReadAfterClosed` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `/nick`, the send and `serverCommand` read one helper shared with `/join` and `/leave`; no gate in `internal/ui` decides "signed out" from the session alone (`statusGate`'s `!s.live` aside) | F1 | by-hand read the diff |
| C3 | In Backoff, and in SigningIn before the first sign-in, a message, a `//` line, a command and `/nick` are still queued (each reaches the new gate) | F4 | test |
| C4 | After `StateChanged{Closed}`, `/nick` with your current name says F1's text, not N142's "already" text | F1 | test |
| C5 | A bare `/help` after SignedOut and Closed opens the local help: saved, the draft cleared, nothing sent | F2 | test |
| C6 | `/read` after Closed says `not connected` and asks nothing; after Backoff it still asks | F3 | test |
| C7 | The existing tests pass unchanged: TestNickSignedOutAndOffline, TestCommandHelpWithoutSessionOrFrame, TestCommandHelpWordsEachState, TestMarkReadNotConnected, TestMarkReadWelcomeAndSignedOut, TestLeaveTypedAfterSignOut | F4 | test |
| C8 | `handcheck/m3.1b2.hc` and `handcheck/m3.1b3.hc` pass with `make handcheck`: a command, a `//` message and `/nick` against aprond, once live, still go out | F4 | hc handcheck/m3.1b3.hc |
| C9 | DESIGN §8.7's `/nick`, `/help` and "Signed out" rows say a `Closed` session counts; the BACKLOG entry removed | F1 | by-hand read the diff |

The runner cannot sign a session out or close it mid-run against a
local aprond, so the new refusals are covered by the UI tests. C8
checks only that the live path is unchanged.

## Out of scope

- `statusGate` (`/status`, `/mute`): it already refuses while not
  live (`!s.live`), which covers SignedOut and Closed.
- The sidebar, the status bar's connection words, or what a
  signed-out server's row does.
- Any other gate found that still reads the session alone: file it
  as a BACKLOG bug, and don't fix it here.

## Stop and ask

- Any change to a test other than the reproducing tests and new ones.
- Any new or changed status-bar words beyond F1 to F3's.
- Moving a gate to another place in its order than F1 says.

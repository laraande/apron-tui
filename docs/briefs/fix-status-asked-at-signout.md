# fix-status-asked-at-signout: a status or mute asked at sign-out stays asking

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A status or mute asked as the
session signs out stays "asking…"". Found by the M2 code review
(2026-12-15, seams pass), by reading the code. Severity: low: it needs
a sign-out in the same moment, and a restart clears it.

`SetStatus` and `SetMute` (`internal/client/status.go`, `mute.go`) put
a function on the session's command queue, and the UI marks the server
(`askingStatus`) or the room (`askingFor`) as asking
(`chooseStatus` in `internal/ui/yourstatus.go`, `sendMute` in
`internal/ui/mute.go`). Only a `StatusResult` or `MuteResult` clears
the mark. When the session ends for good in that moment, `Run`
(`internal/client/session.go`) returns and nothing reads the queue
again, so no result comes. That happens at a SignedOut (an id-less
`denied`, or your account removed, N71) and at a Closed (a permanent
failure before the first sign-in). The marks live on the UI's `server`,
which outlives the session (a new sign-in Adopts a new session into the
same `server`). So the heading's `asking…`, the status menu, `/status`,
the room's mute menu and `/mute` keep answering `<server>: asking…`
until a restart, even after a new sign-in.

A request that was already sent when the connection ended is answered
today: `Run` emits `lostMutes` and `lostStatus` (`Lost`) before the
SignedOut event. And a request queued during a Backoff wait runs with
no connection and is answered `NotLive`. Only the queued function that
never runs is unanswered.

The UI already drops the `/` command list's wait at a SignedOut
(`cmdList.onState`, B8), so the fix follows that pattern in the UI.
It does not answer the queue in the client.

## Reproducing test

`TestAskingEndsWhenSessionEnds` (`internal/ui/localcmd_test.go`) fails
at the brief commit:

```
--- FAIL: TestAskingEndsWhenSessionEnds/signed_out
    localcmd_test.go:422: after signed out: askingStatus true, askingFor map[general:true]
--- FAIL: TestAskingEndsWhenSessionEnds/disconnected
    localcmd_test.go:422: after disconnected: askingStatus true, askingFor map[general:true]
```

On `localShell(true)` (Example Chat, with `status` and `dnd`), it
enters `/status dnd` and `/mute 5m`, checks that both were sent and that
`askingStatus` and `askingFor["general"]` are set, then feeds a
`StateChanged` of SignedOut (one subtest) or Closed (the other, named
`disconnected` by `State.String`), with no result for either ask. It
expects `askingStatus` false and `askingFor` empty. No result is fed,
as the session sends none, so only the code that handles the state
change can clear the marks. The builder may tighten it, never weaken
it.

## Intended behavior

- **F1** A StateChanged of SignedOut or Closed for a server clears that
  server's `askingStatus` and every entry of its `askingFor` (the pause's
  `""` included). It says nothing new: the sign-out's or the failure's
  notice and state row are what the user sees, as today. The heading
  loses its `asking…`. The status menu, `/status`, the mute menus and
  `/mute` work again once the server is live.
- **F2** Other states (Connecting, Backoff, Live, Idle) leave the marks
  as they are. A request sent before a Backoff is answered `Lost`, and
  one queued during the wait `NotLive`, as today. The result clears the
  mark, as today.
- **F3** A result that arrives for a server with no mark changes the
  screen as today: `muteResult` and `statusResult` work whether or not
  the mark is set.

## Code

- `internal/ui`: where the UI follows a server's StateChanged
  (`Shell.event` in `events.go`, or a state helper beside
  `cmdList.onState`), clear `askingStatus` and `askingFor` for SignedOut
  and Closed (F1). Cite the BACKLOG cause in a comment: Run returns, and
  the queued ask is never run.
- Tests: the reproducing test. `TestStatusLine`, `TestMuteLineWhileAsking`,
  `TestMuteResults` and `TestStatusResults` keep passing unchanged. A
  new case for F2: a Backoff leaves both marks set, and the `Lost`
  results then clear them.
- `handcheck/status-asked-at-signout.hc` (C7): the sign-out path the
  fix's code runs on, against a local aprond. The scenario language
  cannot reach the race itself: an ask made after `server restart`
  meets a connection that is not live and is answered `NotLive`.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestAskingEndsWhenSessionEnds` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | SignedOut and Closed clear `askingStatus` and every `askingFor` entry, the pause's `""` included (a case with a pause asked from Preferences) | F1 | test |
| C3 | After the clear and a new SignedIn and Live, `/status dnd` on that server is sent, not answered `asking…` | F1 | test |
| C4 | A Backoff leaves both marks set; the `Lost` `StatusResult` and `MuteResult` that follow clear them | F2 | test |
| C5 | A `MuteResult` or `StatusResult` arriving after the clear shows its notice as today, with no panic and no mark set | F3 | test |
| C6 | A SignedOut of one server leaves another server's marks set | F1 | test |
| C7 | `make handcheck`: on the heading, `s` then `2` sets Do not disturb (`dnd` after the host, no `asking…`); `server restart` signs the account out; the sign-out shows, the heading has no `asking…`, and `s` answers as for a server that is not connected | F1 | hc status-asked-at-signout.hc |

## Out of scope

- Answering the queued functions in the client before `Run` returns
  (the entry's other option): the UI fix covers every ask that shows
  `asking…`. The queued function stays unrun.
- Other queued asks (`Retry`, `AskCommands`, `AskNotJoined`, the page
  loads): `AskCommands` is dropped at SignedOut already (B8), and the
  joins have their own sign-out path (`joinSignedOut`). A gap the
  builder sees there goes to docs/BACKLOG.md as a new Bugs entry, not
  into this fix.
- The status bar's "setting your status on <server>…" notice: it ends
  on its own timer, as today.

## Stop and ask

- If clearing at Closed turns out to drop a mark that a later result can
  still clear (a Closed after which the same session goes on), leave
  Closed out, keep SignedOut, and return the question.

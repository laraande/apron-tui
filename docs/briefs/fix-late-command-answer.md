# fix-late-command-answer: a late answer goes under the next command

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A late answer of a discarded command
shows under the room's next one".

In #ops, `/kick @bob` gets no reply for 30 s, `x` ends it, and `/topic-x` is
sent. The server then answers the `/kick` with its `~private` notice.
`linkAnswer` (`internal/ui/notices.go`) takes it as the answer of the room's
written command, so the server log shows it under `/topic-x`. `e` on a
command that may have run does the same.

Found by a code review on 2026-12-20, never seen in use; severity low. The
user lifted the hold on low bugs for this one (2026-12-23).

fix-stalled-command-no-row closed this for a command with no room, with
`roomlessHeld`. A command with a room is ended by the user instead, in
`discardRow` and `editRow` (`internal/ui/outbox.go`), which set no hold.

## Reproducing test

Two tests in `internal/ui/latecommand_test.go`, a new file, fail at the brief
commit:

- `TestN145_NoLinkToNextAfterDiscard`: a stalled command is ended with `x`.
  A notice while the room's next command is written is not under that
  command; it still shows in the room. The command after that takes its
  notice again. (Its cases `x unconfirmed`, `x expired` and `e expired`
  asked for a hold that F1 no longer sets, the user, 2026-12-23: at HEAD
  they expect the link.)
- `TestN145_DiscardHoldKept`: after the `x`, the end of an older command, or of
  one never written, does not bring the link back.

```
latecommand_test.go:73: the late notice is under the next command:
  ["#general › /kick @bob — discarded; it may still run"
  "#general › /topic-x" "  | a notice"]
```

Each case reaches `linkAnswer` with a written command of the same room: the
helper checks that the notice came into the room and that `/topic-x` has its
log entry.

## Intended behavior

A *hold* on a room: no notice of that room is linked to a command.

- **F1** `x` or `e` on a command with a room whose answer may still come on
  this connection sets a hold on its room: one with a write on the current
  connection that got no answer. The session says so in a new field of the
  entry, not the UI from the state or the words. It holds in any state:
  sending, being written at that moment, or queued or failed by a
  `retry_after` that answered only one of two writes (`R` on a stalled
  one). A reply of no known shape is no answer here, so that entry sets a
  hold too, also once `R` queued it again. Unconfirmed, Expired, and any
  other whose writes were all on an earlier connection set none: a
  `~private` notice goes to "only this connection" (A.1, informative). The
  room is the command's own, also when its row shows in another room
  because its own is gone.
- **F2** While the hold is on, a `~private` notice of that room is a notice as
  any other: in the room, at the time it came, or in the server's log when
  the room is not in the sidebar. That holds for the next command's own
  answer too: nothing tells the two apart (N145).
- **F3** The hold ends when the server answers, with a result or an error, a
  command of that room sent after the discarded one (a higher `Key`), or
  when the connection ends, whichever is first. The end of an older
  command, in an event in flight at the `x`, does not end it, nor does one
  never written (`ownError`, N146). An answer that leaves the command in
  the outbox (a `retry_after`, a reply of no known shape) does not end it
  either: only a `CommandDone` does. A relist (Listing) is no end of the
  connection.
- **F4** `x` or `e` on any other command sets no hold and leaves one that is on
  as it is: one never written, one whose every write got a `retry_after`,
  or one written only on an earlier connection.
- **F5** A hold is for one room of one server. Every sign-in with a new
  session drops it, with the outbox taken over or not: that is a new
  connection. The server naming another account on the same connection
  leaves it.
- **F6** `roomlessHeld` follows the same rule: set by the same field when
  `commandsFailed` drops a command with no room, ended by the connection's
  end too. After a reconnect the next command with no room takes its
  notices.
- **F7** A write answered `retry_after` while an earlier write of the same
  entry has no answer leaves the entry marked `MayBePosted`, for every
  kind of entry. "Earlier" is since the entry was made or last failed: a
  write that an earlier failure answered (`denied`, say) does not count,
  nor does one made as another user. A mark once set stays, also when the
  first write's own `retry_after` comes later.
- **F8** Words change only through F7's mark, to words the app has already:
  - `x` and `e`: `discarded; it may have run`, a post's `it may have been
    posted: check the room before sending it again`, a save's or reaction's
    own;
  - the row once the wait is over: `queued — it may have run already`;
  - a delete that failed so refuses an edit or a move of its message (`may be
    deleted already — x discards the delete first`), and the count at a
    sign-in as another user has the marked ones;
  - `rate limited — sending again in 5s` and `failed: rate limited three
    times in a row` stay as they are.
- **F9** A request written twice on one connection under one id (`R` on a
  stalled entry) may get two replies. After an error reply `internal/proto`
  goes on waiting for the other; after a result it does not. A result that
  comes so ends the entry as done, also one queued again or failed: it is
  not sent again (the user, 2026-12-23). With two writes open, an error is
  taken as the newest one's.

One room's states against inputs:

| State | `x` or `e`, F1's | `x` or `e`, F4's | A newer command's `CommandDone` | An older one's | One ends never written | The connection ends | A notice while a command is written |
|---|---|---|---|---|---|---|---|
| no hold | hold (F1) | no hold (F4) | no hold | no hold | no hold | no hold | linked, as today |
| hold | hold, for the newer of the two (F1) | hold (F4) | no hold (F3) | hold (F3) | hold (F3) | no hold (F3) | not linked (F2) |

Orders of events:

| Order | What happens |
|---|---|
| the command's result comes before the `x` | the session no longer has it: `x` does nothing, no hold |
| `x`, then the late notice with nothing written | a notice of its own, as today; the hold stays on |
| `x`, the late notice, then the next command's own notice and result | neither is linked; the result ends the hold (F2, F3) |
| `x`, the next command's result, then the late notice | no hold: linked if a third command is written then, a case left open (N145) |
| `x`, then a post in the room and its result | the hold stays on: only a command's answer ends it (F3) |
| `x`, then the next command gets `retry_after`, or its reply has no known shape | the hold stays on (F3); `x` or `e` on that one moves it to that one (F1); `R` and then its result ends it (F3) |
| `x`, then the connection ends | no hold: after the reconnect the next command takes its notice (F3) |
| written, the connection ends, then `x` or `e` (unconfirmed or expired) | no hold (F1) |
| written, a reconnect, written again there, then `x` | hold: the new write is open (F1) |
| `R` on a stalled command, `retry_after` to one write, then `x` or `e` | hold, and the words say it may have run (F1, F7) |
| the same, then the other write's `retry_after`, then `x` | no write is open: no hold; the mark and its words stay (F4, F7) |
| `x`, a sign-in that takes the outbox over | no hold (F5) |
| the command's room is gone, `x` on its row in another room | hold on the command's room, none on the other (F1) |
| `x`, the room left and joined again on one connection | the hold stays on (F3) |

## Code

- `internal/ui/shell.go`: the holds, beside `roomlessHeld`: by room, the `Key`
  of the newest command discarded there.
- `internal/ui/outbox.go`: `discardRow` and `editRow` set it in one shared
  place, from the entry `discardPost` returns and its new field.
- `internal/ui/command.go`: `commandDone` ends it (F3); `commandsFailed`
  reads the new field (F6).
- `internal/ui/events.go`: the end of the connection drops both holds.
- `internal/ui/notices.go`: `linkAnswer` reads it (F2).
- `internal/ui/signin.go`: cleared at every sign-in with a new session.
- `internal/client`: the writes with no answer on this connection, and the
  field that says so (F1), in `outbox.go`, `outboxstep.go`,
  `outboxreply.go` and `outboxidentity.go`; the mark (F7) in `retryAfter`.
  `ran()` alone does not do: it counts a write that was refused.
- `internal/proto/conn.go`: `resolve` waits for the other reply (F9).
- NOTES.md: N145's text says what the hold does for a room and its cost (F2);
  its Tracker row names the new tests. Its two open points this change
  settles go (the connection, `R` then `retry_after`). N113 says F7. A new
  entry holds F9's question (one reply or two, spec 1.1 and 1.2) and its
  interim answer.
- docs/GUIDE.md and docs/DESIGN.md: when a hold ends (F3, F6).
- docs/BACKLOG.md: the entry named in the Symptom is removed.
- `handcheck/fix-late-command-answer.hc`, new (C10).
- Tests: the reproducing tests, and those of C2 to C5, C8, C9 and C11 to C16.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The two reproducing tests fail at the brief commit and pass at HEAD, not weakened but for the three cases F1 reversed | Reproducing test, F1, F2, F3 | test |
| C2 | A notice held back in a room not in the sidebar is an entry of its own in the server's log | F2 | test |
| C3 | `x` on a command never written, and `x` and `e` on one failed by `retry_after` with no write open, set no hold: the next command's notice is under it; with a hold on, they leave it on | F4 | test |
| C4 | With a hold on #general, a command in #ops and one with no room still take their notices; with `roomlessHeld` on, one in #general does; another account named on the same connection keeps the hold | F5 | test |
| C5 | Both holds go at a sign-in that drops the outbox and at one that takes it over | F5, F6 | test |
| C6 | N145's entry and Tracker row say it and name TestN145_NoLinkToNextAfterDiscard and TestN145_DiscardHoldKept | F2, F3 | notes N145 |
| C7 | TestCommandLogDiscardAndEdit and the outbox goldens pass unchanged | F8 | test |
| C8 | `x` and `e` on a command queued again with a write open set a hold; `x` on a row shown in another room, its own gone, holds the command's room and not that one | F1 | test |
| C9 | With a hold on, the next command going back to queued by `retry_after` keeps it; its result then ends it | F3 | test |
| C10 | Against aprond, `/help` twice in #design: each has its answer's count of lines under it in the server's log, so an answered command leaves no hold | F4 | hc fix-late-command-answer.hc |
| C11 | The connection's end drops the hold, and a relist does not; `x` and `e` on an unconfirmed or expired command set none | F1, F3 | test |
| C12 | TestN145_HoldKeptAfterFailure, reworked: the end of the connection ends `roomlessHeld`, an expired roomless command sets none, one with a write open does | F6 | test |
| C13 | The client's field over a real exchange: true once written, false after its answer or the connection's end, true again when written on the next, true after `R` and one `retry_after`, false after the second | F1 | test |
| C14 | `R` on a stalled post, save, reaction and command, then `retry_after`: marked. One write and `retry_after`, a refused post sent again by `R` then `retry_after`, and one sent again as another user: not marked | F7 | test |
| C15 | After C14's marked `retry_after`, `x` and `e` on a command and a post show F8's words | F8 | test |
| C16 | A request written twice: after an error a second reply is taken, after a result none is; a late result ends an entry queued again; a reply of no known shape to one of the two is pinned | F9 | test |

The late answer itself has no scenario: it needs a server that answers after
30 s, which a local aprond can't give. The tests pin it.

## Out of scope

- Telling a late answer from the next command's own: the spec gives a notice
  no request id (N145, upstream).
- Where the notice shows in the room: by the time it came, so still after
  the next command's line there.
- The words and the stall of an entry with no row.
- A command ended by the client's own "no commands" error (N146) while its
  write is open, with `command` taken away and given back on one
  connection: left open in N145.
- `handcheck/m3.1b4.hc`, whose second check fails on `main` already
  (2026-12-23): Enter after `/kick @bob` sends `/kick @guest_1`.

## Stop and ask

- Any change to words the user sees beyond F8.
- A change of `internal/client` or `internal/proto` beyond F1's field, F7's
  mark and F9.

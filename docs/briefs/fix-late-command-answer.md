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

- `TestN145_NoLinkToNextAfterDiscard`: a command stalled, unconfirmed or
  expired is ended with `x`, or expired with `e`. A notice while the room's
  next command is written is not under that command; it still shows in the
  room. The command after that takes its notice again.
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

- **F1** `x` or `e` on a command with a room whose answer may still come sets
  a hold on its room. That is one the session gives back as Sending,
  Unconfirmed or `MayBePosted`: just those whose words say `it may still run`
  or `it may have run`. This holds in any state (queued again by `R`, being
  written at that moment) and after an answer that settled nothing (a reply
  of no known shape, a `retry_after` to a resend). The room is the command's
  own, also when its row shows in another room because its own is gone.
- **F2** While the hold is on, a `~private` notice of that room is a notice as
  any other: in the room, at the time it came, or in the server's log when
  the room is not in the sidebar. That holds for the next command's own
  answer too: nothing tells the two apart (N145).
- **F3** The hold ends when the server answers, with a result or an error, a
  command of that room sent after the discarded one (a higher `Key`). The end
  of an older one, in an event in flight at the `x`, does not end it, nor
  does one never written (`ownError`, N146). An answer that leaves the
  command in the outbox (a `retry_after`, a reply of no known shape) does not
  end it either: only a `CommandDone` does.
- **F4** `x` or `e` on any other command, whose words are `discarded` or `back
  in the input` alone, sets no hold and leaves one that is on as it is: one
  never written, or refused by three `retry_after` with no earlier write
  left open.
- **F5** A hold is for one room of one server. Other rooms, and commands with
  no room (`roomlessHeld`), are as today. It goes where `roomlessHeld` goes at
  a sign-in: with the outbox it belongs to. It stays where that stays: when
  the outbox is taken over, and when the server names another account on the
  same session.
- **F6** No words change, in the row, the status bar or the log.

One room's states against inputs:

| State | `x` or `e`, F1's | `x` or `e`, F4's | A newer command's `CommandDone` | An older one's | One ends never written | A notice while a command is written |
|---|---|---|---|---|---|---|
| no hold | hold (F1) | no hold (F4) | no hold | no hold | no hold | linked, as today |
| hold | hold, for the newer of the two (F1) | hold (F4) | no hold (F3) | hold (F3) | hold (F3) | not linked (F2) |

Orders of events:

| Order | What happens |
|---|---|
| the command's result comes before the `x` | the session no longer has it: `x` does nothing, no hold |
| `x`, then the late notice with nothing written | a notice of its own, as today; the hold stays on |
| `x`, the late notice, then the next command's own notice and result | neither is linked; the result ends the hold (F2, F3) |
| `x`, the next command's result, then the late notice | no hold: linked if a third command is written then, a case left open (N145) |
| `x`, then a post in the room and its result | the hold stays on: only a command's answer ends it (F3) |
| `x`, then the next command gets `retry_after`, expires, or its reply has no known shape | the hold stays on (F3); `x` or `e` on that one moves it to that one (F1); `R` and then its result ends it (F3) |
| `x`, a reconnect of the same session, as the same or another account | the hold stays on, as `roomlessHeld` does (F5) |
| `x`, a sign-in that takes the outbox over | the hold stays on (F5) |
| the command's room is gone, `x` on its row in another room | hold on the command's room, none on the other (F1) |
| `x`, the room left and joined again | the hold stays on (F3) |

## Code

- `internal/ui/shell.go`: the holds, beside `roomlessHeld`: by room, the `Key`
  of the newest command discarded there.
- `internal/ui/outbox.go`: `discardRow` and `editRow` set it in one shared
  place, from the entry `discardPost` returns.
- `internal/ui/command.go`: `commandDone` ends it (F3).
- `internal/ui/notices.go`: `linkAnswer` reads it (F2).
- `internal/ui/signin.go`: cleared at both places that clear `roomlessHeld`.
- No change expected in `internal/client`.
- NOTES.md: N145's text says what the hold does for a room and its cost (F2);
  its Tracker row names the new tests.
- docs/BACKLOG.md: the entry named in the Symptom is removed.
- `handcheck/fix-late-command-answer.hc`, new (C10).
- Tests: the reproducing tests, and those of C2 to C5, C8 and C9.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The two reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test, F1, F2, F3 | test |
| C2 | A notice held back in a room not in the sidebar is an entry of its own in the server's log | F2 | test |
| C3 | `x` on a command never written, and `x` and `e` on one failed by `retry_after` with `MayBePosted` unset, set no hold: the next command's notice is under it; with a hold on, they leave it on | F4 | test |
| C4 | With a hold on #general, a command in #ops and one with no room still take their notices; with `roomlessHeld` on, one in #general does | F5 | test |
| C5 | The hold goes at both sign-in cases of TestStalledStateGoesWithTheOutbox | F5 | test |
| C6 | N145's entry and Tracker row say it and name TestN145_NoLinkToNextAfterDiscard and TestN145_DiscardHoldKept | F2, F3 | notes N145 |
| C7 | TestCommandLogDiscardAndEdit and the outbox goldens pass unchanged | F6 | test |
| C8 | `x` on a queued command with `MayBePosted` sets a hold; `x` on a row shown in another room, its own gone, holds the command's room and not that one | F1 | test |
| C9 | With a hold on, the next command going back to queued by `retry_after` keeps it; its result then ends it | F3 | test |
| C10 | Against aprond, `/help` twice in #design: each has its answer's count of lines under it in the server's log, so an answered command leaves no hold | F4 | hc fix-late-command-answer.hc |

The late answer itself has no scenario: it needs a server that answers after
30 s, which a local aprond can't give. The tests pin it.

## Out of scope

- Telling a late answer from the next command's own: the spec gives a notice
  no request id (N145, upstream).
- Where the notice shows in the room: by the time it came, so still after
  the next command's line there.
- `roomlessHeld` and the stall of an entry with no row.
- `handcheck/m3.1b4.hc`, whose second check fails on `main` already
  (2026-12-23): Enter after `/kick @bob` sends `/kick @guest_1`.

## Stop and ask

- Any change to words the user sees.
- A need to change `internal/client`.

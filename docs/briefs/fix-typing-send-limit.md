# fix-typing-send-limit: your own typing stays under a server's limit

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Steady typing goes over a server's
typing limit".

While the user wrote one reply on the public demo server (2026-12-23), the
server posted a private notice: `Typing updates are limited to 10 per
minute, so others may not see you typing for a moment.` Severity low; the
user chose to work it, as the one free bug seen in use.

`typingSendStep` (`internal/client/typingsend.go`) sends a start
(`typing: 8`) again at the first change 6 s or more after the last, so 10 a
minute while the user writes, and a stop (`typing: 0`) when the draft ends.
Nothing limits the two together: each short message costs one of each, so
six in a minute are 12 updates.

How that server counts is not known (stops or not, by connection, user or
address), so the fix takes the careful reading of each.

## Reproducing test

Four tests in `internal/client/typinglimit_test.go`, a new file, fail at the
brief commit, on the present 8 s and 6 s and on the missing cap:

- `TestTypingLimitStartTimes`: a start is `typing: 15`, again at 12 s and not
  just before; a stop goes just under 15 s after it, and none at 15 s.
- `TestTypingLimitCap`: of six short messages in 10 s, four are told; the next
  start goes 60 s after the first update, at a change and by no timer; a
  held repeat still gets its stop, and none once its 15 s are over; a stop
  and another room's start in one look, with place for one or two updates.
- `TestTypingLimitSteady`: five minutes of changes, with no message, one every
  5 s and one every 20 s, never put more than 8 updates in 60 s; with no
  message a start goes at least every 15 s.
- `TestTypingLimitOutlivesConnection`: four short messages, then a reconnect or
  another account: no start until 60 s after the first.

```
typinglimit_test.go:69: four of six: sent ["a 8" "a 0" "a 8" "a 0" ...
typinglimit_test.go:141: 9 updates in 60 s, want at most 8
```

The cases that send nothing reach the cap: the session is live, the room
joined, and no start is told, or the last is 12 s old, so only the cap
holds the start back. All four passed with a throwaway fix (2026-12-23).

## Intended behavior

An *update* is a start or a stop that was written. "Full" means that a start
would leave no place for its own stop: 7 or more updates in the last 60 s.

- **F1** A start is `typing: 15`, sent again at the first change 12 s or more
  after the last one. A room is told until a stop, or until 15 s after its
  last start (the user, 2026-12-23).
- **F2** At most 8 updates go in any 60 s, starts and stops together, all
  rooms of the server together (the user, 2026-12-23). An update 60 s old no
  longer counts.
- **F3** A start goes only when its stop fits too, so a stop is never held
  back. A start held back is dropped as any change that cannot be sent: no
  timer sends it later, the next change tries again. A told room whose
  repeat is held back stays told until its 15 s are over.
- **F4** The updates count for the session: on the next connection, after the
  rooms are listed again, and for another account the server names on it. A
  new session starts at 0: signed out and in again within the app, as the
  same user or another, or apron-tui started again.
- **F5** All else is as in docs/briefs/M3.9b2.md (its B1 to B12, but for the
  times): what is a change, when a stop goes, what blocks or forgets.
- **F6** docs/GUIDE.md, "The status bar", says `by itself within 15 seconds
  after you pause`, and after that sentence: `apron-tui sends a server at
  most 8 of these updates a minute, so after several short messages in a row
  others may not see you typing for a while.`

What the user meets: a long message shows them as typing without a break,
unless several short ones came just before it. Of short messages, the first
four in a minute show it.

The session's states against inputs. "Blocked" is any case of that brief's
B5 or B6.

| State | A change | The draft ends, or another room | A block starts, or the connection ends | Time |
|---|---|---|---|---|
| nothing told, not full | start (F1) | nothing | nothing | nothing |
| nothing told, full | dropped (F3) | nothing | nothing | not full once enough updates are 60 s old; nothing sent (F3) |
| told, under 12 s ago | nothing (F1) | stop (F3) | `invisible`: stop (F3); else forgotten, no stop (F5) | nothing |
| told, 12 to 15 s ago, not full | start (F1) | stop (F3) | as above | at 15 s no longer told, nothing sent (F1) |
| told, 12 to 15 s ago, full | dropped, still told (F3) | stop (F3) | as above | at 15 s no longer told, nothing sent (F1) |
| blocked, or no connection | dropped (F5) | nothing | nothing | the updates sent before go on ageing (F4) |

Orders of events:

| Order | What is sent |
|---|---|
| told, an end and a change before the session looks, place for one or two | the stop, which counts first; the start is dropped (F3) |
| told, the same, place for three or more | the stop, then the start (F5) |
| told, forgotten (a reconnect, a `retry_after`), a change | a start if not full; the forgotten one's stop takes no place (F2, F4) |
| full, the draft goes on past the minute | a start at the first change that finds place (F3) |
| signed out, then in again within the minute, a change | a start: a new session (F4) |
| a write fails | not counted; the connection ends (F5) |

## Code

- `internal/client/typingsend.go`: the two constants, the cap, and the times
  of the last updates (at most 8 kept), recorded in `writeTyping` and
  outliving `typingTold`, which is one connection's. Its comments name the
  8 s and the old brief's times.
- `internal/client/session.go`: where those times live, if on the session.
- `internal/client/typingsend_test.go`: the tests that pin `8` and 6 s get the
  new times, with nothing else weakened. `TestTypingSentStop` and any other
  that sends more than the cap allows waits a minute between its cases.
  `TestTypingSentProperty` checks the new times and the cap too, over its
  reconnects.
- `handcheck/m3.9b2.hc`: it makes five start and stop pairs within a minute,
  so the last would show nothing. Its check "a clear ends it" goes: the last
  check clears a told draft too. Its header says why there are four, and its
  `8 s` becomes `15 s`.
- docs/DESIGN.md §8.9 "Send typing": the times, the cap and this brief's
  path. docs/GUIDE.md: F6. docs/BACKLOG.md: the entry goes.
- docs/briefs/M3.9b2.md is not edited.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestTypingLimitStartTimes`, `TestTypingLimitCap`, `TestTypingLimitSteady` and `TestTypingLimitOutlivesConnection` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A start is `typing: 15`, again at the first change from 12 s on; told for 15 s | F1 | test |
| C3 | In any order of changes, ends, moves, blocks, reconnects and time, at most 8 updates in any 60 s, over all rooms (`TestTypingSentProperty`) | F2, F4 | test |
| C4 | A held start is dropped with no timer; a told room always gets its stop, also when a repeat was held | F3 | test |
| C5 | What was sent counts after a reconnect and for another account | F4 | test |
| C6 | The times kept never grow past the cap, after many updates | F2 | test |
| C7 | The other tests of `typingsend_test.go`, `TestN191_InvisibleSendsNoTyping` among them, pass with only times and waits changed | F5 | test |
| C8 | `handcheck/m3.9b2.hc` with its four pairs passes: a send, a switch, a `/` in front and a clear each end the typing pane 2 shows | F5 | hc m3.9b2.hc |
| C9 | docs/GUIDE.md has F6's words | F6 | readme |
| C10 | DESIGN §8.9 "Send typing" has the times and the cap | F1, F2, F3, F4 | design |

## Out of scope

- Leaving out the stop when a message is sent, since the message itself ends
  the typing (spec 4.6): it would show twice as many short messages, but
  changes that brief's B3 and B10.
- Reading a server's limit from its notice, or from any frame.
- Carrying the count over a new sign-in within the app (F4).
- A limit on read cursors or idle reports.
- How others' typing is shown.

## Stop and ask

- An existing test that fails for another reason than the times or the cap.
- Any other number than 15 s, 12 s, 8 updates and 60 s.

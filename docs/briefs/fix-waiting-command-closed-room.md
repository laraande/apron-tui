# fix-waiting-command-closed-room: a waiting command shows in another room

Agreed: 2026-12-24
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A command waiting for its answer shows
in another room once its own closes".

Type `/help` in a room open to read (slice M3.10i), then go to another room
before the server answers. The room open to read closes, so `postRoom`
(`internal/ui/outbox.go`) gives the command's row to the server's first
joined room: `/help` shows there as `sending…`, as if typed there. `/status`
does the same on a server without the `status` capability. The answer goes to
the status bar (`commandDone`, `internal/ui/command.go`).

Found on 2026-12-24 by the last re-check of M3.10i; severity low. The user
lifted the hold on low bugs for this one (2026-12-24).

## Reproducing test

Two tests in `internal/ui/waitingcommand_test.go`, a new file, fail at the
brief commit:

- `TestWaitingCommandOfClosedRoom`: `/help` is sent from #Lab, open to read,
  and its entry is put in each waiting state of the table below; the view then
  goes to the first room. No row of it may show there, the status bar still
  says `1 unsent`, and with #Lab open again the row is back in #Lab.
- `TestWaitingCommandOfClosedRoomNoRooms`: the same with no joined room left:
  no row in the server's placeholder pane, and one once it failed.

```
waitingcommand_test.go:85: rows [101] in {0 dm}
waitingcommand_test.go:114: rows [101] in the placeholder
```

Each case first checks that the command's note says `open`, that its row is in
#Lab while #Lab is in view, and that #Lab closed, so that `postsAt` meets an
entry whose own room is gone.

The file holds two more tests, which pass now and must go on passing: a failed
or stalled command keeps its row in the first room, where `x` reaches it, and
a post or a command of a joined room that is gone shows there while it waits.

## Intended behavior

"Joined" here means that the room has a sidebar row (`roomOf`), and
"closed" that it has none and is not the room open to read.

- **F1** A command sent from a room open to read that is closed now has no row
  in another room, nor in the server's placeholder pane, while it waits and
  has never needed you (F2).
- **F2** Once it failed, or had no reply for 30 s (`no reply yet`), it shows
  where it does today, in the server's first room or the placeholder, so that
  `R`, `x` and `e` reach it. It stays there in every later state until it
  ends, so that `R` does not take the row away from under the selection: the
  next key would act on another message.
- **F3** The status bar's count (`1 unsent`, `no reply`) and the question of
  `Ctrl+C` count a command with no row as before. Its end is said in the
  status bar and logged as before.
- **F4** With its room open to read again, or joined, the command shows there
  in every state, as today.
- **F5** Every other entry shows where it does today: a post, a save, a
  reaction, a command sent from a joined room that is gone, and a command
  with no note.

The row of such a command, by its entry's state and where its room is:

| State | Its room open or joined | Closed, never failed or stalled | Closed, failed or stalled before |
|---|---|---|---|
| queued, also offline | its room (F4) | none (F1) | the first room (F2) |
| sending, also `no reply` after 6 s | its room (F4) | none (F1) | the first room (F2) |
| unconfirmed | its room (F4) | none (F1) | the first room (F2) |
| waiting out a `retry_after` | its room (F4) | none (F1) | the first room (F2) |
| held behind a failed, stalled or rate-limited one | its room (F4) | none; the one ahead by its own row of this table (F1) | the first room (F2) |
| stalled, 30 s with no reply | its room (F4) | can't happen: it needs you now | the first room (F2) |
| failed | its room (F4) | can't happen: it needs you now | the first room (F2) |

Orders of events, with its room closed:

| Order | What happens |
|---|---|
| waiting, then it fails or stalls | its row comes into the first room (F2) |
| it fails or stalls with its room in view, then the room closes | its row is in the first room (F2) |
| failed or stalled, then `R` | its row stays, selected, as `sending…` (F2) |
| stalled, then a `retry_after`, or the connection drops | its row stays (F2) |
| failed as another user's, then its own user is back | its row stays (F2) |
| stalled, then its late answer | the row goes; the status bar says the end, as today (F3) |
| failed with one held behind it, then `x` | the held one is sent, with no row (F1) |
| waiting, then its answer | the status bar says it, as today (F3) |
| waiting, then its room is opened or joined | its row is there (F4) |
| its room joined, then left, while it waits | no row (F1) |
| waiting, then signed out, or the session ends, which also closes the room | no row until a sign-in: only the count (F1, F3) |
| a post behind it in its queue, its room joined and left | the post shows, as today, as `waiting for the message above`, which has no row (F1, F5) |
| `x` or `e`, then an older outbox event | the entry may show until the next event, as today: its note is gone (F5) |

With no joined room and another room open to read, the placeholder is not in
view and can't be reached: a failed command then shows only in the count, as
today.

## Code

- `internal/ui/outbox.go`: `postsAt` skips the entry (F1), from its note's
  `open` (`cmdNote`, `internal/ui/command.go`), its own room and the pane's.
  `outboxEvent` records in the note that it failed or stalled (F2);
  `postsAt` changes nothing.
- `docs/DESIGN.md`, "Where it shows" of §5.4: the exception, in a sentence.
- `docs/BACKLOG.md`: the entry goes.
- Tests: `internal/ui/waitingcommand_test.go`. Its author found no other test
  that pins the row in another room.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestWaitingCommandOfClosedRoom` and `TestWaitingCommandOfClosedRoomNoRooms` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | In each waiting state no row shows in the first room or the placeholder | F1 | test |
| C3 | Failed and stalled show in the first room, and `x` reaches the row | F2 | test |
| C4 | With its room closed, `R` on the failed and on the stalled row keeps the row, selected, through sending, a `retry_after`, unconfirmed and a second failure; its end takes it away | F2 | test |
| C5 | The bar says `1 unsent` with no row, and `Ctrl+C` still asks | F3 | test |
| C6 | With its room open again, or joined, the row is in that room; joined and then left, there is none | F1; F4 | test |
| C7 | A post and a command of a joined room that is gone show in the first room while they wait | F5 | test |
| C8 | Opening a room to read, `R` and `/join` in it work as before | F4; F5 | hc m3.10i.hc |

## Out of scope

- A failed command that no pane in view shows (no joined room, another room
  open to read): as today.
- Where a post or a command of a joined room that is gone shows.
- `/help` itself, its answer, and what the status bar says at its end.

## Stop and ask

- A state of the entry that the table lacks.
- Any change to what a row or the status bar says.

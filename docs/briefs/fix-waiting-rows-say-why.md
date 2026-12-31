# fix-waiting-rows-say-why: what waits behind another write doesn't say so

Agreed: 2026-12-31 (planner)
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A refused move holds back the room's
later actions, and nothing says so". Part 1 (fix-refused-actions-end, #804)
ended refused actions; this is the rest of the entry.

A write that failed, had no answer for 30 s or waits out a `retry_after` holds
its room's later writes (`OutboxEntry.Held`, `internal/client/outbox.go`).
`deleteRowOf` (`internal/ui/delete.go`, a move's row too) and `saveRowOf`
(`internal/ui/edit.go`) never read `Held`, so what waits reads `deleting…`,
`moving to #ops…` or `saving…`, as if under way. `entryRow`
(`internal/ui/outbox.go`) and `reactRowOf` (`internal/ui/react.go`) say
`waiting for the message above`, also when it is no message or not above.
`postsAt` leaves every `room_set` out, so a new thread that waits has no row.
Seen on a local aprond, 2026-12-30. Severity: low.

The design is agreed: steps 8 to 10 of `docs/mockups/refusal-notice.html`, and
the last two of its "Smaller choices" ("the mockup" below). All of the fix is
in `internal/ui`: the session already says what is held.

## Reproducing test

All in `internal/ui/waitrow_test.go`, and all fail at the brief commit.

- `TestWaitingRowsNameTheHolder`: a move, an edit, a deletion and a reaction
  behind a refused message, and a message behind each of a move, an edit, a
  deletion and a reaction with no reply, name what they wait for.
- `TestNoReplyRowSaysWhat`: a move, an edit and a deletion with no reply say
  which they are.
- `TestWaitingThreadHasARow`: a held new thread has a row under the refused
  message, with the blank row every unsent row has above it, which offers `d
  discard` alone; it stays while the thread is sent, and goes when the entry
  leaves the outbox.

```
waitrow_test.go:80: no row "deleting: waiting for the move to #ops":
waitrow_test.go:98: no row "moving to #ops: no reply yet":
waitrow_test.go:113: no row of the thread under the message:
```

## Intended behavior

The *holder* of an entry with `Held` is the first entry of its queue in the
server's outbox, before it, that holds something (not `HoldsNothing`), as
`headWaits` looks for it today. A name write and a create with no parent are in
queues of their own (`nameQueue`, `createQueue`), never a room's. Where that
first entry is itself `Held`, the holder has just been discarded and there is
none until the session's next event (planner, 2026-12-31).

- **F1** A held entry's row says `waiting for <holder>`:

  | Holder | Words |
  |---|---|
  | a message | `your unsent message` |
  | a message right above (F2) | `the message above` |
  | a message failed as made by another user than you now | `an unsent message` |
  | a move | `the move to #ops` (`moveName`) |
  | an edit | `an edit` |
  | a deletion, a cleanup too | `a deletion` |
  | a reaction | `a reaction` |
  | a command of the room | `your command` |
  | a new thread | `a new thread` |
  | `/leave`, `/rename`, `/topic`, `/invite`, `/remove` | `your /leave`, and so on |

  The mockup has the messages, the move, the edit, the deletion and the
  reaction (user, 2026-12-31); it doesn't draw another user's message, a
  cleanup and the last three (planner, 2026-12-31). A row whose own
  `retry_after` runs says `rate limited…`, held or not, as today.
- **F2** `the message above` is only for a row at the room's bottom whose
  holder is a message drawn as the unsent row right before it, with no other
  unsent row between (user, 2026-12-31: the mockup). So of two messages behind
  a refused one, the second says `waiting for your unsent message`. A failed
  or running upload's row between them doesn't count (planner, 2026-12-31).
- **F3** What a row is comes first: `moving to #ops: waiting for …`,
  `saving: waiting for …`, `deleting: waiting for …` (user, 2026-12-31: the
  mockup), `adding 👍: waiting for …`, and at the bottom `adding 👍 to a
  message no longer loaded: waiting for …`, as its `no reply yet` is worded
  (planner, 2026-12-31). A message, a command and a new thread have their text
  in the row, and say `waiting for …` alone.
- **F4** With no reply: `moving to #ops: no reply yet`, `saving: no reply
  yet`, `deleting: no reply yet` (user, 2026-12-31: the mockup). The others
  stay as they are.
- **F5** The held rows of F3 are dim and offer the keys they offer now. Their
  words come before `(offline)`, as a message's do: `deleting: waiting for
  your unsent message`, also offline (planner, 2026-12-31). A holder with no
  reply holds no more once the connection drops (`outboxLost`), and what waited
  behind it then reads as today, `… (offline)`.
- **F6** A new thread that waits has a row at the bottom of the room it is
  made under (its `Room`: from inside a thread, that thread's parent). Where
  that room is neither joined nor open to read, the row is in the room the
  thread was typed in (user, 2026-12-31), and where that is gone too, in the
  server's first room; typed in a room open to read that is closed now, it has
  none, as a command has none (planner, 2026-12-31). It is in the order made,
  with a blank row above, as any unsent row (planner, 2026-12-31: the mockup),
  drawn as an unsent message: your name, the state's words, and
  `↳ new thread: pager rota` behind `┆` (in ASCII `-> new thread: …` behind
  `.`). The title is drawn as plain text, never as markdown.
- **F7** It has the row from when it is held, waits out a `retry_after`, or is
  queued or unconfirmed while the connection is down; not while it is only
  behind a write under way or its room is not ready yet, nor for the moment it
  is itself sent. From then on it keeps it until it leaves the outbox, so that
  the row doesn't come and go (planner, 2026-12-31). The rule runs at each
  outbox event and at each change of the server's state: a drop's outbox event
  comes before its state change, or not at all. Its words are a message's:
  `waiting for …`, `queued (offline)`, `queued`, with `— it may have been
  created already` where `MayBePosted`, `rate limited — sending again in 45s`,
  `joining #lab…`, `no reply yet`; sending or unconfirmed, `creating…`.
- **F8** The row offers `d discard` alone, in every state: no retry, no edit,
  no thread or move from it; the bar doesn't say `↑ retry or discard` for it.
  Its menu has `Copy text` (the title) and `Discard`, under the title `your new
  thread`. `d` ends the wait for its room to open, and says `discarded`, with
  what `mayWords` adds: `; it may still be created` sending or unconfirmed, `;
  it may have been created` with `MayBePosted` (planner, 2026-12-31). Up in an
  empty input selects it when it is the newest row, but where another row
  needs you (`outAttention`, the hint `↑ retry or discard`) Up selects the
  newest row that does instead of the thread's, or the hint would lead to a
  row where `d` drops the thread. With `up_edits_last` Up edits the newest row
  it can, passing over the thread's as over a reaction; where a row needs you
  it selects, as said (planner, 2026-12-31). This is for the key Up alone: a
  tap, the wheel, Shift+Up, PgUp and Esc from the input start at the newest
  row, as today, and never move the view to the row that needs you (planner,
  2026-12-31).
- **F9** Where a held row offers a retry of its holder and doesn't say `the
  message above`, the words name no "above": the menu says `Try the one it
  waits for again` and `Send the one it waits for as @you`, the refusals `the
  one it waits for is sent again in 5s` and `discard the move or command ahead
  of it first` (it may be another than the holder, `aheadBlocks`). With `the
  message above` they stay (planner, 2026-12-31).
- **F10** What is counted doesn't change: a waiting thread is `1 unsent`, as
  now. A create with no parent, and the other writes with no row, get none.

At 44 columns the pane is 44 cells. A row under a message is wrapped to 42 by
`wrapWords`, as today, so the longest agreed text there takes two rows:

```text
  moving to #ops: waiting for your unsent
  message
```

At the bottom the words follow your name and wrap as `wrapFirst` does. The
menu's longest, `Send the one it waits for as @you`, is 33 cells with a
three-letter name, and is cut as the menu cuts its rows today. The refusals
are the status bar's, cut there as today.

A row's words, its state against what comes:

| State of the entry | Shown | Its holder ends or is discarded | The connection drops | Another user signs in |
|---|---|---|---|---|
| held | F1 to F3; a thread's row appears (F7) | the words of what it is then, or of the next holder (F1); a thread keeps its row (F7) | a failed holder, or one with a `retry_after`, still holds: the same words; one with no reply holds no more: as today, `… (offline)`; a thread keeps its row (F5, F7) | a post, command or save: as today, its failed row; an action ends (#804); a thread is said in the bar and goes (`commandsFailed`), its row with it (F7) |
| held, its holder just discarded (before the session's next event), one or more behind it | the words of an entry not held, for each (F1) | can't happen: it has none | as today | as above |
| held, its own `retry_after` running (an edit queued again at the end) | as today: `rate limited…` (F1) | as today | as today | as above |
| queued behind a write under way, or its room not ready, not held | as today: `saving…`, `queued`; a thread has no row unless it had one (F7) | as today | as today: `(offline)`; a thread gets its row (F7) | as above |
| waiting out its own `retry_after`, not held | as today: `rate limited…`; a thread gets its row (F7) | can't happen: nothing holds it | as today | as above |
| behind a `/join` | as today: not `Held`; the join's wait is its `RetryAt` (`snapshot`) | as today | as today | as above |
| joining its room, the head or behind it | as today: `joining #lab…`; a thread that has its row the same, else none (F7) | the join refused: the first message fails and holds the rest, which are then held (F1, F7); a thread ahead of it ends itself (`joinEnds`) | as today; a thread gets its row (F7) | as above |
| sending | as today; a thread that has its row: `creating…` (F7) | can't happen: it is the head | as the next row | as today: waits for its answer |
| unconfirmed: the connection lost before its answer | as today: `sending…`, `deleting…`; a thread gets its row, `creating…` (F7) | can't happen: it is the head | as today | as above |
| no reply for 30 s | F4; a thread that has its row: `no reply yet` until it is dropped (`commandsFailed`), its row with it | can't happen: it is the head | as unconfirmed | as today |
| failed | as today; a thread is said in the bar or the box and goes (`commandsFailed`, `roomSetDone`), its row with it | as today | as today | as today |

A waiting thread's row against the keys:

| State | `d` | Enter, a second tap | `e`, `t`, `+`, `r`, a move | `c` | Up in an empty input |
|---|---|---|---|---|---|
| never sent | discards, `discarded` (F8) | the menu (F8) | nothing, as on a row that doesn't offer it (F8) | copies the title (F8) | selects it, or the row that needs you (F8) |
| sending, unconfirmed, no reply | discards, `discarded; it may still be created` (F8) | the menu (F8) | nothing (F8) | copies the title (F8) | the same (F8) |
| queued again with `MayBePosted` | discards, `discarded; it may have been created` (F8) | the menu (F8) | nothing (F8) | copies the title (F8) | the same (F8) |
| it leaves the outbox while selected | as today: the selection goes to the nearest row | as today | as today | as today | as today |
| its menu open as it leaves | as today for a row that goes: the menu closes, and says nothing (`checkMsgMenu`) | as today | as today | as today | as today |

Orders of events:

| Order | What shows |
|---|---|
| the outbox event comes before the shell has the thread's note | can't happen: both are on the UI's goroutine, the note at Enter (`queueCreate`) |
| the holder ends, the thread is sent and made between two events | the row goes with the event that lacks the thread (F7) |
| `d` on the thread as its result comes | made first: `d` finds nothing, as today (`discardPost`); discarded first: the late result is dropped, as today |
| the holder is retried and refused again | held again by the same one: the same words (F1) |
| the holder's message comes to be loaded or unloaded | its words don't change (F1), but `the message above` may (F2) |
| the room the thread is made under is left while it waits | its row goes to the room it was typed in, or where that is gone too, to the server's first room, as a message's does (F6) |
| the room it is made under, not joined before, is joined or opened to read while it waits | its row goes there (F6) |
| the room it was typed in is left while it waits, the one it is made under not joined | its row goes to the server's first room (F6) |
| it was typed in a room open to read, closed while it waits, the one it is made under not joined | no row anywhere, as for a command (`closedWaiting`); it counts (F6) |
| a room open to read is closed while a thread that joins it waits | no row anywhere, as for a message (`closedWaiting`); it counts |
| the connection drops with a thread queued, and no outbox event comes | the state change gives it its row (F7) |

## Code

- `internal/ui/waitrow.go`, new: the holder (F1), its words (F2), and the
  thread's row (F6 to F8; `enterSelect` in `select.go` for Up). `headWaits`
  (`internal/ui/rowmenu.go`) uses the same holder.
- `internal/ui/outbox.go`: `entryRow`, `postsAt`, `entryMessage`, `noteNeedy`
  (F7's mark can be on `cmdNote`, as `needed` is), `outLines`, `do1`,
  `discardRow`. `delete.go` (`deleteRowOf`), `edit.go` (`saveRowOf`, `upEdit`),
  `react.go` (`reactRowOf`).
- `internal/ui/rowmenu.go` (`retryWords`, `queueRefusal`, `headWaits`,
  `editWaits`, `rowRows`, `rowTitle`), `offers.go` (`messageOffers`),
  `copy.go`.
- The holder is found once for each row drawn, in a scan that ends at it: no
  pass over the outbox for each pair of entries.
- Each place in `internal/ui` that takes an unsent row with no `Save`, no
  `React` and no command for a message must now ask for a thread too.
- Tests that pin today's words change, never only go: `TestReactPendingRows`,
  `TestDeleteFailureRows` and the others that read `no reply yet` or `waiting
  for the message above`, and the goldens.
- `docs/DESIGN.md` 5.4 ("Order", "Where it shows", and "Other entries … have no
  row") and 8.6 (the menu's rows); `docs/GUIDE.md` ("Unsent messages", "The
  message menu", `/thread`, and the edit's, deletion's, move's and reaction's
  parts that quote the words).
- `docs/backlog/bugs/a-refused-move-holds-the-rooms-later-actions.md` goes.
- NOTES.md: no new question. The entries that quote the changed words follow.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestWaitingRowsNameTheHolder`, `TestNoReplyRowSaysWhat` and `TestWaitingThreadHasARow` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Each holder of F1's table, for a held message, move, edit, deletion, reaction, command and thread; a failed edit that holds nothing, a `/nick` and a `/create` are never the holder | F1; F3 | test |
| C3 | `the message above` for the row right under it alone: the second behind it, a row under an older message, and one behind a command say something else | F2 | test |
| C4 | Held by a failed message and offline: the words of F3, without `(offline)`; a holder with no reply, then a drop: as today with `(offline)`; a held row whose own `retry_after` runs: `rate limited`; the keys offered are what they were | F5 | test |
| C5 | A holder discarded with two entries behind it, and a holder that ended: the words of the next event, and between the two those of an entry not held | F1 | test |
| C6 | `no reply yet` with what it is, under the message and at the room's bottom | F4 | test |
| C7 | The thread's row comes when held, rate limited, and queued or unconfirmed offline (also with no outbox event at the drop), not behind a message being sent, not for a thread sent at once; it stays through each later state, with the words of F7, and goes when made, refused, dropped or another user signs in | F7 | test |
| C8 | From inside a thread, the row is in the parent's room; its room left, or never joined, in the room it was typed in, and with that gone too in the server's first; in a room open to read, in that room alone; `the message above` is right there too, with an unsent message of the room it was typed in before it | F6 | test |
| C9 | Each cell of the thread row's key table; Up with a refused message and a waiting thread under it selects the message, with `up_edits_last` too; a tap, a wheel step and PgUp from the input, with the message out of view above, don't jump to it | F8 | test |
| C10 | The bar has no `↑ retry or discard` for a thread's row; `d` leaves nothing that opens a room later | F8 | test |
| C11 | A title with markdown, controls, ESC, bidi marks or 300 characters, as `t` can take from a server's message, and a hostile room title in `the move to …`, are drawn plain, sanitized and within the pane | F1; F6 | test |
| C12 | The menu's and refusals' words for a held row that says `the message above`, and for one that doesn't | F9 | test |
| C13 | Goldens of steps 8 and 10 at 44 and 100 columns, step 8 in ASCII too, and a thread's menu at 44; the thread's row has its blank row above | F1; F3; F4; F6; F8 | golden |
| C14 | The counts, and Ctrl+C's question, are what they were | F10 | test |
| C15 | A new scenario: a rate limited message, then a reaction to an older one and `/thread pager rota`; each says what it waits for, and `d` takes the thread's row away | F1; F3; F6; F8 | hc fix-waiting-rows-say-why.hc |
| C16 | `m2.3b2.hc` and `m4.1e4.hc` still pass, their words changed only where F1, F2 or F9 says so | F2; F9 | hc m4.1e4.hc |
| C17 | DESIGN and GUIDE say what the code does; the backlog entry is gone | F1; F6 | design |

## Out of scope

- What holds a room, and what a retry sends: `internal/client` stays as it is.
- A retry key on a held move, edit or deletion, which has none today.
- A row for `/create`, `/leave`, `/rename`, `/topic`, `/invite`, `/remove`.
- `rate limited — sending again in …` on an action's row, which doesn't say
  what the action is.

## Stop and ask

- A state, a holder or an order the tables lack, where two outcomes are fair.
- Any change in `internal/client`.
- More than about 450 lines of product code, comments included.

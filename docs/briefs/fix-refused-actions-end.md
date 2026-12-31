# fix-refused-actions-end: a refused move holds the room, and nothing says so

Agreed: 2026-12-31 (planner)
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A refused move holds back the room's
later actions, and nothing says so" (in part).

The server refuses a move (`denied`). `replyError`
(`internal/client/outboxreply.go`) makes its entry `Failed`, and a failed head
holds its room's queue (`writable`, `internal/client/outboxstep.go`), so
nothing done later in that room is sent until the row is discarded. The user
took the red row for a notice, and two new threads waited behind it. A refused
deletion, reaction and edit do the same. Severity: medium.

The design is agreed: `docs/mockups/refusal-notice.html` (#798), with its
"Smaller choices". The user split the work in two PRs (2026-12-31). This is
part 1: refusals end or hold nothing, and the box. Part 2, the words of rows
that wait and a row for a new thread that waits, stays in the entry.

## Reproducing test

All fail at the brief commit.

- `TestRefusedActionEnds` (`internal/client/refusedends_test.go`): a move, a
  deletion and a reaction answered `denied` leave the outbox, and a new thread
  behind each is written with nothing discarded.
- `TestRefusedEditHoldsNothing` (same file): an edit answered `denied` keeps
  its failed entry and text, and the thread behind it is written.
- `TestRefusalBoxStaysUntilAcknowledged` (`internal/ui/refusalbox_test.go`): a
  refused join is still on the screen after `hello` is typed; Enter closes the
  box and sends nothing; an Enter later sends.

```
refusedends_test.go:49: still in the outbox: failed, failure &{Cause:rejected
refusedends_test.go:53: the thread behind it was not sent
refusalbox_test.go:21: after typing, the screen lacks "not joined: "
```

## Intended behavior

"The mockup" is `docs/mockups/refusal-notice.html`. An *action* is a move, a
deletion (but a cleanup, M4.2a8 B10, which stays as it is) or a reaction.

The client:

- **F1** An action that fails ends at once: its entry leaves the outbox, holds
  nothing, counts nowhere, and `OutboxChanged` reports it once, with what the
  UI needs to say it (the entry as it was, with its `Failure`). This holds for
  the causes Rejected, TooLarge and RateLimited always, since they are
  answers, and for every other cause when no write of it may have run. The
  exception is F2 (user, 2026-12-31: the mockup).
- **F2** An action that may have been done, no usable answer having come
  (Expired and InvalidReply always; another cause, not one of F1's three, with
  `MayBePosted`), keeps its row and holds its queue, as today. Retried and
  then refused, it ends as F1 says. After a change of user, an error is still
  its cause (Rejected), and a `retry_after`, the first too, ends it as
  OtherUser unless `MayBePosted` (planner, 2026-12-31).
- **F3** An edit whose failure would end an action by F1 keeps its row, its
  text and its keys, counts as unsent and failed, and holds nothing. Another
  failed edit holds, as today (user, 2026-12-31: the mockup). So does one
  whose join was refused, or each edit behind it would ask to join again. One
  that held nothing goes on holding nothing when another user signs in: its
  own failure decides, not OtherUser's (planner, 2026-12-31).
- **F4** A retry of an edit that holds nothing sends that edit alone, and
  puts it at the end of its queue, so that no two writes of a queue are in
  flight. A retry of any other entry leaves such edits alone, and it is no
  queue's head, for `Held` and for the retry of a held row too. What refuses a
  retry because of others in the queue (`retryBlocked`) doesn't refuse it. An
  edit that held nothing and is queued again because its own user is back
  (`back`) goes to the end of its queue too (planner, 2026-12-31).
- **F5** A post, a command and every other write fail and end as today.
- **F6** A deletion or a reaction that waits for a join of its room ends with
  cause JoinRefused, each one reported, however the join fails: an error, the
  third `retry_after`, an answer of no known shape, no answer in 30 s, no
  `rooms`. With `MayBePosted` it stays (F2). The status bar no longer says it
  for them (`joinWriteFailed`). A post and an edit there stay as today, and a
  post failed in another room is said in the bar also when the same join ended
  a new thread (planner, 2026-12-31).

The box:

- **F7** Each of these is one refusal, in the order the events tell them: an
  action's end (F1), and the server's error to a join, a leave, a create (a
  thread too, also one whose parent's join was refused), an add, a remove, a
  name write and a change of a room's name or topic. For all these writes,
  also the third `retry_after`, and for a thread, no reply to that join. What
  the client itself says (an `Err` with code 0, too large to write, a lost
  capability) and a line dropped with no reply stay in the status bar, as
  today (user, 2026-12-31: the mockup; the third `retry_after`: planner).
- **F8** The box, across the pane, at most 72 cells wide (planner,
  2026-12-31), right above the rule. The pane gives up the rows, so its newest
  messages stay in view above it, as it does for the reaction picker
  (`paneSize`). In WRITE at 44 columns:

  ```text
  ┌─ not moved to #ops ─────────── Enter ok ─┐
  │ Bob in #general: “all quiet on #ops”     │
  │ Example Chat: Only the author may edit,  │
  │ move, or delete this message             │
  └──────────────────────────────────────────┘
  ```

  The title is in the warning style, the second row dim. A title too long for
  its edge is cut with `…`; the second row is one row, cut with `…`; the
  reason wraps to at most four rows, the fourth ending in `…` when cut.
- **F9** Titles, and the second row where there is one (planner, 2026-12-31;
  the first four and the join's are the mockup's):

  | Refused | Title | Second row |
  |---|---|---|
  | move | `not moved to #ops` | the message |
  | deletion | `not deleted` | the message |
  | reaction added | `👍 not added` | the message |
  | reaction removed | `👍 not removed` | the message |
  | `/join` | `not joined: #lab` | none |
  | `/leave` | `not left: #lab` | none |
  | a room or thread | `not created: #ops` | none |
  | `/invite` | `not added: @bob` | `to #ops` |
  | `/remove` | `not removed: @bob` | `from #ops` |
  | `/nick` | `name not changed` | `/nick Lars` |
  | a room's name | `not renamed: #ops` | none |
  | a room's topic | `topic not changed: #ops` | none |

  The message is `Bob in #general: “text”`, or `your message in #general:
  “text”`: its first line with text; with a file and no text `Bob in #general:
  a file`; not known, `a message in #general`. All of it is taken when the
  refusal comes and never read again. A room, a person and an emoji are named
  as the rows and the bar name them now (`moveName`, `leaveName`,
  `cmdNote.member`, `reactWhat`).
- **F10** The reason is `<server's name>: <its message>`, through
  `serverText`. With no message, the code: `Example Chat: (denied)`, or
  `(error 4711)`. No code otherwise. A cause that is the client's own has no
  server's name before it, and its words are `failWords`' without `failed: `;
  `deleted meanwhile` for Changed; `could not join #lab: <why>` for
  JoinRefused. `unsupported` to an add, a remove or a change says `<server>
  cannot add people to rooms`, and so on, as today without `: nothing
  changed`. A create keeps `createErrText`'s words, without a leading `could
  not create <name>: `; a thread whose parent's join failed says `could not
  join #lab: <why>`. The third `retry_after` says `rate limited three times in
  a row` (planner, 2026-12-31).
- **F11** One box at a time, the oldest first, the same in every room and for
  every server. With more than one since the box last went, `1 of 2 · Enter
  ok`: closing the first makes it `2 of 2`, and one that comes meanwhile
  raises the second number.
- **F12** The box shows in WRITE, MESSAGES and ROOMS (the tables below). It
  waits, not drawn and taking no key, while anything else is open, on the
  welcome screen and in a terminal too small. A completion list covers it and
  has its keys first. An Enter that the list would let through to the line
  (`compKey` false) closes the list alone: nothing runs or is sent, and the
  box shows (planner, 2026-12-31).
- **F13** Enter, Esc and a tap on the box close it, and do nothing else:
  nothing is sent, no menu opens, no reply, edit or mode ends. Enter is also
  `Ctrl+J` without keyboard enhancements, whatever `return_key` says, as for a
  question (`confirmKey`). For its first `settleTime` on the screen, each time
  it comes to show, the three do nothing at all; a list that closes over it
  makes it come to show. An Enter that closed a box, or that it ignored, makes
  another within `enterAgain` do nothing, as after a menu's (`menuEnter`), so
  a held Enter neither sends nor closes a box unread. Every other key, a
  paste, the wheel and a tap elsewhere do what they do today (planner,
  2026-12-31, for what the mockup lacks).
- **F14** While the box shows, the status bar's hint is `Enter ok`, in the
  warning style.
- **F15** Where the pane lacks the rows, the box gives up rows of the reason,
  down to one (ending in `…`), then the second row; the pane keeps two rows
  while the box can shrink, and one always. Where three rows of box and one of
  pane don't fit, and always at 4 to 7 rows, there is no box: the status bar
  shows the title in the warning style and `Enter ok`, and keeps them until
  they are closed as F13 says (Enter and Esc; no tap). `1 of 2` goes first
  where the bar is narrow, then the title is cut with `…`.
  A notice waits under the title, and shows after it if its time isn't over.
- **F16** Quitting neither counts nor asks about a refusal. They live in
  memory only, and outlive a sign-out, another user's sign-in and a removed
  server until closed (planner, 2026-12-31).
- **F17** A refused move never says `moved to #ops` or `not moved: the server
  kept…` (`movesDone` takes an entry that left the outbox for a done one). A
  refused join or create ends its follow and takes its waiting words
  (`joining #lab…`) off the bar, as the refusal's words replace them today.

What an action's end is, by its state and what comes:

| State | An error answer | A third `retry_after` | An answer of no known shape | Another user signs in | Its check or capability fails at its turn | A result |
|---|---|---|---|---|---|---|
| queued, never written | can't happen: no request is out | can't happen: not written | can't happen: not written | ends (F1) | ends (F1) | can't happen: not written |
| queued again by a retry, or waiting out a `retry_after` | as today: a late one is dropped (`replyError`) | as today: a late one is dropped | as today: dropped | ends, or stays with `MayBePosted` (F1, F2) | ends, or stays with `MayBePosted` (F1, F2) | as today: done |
| sending, also stalled | ends (F1) | ends (F1) | stays (F2) | as today: waits for its answer (`outboxIdentity`) | a stalled one retried without its capability stays (F2) | as today: done |
| sent, another user signed in since | ends (F1) | ends (F1) | stays (F2) | as today: waits | as today: not looked at | as today: done |
| unconfirmed: the connection lost, or a stalled reaction to be built again (`stepRewrite`) | as today: dropped | as today: dropped | as today: dropped | stays (F2) | stays (F2); past 60 s Expired, stays (F2) | as today: done |
| kept by F2 | as today: dropped (`replyError`) | as today: dropped | as today: dropped | stays (F2) | can't happen: not looked at until a retry | as today: done |
| waiting for its room's join, whose answer it is | ends (F6) | ends (F6); after a first or second the join waits, as today | ends (F6) | ends (F1) | ends (F1) | as today: written once joined |

"Ends" for one waiting for a join is "stays" with `MayBePosted` (F6). An
action kept as another user's goes on as today when its own user is back
(`back`).

An edit, by how it failed:

| Failed as | Holds its queue | Another user signs in | Its own user is back |
|---|---|---|---|
| what ends an action by F1, but JoinRefused | no (F3) | still no (F3) | failed as before, holds nothing; never written: queued, at the end (F4) |
| Expired, InvalidReply, or `MayBePosted` by F2 | as today: yes | as today: yes | as today (`back`) |
| JoinRefused | as today: yes (F3) | as today: yes | as today (`back`) |

A discard as the refusal comes: the first of the two wins. Discarded first,
nothing is reported; ended first, `d` finds nothing, and the box says it. A
late answer to an action that ended is dropped, and says nothing twice.

The box, states against inputs:

| State | Enter | Esc | A tap on it | Another key, a paste | Another refusal comes | An overlay, a menu or a question opens |
|---|---|---|---|---|---|---|
| shown under `settleTime` | nothing, nothing sent (F13) | nothing (F13) | nothing (F13) | as today (F13) | the count's second number (F11) | waits; its `settleTime` starts again when it shows (F12, F13) |
| shown, WRITE (draft, reply, edit, thread's title, command line) | closes it alone (F13) | closes it alone (F13) | closes it (F13) | as today (F13) | the count (F11) | waits (F12) |
| shown, MESSAGES or ROOMS | closes it alone (F13) | closes it alone (F13) | closes it (F13) | as today (F13) | the count (F11) | waits (F12) |
| shown, a completion list over it | the list's; one it lets through closes the list alone (F12) | the list's (F12) | as today: taps do nothing (`mouseTakes`) | as today | the count (F11) | waits (F12) |
| just closed, another behind it | nothing within `enterAgain` of the last Enter, nor for `settleTime` (F13) | nothing (F13) | nothing (F13) | as today | the count (F11) | waits (F12) |
| just closed, none behind it | nothing within `enterAgain` (F13) | as today | as today | as today | a new box, `1 of 1` not said (F11) | as today |
| waiting under something else | that one's (F12) | that one's (F12) | that one's (F12) | that one's (F12) | queued (F11) | as today |
| the status bar's form (F15) | as the box (F13) | as the box (F13) | nothing (F15) | as today | the count (F15) | waits (F12) |

`Alt+Enter` and `Alt` with a key are other keys, as today, but where
`escThenKey` runs (an `Alt` key with no binding, in WRITE): its Esc is the
box's, so it closes the box, or in the first `settleTime` does nothing, and
the key is then taken as after an Esc that stays in the input. `Ctrl+C` is as
today.

The guards that come first in `key` today keep their place: an Enter or Esc
that `heldAfterLink`, `strayReturn`, `ranAt`, `menuJustGone` and the others
drop does nothing, and the box stays. Then a question, menu or overlay, the
completion list, the box, and after it `editorKey`: an Esc after `Ctrl+X`
closes the box.

Orders of events:

| Order | What happens |
|---|---|
| a press on the box, a second refusal, the release | closes the first: the box is the same (F11) |
| a press on the box, Enter closes it, the release on the next one | nothing: not the box pressed (F13) |
| a press on the box in its first `settleTime`, the release after it | nothing: the press counts (F13) |
| Enter held down since before the box came | nothing, until it is let go for `enterAgain` (F13) |
| Enter chooses in a list over the box, Enter again at once | the second does nothing: the box has just come to show (F13) |
| a refusal while Enter's press is on its way | the box ignores it, and nothing is sent (F13) |
| a move refused, its room left meanwhile | the box, with the message as it was held (F9) |
| an action made and refused between two `OutboxChanged` events | the box: the event says it, not the outbox before (F1, F9) |
| the server's title changes, the box open | the box keeps its words (F9) |
| the terminal grows from 7 rows | the box shows, its `settleTime` not started again (F15) |

## Code

- `internal/client/outbox.go`, `outboxstep.go`, `outboxreply.go`,
  `outboxidentity.go`, `joinwrite.go`: F1 to F6. `cleanup()` and
  `dropCleanups` (`followed.go`) are the model for an entry that never stays
  failed, in `writable` too, where the entry behind goes in the same step. The
  writes say it through an interface, never by type
  (`TestWriteEndsAreMethods`).
- `internal/ui/refusal.go`, new: the queue of refusals, words, box, keys.
- `internal/ui/outbox.go` (`outboxEvent`: before `pruneSaveBases`, which drops
  the message a box names), `move.go`, `delete.go`, `react.go`, `rowmenu.go`
  (rows and refusals that can't happen any more go), `localcmd.go`,
  `create.go`, `invite.go`, `rename.go`, `command.go`, `openread.go`.
- `internal/ui/keymap.go`, `mouse.go`, `select.go` (`paneSize`), `view.go`,
  `statusbar.go`: F8, F12 to F15. A `\r\n` is one press.
- Tests that pin today's behavior change, never only go: among them
  `TestSaveEditAfterFailedEdit`, `TestSaveEditAfterFailedEditRetried`,
  `TestSaveUnavailable`, `TestSaveNeedsEdit`, `TestMoveFailureRows`,
  `TestDeleteFailureRows`, `TestDeleteOtherUserBlocksRetry` and the reactions'.
- `docs/DESIGN.md` 5.4 (the table, "Order", "A retry of a failed entry",
  "Identity", "Where it shows") and 8.2 (Enter and Esc); `docs/GUIDE.md`
  (moves, deletions, reactions, edits, unsent messages, the commands);
  `docs/KEYS.md` where it lists what Enter and Esc do.
- `docs/backlog/bugs/a-refused-move-holds-the-rooms-later-actions.md`: stays,
  cut to part 2.
- NOTES.md: N113, N114, N143, N146, N171 and N179 say that an action becomes
  a failed row; each says what is true now, with its Tests and Tracker row.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRefusedActionEnds`, `TestRefusedEditHoldsNothing` and `TestRefusalBoxStaysUntilAcknowledged` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Each cell of the action table that ends or stays, for a move, a deletion and a reaction, reported once or not at all, and the next write goes or waits | F1; F2 | test |
| C3 | N113: a third `retry_after` ends an action, and one with an older unanswered write too | F1 | test |
| C4 | N114: never written and another user signs in: ends, and is not sent when its user is back; refused after the change: ends | F1 | test |
| C5 | N143, N146, N171, N179: at its turn an action whose room's recovery failed still waits; one without its capability, on a tombstone, or with a set that may be behind ends, never sent | F1; F2 | test |
| C6 | Each cell of the edit table; an edit kept by F3 offers its keys | F3; F4 | test |
| C7 | A retry of such an edit goes alone, after a write in flight and what waits; a retry of a failed or held post leaves it; another user's failed entry doesn't refuse it | F4 | test |
| C8 | A refused post, command and cleanup are as before | F5 | test |
| C9 | Each way a join fails (F6) ends each waiting deletion and reaction with a report, and one with `MayBePosted` stays; a post and an edit stay, and one `room_join` is sent, not one per edit | F3; F6 | test |
| C10 | Each refusal of F7 makes a box; each of the client's own and a dropped line only the status bar | F7 | test |
| C11 | Goldens of the box at 44 and 100 columns, and in ASCII mode: a move, a reaction, a join, two refusals, a title and a second row too long, a reason of five rows | F8; F9; F11 | golden |
| C12 | Each title and second row of the table, a file without text, a message not known, and one refused between two events | F9 | test |
| C13 | Each reason of F10: a server's, an empty one, an unknown code, a client's own, `unsupported`, each of a create's, a thread whose parent's join was refused or unanswered | F10 | test |
| C14 | A hostile server's message, title, room, name and emoji (controls, ESC, bidi, very long) are drawn sanitized and within the box | F9; F10 | test |
| C15 | Three refusals of two servers, one coming after the first is closed: order and counts, the same in another room | F11 | test |
| C16 | Each row of the box table, each input: Enter, Esc, a tap, a letter, a paste, another refusal, something opened over it; in WRITE also with a reply, an edit, a title and a command line open | F12; F13 | test |
| C17 | A held Enter, from before the box or its own, closes at most one box and sends nothing; `\r\n` is one press; `Ctrl+J`; `Alt` with a key; each guard that comes first; an Enter a completion list lets through; the orders table | F12; F13 | test |
| C18 | The hint `Enter ok` shows with the box, and the usual ones are back after it | F14 | golden |
| C19 | Goldens at 7, 8, 9 and 12 rows, and at 24 rows with a draft of many rows; the status bar's form at 44 columns, `1 of 2` with a long title; growing from 7 rows; a notice under the title | F15 | golden |
| C20 | With the box open the selected message and the newest one stay in view, and a tap above it hits the row drawn there | F8 | test |
| C21 | Ctrl+C with only a refusal open quits as with nothing unsent; the box outlives a sign-out | F16 | test |
| C22 | A refused move says no `moved to` and no `not moved: the server kept`; a refused join and create leave no waiting words | F17 | test |
| C23 | `m3.5a4.hc`'s last check sees the box for bob's message, not the failed row, and Enter closes it | F1; F8 | hc m3.5a4.hc |
| C24 | A new scenario: a refused move of bob's message, a thread made after it at once, the box kept while typing and in another room, Enter closing it with the draft unsent, then two refusals one by one | F1; F11; F13 | hc fix-refused-actions-end.hc |
| C25 | DESIGN, GUIDE and KEYS say what the code does; the backlog entry is cut to part 2 | F1 | design |
| C26 | N113, N114, N143, N146, N171 and N179 are true to the code, Tests and Tracker row included | F1 | notes N113 |

## Out of scope

- Part 2 of the mockup, steps 8 to 10: what waiting rows say, `moving to
  #ops: no reply yet`, and the row of a new thread that waits. The backlog
  entry keeps it.
- A refused message, and a command's error on its echo.
- The words of failures that stay in the status bar.

## Stop and ask

- A state, an input or an order the tables lack, where two outcomes are fair.
- Anything that would drop an edit's text, or send an action twice.
- More than about 600 lines of product code.

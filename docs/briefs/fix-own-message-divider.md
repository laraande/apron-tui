# fix-own-message-divider: the divider sits above your own newer messages

Agreed: 2026-12-10
Kind: fix

## Symptom

After a restart, a room's `new messages` divider goes where the last run
read to: the saved cursor in `state.json` (`divFor`,
`internal/ui/state.go`; N96, `TestN96_SavedReadPlacesDividerOnly`). It
ignores messages you posted after that cursor from another client
(apron-web, `apron-tui pipe`). A message you wrote means you read the room
up to it, so the divider above it marks as new what you have already seen.

Found in `reads.log` (2026-12-10, 16:35 run, a friend's apron-go/11
server, room #General): the saved cursor was ken's 17:18 message of
Dec 8, R was your 16:17 message of Dec 10, and the line was
`divider why:opened div:<saved> r:<R> saved:<saved> unread:0`. The
divider showed above seven messages, three of them yours (15:10, 15:28,
16:17); it shows at all because ken's 15:31 reply comes after it
(`divAt`). Severity: low (a misplaced divider, no message lost or
counted), but it is the most visible read-state mark, and the user
expected none there.

`divFor` has two callers in `internal/ui/unread.go`: `open` (a room made
current) and `readCurrent` (back in view with unread messages). Both go
through the fix.

## Reproducing test

`TestN128_OwnMessageMovesDivider` (`internal/ui/state_test.go`) fails on
main:

```
state_test.go:330: want the divider between your message e and f:
```

It builds six messages a–f, bob's but e, which is yours (`ada`); the
saved cursor is c and R is f (what the room held at start counts as
read). It wants the divider between e and f, no unread count, and
nothing saved before a key. Its second part is the unchanged case the
fix newly reaches: your message b at or below the saved cursor c leaves
the divider between c and d, as today. That part passes on main; it is
there so that a fix which takes your newest message without comparing it
to the saved cursor fails. The builder may tighten the test, never
weaken it.

## Intended behavior

- **F1** `divFor` places the divider no earlier than your newest message
  in the room after the saved cursor and at or below R: when the saved
  cursor is below R, the divider goes after the newest message of yours
  (the current `user_id`) with an id in (saved, R]; with none, at the
  saved cursor as today. When the saved cursor is not below R, at R as
  today.
- **F2** Nothing else changes: the unread count, R, and the saved cursor
  stay as they are (the saved cursor still moves only when the newest
  message is drawn, `passSaved`). Your messages after the divider still
  do not show it alone (`divAt`).
- **F3** The `divider` line in `reads.log` gives the message of yours it
  used: an `own` field with its id, 0 for none, so a later log shows why
  the divider moved.
- **F4** NOTES gets **N128** ("The divider and your own messages after the
  saved cursor", ours, M2), refining N96: the interim answer, its
  evidence (the log lines above, without the server's address), and the
  test; a Tracker row naming `TestN128_OwnMessageMovesDivider`. N96's
  paragraph on the saved cursor points to N128.

## Code

- `internal/ui/state.go`: `divFor` (F1); it needs the room's items and
  the server's `youID`.
- Your messages are the current pane's message items (`m.items()`,
  `item.message()`: unsent posts are notices and don't count) whose
  `userID` is the server's `youID`. With no `youID`, there are none, as
  in `divAt`. Both callers pass `m.cur`.
- `internal/ui/unread.go`: `noteDivider` logs `own` (F3).
- `NOTES.md`: N128 and its Tracker row, in the PR's `docs(notes)` commit
  (F4).
- Tests: the reproducing test; a `reads.log` test for `own` if the
  divider line has one.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN128_OwnMessageMovesDivider` fails on main and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Your message at or below the saved cursor leaves the divider at it; with no saved cursor, or one not below R, the divider is at R; both through the new code | F1 | test |
| C3 | Back in view (`readCurrent`) with unread messages, the divider also goes after your newest message | F1 | test |
| C4 | Count, R and the saved cursor unchanged by the fix; `TestN96_SavedReadPlacesDividerOnly` passes unchanged | F2 | test |
| C5 | The `divider` line in `reads.log` has `own`: your message's id, or 0 | F3 | test |
| C6 | N128 entry and Tracker row name `TestN128_OwnMessageMovesDivider`; N96 points to it | F4 | notes N128 |
| C7 | Hand check (`handcheck/*.hc`): a room with a saved cursor and, after it, a message from you and then one from someone else opens with the divider after yours (new `handcheck/own-message-divider.hc`, set up as `m2.2f3.hc`) | F1 | hc own-message-divider.hc |

## Out of scope

- Live counting: a message from someone else before one of yours that
  came live from another client still counts as unread, and R does not
  move with your message. That is the client's count
  (`internal/client/unread.go`), and read-cursor sync with the server
  (spec 4.6 activity) is M3.x.
- The watermark rules from #218 (the mark taken at the first change, the
  provisional mark taken again from the record, R 0 without rooms):
  unchanged.
- Saving the cursor at your own message at start.

## Stop and ask

- F1 uses only the items the pane holds. If finding your message seems
  to need paging or a call into the client, stop.
- If F1 needs a change in `internal/client` (R, the count, `Unread`), stop.
- If N128 is taken on main when the builder starts, stop.

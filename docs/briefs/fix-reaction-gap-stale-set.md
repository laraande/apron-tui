# fix-reaction-gap-stale-set: no reaction from a set that may be stale

Agreed: 2026-12-21
Kind: fix

## Symptom

The Bugs entry "A reaction to a message drawn below a gap row is built
from a stale set". A reaction sends my complete set on the message (spec
4.7), built from my set as the store holds it (`reactWrite.build`,
`internal/client/reaction.go`; `Store.UserSet`,
`internal/store/reactions.go`). Nothing checks that the history after that
set is loaded, so a change of my set there is undone for everyone.

It takes one device only, which the entry does not say: an old message
that was edited is drawn because of its edit (`Row.Earlier`), while the
history from the message to the tip is not loaded. A reaction of mine
there reads as an empty, complete set, and the next one removes it.

Found by the spec review of M3.6a1 (finding F1 c), 2026-12-20; the
one-device case by reading for this brief, 2026-12-21. Neither seen in
use. Severity: medium: ordinary use, and it changes data on the server.

The user decided (2026-12-21): refuse such a reaction and say why; on a
server without `history`, where nothing can be loaded, keep sending the
set as held.

## Reproducing test

`TestN179_ReactionOnOldEditedMessage` and `TestN179_ReactionAboveGap`
(`internal/client/reactiongap_test.go`) fail at the brief commit:

```
reactiongap_test.go:45: reactions written:
    {"message_id":"50","emojis":["🎉"]}
reactiongap_test.go:83: reactions written:
    {"message_id":"102","emojis":["👍","🎉"]}
```

The first holds message 50 through its edit at 95, with `[90 100]`
loaded and my 👍 at 60 not: the reaction must fail unsent, and after the
older page `R` must send both emojis. The second queues a reaction
offline; the resume leaves a gap after my set's record at 103, so the
reaction must fail unsent. Both assert the segments first, so the
coverage rule is what they meet.

## Intended behavior

- **F1** My set on a message is *behind* when a newer record of it may lie
  in history that is not loaded. It is judged only where history can be
  loaded: the server lists `history` now, and the room is tracked and has
  a segment (else F6). The room is the one the store homes the message
  in; for a message it does not hold, the room the reaction names, else
  the room of my set's record. My set is behind when either holds:
  - the position P is below the tip segment's `Lo`, P being the greatest
    of the `message_id`, the `log_id` of my set's record when that record
    lies in this room, and the room's floor;
  - my set's record lies in another room (the message moved) and is not
    empty: the server logs a set that is not empty again in the new room
    (spec 4.4), so one with no record there may have been emptied before
    the move. The move's own record lifts it, usually at once.
- **F2** A reaction, add or remove, whose set is behind is not sent: it
  fails with a cause of its own, not `SetCut`. The check comes after the
  tombstone's and the cut set's, and before "already holds" (a stale set
  must not read as done). One that may have run is failed with `MayBePosted`.
  On a connection without `reactions` it fails `NoReactions`, as today.
- **F3** A set that a reaction of mine wrote and got its result for, still
  in the list (N178), is my current set: not behind.
- **F4** `+` on such a message, and a pick when the set fell behind while
  the picker was open, say so in the status bar and send nothing; the
  selection hint does not offer `+` there, as for a cut set. It is the
  last of the refusals of `reactRefusal`, after the cut set's:

  ```text
  can't react: later history isn't loaded
  ```

  Where that does not fit whole in the status bar, 31 cells:

  ```text
  can't react: history not loaded
  ```

- **F5** The failed reaction's row says the long text, and wraps as the
  other failures do. With `MayBePosted` it goes on `; it may have been
  added already` (or `been removed`). Its keys are `R retry · x discard`,
  as `Rejected`'s are, with the same exceptions. `R` builds it again from
  the set as it is then; still behind, it fails the same way.
- **F6** As today, from the set as held (N179's interim stays): a server
  without `history`, also one that dropped it while the room keeps its
  segments; a room that is not tracked; one with no segment.

A reaction, its set's state against when it is looked at (planner,
2026-12-21, but for F1, F2, F4 and F6):

| State | `+` or a pick | The write's check | `R` on the failed row |
|---|---|---|---|
| not behind | opens; sends (F1) | sent, or done when it holds, as today (`check`) | sent |
| behind: a gap row after P, or an older row and P below the tip | refused (F4) | fails, not sent (F2) | fails again (F5) |
| behind, then the pages that join P to the tip came | opens (F1) | sent from the set the page brought | sent from it (F5) |
| behind, and a live record of my set came | opens: P is that record (F1) | sent from it | sent from it |
| behind and cut | the cut set's text (F2) | `SetCut` (F2) | none: `x discard` only, as today |
| behind and deleted | the tombstone's text, as today (`reactRefusal`) | `Changed`, as today | none, as today |
| my set in the list (N178), no record yet | opens (F3) | sent from the list's newest (F3) | the same |
| offline, or the room's recovery waits or runs | judged by the segments held now (F1) | none until it completes, as today (`stepHold`, the queue's phase); then judged | queued, then judged |
| the room's recovery failed | judged by the segments held now (F1) | held, as today (`stepHold`) | as today |
| no `history`, not tracked, no segment | opens (F6) | sent from the set as held (F6) | the same |
| older loading stopped at the memory limit | refused (F4) | fails (F2) | fails again (F5) |
| written, no answer, reconnected, now behind | refused (F4) | fails with `MayBePosted` (F2) | built again once loaded, a new id |
| written, no answer on this connection, now behind | refused (F4) | as today: the same params again under the same id, which the server runs once (`stepRewrite`); with a newer record held it reaches the check: fails with `MayBePosted` (F2) | as today |
| the message moved, my set held from the old room | not empty: refused; empty: by P (F1) | the same: fails, or by P (F1) | the same |
| the message moved, its new room still recovering | by the segments held now (F1) | judged when the queue's room is ready, as today (`ready`): N179, Cost | the same |
| the picker open, the message's row gone from the view | as today: queued (`reactDo`) | judged (F1) | none: `x discard` only, as today (`reactRowOf`) |
| the same user signed in again in the UI: a new, empty store | by its segments (F1) | judged after the first recovery, not after the fill that follows: may fail (F2) | sent once loaded |
| no `reactions` on this connection | the text for that, as today | `NoReactions`, as today (`lost`) | none, as today |
| written, no answer, reconnected, my echo in the tip | opens | done, as today (`TestReactionLostResultDone`) | none |
| signed out | behind: refused (F4); else as today (`reactDo`) | none: it stays queued, as today | as today |
| another user signed in | by their set (F1) | `OtherUser`, as today | none, as today |

Orders of the events of a trim (the store drops the record of my set,
and the segment loses its range):

| Order | My set |
|---|---|
| record held, trimmed with its range, `+` | behind (F1) |
| result, record trimmed, `+` | the list is cleared, as today (`foldMine`): behind (F1). When it held an empty set and a newer one, the newer stays: mine, not behind (F3) |
| trimmed, its page loaded again, a gap still after it, `+` | behind (F1) |
| trimmed, loaded again up to the tip, `+` | held (F1) |
| the room left or reset, no segment | as held, as today (F6): the other Bugs entry |

## Code

- `internal/store`: `UserSet` (or a method beside it) says behind; the room of
  an unheld message is an argument. Lookups only: no walk over messages or
  sets, since each row of a view asks (`mineView`).
- `internal/client/reaction.go`: `mySet`, `check`, `failView`, `MySet` (a
  field beside `Cut`, also in `viewSum`); `outbox.go`: the new
  `FailCause`, at the end of the list.
- `internal/ui`: `reactRefusal` and its callers (`react.go`), the row's
  words (`failWords`) and keys.
- Tests: the reproducing ones; a store table for F1; `TestReactRefusals`,
  `TestReactRechecks`, `TestReactFailureRows` get the new case.
- `handcheck/fix-reaction-gap-stale-set.hc`: `m3.6a2.hc` and `m2.4c.hc`
  show the picker and a room longer than the pages loaded at start.
- `NOTES.md`: N179's interim, Cost, Code and tests, and Tracker row.
- `docs/DESIGN.md`: §5.4 (the reaction), §8 (the `+` row). `README.md`:
  what `+` says. `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | Both reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestN179_ReactionOnOldEditedMessage; test TestN179_ReactionAboveGap |
| C2 | A store table: P from the `message_id`, from my record in the room, from the floor; an empty tip; a tip that starts at 1; an unheld message with and without a room; my record in another room, empty and not, and then the move's own record | F1 | test |
| C3 | After a trim and after a middle trim, a set the store dropped is behind, still so with its page back and a gap after it, and held once loaded up to the tip | F1 | test |
| C4 | Behind: a remove fails too; one whose stale set already holds the add fails and is not done; the cause is the new one; a cut set still fails `SetCut` and a tombstone `Changed` | F2 | test |
| C5 | Written, no answer, then a reconnect that leaves the set behind: fails with `MayBePosted`, not sent again | F2 | test |
| C6 | A live record of my set on a message below the tip makes the next reaction go, built from it; so does a set in the N178 list | F1; F3 | test |
| C7 | No `history` from the start, `history` dropped while the room keeps its segments, a room not tracked, and no segment: sent from the set as held, each on a message whose P is not loaded | F6 | test |
| C8 | `+` and a pick after the view changed are refused, nothing sent, the selection hint without `+`; the long text at 100 columns, the short one whole at 44 | F4 | test TestReactRefusals; test TestReactRechecks; golden |
| C9 | The failed row: its text, with and without `MayBePosted`, for an add and a remove; `R retry · x discard` | F5 | test TestReactFailureRows |
| C10 | The failed row at 44 columns wraps whole | F5 | golden |
| C11 | In rex: `+` on an old edited message says why; after loading to the top it opens the picker | F4 | hc fix-reaction-gap-stale-set.hc |
| C12 | N179 and its Tracker row: refused where history can be loaded, the interim kept for F6, both tests named; Cost names a set below the floor (nothing can load it), a message moved away and back, and one whose new room is still recovering | F1; F6 | notes N179 |
| C13 | DESIGN §5.4 and the `+` row say the rule and its text | F1; F4 | design |
| C14 | README lists the new refusal and that loading the history lifts it | F4 | readme |

## Out of scope

- The Bugs entry "A reaction set dropped later from the store reads as
  held". The user keeps it out of this fix (2026-12-21), so its text in
  `docs/BACKLOG.md` is not changed, though F1 also refuses most of its
  cases on a server with `history` (C3).
- Loading the missing history by itself when `+` is pressed.
- The upstream proposal in N179.
- Reading the `log_id` of a move to refuse less: it rests on N7's open
  question. Loading the new room further lifts the refusal.

## Stop and ask

- Any text on screen that F4 and F5 do not give.
- A case where F1 refuses a message whose history is all loaded.

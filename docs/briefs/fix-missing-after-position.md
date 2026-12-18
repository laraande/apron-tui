# fix-missing-after-position: a room's lower bound from one kept position

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes two docs/BACKLOG.md Bugs entries, with one structural change
(decided 2026-12-18, in place of a third patch to the no-history row):

- "A read message moved out above an untracked room's tip hides the
  lower bound", whole.
- "A room tracked again keeps its old ready mark", only its part about
  exact counts while the room recovers. The `Ready` and `Failed` marks
  stay as they are, and the entry stays for them.

Both are low severity. Unread counts read exact when messages may be
missing, after rare sequences: two reconnects without history and a
move of the message last read, or history that goes and comes back.

Today `sessionState.lower` (`internal/client/unread.go`) works out
whether a room's counts are a lower bound from three inputs. These are
the tip against `R` and the floor; the "no history" row's position
(`store.NoHistoryAfter`, a row at or after `R`); and, for a direct room,
the `memory` flag that eviction sets (`store.Incomplete`, `markMemory` in
`internal/store/limits.go`). The row is a display mark, and two things
make it a poor input:

- `MarkNoHistory` (`internal/store/view.go`) places it at the newest
  delivered message the room still holds, or the top of its tip. A
  message the user read (`R` on it) that is live above an untracked
  room's tip, or in a direct room, and then moves to another room or is
  forgotten, leaves the row below `R`. If the row's key equals the
  earlier row's key, no row is added at all. The counts then read exact.
- `SetTracked(room, true)` drops the row when history comes back. The
  old tip still reaches `R`, so the counts read exact while the
  recovery that loads the missed messages runs
  (`TestUnreadLowerCoveredTrackedAgain` pinned that).

The `memory` flag has the opposite fault: a direct room that eviction
trimmed stays a lower bound for the rest of the run, even once `R` is
past everything that went (N98 notes this). Once tracked and covered,
the flag is not asked at all, and nothing has loaded what went.

The fix: the store keeps one explicit per-room position, "messages may
be missing after P", and `lower` asks it in place of the row and the
flag.

## Reproducing test

These fail at the brief commit:

- `TestUnreadLowerCoveredReadMovedOut` and
  `TestUnreadLowerDirectReadMovedOut` (`internal/client/unread_test.go`):
  the first entry, in a covered room that is not tracked and in a direct
  room.
- `TestUnreadLowerCoveredTrackedAgain` (changed: it pinned the exact
  counts) and `TestUnreadLowerUntilRecoveredAgain`
  (`internal/client/historyloss_test.go`, through a session): the second
  entry's counts.
- `TestUnreadLowerCoveredAfterDirectTrim` (changed: it took a `Cover`
  for a completed recovery) and `TestUnreadLowerDirectTrimPastR`:
  eviction sets the same position (F2).

```
historyloss_test.go:208: history back, recovering: {RoomID:a R:100 Count:1 ... Lower:false ...} (lower false), want a lower bound
unread_test.go:1783: tracked again, not recovered: exact
unread_test.go:1787: tracked again, covered, not recovered: exact
unread_test.go:1810: covered from 1, trimmed while direct, not recovered, R 0: exact
unread_test.go:1834: trimmed at 50, R 60: lower true
unread_test.go:1893: R 110 moved out above the tip, then no history: exact
unread_test.go:1908: R 20 moved out, then no history: exact
```

What they set up:

- **Moved out, covered.** Tip 50..100, not tracked, a first
  `MarkNoHistory` (row at 100). A live message 110 above the tip is then
  moved to `b` at log 200, and a second `MarkNoHistory` follows. `R` 110
  must be a lower bound: the room reached 200 (a move is in both logs).
- **Moved out, direct.** Messages 10 and 20; 20 moves to `b` at log 30;
  then `MarkNoHistory`. `R` 20 must be a lower bound, though the room
  now holds only 10.
- **Tracked again.** After the row, `SetTracked(true)` and an empty
  `Cover` at the tip's top: still a lower bound. Neither clears the
  position, and each step is checked.
- **Until recovered, session.** The session goes live at 100 and gets
  bob's 110. History goes, and a reconnect without it gives a lower
  bound. On a reconnect with history, while the recovery's request is
  open, the last Unread and `lower` must both say lower bound. After
  the page (120, 130), the count is 3 and exact. That second half
  passes today: it pins that the completed recovery clears the position
  (F3), which only the fix's clear can keep true.
- **Eviction.** A direct room with 10..50, trimmed: a lower bound for
  `R` 0 and 50, exact for `R` 60 after message 60 arrives. Tracked and
  covered from 1 without a completed recovery, `R` 0 is still a lower
  bound and `R` 60 is exact.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** The store keeps for each room the newest position it reached:
  the greatest `log_id` of a record delivered to the room (a message,
  including a move into or out of it, which is in both logs; an edit; a
  reaction, membership or room record; a record of a removed account,
  whose position still counts, N74). Not the delivery or page
  `latest_log_id`, which counts what was missed. Not an embedded
  `reply_to` snapshot, which was not delivered. Unlike `head`
  (`seeLog`), it is not raised by `latest_log_id`.
- **F2** The store keeps for each room an optional position `P`,
  "messages may be missing after P". It is set to the newest position
  the room reached (F1), and never lowered while set:
  - by each reconnect without history, or without rooms (`goLive`,
    where `MarkNoHistory` is called today);
  - by eviction trimming a direct room (where `markMemory` sets the flag
    today). What went lies at or below that position, so an `R` past it
    is exact.
- **F3** Only a completed recovery of the room clears `P` (the
  completion in `internal/client/recover.go` that sets `PhaseLive` and
  `SetFailed(false)`). `SetTracked`, `Cover`, a failed recovery and a
  page load leave it. `ResetRoom` (another log, a room left) and
  `dropRoom` (the room forgotten) clear it with the rest of the room.
- **F4** `lower` answers true when the last recovery failed or the mode
  is Failed (as today); or `P` is set and `R <= P`; or, in covered mode,
  the tip does not reach `R` and does not reach the floor (as today). The
  no-history row and the `memory` flag are no longer inputs to the
  counts. `NoHistoryAfter` and `Incomplete` go, or are kept only if
  something else still needs them.
- **F5** The "no history" row keeps its own placement (`MarkNoHistory`,
  unchanged). The `RowMemory` row keeps the `memory` flag. Both are
  display only. What the UI draws for a lower bound is N98's rule,
  unchanged.
- **F6** User-visible change: a direct room that eviction trimmed loses
  its `+` once `R` is past what went. A room whose message at `R` moved
  out keeps the `+` after a reconnect without history. A room tracked
  again keeps it until its recovery completes.
- **F7** docs/DESIGN.md §4.5's lower-bound paragraph states the rule
  from the position: what sets and clears it. It drops the pointer to
  the BACKLOG entry. §4.4's "No history" row line is unchanged. NOTES
  N98 drops the sentence on the `+` kept for the rest of the run. The
  comment on `lower` says the same as §4.5.
- **F8** docs/BACKLOG.md: the first entry goes; the second keeps only
  its `Ready`/`Failed` part (its "Its counts read exact meanwhile" text
  and the pointer to `TestUnreadLowerCoveredTrackedAgain` go).

## Code

- `internal/store`: the reached position (F1) where records are applied
  (`applyMessage`, the room record, membership and reaction records:
  where `seeLog` is called with a record's own `log_id`); `P`, its
  setter, its clear and its query (F2, F3). Names are the builder's.
- `internal/client/signin.go` `goLive`: sets `P` with the row (F2).
- `internal/client/recover.go`: clears `P` at completion (F3).
- `internal/client/unread.go` `lower` and its comment (F4, F7); the
  `Unread.Lower` field comment.
- `docs/DESIGN.md` §4.5, NOTES.md N98, docs/BACKLOG.md (F7, F8).
- Tests: the reproducing tests. Store tests for F1, F2 and F3 on the
  store's own API. `TestUnreadLowerCoveredNoHistory`,
  `TestUnreadLowerCoveredNoHistoryAfterMove`,
  `TestUnreadLowerCoveredFloorNoHistory`,
  `TestUnreadLowerDirectIncomplete`, `TestUnreadLower`,
  `TestUnreadLowerAfterHistoryGoes`,
  `TestUnreadLowerAfterHistoryGoesNothingUnread`,
  `TestNoHistoryRowAfterHistoryGoes` and
  `TestN98_LowerWithNothingUnreadHasNoMark` pass unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The six reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Reached position: a delivered message, a move in and out (both rooms), an edit, a reaction, a membership and a room record raise it; a `latest_log_id` (delivery and page) and an embedded `reply_to` snapshot don't; a removed account's record does (N74) | F1 | test |
| C3 | `P` is set by a reconnect without history and by one without rooms, to the reached position, and is never lowered by a later set | F2 | test |
| C4 | Eviction of a direct room sets `P`; eviction of a tracked or covered room doesn't | F2 | test |
| C5 | A completed recovery clears `P`; `SetTracked`, `Cover`, a failed recovery and a page load each leave it, each reached with `P` set | F3 | test |
| C6 | `ResetRoom` and `dropRoom` clear `P`: a room left and joined again counts exact once its tip reaches `R` | F3 | test |
| C7 | `lower`: `R <= P` is a lower bound in direct, covered and loading modes; `R > P` falls to the tip and floor rule; Failed answers as today | F4, F6 | test |
| C8 | The row's placement and `RowMemory` are unchanged (`TestNoHistoryRowAfterHistoryGoes` and the store's view tests pass unchanged) | F5 | test |
| C9 | N98: a lower bound with nothing unread is still count 0 with `Lower` (`TestN98_LowerWithNothingUnreadHasNoMark` and `TestUnreadLowerAfterHistoryGoesNothingUnread` pass unchanged) | F5 | test |
| C10 | N19: history dropped by a later `server` frame, then a reconnect, sets `P` (`TestUnreadLowerAfterHistoryGoes` passes unchanged) | F2 | test |
| C11 | N66: a live move out raises the source room's reached position | F1 | test |
| C12 | docs/DESIGN.md §4.5, NOTES N98 and the comment on `lower` state the rule (F7); docs/BACKLOG.md as F8 says | F7, F8 | design |

No hand check: a local aprond can't drop `history` partway through a
connection, and the UI draws `Lower` as before (N98).

## Out of scope

- Resetting `Ready` and `Failed` when a room is tracked again: the rest
  of "A room tracked again keeps its old ready mark".
- Where the "no history" row is drawn (F5).
- The deferred M2.4 questions on losing and regaining history (the
  failure row, the reconnect rows).

## Stop and ask

- If any existing test other than the two changed here
  (`TestUnreadLowerCoveredTrackedAgain`,
  `TestUnreadLowerCoveredAfterDirectTrim`) has to change what it
  expects, stop: that is the user's decision.
- If a recovery can complete without having loaded everything after `P`
  (a recovery that starts above `P`, or a tipless one), so that F3
  would clear `P` too early, stop and describe the case.
- If a record type not named in F1 carries a `log_id` in the room's log
  and is delivered to it, stop and ask whether it counts.

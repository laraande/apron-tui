# fix-untracked-room-counts: an untracked room's counts read exact after history goes

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "After history goes, an untracked
room's counts read exact". Found by the code review of M2.4c (memory
limits and history loss, #225), 2026-12-12; it predates that PR.
Severity: low. Unread counts are too low after a rare server change, and
the pane's "no history" row already shows that messages are missing.

When a later server frame drops `history` (N19), each room keeps its
segments but is no longer tracked (slice M2.4c B3). Its store mode stays
Covered. After a reconnect to that server, `goLive`
(`internal/client/signin.go`) puts the "no history" row in each room
(`store.MarkNoHistory`): no room recovers, so what was sent while the
client was away is missing. `sessionState.lower`
(`internal/client/unread.go`) decides whether a room's counts are a lower
bound. For a Covered room it checks only the tip against `R` and the
floor. It never asks `store.Incomplete`, which sees the no-history row,
so the counts of such a room stay exact. A direct room in the same case
shows a lower bound (`TestUnreadLowerDirectIncomplete`). Nothing in the
room changes at the reconnect, so the UI keeps the last Unread it got,
with `Lower` false.

`store.Incomplete` also answers true for a room that eviction trimmed in
direct mode (`mode.memory`), but `markMemory` sets that only for a room
with no segment and not tracked, so for a Covered room only the
no-history rows count.

## Reproducing test

`TestUnreadLowerAfterHistoryGoes` (`internal/client/historyloss_test.go`)
and `TestUnreadLowerCoveredNoHistory` (`internal/client/unread_test.go`)
fail at the brief commit:

```
historyloss_test.go:148: reconnected without history: {RoomID:a R:100 Count:1 Mentions:0 Replies:0 Lower:false ...}, want 1, a lower bound
unread_test.go:1758: mark at 100, R 60: exact
unread_test.go:1758: mark at 100, R 100: exact
```

The first goes through a session: room `a` is recovered and live at 100,
bob's message 110 is unread (`R` 100, count 1, exact), the server then
drops `history`, and the client reconnects as the same user (`ada`: a
different `user_id` would forget the read cursors and test something
else). The room must stay Covered, and its last Unread must say count 1,
a lower bound. Without the fix no Unread for `a` comes after the
reconnect at all, so the test keeps the one before it.

The second calls `lower` on a store: a Covered room that is not tracked,
with a tip of 50..100 that reaches `R`. It is exact with no mark, a lower
bound with the no-history row at 100 for `R` 60 and `R` 100, and exact
again for `R` 130, above the row. The case with no mark reaches the
Covered branch with the tip reaching `R`, so it shows that only the row
makes the change. The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** A Covered room's counts are a lower bound when the room got the
  "no history" row at or after `R` (the rule `store.Incomplete` has for a
  direct room), whatever its tip and floor say. The tip and floor rule
  stays as it is otherwise.
- **F2** A no-history row below `R` (the user read past it) leaves the
  counts exact, as for a direct room.
- **F3** Nothing else changes. A tracked room drops its no-history rows
  (`SetTracked`), so its counts follow the tip as before. Failed and
  Loading rooms answer as today. What the UI draws for a lower bound is
  N98's rule, unchanged: only a mention count takes the `+`, a lower
  bound with nothing unread held draws no mark.
- **F4** docs/DESIGN.md §4.5 says that a room in covered mode that
  reconnected without history after a message past `R` has a lower
  bound too, next to the direct-mode sentence. The comment on `lower`
  says the same.

## Code

- `internal/client/unread.go`: `lower`'s Covered branch also answers
  `st.store.Incomplete(room, r)` (F1, F2); its comment (F4).
- `docs/DESIGN.md` §4.5 (F4).
- Tests: the two reproducing tests. `TestUnreadLower` and
  `TestUnreadLowerDirectIncomplete` stay as they are and pass.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestUnreadLowerAfterHistoryGoes` and `TestUnreadLowerCoveredNoHistory` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A Covered room with the no-history row at or after `R` is a lower bound, though its tip reaches `R`; with the tip reaching the floor too | F1 | test |
| C3 | A Covered room whose no-history row is below `R` is exact; with no row, the tip and floor rule answers as before (`TestUnreadLower` unchanged) | F2, F3 | test |
| C4 | N98: a Covered room with the row at or after `R` and nothing unread is a lower bound with count 0 (the UI's `TestN98_LowerWithNothingUnreadHasNoMark` unchanged and passing) | F3 | test |
| C5 | A room tracked again after the row (history back) is exact once its tip reaches `R` | F3 | test |
| C6 | docs/DESIGN.md §4.5 and the comment on `lower` state the covered-mode case | F4 | design |

No hand check: a local aprond can't drop `history` partway through a
connection, and the UI draws `Lower` as before (N98).

## Out of scope

- What the UI draws for a lower bound (N98, the failed mark of design
  §8.4).
- Whether a room that later regains history should keep or reset its
  ready mark: BACKLOG "A room tracked again keeps its old ready mark",
  which waits on the M2.4 history-loss questions.
- Rooms in direct mode: `TestUnreadLowerDirectIncomplete` already covers
  them.

## Stop and ask

- If any existing test other than the two named here has to change what
  it expects, stop: that is a decision for the user.
- If a Covered room can hold a no-history row in another way than after a
  reconnect without history (so F1 would mark it as a lower bound in a
  case it should not), stop and describe that case.

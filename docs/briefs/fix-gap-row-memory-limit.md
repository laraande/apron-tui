# fix-gap-row-memory-limit: a gap row at the memory limit loads nothing from below

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "A gap row at the memory limit
offers a load that does nothing". Found by the code and spec reviews of
M2.4c (m2/history-loss, #225), 2026-12-12; it predates that PR, whose
middle trim (N92) makes a gap at the limit easier to reach.

A gap row loads from the side the selection came from (V-UX-5, M2.4a2
B13). From below, `Session.LoadGap(room, from, FromBelow)`
(`internal/client/paging.go`) picks the segment under the gap and asks
for an older page of it. `loadAt` refuses an older page while
`store.CanLoadOlder` is false (the memory limit, DESIGN 4.6: the room
holds `RoomMessagesMax` messages, or Evict trimmed it while in view), so
nothing is sent. The row still reads `not loaded: 14:02 – 16:40 ·
messages above may be out of date · Enter to load`, and Enter, a move
onto it and the load ahead all do nothing, with no word on screen. The
older row at the top already reads `memory limit reached` in this state
(M2.4c B5); the gap row has no such case. Reached from above, the same
gap loads: a newer page of the segment above it, which `loadAt` does not
gate on the limit.

Severity: low. No message is lost; moving onto the gap from above loads
it.

The user chose the fix (2026-12-18): at the limit, a gap asked from
below loads from above instead, so the row's `Enter to load` stays true.
It is a choice of ours, recorded as a new NOTES entry, N152. The
spec-architect checked it (2026-12-18): newer loads are meant to stay
open at the limit (DESIGN 4.6 and M2.4c B5 stop only loading older;
N92's middle trim needs the gap to load from above), and no trim drops
the page just loaded so that the same page is asked again (`trimMiddle`
cuts only above the view's `hi`; the other trims take the gap row with
the page). It departs from DESIGN 6.4's side table, which gains a line.

## Reproducing test

`TestN152_GapFromBelowAtLimitLoadsNewer` (`internal/client/paging_test.go`)
fails at the brief commit:

```
fakeserver.go:337: fakeserver: no frame from the client
```

It builds `gapRoom` (segments [1 500] and [801 1000], gap 501..800) with
`Limits{RoomMessages: 3, RoomMessagesKeep: 2, RoomMessagesMax: 3}`, so
the three messages it holds put the room at `RoomMessagesMax` without
passing `RoomMessages`. It first checks `CanLoadOlder` is false, so the
code under test is the limit's refusal, not a missing segment. Then
`LoadGap("a", 501, FromBelow)` must send the forward request
(`after` 501, `before` 800, `limit` 200), the view's `Load` must name the
gap row (501), and the reply's message must be applied. With these small
limits Evict trims the room after the page lands, so the test does not
check the segments after it. The builder may tighten it, never weaken
it.

## Intended behavior

- **F1** While `CanLoadOlder` is false for the room, a gap ask from below
  (`LoadGap` with `FromBelow`) loads the gap from above: the same forward
  request as `FromAbove` (`after` the upper segment's hi + 1, `before`
  the lower segment's lo − 1). While `CanLoadOlder` is true, it loads
  from below as today.
- **F2** The gap row shows the load as any gap load does (`loading
  14:02 – 16:40…`), and its words before the ask are unchanged
  (`… · Enter to load`): Enter, a move onto it and the load ahead each
  send one page, from above, at the limit.
- **F3** Unchanged: the older row at the limit reads `earlier messages ·
  memory limit reached` and asks nothing (M2.4c B5); `LoadOlder` and
  `LoadNewer` keep their rules; a gap reached from above loads as today.
- **F4** As DESIGN 6.4 says of any gap load, it repeats while the user
  stays at the row, one page per step, until the segments merge: at the
  limit from below too, now that the pages land above the row. Each page
  may make Evict trim (N92's middle trim, or N130's trim to the newest
  when nothing lies between); that is the limits working, not a fault.
- **F6** At the limit, the load ahead (slice M2.4a3, B5 and B6) asks a
  gap row it reaches from below, while the row is not selected, for one
  page only: it does not ask that row again after the page lands, though
  the row stays within its distance (the page lands above the row, so
  the row no longer moves away). Keep-up goes on paging such a row only
  while the selection is on it (Enter or a move onto it, F4). Below the
  limit, and for a gap reached from above, the load ahead is unchanged.
  Decided by the user, 2026-12-18, after the code review of the first
  run found the load ahead paging a whole gap no one selected.
- **F5** A load held over a server's wait or a recovery (B3, N65) and
  made again (`again`) stays a forward load of the same gap, and does not
  turn back into a refused backward one if the limit holds; if the limit
  lifts meanwhile, it may stay forward.

## Code

- `internal/client/paging.go`: the direction is decided on the session
  loop, where `CanLoadOlder` may be read: `LoadGap` fixes `older` before
  the loop today (`side == FromBelow`), so its pick returns the
  direction too, and the load is built as a newer one at the limit
  (`again` and `sendLoad` then stay consistent). Its doc comment says so
  (`// N152: ...`).
- NOTES: a new entry N152 (a choice of ours: the gap from below at the
  memory limit loads from above), with its Tracker row naming the tests,
  in the PR's `docs(notes)` commit.
- The UI package's `paging.go`: at `OlderLimit` the load ahead
  (`ahead`, `keepUp`) asks a gap row it reaches from below, while the
  row is not selected, for one page only (F6). No other UI code change;
  the gap row's words stay as they are (F2). No hand-check scenario:
  neither aprond nor the runner can reach a memory limit
  (`handcheck/m2.4c.hc`, its header), so the rule is pinned by a test
  that counts asks (C9).
- DESIGN 6.4 (`LoadGap`) gains a sentence for F1; DESIGN 4.6's limit
  paragraph names the gap row's fallback.
- Tests: the reproducing test; a case for F5 (a held load made again at
  the limit); a UI paging test that Enter on a gap row reached from
  below with `OlderLimit` set still asks (the `loadPage` fake), so the UI
  never adds its own refusal.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN152_GapFromBelowAtLimitLoadsNewer` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | At the limit, `LoadGap` from below sends the forward request of `FromAbove`, for both causes of the limit (`RoomMessagesMax` held, and `limited` after Evict trimmed the room in view); with the limit off, `TestLoadGapFromBelow` passes unchanged | F1 | test |
| C3 | NOTES N152 states the choice, and its Tracker row names the tests | F1 | notes N152 |
| C4 | The view's `Load` names the gap row while the forward page loads, and the row reads `loading …` | F2 | test |
| C5 | Enter on a gap row reached from below in a view with `OlderLimit` set asks for its page; the older row at the limit still asks nothing (`TestOlderRowAtMemoryLimit` unchanged) | F2; F3 | test |
| C6 | A load from below at the limit held over a `retry_after` wait (N65) is sent again as the same forward request | F5; N65 | test |
| C7 | Staying at the row at the limit pages the gap from above until the segments merge, one page per step; a page landed above the row survives a middle trim (N92), and `R` stays held while the gap shrinks from above (N120) | F4; N92; N120 | test |
| C8 | At the limit with nothing between the view and the newest part, a page loaded from above reaches N130's trim to the newest without an error or a repeated request for the same page | F4; N130 | test |
| C9 | At `OlderLimit`, with the selection on a message below a gap row within the load ahead's distance, the load ahead sends exactly one ask for that row over at least five view changes in which the gap shrinks from above (a count of asks, not time); with the selection on the row, keep-up asks once per view change until the merge; below the limit the load ahead's tests on main pass unchanged | F6 | test |
| C10 | The BACKLOG Bugs entry "At the memory limit the load ahead pages a whole gap from below", added by the first run, is gone; DESIGN 6.4's load-ahead text and N152 state F6 | F6 | design |
| C11 | DESIGN 6.4 and 4.6 state the fallback | F1 | design |

## Out of scope

- The older row's behavior at the limit (M2.4c B5), the limits
  themselves and Evict's trims (N92).
- Any change to the gap row's words.

## Stop and ask

- If a forward page loaded at the limit is dropped again at once by
  Evict, so that the same page is asked for again, stop: the spec review
  found no such path, and a bound on that loop is the user's choice.
- Any change to the gap row's words, or a UI code change beyond the
  load ahead's rule in F6.

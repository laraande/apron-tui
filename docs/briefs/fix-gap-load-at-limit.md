# fix-gap-load-at-limit: a gap load is dropped when the memory limit arrives

Agreed: 2026-12-26
Kind: fix

## Symptom

The BACKLOG Bugs entry "A gap load from below dropped when the memory limit
arrives during its wait" (low, found by a code review on 2026-12-18, seen in
the code only). The user chose to work it on 2026-12-26 though low bugs wait
until M3 ends.

A gap row asked from below is built as an older page of the segment under
it. When the room reaches its memory limit (`store.CanLoadOlder` false)
before that page is applied, `again` (`internal/client/paging.go`) builds
the load again with `loadAt`, which refuses older pages, and the load goes
without a word: the row stays, `Enter` seems to have done nothing. It
happens to a load held over a reconnect (`nextLoad`), in a short
`retry_after` wait (`loadWait`), and with its reply in flight (`loadReply`
throws the page away). An ask made at the limit already loads from above
(N152); this is the same choice for one made just before it.

Reproduced on 2026-12-26 at the shipped limits, with a throwaway test: a room
scrolled back with 49 999 messages, and one live message during the load.
The page in flight was thrown away, and after a short wait nothing was asked.
The user asked for that proof before the fix, and for a build by hand in the
planner's session, not by the workflow.

## Reproducing test

Each fails at the brief commit, all in `internal/client/gaplimit_test.go`:

- `TestN152_GapLoadLimitDuringReconnect`: the recovery's page brings the
  limit; the held load must go as `after 501, before 800`. No request comes.
- `TestN152_GapLoadLimitDuringShortWait`: a live message brings the limit
  during a wait of 2 s; the same forward request must go when it ends, with
  a new id. No request comes.
- `TestN152_GapLoadLimitDuringReply`: a live message brings the limit while
  the page is in flight; its message must be applied. Nothing is applied.

`wantOlder` checks in each that `CanLoadOlder` is true at the ask and false
before the step under test, so the refusal is what the test meets.

## Intended behavior

- **F1** A load of a gap row asked from below, not sent yet when the limit
  arrives, is sent as the load `LoadGap` makes at the limit: forward from the
  segment above the row. It is decided when the load is sent, so a limit
  that lifts again before that changes nothing. Once changed it stays
  forward, also when the write fails and it is held again. Until it is sent
  its view still says `Older`; the UI words nothing by that.
- **F2** After a short `retry_after` wait the changed load is a new request
  with a new id (spec 1.2: only the same request keeps its id). It goes as
  soon as the wait is over, and the count of waits in a row goes on.
- **F3** A valid page from below that was in flight when the limit arrived
  is applied and covered as before the limit, up to one page past it, when the
  room is live as it arrives; `Evict` then trims as after any page. The
  session asks nothing again by itself; the UI's load ahead may, as after
  any page.
- **F4** Unchanged: a load whose segment or row is gone is dropped, also when
  a middle trim moved only the start of the segment under the row; the older
  row at the top (row 0) and a page of step 7 (`auto`) still stop at the
  limit, also with a reply in flight; a forward load stays forward.

What happens to a load of a gap row from below, by its state when the limit
arrives:

| State | Then | Result |
|---|---|---|
| held: reconnect, room not live | room live again | sent from above (F1) |
| held: the server's long wait | the wait ends | sent from above (F1) |
| held | the write fails | held as a forward load (F1) |
| short `retry_after` wait | the wait ends, room live | sent from above, new id (F2) |
| short `retry_after` wait | the wait ends, room not live | held, then as the first row |
| short `retry_after` wait | the connection ends, or a room open to read is joined or signs in anew | held at once, as today, then as the first row |
| in flight | a valid page, room live | applied (F3) |
| in flight | any reply or a timeout, room recovering | held, the reply not used, as today; then as the first row |
| in flight | a valid page in a room open to read, its head below the position | the log starts over, the load goes, as today |
| in flight | `retry_after`, short | waits, then sent from above (F2) |
| in flight | `retry_after`, long, or the fourth in a row | failure on the row, as today; the next ask loads from above (N152) |
| in flight | an error, an invalid page or a timeout, room live | failure on the row, as today |
| in flight | the connection ends | held, then as the first row |
| in flight | it ends on an oversized frame | the page limit halves and it is held; at the least limit it fails on the row, as today |
| any | the segment or the row goes | dropped, as today (F4) |
| any | a room open to read is closed, or another account signs in | dropped, as today |
| any before it is sent | the limit lifts | sent from below, as asked (F1) |

## Code

- `internal/client/paging.go`: `again` gives the forward load for F1;
  `sendLoad` takes its direction too; `loadWait` sends a changed load through
  `sendLoad` with no kept id; `loadReply` applies by the load as it was sent.
- Tests: the reproducing tests, and the cases of C5 to C9. No existing test
  changes.
- NOTES N152 and its Tracker row; docs/DESIGN.md 6.4's paragraph on the
  memory limit; the BACKLOG entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The three reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A held gap load is sent from above after a reconnect that brings the limit | F1 | test |
| C3 | After a short wait it goes from above with a new id, and the view shows the forward load on the row | F2 | test |
| C4 | A page in flight at the limit is applied and covered: the gap row shrinks from below, nothing is asked again | F3 | test |
| C5 | A load held through the server's long wait goes from above when it ends | F1 | test |
| C6 | An older-row load (row 0) held when the limit arrives sends nothing, and one in flight is not applied | F4 | test |
| C7 | A page of step 7 at the limit is never turned into a forward load | F4 | test |
| C8 | A limit that lifts before the held load is written leaves it from below | F1 | test |
| C9 | A page that arrives while the room recovers at the limit is not applied, and the load then goes from above | F1 | test |
| C10 | NOTES N152 says this and its Tests list and Tracker row name the new tests | F1 | notes N152 |

## Out of scope

- The load ahead's one page per move at the limit (N152), and how the UI
  words the limit.
- A held load dropped because a middle trim moved the start of the segment
  under its row: rare, asking again loads it, not filed.
- The other Bugs entries.

## Stop and ask

- If a case of the table can't be built as it says, or an existing N152 test
  would have to change.

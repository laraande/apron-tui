# fix-join-leave-hold-order: a join and leave test reads results by order

Agreed: 2026-12-18
Kind: fix

## Symptom

The docs/BACKLOG.md Bugs entry **`TestJoinLeaveHold` can see the two
results in the other order**. TestJoinLeaveHold
(`internal/client/membership_test.go`) joins `general` and leaves
`ops` right after `namedLive`, and expects the join's
`MembershipDone` first. `namedLive` (`internal/client/name_test.go`)
returns once `c.Reply` has handed the recovery replies to the client's
reader, which may be before the run loop has applied them. A join or
leave is checked only when its room is ready, so the join of `general`
can wait while `general` still recovers; the leave of `ops` (a room
not tracked, ready at once) then ends first. The results carry their
keys, so their order across rooms means nothing: the client is right,
the test is wrong.

Seen in CI on main at the merge of #388 (2026-12-18), and in #390's
arm64 test job on the same base: `memberships [{Key:2 Room:ops …}
{Key:1 Room:general Join:true …}]`.

Severity medium: the app is not affected, but each failure turns CI
red, on main or on any PR, and blocks the merge (`ci-ok` is required)
until someone re-runs the job.

## Reproducing test

`TestJoinLeaveHoldWhileRoomRecovers` (`internal/client/membership_test.go`)
fails at the brief commit: it calls `h.membershipsByKey()`, a harness
helper the fix adds, so the package's tests do not build.

```
internal/client/membership_test.go:193:12: h.membershipsByKey undefined (type *harness has no field or method membershipsByKey)
```

It signs in by hand, answers `other`'s recovery but holds `general`'s
open, then joins `general` and leaves `ops`, and only then answers
`general`'s recovery. So the order CI saw is certain: the test checks
both results by key and that the leave's came first. With a throwaway
helper as F1 describes it passes, three runs of three (2026-12-18, not
committed). The builder may tighten it, never weaken it.

## Intended behavior

- **F1** A harness helper `membershipsByKey()` (in a `_test.go` file
  of `internal/client`) returns the `MembershipDone` results noted so
  far as a `map[uint64]MembershipDone`, keyed by `Key`.
- **F2** TestJoinLeaveHold checks its two results by key through F1,
  not by their place in `h.memberships`, and still checks there are
  exactly two and nothing was sent.
- **F3** Every other check in `membership_test.go` that reads
  `h.memberships[i]` for results of different rooms whose order the
  client does not fix is changed the same way. The builder reads each
  (TestJoinLeaveErrorEndsIt, TestLeaveWrite,
  TestN146_JoinLeaveNeverWrittenWithoutRooms among them) and keeps an
  order check only where the test's own steps fix the order (a reply
  given, and settled with `synctest.Wait()`, before the next request
  is made), saying in the PR which ones it changed and why each kept
  one is fixed.
- **F4** Tests only: no change outside `*_test.go` files.

## Code

- `internal/client/membership_test.go` (or `outbox_test.go`, next to
  `outbox()`): `membershipsByKey` (F1); TestJoinLeaveHold (F2); the
  checks of F3.
- No product code. No N-numbered test changes name, so the NOTES.md
  Tracker needs no change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestJoinLeaveHoldWhileRoomRecovers` fails at the brief commit and passes at HEAD, not weakened: it still holds `general`'s recovery and checks the leave came first | Reproducing test | test |
| C2 | `membershipsByKey` returns every result noted, keyed by `Key` | F1 | test |
| C3 | TestJoinLeaveHold checks both results by key, their count, and that nothing was sent | F2 | test |
| C4 | Each `h.memberships[i]` check left in the file has its order fixed by the test's own steps; the PR names the ones changed and kept | F3 | by-hand |
| C5 | `git diff --stat origin/main...HEAD` in the worktree lists only `*_test.go` files and the brief | F4 | by-hand |
| C6 | `go test -race -count=50 -run 'TestJoinLeave\|TestLeaveWrite\|TestJoinWrite\|TestN146_' ./internal/client/` passes | F3 | test |

## Out of scope

- Adding `synctest.Wait()` to the end of `namedLive`: many tests use
  it, and the by-key check is enough here. A BACKLOG entry if a later
  flake points at it.
- Any change to when a join or leave is checked (`internal/client`):
  the client's order is right.
- Other flaky tests (TestPasteTap has its own BACKLOG entry).

## Stop and ask

- A check of F3 whose order seems to matter to the behavior under
  test, not only to the test's steps: leave it as it is and return
  the question.
- Any change outside `*_test.go` seems needed.

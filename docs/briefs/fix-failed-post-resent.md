# fix-failed-post-resent: a failed post goes again after a user round trip

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A failed post is sent again on
its own after a sign-in round trip".

An outbox entry that failed for its own user (the server rejected it,
too large, rate limited three times, expired, an invalid reply, changed
meanwhile, no commands, no rooms) is failed again as another user's
when the session signs in as someone else (`outboxSignedIn`) or the
connection's identity changes (`outboxIdentity`): `otherUser`
(`internal/client/outbox.go`) replaces its cause with `OtherUser`. When
its own user is back, `back()` returns every entry failed as
`OtherUser` to queued (never written) or unconfirmed (written), so the
post goes out again with no `R`: a post the server refused is sent
again, with the same id. Writes that set state, failed as `changed
meanwhile`, take the same path. A failed head also holds its room's
queue; after the round trip the posts behind it go too.

The UI's own sign-in as another user replaces the session (and drops
its queue), so the round trip happens within one session: a `user_id`
change of the same account (N114), or a reconnect whose stored token
now signs in as someone else and later as the first user again.

Found by the second code review of the outbox refactor
(refactor/outbox-writes, 2026-12-16), by reading the code; older than
that branch. Severity low: it needs a sign-in as another user and back
while an entry shows failed.

## Reproducing test

`TestOutboxFailedStaysFailedAcrossUserRoundTrip`
(`internal/client/outbox_test.go`) fails at the brief commit:

```
outbox_test.go:1225: back as a: unconfirmed <nil>, want failed &{Cause:rejected ...}
outbox_test.go:1230: back as a: id "r1" maybe true, want r1 false
```

For each cause but `OtherUser`, and by both ways in (`outboxSignedIn`,
`outboxIdentity(user, false)`), it fails a written entry of user `a`
with that cause, signs in as `b` (the entry must then fail as
`OtherUser`, as today), then as `a` again, and expects the entry
failed with its first `Failure` unchanged, the same request id, and
`maybe` false as it was before `b` (`otherUser` sets it for a written
entry). The builder may tighten it, never weaken it.

## Intended behavior

- **F1** While another user is signed in, an entry that had failed for
  its own user shows as failed as another user's, as today (its row,
  `R send as @<user>`, a new id on `R`).
- **F2** When its user is back, by a sign-in or an identity change, it
  is failed again with its own earlier failure (cause, server error),
  and `MayBePosted` as before the other user. It is not queued or
  written until `R`, and a queued entry behind it in its room stays
  held behind it, as before the round trip.
- **F3** An entry that had not failed before the other user (queued,
  unconfirmed, or `Sending` and then failed by `otherUser`) goes back
  as today (`TestOutboxUserComesBack`, the 60 s rule).
- **F4** Through more than one other user (`a`, then `b`, then `c`,
  then `a`), the earlier failure kept is `a`'s own, never a
  `OtherUser` one.
- **F5** `R` as the other user sends it as theirs, as today; the kept
  failure is then gone, so a later sign-in as `a` restores nothing.
  `x` removes it as today.
- **F6** No new words on screen: the restored row reads as it did
  before the round trip.

- **F7** Added after the reviews, on the user's request (2026-12-20),
  for the docs/BACKLOG.md Bugs entry "A command or join refused across
  a sign-in round trip is sent again", which this PR's reviews found:
  a command, `/nick`, join, leave or room write in flight when the
  connection's identity changes, and refused by the server after that
  (any error but `retry_after`), ends as its own refusal ends it: its
  done record with the server's error, and no entry left, so nothing
  is written again when its user is back. A `retry_after` answer goes
  as before (failed as another user's).

## Code

- `internal/client/outbox.go`: `otherUser` keeps the failure it
  replaces when that failure is not `OtherUser` (with the `maybe` it
  had), and `back()` restores it in place of queued or unconfirmed
  (F2, F4); `RetrySend` (and any path that clears `fail`) clears what
  was kept (F5). Where it is kept is the builder's choice; an
  unexported field of `entry` keeps `Failure` and `OutboxEntry` as
  they are.
- The callers of `back()` (`outboxSignedIn`, `outboxIdentity`) report
  "back" only for an entry that is back in the queue, so a restored
  failure does not fall into the 60 s rule or the queued case.
- Tests: the reproducing test; tests for F2's held follower, F3's
  unchanged cases (already covered: `TestOutboxUserComesBack`,
  `TestN113_WaitKeptAcrossIdentityRoundTrip`), F4 and F5 beside it.
- No hand check: neither aprond nor the demo can make a session change
  user and back while a post shows failed. No NOTES entry changes; N4
  and N114's rows stand (the restored row's `may not have been sent`
  follows `MayBePosted` as before).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestOutboxFailedStaysFailedAcrossUserRoundTrip` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestOutboxFailedStaysFailedAcrossUserRoundTrip |
| C2 | While `b` is signed in, the entry is failed as `OtherUser` with `MadeAs` `a` | F1 | test TestOutboxFailedStaysFailedAcrossUserRoundTrip |
| C3 | Back as `a`: the first failure and `maybe` restored, the same id, not queued, by both ways in | F2 | test TestOutboxFailedStaysFailedAcrossUserRoundTrip |
| C4 | A queued post behind a restored failed head in the same room is not written after the round trip until `R` or `x` on the head | F2 | test |
| C5 | Entries not failed before the other user go back as today; `TestOutboxUserComesBack` and `TestN113_WaitKeptAcrossIdentityRoundTrip` pass unchanged | F3 | test |
| C6 | `a`, `b`, `c`, `a`: the restored failure is `a`'s own cause, not `OtherUser` | F4 | test |
| C7 | `R` as `b` sends it as `b` with a new id; a later sign-in as `a` leaves it `b`'s, with nothing restored | F5 | test |
| C8 | No new user-visible text; the UI packages' tests pass unchanged | F6 | test |
| C9 | Each write kind refused in flight across an identity change ends with its done record and error, no entry left, by both kinds of identity change | F7 | test |

## Out of scope

- The UI sign-in that replaces the session and drops the queue (N4,
  `TestSignInOtherUserDropsQueued`): unchanged.
- How `R` as another user builds the new operation (§1.2, N114):
  unchanged.
- Other outbox bugs in docs/BACKLOG.md: their own fixes, except the
  one F7 closes.

## Stop and ask

- If restoring needs a change to the exported `Failure` or
  `OutboxEntry`, or to `internal/ui`, stop and ask.
- If an existing test pins a failed entry going back to queued or
  unconfirmed after a round trip, do not change it: return the
  question.

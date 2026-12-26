# fix-not-joined-member-count: a room not joined counts entries, not users

Agreed: 2026-12-26
Kind: fix

## Symptom

"A room not joined can show another member count once joined"
(docs/BACKLOG.md, Bugs; low; found by the M3.1d1 spec review, 2026-12-17,
not seen in use). The member count of a room not joined, which the
switcher shows (`12 members`), is the length of the record's `members`
array (`arrayLen`, `internal/client/notjoined.go`). A user listed twice,
an entry with no valid `user_id` and an account the server removed are
all counted. Once the room is joined, the store counts none of them
(`internal/store/room.go`), so apron-tui holds two counts for one room.
A thread not joined, in the same switcher, is counted the same way.

Only a server that sends such lists shows it: aprond does not.
docs/briefs/M3.1d1.md, B4, allowed the raw length; this brief replaces
that rule.

## Reproducing test

`TestN35_NotJoinedCountsUsers` (`internal/client/notjoinedcount_test.go`)
fails at the brief commit:

```
a user twice:         Members:3, want 2 members
no valid user_id:     Members:7, want 1 members
no user at all:       Members:2, want 0 members
a removed account:    Members:2, want 1 members
member_count smaller: Members:3, want 2 members
```

Each case sends one record as the answer to the listing, over the wire,
and then the same record in a `room_update` `joined`, and wants one count
from both. The joined half passes today: the store is right. `erin` is
removed by a `user` notification before the listing is asked, so the
removed case reaches the store's list of removed accounts. Two cases pass
today and must stay: a list of distinct users, and a `member_count` larger
than the list.

## Intended behavior

- **F1** The member count of a room or thread not joined is the number of
  distinct valid `user_id`s in `members`, leaving out an account the
  server removed on this connection (N74), or `member_count` when that is
  larger (N35). A list with no such user counts 0. A record without a
  `members` array has no count, as today.
- **F2** One helper decides, for a joined room's list and for a room not
  joined, whether an entry of `members` counts, so the two can't differ
  again. What the store keeps and counts does not change.
- **F3** The work stays bounded as today: at most `MaxNotJoined` records
  are read in full, and of each member only its `user_id` is decoded. The
  set of ids is dropped once its room is counted.

The count is worked out when the answer is read. An account removed after
that stays in the count until the next listing, which each opening of the
switcher asks for.

Cost, measured on the Mac with 500 rooms of 1,000 members (about 8 MB):
the answer takes about 0.15 s to read instead of 0.05 s, once per
listing. The joined listing already pays this.

## Code

- `internal/client/notjoined.go`: `notJoinedRoom` counts by F1, with the
  store's removed accounts; `arrayLen` goes. Both listings (the rooms' and
  the threads') go through `parseUnder`. The comments that call the count
  "the length of members" change, here and in `internal/ui/switcher.go`.
- `internal/client/askrooms.go`: `namedRoom` uses `notJoinedRoom` for the
  title and the private flag only; it need not count.
- `internal/store/room.go`: the helper of F2, used by the member list.
- Tests: the reproducing test; `TestNotJoinedCap`, whose 1,000 members all
  have one `user_id`, needs distinct ones to keep its count of 1,000;
  `TestN35_NotJoinedCount` and its comment stay true to F1.
- NOTES.md: N35's interim answer and Tracker row say F1 and name the test.
- `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN35_NotJoinedCountsUsers` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestN35_NotJoinedCountsUsers |
| C2 | A thread not joined counts the same way: a user twice, an invalid entry and a removed account are left out | F1 | test |
| C3 | No `members` array gives no count, whatever `member_count` says; `member_count` larger than the list wins | F1 | test TestN35_NotJoinedCount |
| C4 | The joined list and the listing use one helper; the store's member tests pass unchanged | F2 | test TestN35_MemberCount; test TestN37_MemberListCut; test TestN74_ForgetUserMembers |
| C5 | 1,000 rooms of 1,000 distinct members: 500 records read in full, each counts 1,000 | F3 | test TestNotJoinedCap |
| C6 | Any bytes as `members` give a count from 0 to the number of entries, or `member_count`, and never a crash | F1 | test |
| C7 | N35 says the rule of F1 and its Tracker row names the test | F1 | notes N35 |
| C8 | Against aprond the switcher still shows `1 member` | F1 | hc m3.1d5.hc |

## Out of scope

- Counting again when an account is removed after the listing.
- The member list of a joined room, and what the store keeps.
- The number a server gives as `member_count`: it is shown as sent.

## Stop and ask

- Any change to what a joined room counts or keeps.

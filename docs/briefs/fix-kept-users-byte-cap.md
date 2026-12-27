# fix-kept-users-byte-cap: the kept users have no byte limit

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Kept users have no byte cap". Found
2026-12-20 while writing the limits table, by reading the code; not seen in
use. Severity: low. The user lifted the hold on low bugs for it
(2026-12-26).

The client keeps the `user_id` and name of up to 50 000 users per server
(`keptUsers`, `internal/client/users.go`), each string whole. Only their
number is bounded (`capUsers`, `MaxUsers`). A hostile or broken server can
send names, or IDs, of any length up to the 16 MiB read limit, and the
process grows until it is killed; posts not yet sent are lost with it.
docs/DESIGN.md §4.6 plans 32 MiB for the kept users of one server.

The entry speaks of names only. The IDs have no limit either, nor have the
links from an account's earlier `user_id` to its newest (`olds`, `owner`,
N87): up to 50 000 of them wait for a name (`pend`) and are in no count of
bytes. A limit on names alone would leave both open.

## Reproducing test

In `internal/client/usersbytes_test.go`, a new file. All three fail at the
brief commit:

```
36043905 bytes of kept users, want at most 30198987 and close to it
past: 4097 bytes kept, want the first 4096
41943151 bytes of ids, want at most 33554432
```

- `TestKeptUsersByteCap`: 9 000 users with names of 4 000 bytes, far fewer
  than `MaxUsers`, so that only the bytes can start the trim. The oldest go;
  you, the author of a kept message and the newest stay.
- `TestKeptNameCut`: a name of exactly 4 096 bytes stays whole, one byte
  more is cut, and a cut never splits a character.
- `TestKeptUsersLinkBytes`: 20 links between IDs of 1 MiB with no kept name.
  They go before any kept user, and a link made after them works.

The limits are written out in the tests, so that a changed constant fails
them. The builder may tighten the tests, never weaken them.

## Intended behavior

- **F1** Per server, the client counts the bytes of what `keptUsers` holds:
  each kept `user_id` and name, and both IDs of each link to an earlier
  `user_id`. A string held twice counts twice, so the count is never too
  low. It is a running total: no change walks the kept users.
- **F2** A kept name is at most 4 096 bytes, cut at a character's start. The
  screen shows at most 64 cells and 2 048 bytes of a name, so only one
  padded with characters that draw nothing can look different. The cut name
  is a copy: it does not hold the long one in memory.
- **F3** Past 32 MiB, `capUsers` trims to nine tenths of it, in today's
  order: first users in no kept room's member list who wrote no kept
  message, then the least recently changed. You are never dropped (your
  current `user_id`; an earlier one can be, as today). A user
  dropped is shown as one never kept is, today: by the name recorded in the
  message or member list, else by the `user_id`.
- **F4** Before any kept user, the trim for bytes lets go the links that
  wait for a name (`letPendGo`). When that is enough, no user goes.
- **F5** The limit of 50 000 users and its trim to 45 000 stay. Each limit
  trims only when it is the one passed: users past 50 000 with few bytes
  are not trimmed for bytes, nor the other way round. Past both, the trim
  goes on until both are met.
- **F6** The check costs the same whatever is held, and a trim runs at most
  once per 3.2 MiB counted past the limit, never on each frame (linked IDs
  count a name many times: docs/DESIGN.md §9.10). It runs
  where `capUsers` runs today, after each frame or result that keeps users,
  so within one frame the total can pass the limit by what that frame
  brings, at most.

Accepted: your own name is cut as any other. A `/nick` with a name longer
than 4 092 bytes is then never found to be the name already held (N142), so
it is always sent (the user, 2026-12-26), and sent again after a lost reply,
which changes nothing on the server; back too late to send it again, the
`/nick` ends as failed, which may have been applied.

## Code

- `internal/client/users.go`: the constants, the running total, the cut in
  `setAs`, `capUsers`. `forget` and `drop` delete from the maps too.
- `docs/DESIGN.md` §4.6: the byte row of the kept users names its constant
  and `TestKeptUsersByteCap`; the row for one user becomes one for a kept
  name (4 096 bytes, its constant, `TestKeptNameCut`), since only the
  `user_id` and name are kept today: when more is kept (M4), the `ext` goes
  first, as the row says now. The text above the tables on how a kept user
  is counted (raw JSON times two) says what F1 counts. §9.10's row on the
  people index says that kept names have no byte cap: now they have. The
  two notes that the budget is planned (§12), and the V-S-6 row, which is
  then `fixed`.
- `docs/BACKLOG.md`: the entry goes.
- Tests: the reproducing tests, and those of the Checklist.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestKeptUsersByteCap`, `TestKeptNameCut` and `TestKeptUsersLinkBytes` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The running total equals a fresh count after any sequence of the operations of `keptUsers` (set, replace, merge, renamed, reused, exists, forget, drop, letting links go), over random sequences with few IDs, so that they meet | F1 | test |
| C3 | The cut name shares no memory with the long one; an invalid UTF-8 tail or a cut at any offset gives a valid prefix of at most 4 096 bytes | F2 | test |
| C4 | Users in a kept member list, or who wrote a kept message, go only after all others: with those alone past 32 MiB, the least recently changed of them go, and you stay | F3 | test |
| C5 | With links that wait for a name past the limit and kept users under it, no kept user goes | F4 | test |
| C6 | Past 50 000 users with short names, `TestKeptUsersCap` passes unchanged; past both limits at once, both are met after one trim | F5 | test |
| C7 | After a trim, 3 MiB of further names start no second one (count the passes, not the time) | F6 | test |
| C8 | N87, N94, N85, N136, N168: their tests in `internal/client/users_test.go` pass unchanged, and a cleared name and a name left out stay apart after the cut | F2 | test |
| C9 | A name over 4 096 bytes that comes again, unchanged, is no change: no room is sent again and no `YouUpdated` for your own | F2 | test |
| C10 | docs/DESIGN.md says what the Code section says; `TestDesignLimitsNameConstants` passes with no `(planned)` row left for the kept users | F1, F2, F3 | design |
| C11 | Two people of one name are still told apart, with today's screens | F2 | hc fix-outbox-twin-name-rows.hc |

## Out of scope

- The BACKLOG entry on a sender named only in their messages: a user this
  trim drops no longer counts by name where the room sends no member list,
  as with today's limit on the number of users.
- The names in the store's records and member lists: the 128 MiB budget of
  the records holds them.
- A limit on the length of a `user_id`: its bytes count, and the spec sets
  no length.

## Stop and ask

- Any text on screen would change for a name of up to 2 048 bytes.
- A test that is on main has to change.
- Bytes that `keptUsers` holds and F1 does not name.

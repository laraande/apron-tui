# fix-positions-trim-live-user: the positions trim drops the live user's rooms

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "The positions trim can drop
the live user's room and keep a dead user's" (severity low, found by
the spec review of fix/positions-file-over-limit, 2026-12-16; recorded
as a known limit in N139).

Past the 4 MiB limit, `Positions.Snapshot` (`trim`,
`internal/persist/positions.go`) leaves out room entries longest room id
first, ties by room id, then user id. It does not know which user is
live. A positions file (`state.json`, `tail-<name>.json`) can hold
entries of user ids no longer used: after a `user_id` change (N70) the
old id's entry stays. So:

- the live user's copy of a long-id room can be dropped while a dead
  user's copy of it stays (the tie by user id), and that room prints
  from now in `tail`, or comes up read in the UI, on the next run;
- a dead user with a multi-MiB id and a short room id costs every room
  with a longer id, the live user's included, before its own entry goes:
  its id's bytes count only once its last room goes.

Only the live user's positions are used in a run; a dead user's are
kept only in case that id comes back. So a dead user's entries go first.

Decided with the user (2026-12-20): the live user is the `user_id` of
the latest sign-in in this process (after a change mid-run the old id is
dead); tail's left-out warning counts only the live user's rooms.

## Reproducing test

These fail at the brief commit (they call `SetLive`, which the fix adds;
with a no-op `SetLive` they fail on the behavior, as shown):

- `TestSaveOverLimitKeepsLiveUserRooms`
  (`internal/persist/positions_test.go`): ada (live) and old (dead) each
  hold the same 30 rooms of 70 to 99 KiB ids, about 5 MiB in all, and ada
  a short room too. After `Save`, ada keeps every room, and `LeftOut` is
  0. With a no-op `SetLive`: `the live user lost 6 of 31 rooms; the dead
  user kept 25`.
- `TestSaveHugeDeadUserIDGoesBeforeLiveRooms` (same file): a dead user
  with a 3 MiB id holds one room `dm`; ada (live) holds 20 rooms of 70
  to 89 KiB ids. After `Save` only ada is left, with all 20 rooms. With
  a no-op `SetLive`: `users 2, ada kept 13 of 20 rooms`.

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** `Positions.SetLive(user)` names the live user; a later call
  replaces it. Past the limit, after the unknown keys and the user
  entries holding nothing (as today), `Snapshot` leaves out the entries
  of every user that is not the live one (rooms, then `active_room`
  values, in today's order), and each such user entry left holding
  nothing goes with its id's bytes counted; only then the live user's
  rooms, then its `active_room`, in today's order. With no live user
  set, or a live user with no entry, the order is today's.
- **F2** `LeftOut` counts only the live user's rooms left out; with no
  live user set, every room left out, as today. So tail's warning
  (`the positions of N rooms with long ids were not saved: the file
  would pass 4 MiB`, unchanged words) names only what this run loses,
  and a save that drops only dead users' entries prints nothing.
- **F3** `tail --resume` calls `SetLive` with the `user_id` of each
  sign-in (`client.SignedIn`), before the next save.
- **F4** The UI calls `SetLive` with the `user_id` of each sign-in on
  that server. A suggested hook: `uiState.Reads`, which the session
  calls with the signed-in `user_id` at each sign-in
  (`internal/client/saved.go`); a clearer one is the builder's choice,
  without changing what `client.Saved` means to other callers.
- **F5** The work stays bounded, as the marshal count checks
  today: the extra pass adds a fixed number of whole-file marshals.

## Code

- `internal/persist/positions.go`: `SetLive`, the live user in
  `Positions`, `trim` with the dead users' pass first, `LeftOut` (F1,
  F2, F5).
- `cmd/apron-tui/tail.go` or `resume.go`: `SetLive` at sign-in (F3).
- `cmd/apron-tui/state.go`: `SetLive` at sign-in (F4).
- `docs/DESIGN.md` §7.7, positions bullet: the order says dead users
  first.
- NOTES.md N139: the interim answer says the live user's entries go
  last, the known-limit paragraph goes, and the two tests are named in
  it and in its Tracker row (the `docs(notes)` commit).
- Tests: the reproducing tests; others as the checklist says.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestSaveOverLimitKeepsLiveUserRooms` and `TestSaveHugeDeadUserIDGoesBeforeLiveRooms` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | With no `SetLive` call the trim order is today's: `TestSaveOverLimitDropsLongestIDRooms`, `TestSaveHugeUserIDLosesItsEntry`, `TestSaveOverLimitDropsLongestActiveRoomsLast` and `TestSaveEmptiedUsersDoNotFillTheFile` pass unchanged | F1 | test |
| C3 | A live user too big to fit alone: the dead users' entries are all gone, then the live user's rooms go longest id first, and its `active_room` last; a second `SetLive` moves the live mark (the first user's entries then go first) | F1 | test |
| C4 | A live user with no entry in the file: today's order, and no error | F1 | test |
| C5 | `LeftOut` counts only the live user's rooms (a save that drops dead users' and two of the live user's rooms gives 2), and every room with no live user set | F2 | test |
| C6 | tail: a run whose save drops only a dead user's rooms prints no left-out warning, and keeps the live user's rooms in the file; after a `user_id` change mid-run (N70) the new id is the live one | F2, F3 | test |
| C7 | UI: after a sign-in, a `state.json` save past the limit keeps the signed-in user's rooms over a dead user's copy of them; after a `user_id` change (N70) the new id is the live one | F4 | test |
| C8 | Whole-file marshals in one `Snapshot` stay within a fixed count the test asserts, with a live user set and 5,000 long-id rooms over several users | F5 | test |
| C9 | DESIGN §7.7's positions bullet gives the new order | F1 | design |
| C10 | N139 updated and its Tracker row names the two reproducing tests | F1 | notes N139 |

## Out of scope

- Ageing out entries of users not seen in a while (a new key in the
  file): not chosen.
- N68's unsaved guest entries in tail: tail already saves nothing for a
  guest with no token; no change.
- A length bound on ids anywhere else.

## Stop and ask

- If the UI has no point where the signed-in `user_id` is known to the
  state writer without changing the `client.Saved` interface's meaning
  for its other users, do not change it: stop and say which hook you
  found.
- Any change to the warning's words, or a new message.

# fix-keep-unknown-file-keys: an older build's save keeps a newer build's keys

Agreed: 2026-12-15
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "An older build's save drops keys a newer
build added to its files". DESIGN §7.7 lets a later build add a key that
an older build can ignore without a version bump, as `passkey` was. But
an older build that saves `account.json` (`Held.Save`,
`internal/auth/store.go`) writes the fields it knows only, and an older
UI or `tail --resume` rewrites `state.json` or `tail-<name>.json` the
same way (`Positions.Save` and `Snapshot`, `internal/persist/positions.go`,
despite `Position`'s comment that a writer carries such keys through).
The newer key is lost on every save. Found by the M2 code review
(2026-12-15), by reading; no such key exists yet. Severity low today; it
bites at the first such key, so it is fixed before distribution.

Decided by the user, 2026-12-15: carry unknown members through a read
and a write of both files (json/v2's `,unknown` member), rather than
saying in DESIGN that such a key must be safe to lose.

`account.json` is saved from callers that build the `Account` afresh (a
new sign-in, `cmd/apron-tui/login.go`; `Grant.Commit`), not only from
one loaded from the file, so the unknown members are taken from the
file as it is under the token lock when `Held.Save` writes, not from the
`Account` value.

## Reproducing test

These fail at the brief commit:

- `TestSaveKeepsUnknownAccountKeys` (`internal/auth/store_test.go`):
  an `account.json` of version 1 with two unknown keys (`later`, an
  object; `note`, a string) is saved under the lock three ways. Loaded,
  token changed, saved: both keys stay, values unchanged. A new
  `Account` of the same `user_id`: both stay. Another `user_id`: both go.
  Fails now: the first two lose them.
- `TestSaveKeepsUnknownPositionKeys` (`internal/persist/positions_test.go`):
  a positions file with an unknown key at the top, in a user's entry
  and in a room's entry is loaded, one room's checkpoint changed, one
  room and one user's entry forgotten, saved. The three unknown keys of
  what is kept stay, the changed checkpoint is saved, the forgotten room
  and user are gone with their keys; a second load and save writes the
  same bytes. Fails now: the unknown keys are lost.

Two tests of cases the fix newly reaches, which pass now and must still
pass: TestSaveCarriesNothingFromAnotherFile (`internal/auth`: a stored
file of another address, an invalid one, one without a version carries
nothing; a first save writes the known keys only) and
TestDiscardedPositionsCarryNothing (`internal/persist`: a file that is
`Discarded` carries nothing). Each sets up a real file at the path, so
the save's new read reaches it.

## Intended behavior

- **F1** `Held.Save` writes, beside the account's known keys, the
  unknown members of the `account.json` stored at that moment, when that
  file is a valid account file of this version, for this address, and
  its `user_id` is the saved one's. Otherwise (no file, another address,
  invalid, another `user_id`, including a stored `""` and a saved user)
  it writes the known keys only, as today. A newer file is never written
  (unchanged: callers already refuse it).
- **F2** A positions file that loads (`Loaded`) keeps the unknown
  members of its top level, of each user's entry and of each room's
  entry through every later `Save` and `Snapshot`, with the rooms and
  users this build changes. A room or user entry this build forgets
  (today's rules: a room with no checkpoint and no read cursor, a user
  with no rooms and no active room) goes with its unknown members. A
  `Missing` or `Discarded` file carries nothing.
- **F3** `Account` and `Position` stay comparable with `==` (callers
  compare them: `Grant.Commit`'s `a == g.acct`, `Positions.set`, tests
  with `maps.Equal`): the unknown members live outside those types.
- **F4** The size limits (64 KiB for `account.json`, 4 MiB for a
  positions file) are unchanged; a file over its limit is refused at
  read, as today.
- **F5** DESIGN §7.7 says what the files do now: in the `account.json`
  bullet, "Unknown keys are ignored" becomes that they are ignored and
  written back unchanged while the account stays the same user's; the
  positions bullet says the same for its unknown keys, and that a room
  or user this build forgets takes them with it. `Position`'s comment
  in `positions.go` says how.

## Code

- `internal/auth/store.go`: `accountFile` gets an unknown-members
  field; `Held.Save` reads the stored file (under the lock it holds)
  for it (F1, F3).
- `internal/persist/positions.go`: `positionsFile`, `userPositions`
  and the stored form of a room's position keep their unknown members
  (F2, F3).
- `docs/DESIGN.md` §7.7 (F5).
- Tests: the reproducing tests; FuzzParsePositions and the account
  store's fuzz test gain a round trip (a file that loads, saved and
  loaded again, gives the same positions or account).
- No NOTES.md rule is reached (no protocol data; grep found none).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestSaveKeepsUnknownAccountKeys` and `TestSaveKeepsUnknownPositionKeys` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Same user, loaded or afresh: unknown keys kept; another user, a stored `""` user, another address, invalid, no version, no file: none carried, each case reached | F1 | test |
| C3 | Unknown keys kept at the three levels; a forgotten room or user takes its keys; `Missing` and `Discarded` carry nothing | F2 | test |
| C4 | `Snapshot` (the UI's later write) keeps them as `Save` does | F2 | test |
| C5 | `Account` and `Position` compare with `==`; no caller changed for it | F3 | test |
| C6 | Fuzz round trips for both files, seeds committed | F4 | test |
| C7 | DESIGN §7.7 and `Position`'s comment say F5's rules | F5 | design |
| C8 | By hand, with a local aprond: sign in with `apron-tui login`, add `"later": 1` to `~/.local/state/apron-tui/servers/<key>/account.json` and `"later": 2` at the top of `state.json`, run the UI, switch rooms, quit; both keys are still in the files (`grep later` in a shell pane) | F1, F2 | by-hand |

## Out of scope

- `servers.toml`: an unknown key there is an error by design (§7.7).
- `config.toml`: never rewritten.
- A positions file over 4 MiB (its own BACKLOG entry).

## Stop and ask

- A key whose value this build would misread (it shares a name with a
  known key, or changes a known key's type): that is a version bump,
  not this fix; ask if a test seems to need it.
- Any change to which files count as `Discarded` or invalid.

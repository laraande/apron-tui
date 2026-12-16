# fix-positions-file-over-limit: an oversized positions file stops tail

Agreed: 2026-12-16
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "A positions file over 4 MiB
stops every later `tail --resume`" (severity medium, found by the M2
code review, 2026-12-15, by reading the code).

`Positions.Snapshot` (`internal/persist/positions.go`), which `Save` and
the UI's state writer (`uiState.take`, `cmd/apron-tui/state.go`) use,
writes a positions file of any size: past `positionsLimit` (4 MiB) it
drops only the unknown keys, never a room. `LoadPositions` reads with
`ReadPrivate(path, positionsLimit)`, which refuses a larger file with an
error. Room ids and user ids have no length bound in the spec (§2.4), so
a server with a few dozen rooms of 100 KiB ids makes `tail --resume`
save a file it then cannot read. `openResume`
(`cmd/apron-tui/resume.go`) prints the size error and exits 1, on that
run and every later one, until the user finds and deletes the file. The
UI's `openState` turns saving off for that server ("the state of this
server cannot be read").

The files hold positions only: losing one costs a fetch, never a message
(docs/DESIGN.md §7.7). So the fix drops positions to stay under the
limit, and reads an oversized file as discarded, as an invalid one is
read today. A newer file is still never guessed at nor written over
(§7.7), whatever its size.

## Reproducing test

These fail at the brief commit:

- `TestSaveOverLimitDropsLongestIDRooms`
  (`internal/persist/positions_test.go`): three short-id rooms with a
  checkpoint (ada) and a read cursor (bob), and 60 rooms of 70 to
  129 KiB ids spread over both users, about 6 MiB. After `Save` the file
  is at most `positionsLimit` and loads as `Loaded`; the short rooms keep
  their positions; some long rooms are kept and some dropped, and every
  kept long id is shorter than every dropped one. Today:
  `file 6117074 bytes, <nil>: want at most 4194304`.
- `TestLoadOversizedPositionsIsDiscarded` (same file): a version-1 file
  for this address, just over the limit (one 4 MiB room id). It loads as
  `Discarded` with no users, and a save then replaces it with a file that
  loads. Today: `... is larger than 4194304 bytes: want Discarded, nil`.
- `TestLoadOversizedNewerPositionsIsNewer` (same file): a file over the
  limit with `"version":2`, the key first and last. It is
  `ErrNewerPositions`. Today: `... is larger than 4194304 bytes, want
  ErrNewerPositions`.
- `TestTailResumeOversizedFileReplaced`
  (`cmd/apron-tui/resume_test.go`): `tail --resume` with an oversized
  file says `<path> is larger than 4 MiB; it will be replaced` before it
  connects, runs, exits 0, and the file is replaced by a smaller one.
  Today tail prints `<path> is larger than 4194304 bytes` and exits 1,
  and the test fails at its first wait (10 s).

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** `Snapshot` keeps the file within `positionsLimit`. Past the
  limit it first drops the unknown keys (as today), then leaves out room
  entries, longest room id first, across all users (ties: by room id,
  then user id), until the file fits. If it still doesn't fit with no
  room entries left, it clears `active_room` values, longest first. A
  user entry these passes leave holding nothing (no room, no
  `active_room`) is removed, as `put` removes one on every other path,
  and its bytes count towards the fit: user ids alone never fill the
  file. If it still doesn't fit, it returns an error and nothing is
  written: `Save` keeps the old file. What it left out is dropped from
  memory too, as the unknown keys are, so a later `Rooms` and the next
  snapshot agree with the file.
- **F2** The work is bounded: the number of whole-file marshals in one
  `Snapshot` does not grow with the number of entries left out (sizes
  are worked out per entry, then one marshal checks the result).
- **F3** `LoadPositions` reads a file over the limit as `Discarded` (no
  error), unless its version is newer: then `ErrNewerPositions`, as
  today, found by streaming the file for the top-level `version` key
  without holding the file in memory, wherever the key sits. An unsafe
  file (a symlink, wrong mode or owner) is still `ErrUnsafe` at any
  size; a file that cannot be read is still an error.
- **F4** `tail --resume` says, for an oversized file (in place of the
  invalid-file line, which stays for invalid files):

  ```text
  tail: <path> is larger than 4 MiB; it will be replaced
  ```

  and, when another tail holds the lock:

  ```text
  tail: <path> is larger than 4 MiB; it is ignored
  ```
- **F5** When a save of `tail --resume` leaves rooms out (F1), tail
  warns once per run, with the count of rooms in that save:

  ```text
  tail: warning: the positions of <n> rooms with long ids were not saved: the file would pass 4 MiB
  ```

  The failed-save warning stays as it is for the F1 error case.
- **F6** The UI says nothing new: an oversized `state.json` is used as
  discarded (saving stays on, as for an invalid file), and a save that
  leaves rooms out is silent.

## Code

- `internal/persist/positions.go`: `Snapshot` trims (F1, F2) and tells
  its caller how many rooms it left out (the shape is the builder's:
  a method, a field or a return value); `LoadPositions` reads an
  oversized file as `Discarded` after a streamed version check (F3). The
  `Load` kinds may gain a reason, or a new kind, so tail can tell an
  oversized file from an invalid one; `OpenPositions` passes it on.
- `internal/persist/private.go`: only if `ReadPrivate` needs a sentinel
  error for "larger than the limit"; its other callers keep their
  behavior.
- `cmd/apron-tui/resume.go`: the lines of F4 and F5.
- `cmd/apron-tui/state.go`: no change expected beyond what F6 needs.
- `docs/DESIGN.md` §7.7, the `state.json` and `tail-<name>.json` bullet:
  an oversized file is discarded unless newer, and a save drops
  positions, longest room id first, to stay under the limit.
- Tests: the reproducing tests; `TestTailResumeFileVersions` and
  `TestSaveDropsUnknownKeysOverLimit` keep passing unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The four reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Past the limit, unknown keys go first: a file whose unknown keys alone take it over keeps every room (`TestSaveDropsUnknownKeysOverLimit` unchanged) | F1 | test |
| C3 | With no room entries left, `active_room` values go, longest first; a user entry left holding nothing is removed, so a file whose emptied user ids alone would pass the limit saves, and a user id over the limit loses its entry instead of failing every save; when nothing left can be removed and the file still doesn't fit, `Save` returns an error and the old file is unchanged on disk | F1 | test |
| C4 | Left-out rooms are gone from memory: `Rooms` after the save and a second `Snapshot` match the file | F1 | test |
| C5 | 5,000 rooms with long ids: whole-file marshals in one `Snapshot` stay under a fixed count the test asserts (a test hook counts them), not time | F2 | test |
| C6 | An oversized file whose top-level `version` is newer is `ErrNewerPositions`, key first and last, and is not written by a later `OpenPositions` caller; a `"version"` key nested in a room is not taken for it | F3 | test |
| C7 | An oversized symlink, and an oversized file of mode 0644, are still `ErrUnsafe` (the new path runs after the safety check) | F3 | test |
| C8 | tail prints the F4 lines, the busy one with another tail holding the lock, and exits 0; an invalid small file still gets today's line | F4 | test |
| C9 | A tail save that leaves rooms out prints the F5 warning once per run with the count, and none when nothing is left out | F5 | test |
| C10 | The UI with an oversized `state.json`: no note, saving on, and the next write replaces it with a file that loads | F6 | test |
| C11 | DESIGN §7.7's positions bullet says what F1 and F3 do | F1, F3 | design |

## Out of scope

- A length bound on room ids or user ids elsewhere (the store, the UI).
- "A busy tail --resume promises saved positions it then drops" (the
  busy line printed before the file reads): its own Bugs entry. Keep the
  busy line where it is.
- `account.json`, `servers.toml` and `ReadPrivate`'s other callers.

## Stop and ask

- If a newer file's version cannot be found by streaming without
  reading more than the file's size bound into memory at once, do not
  read it whole: stop and say what you found.
- If F1's order (rooms, then active rooms, then user entries left
  holding nothing, then an error) cannot keep a file within the limit
  for a case the tests show, do not drop a user that still holds a
  position, nor other keys: stop and say which case.
- Any wording other than F4's and F5's.

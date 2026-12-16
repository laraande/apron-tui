# fix-room-record-odd-string: a room record with an odd string is lost

Agreed: 2026-12-15
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A room record with an odd string
in it is dropped without a word".

`ApplyRoom` (`internal/store/room.go`) decodes a room record leniently
(`proto.Unmarshal`, N29), deletes the delivery members from the decoded
map, then writes the map out again with `json.Marshal(m,
json.Deterministic(true))`. That marshal checks each raw member value
strictly, so a record with a lone surrogate escape (`"title":"a\ud800b"`,
which a JavaScript server sends for a title cut through an emoji), a raw
invalid UTF-8 byte, or a repeated member name inside `ext` fails it, and
`ApplyRoom` returns with no change and no log line. A new room then has
no record and shows untitled; a rename of a stored room never lands; the
record's `log_id` advances neither `recLog` nor the head, so an older
record can still replace the stored one. N29 says one odd string must
not lose a record. The delivery fields of the frame still apply (they
are read before the marshal).

Found by the M2 code review (2026-12-15, `proto` and `store`), by
reading the code; the three marshal errors were reproduced in a scratch
program. Severity medium: a real server can send such a title, and the
room keeps a wrong or missing name until a later clean record.

The record's readers (`roomTitle` in `internal/client/listing.go`,
`isThread` in `track.go`, `bell.go`) decode it with `proto.Unmarshal`, so
a stored record that keeps the odd bytes reads with U+FFFD, as every
server value does (N29).

## Reproducing test

`TestN29_RoomRecordWithOddStringIsKept` (`internal/store/room_test.go`)
fails at the brief commit:

```
room_test.go:44: no record stored; log:
room_test.go:47: record log 100, head 200: want 200, 200
room_test.go:57: title = "old", want "a�b"
```

For each of the three odd strings (a `\ud800` escape in the title, a raw
`\xff` byte in the title, `"k"` twice in `ext`), it applies a record
with `log_id` 200 and a `latest_log_id` from a frame, to a new room and
as a rename of a stored room at `log_id` 100. It expects `ApplyRoom` to
report a change; the record stored with `log_id` 200 and the head at
200; the stored record to decode with `proto.Unmarshal`, its title
`a�b` (or `ok`), its `ext` present and no `latest_log_id` in it;
the same record again (from history) to be no change; and an older
record (150) to stay out. Each case reaches the marshal: the record is
an object with a valid `room_id` and `log_id`, newer than any stored.
The builder may tighten it, never weaken it.

## Intended behavior

- **F1** A room record that `proto.Unmarshal` accepts is stored whatever
  odd strings or repeated names its members hold below the top level:
  the delivery members (`latest_log_id`, `history_log_id`, `members`,
  `member_count`) are removed without a strict check of the rest (the
  same lenient options as the decode, or cut from the raw bytes; the
  builder's choice). A top-level member repeated in the record takes its
  last value, as the decode already gives.
- **F2** The stored record decodes with `proto.Unmarshal` to the values
  the original would: a lone surrogate or invalid byte reads as U+FFFD,
  a repeated name inside `ext` as its last value (N29).
- **F3** N2's rules hold for such a record: the same record again with
  the same `log_id` is no change, an older one stays out, one without
  `log_id` replaces. The equality behind "the same record" stays
  byte-for-byte on what is stored, and the same input always stores
  the same bytes.
- **F4** If removing the delivery members still fails, the record is
  dropped with the store's usual warning (`s.drop("room", <reason>)`),
  never silently.

## Code

- `internal/store/room.go`: `ApplyRoom`'s strip of the delivery members
  (F1, F3, F4).
- NOTES.md N29: `TestN29_RoomRecordWithOddStringIsKept` added to its
  Tests and its Tracker row, and one sentence in its interim answer
  that a stored record keeps the odd bytes (or U+FFFD) and is not
  dropped, in the PR's `docs(notes)` commit. docs/BACKLOG.md loses the
  entry.
- No hand-check scenario: aprond and the demo send valid JSON, and the
  scenario language cannot script a server frame; the UI's path for a
  title (sanitize, then the sidebar) is unchanged.
- Tests: the reproducing test; a test for F4 if the builder's code has
  a failure path left (else the brief's C5 says there is none).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN29_RoomRecordWithOddStringIsKept` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestN29_RoomRecordWithOddStringIsKept |
| C2 | A lone surrogate, an invalid byte and a repeated name in `ext` each store the record, new and as a rename, with its `log_id` and the head advanced | F1 | test TestN29_RoomRecordWithOddStringIsKept |
| C3 | The stored record decodes to U+FFFD for the odd part and to the last value for a repeated name; no delivery member left in it | F2 | test TestN29_RoomRecordWithOddStringIsKept |
| C4 | N2: the same odd record again is no change; an older one stays out; one without `log_id` replaces; `TestN2_RoomRecordWithoutLogIDReplaces` and `TestRoomDeliveryFields` pass unchanged | F3; N2 | test |
| C5 | A failure left in the strip is logged with `s.drop`, with a test; or the diff shows no failure path is left | F4 | test; by-hand read the diff |
| C6 | `roomTitle` returns the title with U+FFFD for a room whose record had a lone surrogate, through the client's listing path | F2; N29 | test |
| C7 | A title holding a lone surrogate, an ESC sequence, a C1 control and U+202E is stored and drawn in the sidebar with none of the controls (hostile data on the newly kept path) | F1; F2 | test |
| C8 | NOTES N29 states that a room record is kept, and its Tests and Tracker row name `TestN29_RoomRecordWithOddStringIsKept` | F1 | notes N29 |
| C9 | The BACKLOG Bugs entry removed | F1 | test |

## Out of scope

- Other records that are stored after a strict marshal, if the builder
  finds any (messages, memberships, reactions): name them in the PR as
  a new BACKLOG Bugs entry, do not fix them here.
- What a title with U+FFFD looks like in the sidebar: the sanitize and
  render rules for it are unchanged.
- The cost of large records (BACKLOG "A hostile server's records can be
  16 MiB each").

## Stop and ask

- If keeping the odd bytes would change what any existing test pins for
  a stored record's bytes beyond the cases above: leave that test and
  return the question.
- If the fix needs a change in `internal/proto` (a new exported option
  or helper) beyond reusing `proto.Unmarshal`'s options: keep it in
  `internal/store` if possible; otherwise return the question.

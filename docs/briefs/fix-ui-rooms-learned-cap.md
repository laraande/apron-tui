# fix-ui-rooms-learned-cap: rooms learned without a listing grow without bound

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "On a server without `rooms`, the
UI's room list grows without bound". Found by the M2 code review
(2026-12-15, seams pass), by reading the code. Severity: low, a hostile
or broken server only, but the stall lasts until the process is killed,
which loses unsent posts.

The entry predates the RoomList refactor (#380): the rooms are no longer
learned in `internal/ui/rooms.go` (`roomLearned` is gone) but in the
session, `sidebar.message` (`internal/client/roomlist.go`), called from
`loop.applied` (`internal/client/message.go`). On a server that learns
its rooms (no `rooms` capability, or live without a listing, N62), each
message from a room id not yet a row adds one, with no bound. Each new
row makes the next `sidebar.send` build, sort and compare every row, and
the UI's `roomsList` and `sideRooms` (`internal/ui/rooms.go`,
`internal/ui/events.go`) then rebuild and sort the whole sidebar. A
server sending cheap messages from 100,000 room ids costs on the order of
n² row visits on both sides, and the relay fills and blocks the session.

The store already bounds what it keeps: past `Limits.Rooms` (default
5,000, docs/DESIGN.md §4.6) it drops rooms that are not joined, not
tracked and not in view, which learned rooms are. The sidebar keeps them
all.

The same unbounded growth has a second way in: the N6 probe (a
`history` without `room_id` after sign-in, `identity.go`) adds every
room id of its page as a partial listing (`sidebar.listing(rooms,
true)`), once per connection, so a hostile server adds a page's worth of
ids at each reconnect.

## Reproducing test

`TestRoomListLearnedRoomsCapped` (`internal/client/roomlist_test.go`)
fails at the brief commit:

```
roomlist_test.go:579: last room list [a:r r0: r1: r2: r3: r4:], want the seeded room and two learned
roomlist_test.go:583: 0 limit lines, want 1; log:
```

A session with `Limits.Rooms` 3, seeded with one room (`a`), signs in
to a server without `rooms` and gets five messages from five new rooms.
The last RoomList must hold `a`, `r0` and `r1` (three rows: the seeded
room counts), and the log must hold the limit line exactly once, though
three messages came past the limit. The builder may tighten it, never
weaken it.

## Intended behavior

- **F1** A room learned without a full listing (a message, in
  `sidebar.message`, or the N6 probe's partial listing) is added only
  while the sidebar holds fewer rows than the store's room limit
  (`Limits.Rooms`, with its default when zero). Every row counts:
  seeded, from an earlier connection's listing (N62), or learned.
- **F2** A room past the limit gets no row. Its messages are applied to
  the store as today (which may drop the room, §4.6); the UI shows them
  as it shows a message of a room not in the sidebar today (N22, N89).
- **F3** The first time a room is refused, the session logs, at Info:

  ```text
  msg="rooms learned without a listing reached the limit; later rooms are not listed" limit=<Limits.Rooms>
  ```

  Once, until a sign-out empties the rows (state SignedOut); then once
  again the next time. Not once per message.
- **F4** The N6 probe's `RoomsListed{Partial: true}` names only the
  rooms the sidebar holds after it, so no UI step treats a refused room
  as listed.
- **F5** A full listing (`room_list`, `room_update` joined) is not
  capped here: joined rooms past the limit stay listed, as docs/DESIGN.md
  §4.6's row "Rooms of one server" says.
- **F6** docs/DESIGN.md §4.6, row "Rooms of one server", says that rooms
  learned without a listing stop at the limit, with the log line; the
  comment on `sidebar.message` says the same.

## Code

- `internal/client/roomlist.go`: the sidebar knows the room limit (set
  where the session makes its store, `loop.go`) and refuses a learned
  row past it (F1), with the log line and its once flag, reset on
  SignedOut (F3); `listing(…, true)` likewise.
- `internal/client/identity.go`: the probe's `RoomsListed` names the
  rooms kept (F4).
- `docs/DESIGN.md` §4.6 (F6).
- Tests: the reproducing test; a probe test past the limit; a sign-out
  test for the log line. `TestRoomListLearnsFromMessages`,
  `TestRoomListSeededLearnsBesideSeed` and
  `TestN62_UnsupportedListingUntracksRooms` stay as they are and pass.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRoomListLearnedRoomsCapped` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | The limit is the store's: a session with zero `Limits` caps at the default 5,000 (a unit test on the sidebar with the default, not 5,000 messages through the fake server) | F1 | test |
| C3 | N62: on a server with `rooms` that went live without a listing, the earlier connection's rows count toward the limit, and a message past it adds no row | F1 | test |
| C4 | N6: a probe page naming more rooms than the limit leaves adds rows only up to it; its `RoomsListed` names only those; the log line comes once | F1, F3, F4 | test |
| C5 | A message from a refused room is still applied: the store holds it (or dropped it under §4.6) and its `MessageApplied` is emitted | F2 | test |
| C6 | After a SignedOut and a new sign-in, the first refused room logs the line once again | F3 | test |
| C7 | A full listing larger than the limit lists every joined room (no cap) | F5 | test |
| C8 | Hostile data: 10,000 messages from distinct room ids with `Limits.Rooms` 100 send no RoomList with more than 100 rows, and the number of RoomLists sent is at most 100 plus the ones before them | F1 | test |
| C9 | docs/DESIGN.md §4.6 and the comment on `sidebar.message` state the cap | F6 | design |

No hand check: a local aprond lists its rooms (it has `rooms`), so it
cannot send messages from rooms the client learns, and what the UI draws
does not change below the limit.

## Out of scope

- The UI's own cost per RoomList (`roomsList`, `sideRooms`): bounded once
  the rows are; BACKLOG "A RoomList for each room that catches up" covers
  sending fewer lists.
- What the UI logs for each `~server` message of a room not in the
  sidebar (N22) or each notice without a room (N89): unchanged.
- Dropping sidebar rows when the store drops a room: rows stay until a
  sign-out, as today.

## Stop and ask

- If any existing test other than those named here has to change what
  it expects, stop: that is a decision for the user.
- If a path other than `sidebar.message` and the probe's partial listing
  adds sidebar rows without a full listing, stop and name it before
  capping it.

# fix-client-status-timers-growth: mutes and request timeouts grow without bound

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Status notifications and `rooms`
toggles grow client state without bound". Found by the M2 code review
(2026-12-15, `client`), by reading the code. Severity: low, a hostile
server only; memory and CPU grow for one sign-in and can end in running
out of memory.

Two per-connection structures in `internal/client` only grow:

- `loop.statusNotice` (`bell.go`) stores the room of every `status`
  notification with `mute` in `sessionState.mutes.rooms`, with no check
  that the id is a valid room id (`proto.ValidOpaqueID`, §2.4) and no
  cap. `ValidOpaqueID` has no length bound, so a count cap alone does
  not bound memory: each id may be up to a frame (16 MiB). Each mute
  also sets `mutesChanged`, so the next turn walks every store room.
- `loop.after` (`loop.go`) appends each request's timeout timer to
  `l.timers`, which only `stopTimers` empties, at the connection's end.
  A reply or a timeout leaves the timer in the slice. A server frame
  that toggles `rooms` sends `room_list` again each time (`listAgain`,
  `identity.go`, which forgets the earlier listing, N73), so a hostile
  server grows the slice by one a frame. `viewChanged` (`view.go`)
  already keeps its timer out of `l.timers` for the same reason.

The user decided (2026-12-19): muted rooms are bounded by the store's
room limit and by 1 MiB of room ids in total; invalid ids are ignored;
reaching the bound logs one line.

## Reproducing test

These fail at the brief commit (`internal/client/bounds_test.go`):

- `TestStatusMuteInvalidRoomIgnored`
- `TestStatusMutedRoomsCapped`
- `TestStatusMutedRoomIDBytesCapped`
- `TestRoomsToggleKeepsNoTimers`
- `TestTimedOutRequestKeepsNoTimer`

```
bounds_test.go:38: muted rooms ["x\a" "a" "a b"], want only a
bounds_test.go:58: muted rooms ["r2" "r3" "r4" "r5" "r1"], want r1 r2 r3
bounds_test.go:107: the second long room muted: over 1 MiB of room ids kept
bounds_test.go:146: 22 request timeouts kept with nothing in flight, want 0
bounds_test.go:164: 2 request timeouts kept after the probe's timed out, want 0
```

What they set up:

- The mute tests sign in live (`liveAt100`) and send `status`
  notifications, then read `st.mutes.rooms` on the loop. The cap test
  sets `Limits.Rooms` 3 and mutes five rooms: `r1`–`r3` stay; the limit
  line is logged once, also after a second refusal; a timed mute of
  `r1` and an unmute of `r2` apply at the limit, and the unmute makes
  room for `r4`. The bytes test mutes two 600 KiB ids and a short one:
  the second long one does not fit in 1 MiB, the short one does.
- `TestRoomsToggleKeepsNoTimers` toggles `rooms` off and on 20 times
  without answering the listings (each forgotten by the next, N73),
  answers the last, and wants no timer kept. This reaches both the
  forgotten and the answered case.
- `TestTimedOutRequestKeepsNoTimer` lets the N6 probe time out (its late
  reply still awaited, N13); the answered `auth` request's timer and the
  timed-out probe's must both be gone.

The timer tests count `len(l.timers)`. If the builder keeps the timers
in another shape (with each request, say), it changes only that count
to its structure, so that it still counts every live request timeout.
The builder may tighten the tests, never weaken them.

## Intended behavior

- **F1** A `status` notification whose `room_id` is present but not a
  valid room id (`proto.ValidOpaqueID`) changes no mute. It is ignored
  as a notification with no `mute` is today (`muteEchoed` and
  `mutesChanged` too).
- **F2** A mute (`true` or seconds) of a room not yet muted is kept only
  while fewer rooms are muted than the store's room limit
  (`Limits.Rooms`, its default 5,000 when zero).
- **F3** It is also kept only while the muted rooms' ids, the new one
  included, add up to at most 1 MiB (1,048,576 bytes).
- **F4** A change to a room already muted (`true`, seconds) and every
  unmute (`false`) apply at any bound. An unmute frees its room's place
  and bytes.
- **F5** The first mute refused under F2 or F3 logs, at Info, in the
  server's log:

  ```text
  msg="muted rooms reached the limit; later rooms' mutes are not kept" limit=<Limits.Rooms>
  ```

  It has no room id. It is logged once, until the mutes are dropped
  (`dropMutes`: a sign-in, another account, a frame without `status`,
  N159), then once again the next time.
- **F6** Each request's timeout timer is kept only while its request
  waits: it is stopped and forgotten at the reply, at the timeout, and
  when the request is forgotten (`conn.Forget`, as `listAgain` and an
  identity change do). Timeouts still fire and act as today.
- **F7** docs/DESIGN.md §4.6 says how far mutes are kept (F2, F3, F5),
  next to its row "Kept user objects, mutes, own status".

## Code

- `internal/client/bell.go`: `statusNotice` checks the id (F1) and the
  bounds (F2–F4); the log line and its once flag, cleared in
  `dropMutes` (F5). The running byte total stays in step with the map.
- `internal/client/loop.go`: `after` and its timers (F6); `reply` and
  `timeout` drop the timer of their id; `stopTimers` still stops all.
- `internal/client/identity.go`: where a request is forgotten, its
  timer goes too (F6).
- `docs/DESIGN.md` §4.6 (F7).
- Tests: the reproducing tests and the ones below. `TestNotifyMutes`,
  `TestN102_MutesKeptOverSignIn`, `TestN103_TimedMuteEndsLocally`, the
  N159 tests and the N73 tests stay as they are and pass.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The five reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | With zero `Limits`, the cap is the default 5,000: a unit test on the mutes or `statusNotice`, not 5,000 frames through the fake server | F2 | test |
| C3 | An invalid room id in an unmute (`false`) or a timed mute is ignored too, and does not set `mutesChanged` (no RoomScope or Quiet sent for it) | F1 | test |
| C4 | The byte total follows unmutes: after the first long room is unmuted, the second long one fits | F3, F4 | test |
| C5 | N159: after the mutes are dropped (a frame without `status`), the next refused mute logs the line once again | F5 | test |
| C6 | N102: mutes sent at sign-in, before Live, are bounded by the same rule and still kept up to it over the sign-in | F2, N102 | test |
| C7 | N103: a timed mute that ended by the client's clock still counts until it is unmuted or dropped, or the builder prunes ended ones first; the test pins which | F2, N103 | test |
| C8 | A reply after its timeout (the late N13 probe) and a timeout after a forgotten request do not panic or act twice | F6 | test |
| C9 | A request in flight keeps its timer: a listing not yet answered still times out as today ("no room list from the server") | F6 | test |
| C10 | Hostile data: 10,000 `status` mutes of distinct ids with `Limits.Rooms` 100 keep at most 100 rooms, and 1,000 `rooms` toggles keep at most one timer | F2, F6 | test |
| C11 | docs/DESIGN.md §4.6 states the mute bounds and the log line | F7 | design |

No hand check: a local aprond sends one mute per room you mute, and the
UI shows nothing new below the bound.

## Out of scope

- The other timers (`viewDue`, `obDue`, `dead`, ping, the history and
  page timeouts kept in `byReq` and `pageReq`): already one each or kept
  with their request.
- The cost of `mutesChanged`'s walk over the store rooms: bounded by the
  store's room limit; not changed here.
- BACKLOG "On a server without `rooms`, the UI's room list grows without
  bound" (`room_update`): its own entry.

## Stop and ask

- A mute bound other than the room limit and 1 MiB, or a mute kept past
  them (by evicting another room's mute): the user decided; leave it
  and ask.
- Any change to what a `status` notification with a valid id does below
  the bound.

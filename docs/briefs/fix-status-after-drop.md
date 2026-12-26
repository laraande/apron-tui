# fix-status-after-drop: a late `status` mutes again after the drop

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A `status` notification after a
frame without `status` mutes again".

A server frame that drops the `status` capability clears your mutes and
your chosen status (N159, `applyServer`, `internal/client/loop.go`). But
four paths go on applying them whatever the current frame lists:

- `statusNotice` (`internal/client/bell.go`): a mute in a `status`
  notification;
- `userNotice` (`internal/client/identity.go`): `you.status` in a `user`
  notification;
- `nameResult` (`internal/client/name.go`): `you.status` in the reply to
  a rename that waited over the drop;
- `authResult` (`internal/client/signin.go`): `you.status` at the
  sign-in, on a server that never listed `status`.

So a pause or `dnd` comes back, the bell stays silent, and you cannot
undo it: `SetMute` and `SetStatus` answer `NoMutes`. After a drop it
lasts until the next sign-in; from the sign-in's `you` it comes back at
each one.

Found by the reviews of fix/status-drop-keeps-mutes (2026-12-19), by
reading the code; the fourth path while writing this brief. Severity
low: it needs a server that drops `status` mid-connection with a request
in flight, or a broken one. Not seen in use.

## Reproducing test

All in `internal/client/statusunlisted_test.go`. Each fails at the brief
commit.

`TestN159_StatusIgnoredWhenNotListed`: signed in with `status` listed, a
frame drops it, then one of a pause, a timed pause, a room mute and
`you.status` `dnd` comes. It expects no `YourStatus` and no `Quiet`, and
a mention that rings unmuted:

```
after the drop: your status [], quiet [{On:true ... Paused:true}], want nothing sent
a mention rings [], want [{RoomID:a Why:9 ...}]
```

`TestN159_RenameReplySetsNoStatus`: a rename is sent, the frame drops
`status`, then the reply comes with a name and `dnd`. The name is kept,
the status is not. The request must be in flight at the drop: the test
takes it from the server's side first.

`TestN159_SignInSetsNoStatus`: a sign-in with `you.status` `dnd` on a
server whose first frame lists no `status` leaves the status not known,
and a mention rings.

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** While the current server frame lists no `status`, a `status`
  notification changes nothing in force: no mute is kept, none is ended,
  no request is marked as echoed. After a drop no limit line is logged
  either.
- **F2** While it lists none, `you.status` in a `user` notification and
  in a rename's reply is not applied. The rest of that `you` (the name,
  a new `user_id`) applies as today.
- **F3** The sign-in follows the same rule: `you.status` in the `auth`
  result of a server that lists no `status` leaves the status not known.
  On a connection where no frame has listed `status` yet, it is **held**
  (F7).
- **F4** The rule reads the frame in force when the notification or
  reply is handled, not when a request was sent. Once a frame of the
  connection has listed `status`, what a later frame without it makes
  ignored is not kept: when a frame lists `status` again, nothing is
  known until the server sends it. Only what F7 holds comes later.
- **F5** While the frame lists `status`, nothing changes.
- **F6** No new words on screen. The first one ignored or held on a
  connection is one debug log line, without its values; later ones are
  silent, as for an ignored `room_update` (N161). After a drop the check
  comes before the params are read, so what they hold does not matter.
- **F7** A server may list `status` only in a frame after the sign-in
  (§3.1). So on a connection that is signed in and where no frame has
  listed `status` yet, your status and mutes are held, not in force, and
  the first frame that lists `status` puts them in force, in the same
  step, before anything after it is handled. Without such a frame they
  never take effect, and they end with the connection. (The user,
  2026-12-26, after the second code review.)
  - The status held is the latest one your `you` carried: the `auth`
    result's, then a `user` notification's or a rename reply's. A `you`
    without `status` leaves it; `null` is None (N112).
  - The mutes held are those sent since the `auth` result, with every
    rule of a mute in force: an unmute ends one, an invalid `room_id`
    changes nothing, a timed one counts from when it came, and the room
    and id-byte limits hold, with their one log line.
  - Another account (§3.3.3) drops what is held of the previous one; a
    status its own `you` carries is held.
  - A frame that still lists no `status` leaves what is held.

A server that takes commands but lists no `status` gets `/mute`,
`/unmute` and `/status` as commands. A mute or a status it sends in
answer is ignored or held like any other: it does not show, and changes
nothing here. (The user, 2026-12-26.)

A status of `invisible` that is ignored or held holds no read cursor back, as
after the frame that drops `status` today (`invisible`,
`internal/client/cursorsend.go`).

What each input does, by the frame in force when it is handled:

| State | `status` with mute | `user` with `you.status` | Rename reply with `you.status` | `auth` result |
|---|---|---|---|---|
| Not signed in, frame lists `status` | applied to the kept mutes, which the sign-in drops, as today | the whole notification is ignored, as today | none in flight | status set, mutes dropped, as today |
| Not signed in, frame lists none, no earlier one did | ignored (F1), not held | the whole notification is ignored, as today | none in flight | status not known, held (F3, F7); mutes dropped |
| Not signed in, frame lists none, an earlier one did | ignored (F1) | the whole notification is ignored, as today | none in flight | status not known (F3), not held (F4); mutes dropped |
| Signed in, frame lists `status` | applied | applied | applied | can't come |
| Signed in, no frame has listed `status` | held (F7) | held, the rest applies (F2, F7) | held, the rest applies (F2, F7) | can't come |
| Signed in, frame lists none, an earlier one did | ignored (F1) | ignored, the rest applies (F2) | ignored, the rest applies (F2) | can't come |

"The frame" is the latest one, first or later: a frame that comes while
the `auth` reply is awaited decides what that reply does. What a frame
itself clears stays as today: the kept status at any frame without
`status`; the kept mutes at a later one, and at the sign-in after a
first one (N159).

The orders that matter:

| Order | Result |
|---|---|
| Mute or status applied, then the drop | cleared at the drop, as today |
| `auth` sent, `status` listed, `auth` reply | status set (F4) |
| `auth` sent, `status` dropped, `auth` reply | status not known (F3, F4) |
| The same, then listed again | still not known: an earlier frame listed it (F4) |
| No `status` listed, `auth` reply, mutes, then a frame lists it | the status and the mutes held take effect at that frame (F7) |
| The same, with another frame without `status` in between | the same: what is held stays (F7) |
| The same, listed before Live | in force at once, sent at Live, as the sign-in's mutes today (N102) |
| Held, listed (in force), dropped, listed again | cleared at the drop, then nothing (F4) |
| Held, then the connection ends | gone; the next sign-in sends its own |
| `SetMute` or `SetStatus` waits, drop, its echo, its reply | ends as `NoMutes` at the drop, as today; the echo is ignored (F1, F2) |
| The same, but listed again before the echo | ended as `NoMutes`; its reply is dropped, as today; the echo is the server's word and applies (F4), and also counts as the echo of a newer request for the same room, as today |
| Rename waits, drop, reply | name kept, status ignored (F2) |
| Rename waits, drop, listed again, reply | name and status applied (F4) |
| Drop, mute ignored, listed again | not muted until the server sends it (F4) |
| Drop, `you` names another account with a status | the account changes; its status is not known (F2) |
| Held, `you` names another account, then listed | only the new account's: its status if its `you` carried one, and the mutes sent since (F7) |

## Code

- `internal/client`: the four paths above ask one question in one place
  (a small helper on `loop`), rather than four copies of the check. It
  cites N159, §3.1 and §4.
- NOTES.md: N159's interim (c), its Code and Tests lists and its Tracker
  row. (c) names the hold (F7) and the server that takes `/mute` as a
  command. The question stays open for upstream. N102's text where it
  says which mutes a test sends, if it changes.
- docs/GUIDE.md, "Notifications and status", where a server without
  `status` gets them as commands: apron-tui does not show or apply the
  mute or status such a server sends back.
- docs/DESIGN.md §8.14, at "a server frame without `status`, drops it":
  add that until a frame lists `status` again, a mute or a status that
  comes is ignored; and the hold of F7. The same in 5.2 and 5.6.
- docs/BACKLOG.md: remove the entry.
- Existing tests that send a mute or a status on a server that lists no
  `status` (18, 17 of them found by trying the fix). Each keeps what it
  checks; its server lists `status`, through one shared helper or
  constant:
  - `bell_test.go`: TestNotifyMutes, TestNotifyDND,
    TestNotifyDNDChanges, TestRoomScope, TestQuiet,
    TestN102_MutesKeptOverSignIn, TestN103_TimedMuteEndsLocally;
  - `bounds_test.go`: TestStatusMuteInvalidRoomIgnored,
    TestStatusMutedRoomsCapped, TestStatusMutedRoomIDBytesCapped,
    TestStatusMutedRoomsCapDefault, TestStatusMuteBytesFollowUnmute,
    TestStatusMuteLimitAtSignIn, TestStatusAndRoomsToggleVolume,
    TestStatusInvalidRoomIgnoredEverywhere (it did not fail, but no
    longer reached what it checks);
  - `cursorsend_test.go`: TestCursorSendEvicted;
  - `bounds_test.go`, TestStatusMuteLimitLineAfterDrop: after the drop,
    a frame lists `status` again before the new mutes come;
  - `status_test.go`, TestN102_StatusFrameAgainBeforeLive: its mutes
    came from a server that never listed `status`, which are now
    ignored. The last connection lists it and is muted; the new one
    lists none, sends mutes and a second frame during the hold. Nothing
    goes out before Live, then one `Quiet` with nothing on and room `a`
    not muted.
- No hand-check scenario: no server we run drops `status`, and the UI is
  not changed.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The three reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestN159_StatusIgnoredWhenNotListed, TestN159_RenameReplySetsNoStatus, TestN159_SignInSetsNoStatus |
| C2 | After the drop, a pause, a timed pause and a room mute change nothing; past the room limit no limit line is logged | F1 | test |
| C3 | `you.status` in a `user` notification is ignored after the drop, while a new name in the same `you` applies; one that names another account changes the account and leaves the status not known | F2 | test |
| C4 | A rename that waits over the drop keeps the reply's name and not its status | F2 | test TestN159_RenameReplySetsNoStatus |
| C5 | At a sign-in on a server that lists no `status`, `you.status` leaves the status not known | F3 | test TestN159_SignInSetsNoStatus |
| C6 | After drop and listed again: a mute ignored in between is not in force, a new one applies, and a rename's reply that waited over both sets the status | F4 | test |
| C7 | The 18 tests of the Code section still check what they did, on a server that lists `status` | F5 | test |
| C8 | Many ignored on one connection log one debug line, with no room ID and no status value | F6 | test |
| C9 | N159 (c), its Tests list and its Tracker row name the new tests | Reproducing test | notes N159 |
| C10 | A frame that lists or drops `status` while the `auth` reply is awaited decides whether its `you.status` is set: both orders | F4 | test |
| C11 | A `SetMute` ended at the drop, then `status` listed again and its echo: the mute applies, and can be undone | F4 | test |
| C12 | DESIGN §8.14 says a mute or a status is ignored until a frame lists `status`, and what is held | F1, F7 | design |
| C13 | First frame without `status`, `auth` result with `dnd`, mutes of a room and of everything, then a frame that lists `status`: nothing in force before it, all of it after; `invisible` the same, for the read cursors | F3, F7 | test |
| C14 | The hold outlives another frame without `status`, and a frame that lists it before Live sends nothing early | F7 | test |
| C15 | Held, the latest wins: a later `you.status` (a `user` notification, a rename's reply, `null`) replaces the sign-in's, a `you` without one leaves it, an unmute ends a held mute, a timed one that ended is not in force | F7 | test |
| C16 | Not held: a mute before the `auth` result, anything after a drop (a drop before the `auth` result too), what the previous account or connection had | F4, F7 | test |
| C17 | Held mutes stay within the room and id-byte limits, with one limit line | F7 | test |
| C18 | N159 (c) and docs/GUIDE.md say that a mute or a status sent back by a server that takes the commands but lists no `status` is not shown or applied | F1, F2 | notes N159 |

## Out of scope

- Other users' `status` (`new`, `users`): kept as today; nothing on
  screen reads it.
- The first frame's exception for the mutes kept from the last
  connection (N159, the user's decision, 2026-12-19): unchanged.
- A second frame without `status` before the sign-in's result sends the
  unmuted state at once, not at Live (N102's hold is not set yet). It is
  so today, found while writing this brief; it needs two frames in that
  moment, so it is not filed.
- Asking upstream (N159 stays `upstream`).

## Stop and ask

- If one of the 18 tests can't keep what it checks once its server lists
  `status`, or a 19th fails, leave it and return the question.
- If the rule needs a change outside `internal/client` (docs aside).

# fix-join-before-live-listing: `/join` before Live waits for the room list

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`/join` before Live finds a room in
the last connection's listing".

While the connection is up but not live (AwaitServer, SigningIn,
Listing), `joinLine` (`internal/ui/join.go`) looks the name up at once in
three places: the joined rooms, the known rooms not joined (by ID,
M3.10d), and the last listing of rooms not joined (`s.nj`). The joined
rooms are not complete yet, and the other two may be the previous
connection's. A hit in either is queued at once, so N44's order (a joined
room's name before the ID or title of a room not joined) is lost.

Say the old listing has a room with ID `zed`, and while offline you
joined a room titled `zed` from another device. After the reconnect, while
the bar says `syncing`, `/join zed` joins the room with ID `zed`. At Live it
would have said `already in #zed`.

The entry names only the listing; the known rooms do the same (found while
writing this brief). docs/GUIDE.md already says that such a line waits and
looks once the connection is live, so the code is what is wrong.

Found by the second code review of fix/join-leave-signed-out, 2026-12-20
(finding 2). Severity low; not seen in use. The user lifted the hold on low
entries for it (2026-12-26).

## Reproducing test

Each fails at the brief commit.

`TestN44_JoinBeforeLiveWaitsForTheRoomList` (`internal/ui/join_test.go`):

```
join_test.go:1291: joins [{0 zed}], draft "", history ["/join zed"]
join_test.go:1291: asks [], waits []
```

For each of AwaitServer, SigningIn and Listing, with a room `zed` in the last
listing, or known only from an earlier one: `/join zed` joins and asks
nothing and waits with `looking for #zed…`. At Live, with a joined room
titled `zed` come meanwhile, it says `already in #zed`; with none, it joins
`zed` with no ask.

`TestJoinBeforeLiveDropUsesTheListing` (`internal/ui/join_test.go`):

```
join_test.go:1314: joins [{0 zed-id}], draft "", history ["/join Zed"]
```

`/join Zed` typed in Listing waits, though the listing has a room titled Zed
(ID `zed-id`). Then the connection ends (Backoff, Idle, Connecting): it joins
`zed-id`, not the name as typed.

`TestKnownRoomJoinAgainWhileItWaits` (`internal/ui/knownrooms_test.go`), an
existing test whose "before Live" cases this brief changes:

```
knownrooms_test.go:826: before Live: waits 0, joins [{0 t9}], bar "joining #ops › Plans…"
```

It said that Enter again on a line that waits for Live acts at once on a room
a list has brought since. Now that line goes on waiting, and settles at Live.
A room joined since still settles it at once.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** While server i is AwaitServer, SigningIn or Listing, `/join <name>`
  acts at once only on a match among the joined rooms (`already in #zed`, or
  `#zed matches 2 rooms: use the room_id`), as today. With none, it queues and
  asks nothing, whatever the known rooms or the last listing have, and waits
  for Live as a line with no match does today: `looking for #zed…` in the
  bar, the line kept in the input. Enter again on it is the same.
- **F2** At Live the line is looked up in N44's full order, as today
  (`joinsState`): joined rooms, known rooms by ID, the last listing, then one
  ask.
- **F3** When the connection ends while the line waits (Backoff, Idle,
  Connecting), the gates are checked, then the name is looked up in the same
  order in what is kept. A match ends the line as one at Live does (F2): a
  joined room moves the view only while the line's follow lasts. Only with no
  match does it end as today: a valid room
  ID is queued as typed, any other name says

  ```text
  could not look up #my room on <server>: the connection ended before it answered
  ```

  Without this, F1 would make `/join Zed` queue the ID `Zed` after a drop, where
  today it joins the listed room.
- **F4** Quitting while a line waits asks nothing and drops it, as today for a
  waiting line with no match. (Today a listed room's join is in the outbox at
  once, so quitting asks `quit and drop 1 unsent?`.)
- **F5** A line that waited, for Live or for an ask, and ends in `already in
  #zed` settles at once. Its move to that room, while the line's follow lasts,
  waits while an overlay, a menu or a question is open, as the open of a room
  `/join` joined does (M3.1d4, B5). A paste question keeps its paste, and the
  room is not read before the view is there. What ends that follow ends the
  move: every answer to a paste question puts the paste in the draft, as a code
  block or as it is, which is an edit, so the view stays.
  (Decided 2026-12-26, after the reviews: the move at once dropped the paste
  with `paste dropped: its room is gone`.)
- No text is new or changed.

What `/join <name>` does at Enter, by state and by the first match in N44's
order:

| State | joined | known or listed | none |
|---|---|---|---|
| AwaitServer, SigningIn, Listing | at once, as today | waits (F1) | waits, as today |
| Live | as today | as today | asks, as today |
| Idle, Connecting, Backoff | as today | as today | asks, `not connected`, as today |
| SignedOut, Closed, or no session | refused, as today | refused, as today | refused, as today |

What ends or keeps a line that waits for Live:

| Event | What happens |
|---|---|
| another of the three states | it goes on waiting, as today |
| a `NotJoined` or `RoomThreads` event, with or without the name | it goes on waiting, as today |
| the room list, or a `room_update joined`, with the name | it goes on waiting until Live, or until Enter again (F1) |
| Enter again, the name now a joined room's | it ends at once, as today |
| Enter again, the name only known or listed | it goes on waiting, once; the new Enter's follow counts (F1) |
| Live | F2; several lines in the order typed, one ask, as today |
| Backoff, Idle, Connecting | F3; several lines in the order typed |
| a frame without `rooms`, then Live or a drop | `<server> has no rooms`, nothing queued, as today |
| SignedOut, Closed, another account, a new session | as today: nothing is queued |
| a frame without `rooms`, then Enter again before Live | as today: sent as a command, or `<server> has no rooms`; the old wait stays and ends as in the row above |
| an edit of the draft, a move of the view | the follow ends, the line waits on, as today |
| a newer `/join`, `/create` or `/thread` | it takes the follow, as today: the older line still joins, and its room does not open |
| the same account under another `user_id` (N70) | the follow ends, the line waits on, as today |
| an overlay, menu or question open at Live or a drop | the line settles under it, as today at Live; a move of the view waits until it closes (F5) |
| a second line that names the same room another way | both wait and each queues its join, as today |
| Ctrl+C | F4 |

A line that waits for an ask instead (typed in Connecting with no match, or
at Live before a relist) keeps that wait in the three states, and Enter again
on it waits with it; its ask's end settles it, as today.

## Code

- `internal/ui/join.go`: `joinLine` tries only the joined rooms when
  `upNotLive(s.state)`, else goes to `joinAsk` (F1); `loseForLive` checks the
  gates and looks the name up before `joinEnded` (F3), sharing with
  `joinsState` what is the same. Cite N44 where the line waits. Update the
  comments that say what a waiting line does (the file's head, `forLive`).
- `internal/ui/sessionwaits.go`: its header says when a waiting line may move
  the view; the drop is one more such time (F3).
- `docs/DESIGN.md` §8.7, the `/join` row: before Live only a joined room's
  match counts, and Enter again follows that; a connection that ends looks
  the name up first.
- `docs/GUIDE.md`, "Joining a room": the paragraph on the line that waits gets
  the same two points, in its own words.
- `NOTES.md` N44: its `/join` bullet says that before Live the known rooms and
  the listing wait for the room list; its Tests list and Tracker row name
  the new test.
- `docs/BACKLOG.md`: the entry removed.
- Tests: the three above, and those the Checklist asks for.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN44_JoinBeforeLiveWaitsForTheRoomList`, `TestJoinBeforeLiveDropUsesTheListing` and `TestKnownRoomJoinAgainWhileItWaits` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Before Live, a joined room's name still acts at once (`already in`, the view moved), also when a known or listed room has that ID; two joined matches warn | F1 | test |
| C3 | In Backoff, Idle and Connecting, a name in the last listing is still queued at once | F1 | test |
| C4 | At Live, two listed matches of a line that waited warn and join nothing; two lines settle in the order typed | F2 | test |
| C5 | At a drop: a known room's ID is joined under its name; two listed matches warn; a room joined during the wait says `already in`, and the view moves only while the line's follow lasts | F3 | test |
| C6 | A frame without `rooms`, then a drop: nothing is queued though the listing has the name, and the bar says `<server> has no rooms` | F3 | test |
| C7 | A sign-out, a `Closed` session, another account and a new session end a line whose name the listing has, and queue nothing | F1 | test |
| C8 | The follow of a line that waited opens the room it joined at Live; an edit during the wait ends the follow | F2 | test |
| C9 | Quitting while a line whose name the listing has waits for Live asks nothing | F4 | test |
| C10 | N44's `/join` bullet, Tests list and Tracker row name `TestN44_JoinBeforeLiveWaitsForTheRoomList` | F1 | notes N44 |
| C11 | A listed room with a hostile title, settled at Live and at a drop, reaches the bar sanitized | F3 | test |
| C12 | `handcheck/m3.1d3.hc` passes: `/join` once live does what it did | F2 | hc handcheck/m3.1d3.hc |
| C13 | DESIGN §8.7 and the guide say F1, F3 and F5; the BACKLOG entry is gone | F1 | by-hand read the diff |
| C14 | With a paste question, a menu or an overlay open, a waiting line settled at Live, at a drop and by its ask's answer says `already in`, keeps the paste and does not move the view or read the room; it moves once that closes, but not after an edit, which any answer to the paste question is | F5 | test |

The states before Live last too short against a local aprond for the runner to
type in them, so the UI tests cover the waits and C12 only the live path.

## Out of scope

- `/join` typed while offline (Idle, Connecting, Backoff) still acts on the
  rooms last known, joined and not.
- `/join`, bare or with the name or ID, of a room open to read joins the room
  in view at once in every state (M3.10i, B18).
- A line that waits for an ask (above), whose end in Connecting may queue a
  valid room ID as typed.
- At Live, the last listing may still be the previous connection's; it is not
  asked for again.

## Stop and ask

- A change to an existing test other than `TestKnownRoomJoinAgainWhileItWaits`.
- A new or changed text in the status bar.
- A change to `internal/client`.

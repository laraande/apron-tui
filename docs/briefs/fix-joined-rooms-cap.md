# fix-joined-rooms-cap: joined rooms grow the client without bound

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "On a server without `rooms`, the
UI's room list grows without bound", as narrowed by PR #444 (which
capped the rooms learned without a listing, brief
`fix-ui-rooms-learned-cap`). Severity: low, a hostile or broken server
only, but the stall or the memory growth lasts until the process is
killed, which loses unsent posts.

What is left after #444: a `room_update` adds a sidebar row for every
room in its `joined`, with no bound (`sidebar.update`,
`internal/client/roomlist.go`, from `liveRoomUpdate`,
`internal/client/live.go`), and the loop applies `room_update` whenever
it has a store (`internal/client/loop.go`), on a server without `rooms`
too. Each such room is tracked, so it starts a history recovery, and
the store never drops a joined room (`evictRooms`,
`internal/store/limits.go`), so the store, the session's per-room maps
and the saved positions grow with it. A hostile server sending one
`room_update` per new room id causes an n² stall on both sides and,
over time, runs the Pi out of memory. docs/DESIGN.md §4.6 says joined
rooms past the limit are listed but not tracked, with a notice; the
code does neither.

This work was first built on the #444 branch after that PR had merged
(four rounds of builds and reviews, 2026-12-19, with the user's choices
at each); it moves here as its own PR. The behavior below is what those
rounds settled, then a fifth round for the last reviews' findings.

## Reproducing test

`TestN161_RoomUpdateWithoutRoomsIgnored` (`internal/client/joinedcap_test.go`)
fails at the brief commit:

```
joinedcap_test.go:60: room lists [{Rooms:[{Room:{ID:x Title:X ...}}] Listed:false}]
joinedcap_test.go:66: room x in the store
joinedcap_test.go:66: room y in the store
joinedcap_test.go:70: tracks map[], rows map[x:0x...]
joinedcap_test.go:74: 0 ignore lines, want 1 per connection; log:
```

A server without `rooms` sends `room_update` twice, with joined,
updated, left and memberships. Today it adds a row and store rooms;
the test wants nothing of it applied and one Debug line per
connection. The builder may tighten it, never weaken it.

## Intended behavior

The cap and the room update rule:

- **F1** A `room_update` that comes while the latest `server` frame
  lacks `rooms`, or before any, is ignored whole, with one Debug line
  per connection (N161: spec 1 "Unknown names", 4, 4.2.3; 3.1 only
  for "the latest frame replaces the last"; a later frame that drops
  `rooms` makes later updates, their `left` too, ignored until the
  next listing).
- **F2** Joined rooms share the room limit (`Limits.Rooms`, default
  5,000) with the learned rooms of #444: every row counts. A
  `room_update` joined room gets a row only while rows are below the
  limit; a full listing keeps at most the limit, in this order: the
  watched room, the rooms that already have a row, then the listing's
  order. Repeated ids count once; a `left` counts once however often
  repeated, and frees its row.
- **F3** Past the limit, a thread gets a row only while its parent has
  one (a parent the session does not know, or knows as joined with no
  row, counts as having none, below the limit too for the latter); a
  forced room keeps its whole parent chain.
- **F4** A room you join or create from this session, and the room the
  UI or `tail` watches, always get a row, even past the limit, and
  bring their parent chain; a `/join` of a room joined with no row is
  sent and opens it. Your own join result tracks a room only once the
  store holds its record, otherwise the `room_update` that brings the
  record admits it; no room is ever tracked without its record.
- **F5** A joined room with no row is not tracked (no history request),
  is taken out of the rooms not joined, keeps its buffered records when
  a relisting cuts it (`untrack(id, true)`), and never rings or counts
  as missed under `notify_about` joined or private (mentions and
  replies still ring). Its leave is sent.
- **F6** One Info line per sign-in when joined rooms reach the limit:
  `joined rooms reached the limit; later rooms are not listed`
  (`limit=<n>`), with its own once flag, beside #444's learned line.
- **F7** `RoomsListed` names every joined room and which got no row
  (`NoRow`, with `Tracked` false); the UI's server log says `rooms
  listed: <n> joined, <m> without a row` (the second part only when m
  > 0). `tail` finds its `#title` among every joined room and watches
  the room it picks when it has no row, at a listing or when a later
  RoomList shows it without one.
- **F8** Read state at a listing: every valid joined room it names gets
  `noteListed`, `markRecord` and `listed`, row or not; only a room
  joined by `room_update` while running gets `joinedRead` (N96).

The store and the shared record:

- **F9** The store drops a joined room with no row as it drops a room
  not joined (past the limit, least recently used, not tracked, not in
  view), keeping a reserve of the 16 newest; the session forgets it
  too (no `R`, watermark, tip or thread position in memory), keeping
  only the saved read cursor and checkpoint on disk and `st.limits`
  (N13). A rowless joined thread takes no first thread position.
- **F10** The session keeps one bounded record of the joined rooms with
  no row that the store dropped (`dropped`: first in first out,
  `Limits.Rooms` + 64, `droppedMore` past it), cleared at a full
  listing, a refused listing (N62), `rooms` going, and sign-out. One
  helper answers "joined with no row" for every rule: rings, leave and
  join checks, threads, relists, and F11.
- **F11** A dropped room that a later listing or update keeps reads as
  first listed, not joined while running: its saved read cursor is used
  and nothing rings or fills to the start of its log.
- **F12** A Watch, your own join or create, or an own or watched
  thread's parent, of a dropped room asks for the listing again, once,
  only on a connection with a listing and `rooms`; a pending relist is
  cleared by any listing.
- **F13** A room that gets tracked with no track and no tip and has a
  saved checkpoint C0 (`tail --resume`) starts from C0 as `seed()` does
  (one helper), so it never saves past an undelivered record (I3).

Round five (the reviews of round four):

- **F14** The "was dropped" question has one predicate, flag included,
  used by `joinedNoRow` (its held and unheld branches alike), the
  listing, the `room_update` path and `adopt`; with `droppedMore`, a
  room counts only if this connection's listing could have named it
  (not a thread whose parent the listing named as not joined).
- **F15** `adopt` and `adoptParent` walk the parent chain with a
  visited set: a cycle (A's parent B, B's parent A) or a self-chain
  ends, never recursing without bound (DESIGN 9.10: a crash is never a
  known gap).
- **F16** With `droppedMore`, a relist from a room update or an own
  join comes at most once per room per listing (a relist per repeated
  frame is a cost a server could drive).
- **F17** F13 seeds only a room that delivered nothing since its C0
  was recorded; a rowless room whose live messages were printed moves
  its known position as it delivers, so `tail --resume` never prints a
  message twice in one run nor skips one.
- **F18** The `dropped` record drops an id's old queue entry when it is
  undropped, so eviction always takes the oldest drop.
- **F19** `tail` watches again only a room it knows is joined (named in
  a listing's `NoRow`, or in a `room_update` `joined`), never a title
  it did not resolve or a room it left.
- **F20** A leave of an untracked room forgets its known position too
  (DESIGN 6.4 "Leaving"), so a rejoin starts as a new room.
- **F21** Docs: README's notification text and DESIGN's notification
  trigger row and §4.6 say exactly which rooms with no row never ring
  (joined rooms on a server with `rooms`; name the overflow case);
  DESIGN 4.6 says `droppedMore` can persist on a very large account;
  `.gitignore` ignores `/cmd/apron-tui/apron-tui`. The DESIGN 4.6 row,
  6.3, 6.4, NOTES N6, N161, the N62 and N161 Tracker rows, and a new
  NOTES entry for a thread joined while its parent is not (spec 4.2.2,
  3.4) with its Tracker row, come in with the moved commits or here.
- **F22** Tests the reviews found weak: the dropped-room-kept-again test
  requires its `Unread` event; the checkpoint-start test asserts C
  reaches 100; F11's test is named `TestN96_...` with a Tracker row.

Round six (the user's choices after round five, 2026-12-19; design by
the spec review). F23 to F33 replace F12's full relist; F34 to F40
replace F17 and remove the 64-record window:

A relist of one room:

- **F23** A relist is `room_list {room_id, members: true}` for one room
  (spec 4.2.1's filter), with no `filter`, on a Live connection with a
  listing and `rooms`. The state stays Live and the outbox keeps
  writing. No full `room_list` is sent for a dropped room in any case.
- **F24** From the reply only the record whose `room_id` is the asked
  one is read, in `joined` or `not_joined`; the rest is ignored. A reply
  naming more rooms (a server that ignores the filter) is never taken as
  a full listing, with one Debug line per connection.
- **F25** The asked room in `joined` is applied as a `room_update` whose
  `joined` holds that one record and the reply's `users`, the asked room
  forced past the limit as a watched or own room is. Nothing of a
  listing changes: `listed`, other rooms' `dropped`, `droppedMore`,
  `relisted`, `dropUnlisted`, and no other room's read state or
  tracking.
- **F26** The room reads as first listed (F11): "was dropped" is asked
  before it is undropped, so there is no `joinedRead` and no ring, and
  its saved read cursor is used. It is tracked as any admitted room,
  from its saved checkpoint when it has one (F13).
- **F27** The asked room in `not_joined` or in neither array is no
  longer joined: undropped and forgotten as a
  `left` room is (a `not_joined` record is stored). One Warning event
  for a watched or own room; no retry.
  An `invalid_params` reply gives up on that room as F31's other
  errors do (spec 1.1 also uses that code for a rejected value), keeping
  its saved position and read cursor.
- **F28** A thread whose parent has no row: a parent the store holds
  joined is adopted, one it does not hold is asked for the same way,
  forced too; when it gets its row the thread is adopted. At most 8
  parent steps per ask, then it gives up with the Warning; a cycle ends
  through `relisted`.
- **F29** One request per room: never asked twice while one is pending
  or since the last full listing (`relisted`), except by a new Watch. At
  most 4 in flight; the rest wait in a first-in queue of at most 64
  rooms; past that an ask is dropped with a Debug line.
- **F30** `retry_after` (-32002, `data.retry_after`) or no reply within
  `NotJoinedTimeout`: one more try for that room after the clamped delay,
  with the same request id (spec 1.2). No relist of any room goes out
  during a `retry_after` wait. A second failure gives up.
- **F31** `unsupported` or `denied`: no retry and no more relists on this
  connection. Any other error, or a malformed reply (no result object,
  or the asked record does not decode): give up for that room;
  `relisted` keeps it. Giving up sends one Warning event naming the room
  and the server's message (sanitized where shown). No outcome ends the
  connection or changes the listing.
- **F32** A full listing supersedes every relist: `listAgain` (a server
  frame, an identity change) forgets the requests in flight, the queue
  and the timers, and late replies are dropped; `applyList` clears
  `relisted` and keeps the watched and own rooms first. `rooms` going
  forgets them too (N161); a sign-out or a lost connection ends them.
- **F33** `droppedMore` needs no full relist: the one-room reply settles
  that room either way; the flag still clears at the next full listing.
  NOTES: N163 (what an id'd `retry_after` or `denied` means for a repeat
  request on a live connection; interim: it refuses that request only)
  and N164 (the 4.2.1 `room_id` filter: a server that ignores it, a room
  the user cannot see, `filter: "joined"` with it; interim as F24 and
  F27; observe row: aprond honors it by its code), each with its
  Tracker row and `TestN163_`/`TestN164_` tests.

`tail --resume` neither repeats nor skips:

- **F34** With `Config.Positions` (only `tail --resume` sets it), a full
  listing past the limit keeps rooms in this order: the watched room,
  own rooms, rooms with a saved position for the signed-in user, rooms
  with a row, then the listing's order. The new pass is not forced: it
  stays within the limit and the walk budget. Without Positions (the UI)
  the order is unchanged.
- **F35** So a room that has a position keeps its row run after run.
  Positions are saved only for tracked rooms, and the positions of rooms
  the listing no longer names are forgotten, so the saved set stays
  within the limit; a server cannot grow it.
- **F36** The rest case: a joined room with a saved position that still
  gets no row (a thread whose parent is not joined, a position saved by
  a `'#room'` run past the limit, a lowered limit) waits. Its live
  messages are neither applied nor reported, and its position stays.
  When it gets a row it recovers from C0+1 (F13, spec 4.3.5 step 3) and
  prints everything once, in order.
  The highest log_id it dropped (live, or in a buffer dropped at a cut)
  is kept and the recovery's H is at least that, so C never passes a
  record it dropped (spec 4.3.5 steps 1 and 2, I3). A transient notice
  still shows at once (DESIGN 6.3). With Positions, a listing that no
  longer names a waiting room forgets its saved position (F35).
- **F37** A seeded or tracked room that a listing cuts drops its buffer
  (`untrack(id, false)`) when it has a saved position, where today the
  buffer is applied and printed.
- **F38** `tail` says once per listing on stderr: `tail: <n> rooms past
  the room limit wait; name one with '#room' to print it` (only when
  n > 0).
- **F39** `printedLive`, `printedMax`, `notePrinted`, `printedBefore` and
  `replayedPrinted` are removed; their tests go or are rewritten for
  F34 to F37.
- **F40** A joined room with no row and no saved position prints live as
  today and saves nothing. Docs: README's `tail --resume` paragraph
  (rooms with a position resume as any room; rooms past the limit with
  no position print live only; a waiting room prints nothing and `tail`
  says so; `'#room'` resumes it; nothing prints twice), DESIGN 6.4 "A
  joined room with no row" and 4.6's order, DESIGN 5.3 and 6.3 for the
  relist; docs/BACKLOG.md loses "tail --resume repeats a late-tracked
  room's live messages" and "A failed relist of a dropped room ends the
  connection", and gains a feature-free note only if something is
  deferred. A message moved from a live room into a waiting room (N66)
  that prints and then prints again after the store drops the waiting
  room is pinned by a test or a NOTES line.

## Code

- `internal/client`: `loop.go`, `roomlist.go`, `listing.go`, `live.go`,
  `track.go`, `rowless.go`, `outbox.go`, `membership.go`,
  `roomwrites.go`, `bell.go`, `unread.go`, `threadpos.go`,
  `recover.go`, `events.go`, `roomrules.go`; `internal/store`
  `limits.go`, `room.go`; `internal/ui/serverlog.go`;
  `cmd/apron-tui/tail.go`. F1 to F13 come with the moved commits
  (built on the #444 branch); F14 to F22 are this round's.
- `docs/DESIGN.md` §4.6, §6.3, §6.4, the notification rules; README's
  notification text; NOTES.md (`docs(notes)` commit); docs/BACKLOG.md
  (the Bugs entry removed, a feature entry for the in-app notice under
  "Any time"); `.gitignore`.
- docs/PLAN.md's M6 line quotes the removed Bugs entry: named in the
  PR for the user, not edited.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN161_RoomUpdateWithoutRoomsIgnored` fails at the brief commit and passes at HEAD, not weakened; also when a later frame drops `rooms` | Reproducing test | test |
| C2 | N161's NOTES entry and Tracker row name its tests | F1 | notes N161 |
| C3 | Joined rows capped: room_update past the limit, full listing order, repeats, repeated `left`, a `left` frees a row | F2 | test |
| C4 | No thread row without its parent's past the limit; a forced room's parent chain | F3 | test |
| C5 | Own join, create, watched room past the limit open; result before update tracks nothing until the record; `/join` of a rowless joined room opens | F4 | test |
| C6 | A rowless joined room: no history request, out of `nj`, buffer kept when cut, no ring or missed, its leave sent | F5 | test |
| C7 | The joined log line once per sign-in, again after sign-out | F6 | test |
| C8 | RoomsListed with NoRow and Tracked false; the server log counts; `tail` past the limit finds and watches its room | F7 | test |
| C9 | A room refused then kept by a listing reads as listed; invalid ids reach no read state | F8 | test |
| C10 | A flood of 10,000 joins with `Limits.Rooms` 100 bounds rows, requests, store rooms, session maps and saved positions (threads too) | F9 | test |
| C11 | `dropped`: FIFO, flag, cleared at a listing, a refused listing, `rooms` going, sign-out; one helper for every rule | F10 | test |
| C12 | A dropped room kept again reads as first listed (`TestN96_...`, with its Unread event required) | F11, F22 | test |
| C13 | A dropped room's Watch or own join asks once; none without a listing or `rooms` (the request's shape as F23 says) | F12, F23 | test |
| C14 | `tail --resume` of a room past the limit starts from C0 and C reaches its end | F13, F22 | test |
| C15 | One "was dropped" predicate: a private room out of the FIFO stays silent, its leave is sent, its rejoin reads as first listed | F14 | test |
| C16 | A parent cycle and a self-chain in `adopt` end | F15 | test |
| C17 | With `droppedMore`, repeated frames relist at most once per room per listing, one room per request | F16, F33 | test |
| C18 | `tail --resume`: over two runs with the listing order reversed, every log_id prints exactly once | F17, F34, F35 | test |
| C19 | Undrop then drop again: eviction takes the oldest drop | F18 | test |
| C20 | `tail '#nosuch'` and a left room are not watched | F19 | test |
| C21 | A left untracked room's rejoin starts as a new room | F20 | test |
| C22 | README, DESIGN notification rules and §4.6, `.gitignore`, the new NOTES entry and Tracker rows | F21 | design |
| C23 | `make handcheck` of `handcheck/m2.4e1.hc` passes: below the limit the server log still reads `rooms listed: <n> joined`, with no `without a row` part | F7 | hc m2.4e1.hc |
| C24 | A one-room relist: `room_id` and `members`, no `filter`; state Live throughout, a post queued mid-relist is written | F23 | test |
| C25 | Reply table: joined; `not_joined`; both arrays empty; `invalid_params`; a 30-room reply holding the asked room (one row added, nothing else changes); without it; another room_id; malformed | F24, F27, F31 | test |
| C26 | The relisted room gets a row past the limit, no other room loses one, it reads as first listed (`TestN96_`), and `tail --resume` recovers it from C0+1 | F25, F26 | test |
| C27 | A dropped thread with a dropped parent: two requests, parent's row first; a 9-step chain gives up | F28 | test |
| C28 | Six rooms asked at once: four requests, then two as replies come; one room asked twice: one request; the queue's bound | F29 | test |
| C29 | Error table (retry_after with -32002 and `data.retry_after`, timeout, unsupported, denied, -32603): Live throughout, rows and tracks unchanged; a retry keeps its id, after the delay only; two failures give one Warning and no third request | F30, F31 | test |
| C30 | A full listing mid-relist, an identity change, `rooms` going: the relist is forgotten and a late reply dropped; unsupported then a Watch of another dropped room sends nothing | F32 | test |
| C31 | N163 and N164 entries and Tracker rows with their tests | F33 | notes N163 |
| C32 | Past the limit with Positions: saved rooms kept ahead of held rows, within the limit (a property test over listings, saved sets and limits); without Positions the order is unchanged; the saved set stays bounded under a 10,000-join flood | F34, F35 | test |
| C33 | A waiting room (a thread whose parent is not listed): 100 live messages print nothing; a later Watch prints C0+1 to the head once | F36 | test |
| C34 | A seeded room cut at a listing with records buffered: none print | F37 | test |
| C35 | `tail`'s waiting line, once per listing, only when some wait | F38 | test |
| C36 | The printed-live window is gone; README, DESIGN 4.6, 5.3, 6.3, 6.4 and BACKLOG as F40 says; the N66 moved-message case pinned | F39, F40 | design |
| C37 | A waiting room's dropped live records (101–105, with a fake server that honors `before`) all print after the Watch, and C never passes one; the same for a cut buffer | F36 | test |
| C38 | `invalid_params` keeps the room's position; a transient notice of a waiting room shows; a listing without a waiting room forgets its position | F27, F36 | test |

The hand check (C23) reruns an existing scenario: a local aprond can't
list more than 5,000 joined rooms cheaply, so it shows only that
nothing on screen changes below the limit.

## Out of scope

- Showing the in-app notice "this server lists more rooms than
  apron-tui keeps": the BACKLOG feature entry.
- The store's room eviction sort (a known gap of DESIGN 9.10, from
  #444).
- The UI's own cost per RoomList: BACKLOG "A RoomList for each room
  that catches up".

## Stop and ask

- If an existing test outside this branch has to change what it
  expects, stop.
- If dropping or forgetting a room breaks a rule for its read cursor,
  saved checkpoint, outbox writes, mutes or threads that F9 to F17 do
  not settle, stop and describe it.

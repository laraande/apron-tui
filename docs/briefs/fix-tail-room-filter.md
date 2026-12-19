# fix-tail-room-filter: tail's room name, unmatched, empty or cut

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes three `docs/BACKLOG.md` Bugs entries, all in `tail`'s room filter
(`cmd/apron-tui/tail.go`), found by the M2 code review (2026-12-15,
`cmd`) by reading the code. Severity low for each.

1. "`tail '#title'` with no match never finds the room later". When no
   joined room has the name, `tailer.rooms` sets `t.roomID = t.want`:
   the title is pinned as a room id. The next listing (a reconnect)
   then says "#general is not among your joined rooms now", and none
   of the room's messages print. Also, `tail` reads rooms only from
   `RoomsListed` (a full listing at sign-in or reconnect, or a probe's
   partial one, N6). Joining the room while `tail` runs comes as a
   `room_update`, which the session reports as a `RoomList` event, and
   `tail` ignores that event.
2. "`tail host '#'` tails every room". A `#` with nothing after it,
   `--room ""` or `--room '#'` gives an empty name, which `tail` reads
   as "no filter", and every room prints without a word.
3. "`tail` loses the `)` of "(moved from #room)" for a long title". The
   `)` is inside the `sanitize.Ident` that cuts `#` + title at 64
   cells, so a move from a room with a 70-character title prints
   `(moved from #xxx…` with no closing parenthesis.

The user's decisions (2026-12-19): a room named by title is resolved
at the join, not only at the next listing; the no-match line is said
once per run, in new words; two rooms with the title joined later end
`tail` as at the start; the empty-name refusal carries a hint.

## Reproducing test

All in `cmd/apron-tui/tail_test.go`; each fails at the brief commit.

- `TestN44_TitleJoinedLaterPrints`: over the fake server (rooms, no
  history, so the joined room is direct and a live message prints with
  no recovery between), `tail '#Lobby'` with only `ops` joined; then a
  `room_update` joins `lobby1` titled Lobby. It wants the line
  `tail: printing #Lobby (room id lobby1)`, then a message in `lobby1`
  on stdout and none from `ops`, and the no-match line once. Fails
  today: no line, after a 10 s wait.
- `TestN44_TitleNoMatchSaidOnce`: a `tailer` with `want` Lobby gets two
  listings without it (the second is a reconnect), then one with it.
  It wants the no-match line once, then the printing line, and the
  filter to pass `lobby1` and not `ops`. Fails today: "not among your
  joined rooms now" twice, and the filter passes neither.
- `TestN44_TitleJoinedTwiceLaterExits`: after a listing without
  Lobby, a `RoomList` (Listed) with two rows titled Lobby. It wants
  the two-rooms line naming `l1, l2`, `code` 2 and `stop` called.
  Fails today: `RoomList` is ignored.
- `TestTailEmptyRoomName`: `#`, `--room ""` and `--room '#'`, each with
  an address that cannot be dialed (`wss://chat.example/`, which never
  resolves), so a run that gets past the check never exits. It wants
  exit 2 and exactly the line of F6 on stderr. Fails today: tail does
  not exit (10 s, the subtests run in parallel).
- `TestTailMovedFromLongTitleKeepsParen`: `tailer.message` with a move
  from a room with a 70-character title. It wants `(moved from #x…`
  and the line to end in `…)`. Fails today:

```
tail_test.go:777: got "00:00 #General <bob>  (moved from #xxxx…xxx…",
want the cut title then ")"
```

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** A name that no joined room has, by id or by title, is not
  pinned: `t.roomID` stays empty until a listing or a join resolves it.
  `tail` says so once per run, at the first listing that does not
  resolve it, never again at later listings:

  ```text
  tail: no joined room is #<name>; printing it once you join it
  ```

- **F2** Until resolved, every later `RoomsListed` (full or partial,
  as today) and every `RoomList` with `Listed` true is matched by the
  N44 rule: an exact `room_id` wins, else a title counts when exactly
  one room has it. A match prints today's lines (`tail: printing #<t>`
  for an id, `tail: printing #<name> (room id <id>)` for a title) and
  pins the id from then on. A `RoomList` with `Listed` false (rooms
  that may be an earlier connection's) is not matched. Once resolved,
  the rest is as today (a reconnect that has lost the room says "not
  among your joined rooms now"), except for a room matched by its
  title (F8).
- **F3** Two or more rooms with the title, at any such match (at the
  start or later), print today's line and end `tail` with exit 2:

  ```text
  tail: #<name> is the title of 2 rooms; name one by its room id: <ids>
  ```

- **F4** While unresolved, the filter is as today: a message whose
  `room_id` (or `prev_room_id`, a move out) is the name as given prints
  (an id not listed yet), and nothing else does.
- **F5** Unchanged: `--resume` with `'#room'` (N68, `onlyRoom` keys on
  the name as given); a title or id matched at the first listing.
- **F6** An empty room name exits 2 before any connection, with one
  line on stderr: for a lone `#` positional,

  ```text
  tail: the room name is empty; leave out '#' to print every room
  ```

  and for `--room ""` or `--room '#'`,

  ```text
  tail: the room name is empty; leave out --room to print every room
  ```

- **F7** A move from a room prints `(moved from #<label>)`: the label
  cut as today, then the `)` after the cut, with no space between.
- **F8** (the user's decision on the PR, 2026-12-19) A room matched by
  its title that is missing from a later full room list (a
  `RoomsListed` that is not partial, or a `RoomList` with `Listed`
  true: a reconnect as a new identity, or a leave) is forgotten, and
  the title is matched again in that same list by F2's rule: one room
  prints `tail: printing #<name> (room id <id>)`, two or more end tail
  as F3 says, and none prints, once:

  ```text
  tail: #<name> is not among your joined rooms now; printing it once you join it
  ```

  after which a later list or join resolves it again (F2), with no
  F1 line. A partial listing never forgets a match (N6). A name
  matched as a room id keeps today's behavior.
- **F9** (the user's decision on the PR, 2026-12-19) On a server
  without `rooms`, the no-match line of F1 is instead:

  ```text
  tail: no room is #<name> yet; this server has no room list, so name the room by its id
  ```

## Code

- `cmd/apron-tui/tail.go`:
  - `tailer.rooms`: the no-match case leaves `roomID` empty and prints
    the F1 line once (a field on `tailer`); the matching moves into a
    helper both events use (F2, F3).
  - `tailer.event`: a `client.RoomList` case, matching while unresolved
    and `Listed` (F2).
  - Argument parsing: the empty-name check of F6 (`fs.Visit` tells a
    set `--room` from an unset one, as for `--token`).
  - The move line: `)` added after the cut label (F7).
  - The usage text (`tailUsage`): a title no joined room has prints
    once you join it.
- `README.md`, `tail`: the `'#room'` row says the same as the usage
  text; the exit status 2 line says a title several rooms have ends
  tail at the start or once you join them.
- `NOTES.md` N44: the interim says the match is made at each listing
  and join until it resolves, not once; the Code line and the Tracker
  row name the three `TestN44_` tests (the PR's `docs(notes)` commit).
- `docs/BACKLOG.md`: the three entries removed, and the two the
  review filed that F8 and F9 fix ("`tail '#title'` keeps the first
  room's id across a new identity", and under "Servers without
  `rooms`", "`tail '#title'` promises a join on a server without
  `rooms`").
- F8 and F9 (a commit of their own, after this brief change):
  `tailer.rooms` and `tailer.roomList` forget a room matched by title
  when a full list lacks it; `resolve` picks the F9 line when the
  server has no `rooms`; README, DESIGN 8.12 and N44 say so.
- Tests: the reproducing tests; TestN44_RoomFilterAmbiguousTitle and
  TestTailerReconnectNoHistoryAndLostRoom unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The five reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A name matched by neither id nor title at the first listing, then by a later full listing (a reconnect), resolves there; a partial listing (N6) that has it resolves it too | F2 | test |
| C3 | A `RoomList` with `Listed` false that has the title resolves nothing; one after the name is resolved changes neither the id nor the output | F2 | test |
| C4 | In a later `RoomList`, a row whose id is the name wins over another row titled with it | F2 | test |
| C5 | While unresolved, a message whose `room_id` is the name as given prints, and a move out of it (`prev_room_id`) too; others do not | F4 | test |
| C6 | `--resume` with `'#room'` by id still saves only that room (TestN68_RoomSavesOnlyThatRoom and TestN68_OnlyRoomSeedsTheRoomByID pass unchanged) | F5 | test |
| C7 | A `#` before an address and `--room` given twice keep today's usage errors; `#ops` positional and `--room ops` still filter | F6 | test |
| C8 | Room ids and titles from a `RoomList` reach stderr only through `sanitize` (the printing and two-rooms lines): a hostile title and id (`internal/testutil/hostile`) in a joined-later room print no escape or bidi control | F2 | test |
| C9 | NOTES N44's interim, Code line and Tracker row name the three `TestN44_` tests | F2 | notes N44 |
| C10 | README's `tail` row and exit status, and `tailUsage`, say what F1 and F3 say | F1 | readme |
| C11 | Two rooms with the title in a later full listing (not a `RoomList`) end tail with exit 2 and the F3 line, as at the start | F3 | test |
| C12 | A short title's move line is as today (`(moved from #Ops)`, TestTailMarkers unchanged); a cut one ends in `…)` | F7 | test |
| C13 | By hand against a local aprond, in a shell pane: `apron-tui tail <aprond> '#hc-later'` with no such room joined shows the F1 line; in the UI in another pane, `/join hc-later` (a room made beforehand and not joined); tail shows `tail: printing #hc-later (room id …)`, and a message posted there in the UI prints in tail | F2 | by-hand |
| C14 | By hand: `apron-tui tail <aprond> '#'`, then `echo $?`: the F6 line and `2` | F6 | by-hand |
| C15 | A room matched by title and missing from a later full listing is matched again there: another room with the title prints the printing line and passes the filter, the old one does not | F8 | test |
| C16 | The same room missing from a `RoomList` with `Listed` true (a leave) prints the F8 line once, and the next listing without it adds no line; a later join resolves it | F8 | test |
| C17 | Two rooms with the title in the list that lost the match end tail with exit 2 and the F3 line, once | F8 | test |
| C18 | A partial listing without the matched room keeps the match; a name matched as a room id keeps today's line and its id | F8 | test |
| C19 | On a server without `rooms`, a partial listing without the name prints the F9 line once, and not the F1 line | F9 | test |
| C20 | NOTES N44's interim, Tracker row and README's `tail` row say what F8 and F9 say | F8 | notes N44; readme |

## Out of scope

- How `/join` and the UI resolve names (N44's `/join` part).
- A room matched by id and left after it was resolved: as today.
- The other `tail` Bugs entries in docs/BACKLOG.md.

## Stop and ask

- If resolving at the join seems to need a new event or field in
  `internal/client` (beyond reading `RoomList` as it is): leave it
  undone and return the question.
- Any wording other than the quoted lines of F1, F3, F6, F8 and F9.

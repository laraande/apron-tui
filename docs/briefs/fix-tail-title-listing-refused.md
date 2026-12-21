# fix-tail-title-listing-refused: a title tail can't match says nothing

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "`tail '#title'` stays silent
where `room_list` is refused", found by the second code review of
fix/tail-room-filter (2026-12-19) by reading the code. Severity low:
no known server refuses `room_list`, and a room id still works there.

On a server that offers `rooms` but answers `room_list` with
`unsupported`, the session goes live with no listing (N62): no
`RoomsListed` comes, every `RoomList` has `Listed` false, and no
history probe runs (it runs only without `rooms`, N6). `tail '#title'`
(`cmd/apron-tui/tail.go`) resolves a name only from a full listing or
a `RoomList` with `Listed` (N44), so on that connection the name never
resolves, the no-match line never prints, and the room's messages
(whose `room_id` is not the title) are filtered out without a word.
README's `'#room'` row says "name the room by its id" only for "a
server without a room list".

A `denied` reply to the listing signs out (N62, DESIGN 5.5) and tail
says so, so only `unsupported` (and any other case where a connection
goes live with no full listing on a server with `rooms`) is in play.

## Reproducing test

Both in `cmd/apron-tui/tail_test.go`; each fails at the brief commit.

- `TestN44_ListingRefusedSaysNameByID`: over the fake server (rooms,
  no history), `tail --guest '#Lobby'`; `room_list` is answered with
  error -32601. It wants, after `tail: live`, the F1 line exactly once.
  Fails today: no line, after a 10 s wait.
- `TestN44_ListingRefusedLineCases`: a `tailer` with `want` Lobby fed
  `StateChanged`, `Backoff` and `RoomsListed` events, case by case
  (the count of F1 lines it wants in brackets): refused once [1];
  refused on two connections [1]; listed [0]; listed, then refused on
  the reconnect [1]; refused, then listed [1]; no `rooms` capability
  [0]; resolved by id, then refused [0]; only a partial listing on a
  server with `rooms` [1]. The cases that want 1 fail today. The cases
  that want 0 pass today and must still pass: each reaches the new
  check at a Live (an earlier listing on the connection, no `rooms`, a
  resolved name), so dropping one of F1's conditions fails one.

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** At a `Live` of a connection that brought no full listing
  (no `RoomsListed` with `Partial` false since the connection began),
  on a server whose latest frame offers `rooms`, while the name is
  unresolved, tail prints once per run:

  ```text
  tail: this server refused the room list, so #<name> prints only if it is a room id, not a title
  ```

  Changed 2026-12-20 (the user, after the code review): the first
  words, `no room is #<name> yet; ... so name the room by its id`,
  were false for a name that is a room id, which still prints there
  (`tailed` falls back to the name as given). At the Live nothing
  tells an id from a title, so the line holds for both.

  `<name>` through `sanitize.Ident`, as the other no-match lines.
  The name stays unresolved: a later connection's full listing still
  resolves it (N44), and says the printing line as today.
- **F2** Nothing else changes: the no-match line of a full listing
  (`no joined room is #<name>; printing it once you join it`), the
  roomless line (N6), a name resolved on an earlier connection (by id
  or title; its filter keeps working by id), and a run with no
  `'#room'` print as today.
- **F3** README's `'#room'` row: "On a server without a room list, or
  one that refuses to send it, name the room by its id."

## Code

- `cmd/apron-tui/tail.go`: a per-connection "full listing came" flag,
  set in `RoomsListed` when not `Partial`, cleared at `Backoff` (and
  wherever a new connection starts); a once-per-run flag of its own for
  the F1 line; the check in `state`'s `Live` case, before or after
  `tail: live` (the builder's choice; the tests read counts and order
  after `tail: live` only in the fake server test). A const beside
  `noneJoined` and `noneRoomless`.
- `README.md`: the `'#room'` row (F3).
- NOTES.md N44: the interim answer says the refused-listing line, and
  its Tracker row and Tests list name both tests (the PR's
  `docs(notes)` commit).
- Tests: the two reproducing tests; no other test changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN44_ListingRefusedSaysNameByID` and `TestN44_ListingRefusedLineCases` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The F1 line, exactly as quoted, once per run, at a Live with no full listing on that connection, rooms offered, name unresolved | F1 | test |
| C3 | A later full listing still resolves the name and says the printing line | F1 | test |
| C4 | No F1 line after a full listing, without `rooms`, or for a name resolved earlier; the other no-match lines unchanged (the N44 tests pass unchanged) | F2 | test |
| C5 | The name in the F1 line goes through `sanitize.Ident`: a name with a control character and an escape prints neither raw | F1 | test |
| C6 | README's `'#room'` row says F3's words | F3 | readme |
| C7 | NOTES N44 interim, Tests and Tracker row name both tests | Reproducing test | notes N44 |

## Out of scope

- A `denied` listing reply: it signs out (N62), unchanged.
- What the UI does where `room_list` is refused (N84 covers it).
- Telling a `RoomList` without `Listed` apart from a stale earlier
  connection's list, or resolving a title from one: N44 keeps joins on
  a connection without a full listing out.

## Stop and ask

- Any change to the F1 line's words, or printing it more than once per
  run.
- Any change to how or when a name resolves (N44), beyond the new line.

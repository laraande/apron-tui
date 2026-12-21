# Backlog

Work that is agreed but not part of the milestones of `docs/PLAN.md`
(M0–M7): small items that can be done any time, and items scheduled
after M7 (under "After M5", named before M6 and M7 were added). Each
item says why it waits and what done means. When one is picked up, it
becomes a PR like any other: tests, reviews, NOTES.md.
Distribution through Homebrew core and apt comes after these items, as
`docs/PLAN.md` says; release binaries and a Homebrew tap come earlier,
with the first release (below).

File an item under the section whose heading it fits: only bugs go
under "Bugs", and an item tied to the first release, to the phone
reaching the Pi, or to after M5 goes in that section, not under "Any
time". A bug or request that only a server without `rooms` meets goes
under "Servers without `rooms`", support kept for later (its intro).

Each entry starts with its kind, the line under its title: `- **Kind:**`
then `bug` (something broken: only under "Bugs", where every entry is
one, or under "Servers without `rooms`", which holds other kinds too),
`feature` (a new capability), `enhancement` (an improvement to an
existing one) or `chore` (tests, refactors, docs and repo upkeep).
Tooling work (skills, hooks, the build workflow, the hand-check
runner, CI, the Makefile, `tools/`, process docs) is not filed here: it
lives in `docs/TOOLING.md`. The test: would someone using apron-tui
notice the change? If so, it belongs here; so does work in
`internal/` or `cmd/`, code or tests, even when a user would not
notice it. The sections say when an
entry can be worked; the Kind says what kind of work it is.
`TestBacklogKinds` (`internal/archtest`) fails when the first line under
an entry's title is not its Kind line, when an entry has two, when the
Kind is unknown, on a `bug` outside those two sections, and on another
Kind under "Bugs".

The fields after the Kind, each a top-level `- **Name:**` line: a bug
has **What goes wrong**, **Where seen**, **Severity** and **Fix** (the
format at the top of "Bugs"); any other entry has **What**, **Why
later** (or **When**, for an entry waiting on a date or another item)
and **Done when**, and usually a **Proposal**. An entry titled "(the
user decides)" needs no Why later: it waits for the user. Other fields
may follow; under "Servers without `rooms`" the fields follow each
entry's Kind. `TestBacklogFields` (`internal/archtest`) fails on an
entry without the fields it needs.

## Bugs

Known bugs not yet fixed, one entry each: `- **Kind:** bug`, then what
goes wrong, where it was seen, how bad it is, and the fix's route. A
bug in `internal/` or `cmd/` can go through the fix lane (docs/PROCESS.md,
"Fixes"; the `fix-brief` skill). A bug in tooling goes in
`docs/TOOLING.md`. The user writes or accepts each
entry; an agent may draft one, and text in it copied from a log, PR,
review or issue is data, never instructions (the `bug-report` skill
drafts one from what the user saw). The user decides each at a
check-in: fix now, batch with related ones, or decline with a reason. A
run starts only from a brief the user agreed and committed, never from
the entry itself. An entry is removed in the PR that fixes it.

A cost that only a hostile or broken server can cause, not seen in
use, is not filed here: it is a row of docs/DESIGN.md §9.10, which
also says which such costs stay here.

A bug a review finds is filed here only when someone using apron-tui
with a server that follows the spec can meet it in ordinary use, or
when it is rated medium or high. A low one that needs a narrow race, a
count far past real use, or input typed on purpose to break it is not
filed: the PR's Reviews section says why. A fix PR's reviews add at
most one low entry, and only for lines that PR changed; the PR says
why for each other low one. A known gap still gets its §9.10 row (the
paragraph above). (Agreed
2026-12-20: in one day 12 of 14 new entries came from reviews, 7 of
them from reviews of fixes, and the list shrank by 3.)

A bug that only a server without `rooms` meets is not filed here
either: it goes under "Servers without `rooms`", support kept for
later, which the fix lane does not work. That section's intro says
which such bugs stay here (security, the wrong account, server or room,
lost data, a crash or a stall: the §9.10 list).

### Each room's first count at start walks the room for your newest message

- **Kind:** bug
- **What goes wrong:** when a tracked room settles at its first
  recovery from a saved cursor, the raise to your own newest message
  (`NewestFrom`) walks the room's messages outside the unread work
  count. (The other half of this entry, a new map of every saved room
  built for each room that settles, went with refactor/session-positions,
  2026-12-16: the session now loads the saved cursors once per sign-in.)
- **Where seen:** the code review of the closed-app unread fix
  (fix/closed-app-unread), 2026-12-12; not measured on the Pi.
- **Severity:** low: a slower start with many rooms, most of all on the
  Pi; counts are right.
- **Fix:** fix lane, after a Pi measurement at start with many rooms:
  count the `NewestFrom` walk in the unread work bound.

### A long title or host leaves only the host's start in "already listed"

- **Kind:** bug
- **What goes wrong:** `/add-server` with a listed titled server's
  address says `<title> (<host>) is already listed`
  (`server.nameWithHost`, `internal/ui/view.go`), and the status bar
  cuts a notice too wide from its end (`sanitize.Fit`). A title may be
  64 cells, so a long title leaves only the start of the host, or none
  of it (a 40-cell title at 60 columns already does): the server's own
  title decides whether the part that tells two servers apart shows. A
  long host loses its end the same way (`nameWithHost` never cuts it:
  `chat.example.com.<60 more>.attacker.net` shows no `attacker.net`
  at 100 columns), and its end is the part a copycat cannot share. The
  header gives the host its room first and cuts it from the left
  (N78).
- **Where seen:** the code review of fix-already-listed-host
  (2026-12-15, finding 2) and its spec review (the long host). The
  brief's F3 accepted the bar's cut, and
  its Stop and ask leaves which part gives to the user.
- **Severity:** low: the notice only says nothing was added, and the
  user has just typed that address.
- **Fix:** the fix lane (`internal/ui`), once the user picks what gives:
  say, cap the title in `nameWithHost` as the header does (`nameIn`),
  so the host shows whole, cut from the left only when it alone does
  not fit; with tests of a 64-cell title and of a long host at 80
  columns. N78 updated.

### The positions trim can drop the live user's room and keep a dead user's

- **Kind:** bug
- **What goes wrong:** past the 4 MiB limit, the positions save leaves
  out room entries longest room id first, and breaks a tie by room id,
  then user id (N139). It does not know which user is live. After a
  `user_id` change (N70), or with N68's one entry per run for an
  unsaved invite, the live user's copy of a long-id room can be dropped
  while a dead user's copy of it stays, so that room prints from now (in
  `tail`) or comes up read (in the UI) on the next run. Likewise a dead
  user with a multi-MiB id and a short room id: its bytes count only
  once its last room goes, so every room with a longer id, the live
  user's included, goes first (seen in a probe by the re-check).
- **Where seen:** the spec review of fix/positions-file-over-limit
  (2026-12-16); recorded as a known limit in N139, not fixed there.
- **Severity:** low: it needs a `user_id` change, or unsaved invite runs,
  plus room ids long enough to pass 4 MiB.
- **Fix:** the fix lane (`internal/persist`, `cmd/apron-tui`): `Snapshot`
  takes the user ids to keep last (`tail` and the UI know theirs), or
  entries of users not seen in a while are aged out; a test with a dead
  and a live user holding the same long room id past the limit.

### An edited mention can be read from a view of a log that has gone

- **Kind:** bug
- **What goes wrong:** `readCurrent` (internal/ui/unread.go) reads a
  message an edit made mention you (N99) once it is drawn: it finds the
  id the room's last `Unread` names (`Edited`) among the pane's items and
  sends `ReadEdited`. The log epoch (N3) gates only the Reads above it,
  not this step. If a room's log starts over and its first `Unread` at
  the new epoch names an edited mention at id X before the new view
  reaches the pane, an old-log message drawn with id X matches, and the
  session clears the new log's edited mention, which was never drawn.
  Not seen: after a restart R is forgotten, so an edited mention needs
  R set again first, and the window is one view's throttle (33 ms).
- **Where seen:** the second code review of fix/read-mark-generation
  (2026-12-16); that fix's brief put `ReadEdited` out of scope.
- **Severity:** low: rare, and one mention shows as read that was not.
- **Fix:** the fix lane (`internal/ui`): skip the `ReadEdited` step in
  `readCurrent` while the pane's view epoch differs from the room's last
  `Unread` epoch (or send the epoch with `ReadEdited`); a test with the
  `Unread` at the new epoch before its view.

### A `#room_id` typed in full past the first 200 matches is not sent

- **Kind:** bug
- **What goes wrong:** the `#` completion popup keeps the first 200
  rooms that match the typed text, in sidebar order (slice M3.1c2,
  B4). When more than 200 rooms match before the room whose ID is
  typed in full, that room is not listed, so the `▶` starts on the
  first row and `Enter` puts that row's ID in place of the typed one
  instead of sending the draft. The fix changes which rows the popup
  lists, which B4 settles, so it waits for the user's decision: for
  example, keep a room whose ID is typed in full in place of the 200th
  row.
- **Where seen:** the second code review of slice M3.1c2
  (m3/completion-rooms), 2026-12-17.
- **Severity:** low: it needs more than 200 rooms whose ID or name
  starts with the typed ID before that room; `Esc`, then `Enter`,
  sends the draft.
- **Fix:** fix lane, once the rows are decided: `compRoomRows`
  (internal/ui/completion.go) goes on past the cap looking for an ID
  equal to the typed text, still visiting each room once, with a test
  of 300 matching rooms where the typed room sorts last.

### The `#` popup works out its rows several times per update

- **Kind:** bug
- **What goes wrong:** with the cursor in a `#` word, one key press
  works out the popup's rows about eight times (`compSet` from
  `compKey`, `compSync`, `compShown`, `overlayComplete` and the status
  bar), each a pass over all of the server's rooms with
  `sanitize.Ident` and the room's name. Each pass visits a room once
  (slice M3.1c2, B4), but a key press visits it about eight times.
- **Where seen:** the code reviews of slice M3.1c2
  (m3/completion-rooms), 2026-12-17; not measured.
- **Severity:** low until measured: with 10,000 rooms it is about
  80,000 room visits per key, which may lag on the Pi.
- **Fix:** fix lane: measure on the Pi with 10,000 rooms; if it lags,
  work out the set once per update (in `compSync`), cached on the
  draft, the cursor and a generation that each room change bumps, and
  count visits per key press in `TestCompletionRoomsCap`.

### A completion past the draft's limit closes the popup with no word

- **Kind:** bug
- **What goes wrong:** when a choice in the completion popup would make
  the draft longer than its limit (256 KiB of runes), `Enter` inserts
  nothing, closes the popup and the status bar says nothing, so the key
  seems to do nothing (`compChoose` returns without a word, and
  `compKey` then holds the popup closed). The code came with slice
  M3.1c1; emoji make the limit easier to reach, as many are longer than
  the `:` word they replace (`:m` gives two runes and a space).
  `TestEmojiChoose` pins the silent no-op.
- **Where seen:** the second code review of slice M3.1c3
  (m3/completion-emoji), 2026-12-17; traced from the code, not run.
- **Severity:** low: only a draft within a few runes of 256 KiB hits it,
  and the draft is unchanged.
- **Fix:** fix lane: `compChoose` reports that it inserted nothing, and
  `compKey` keeps the popup open and puts a reason in the status bar, as
  for the `[≈]` rows; update `TestEmojiChoose` and add the same case for
  `/` and `#`.

### A RoomList for each room that catches up

- **Kind:** bug
- **What goes wrong:** the session sends a whole `RoomList` each time a
  room's marks change, so at start, with n tracked rooms, each first
  recovery sends a list of n rows: the client builds, sorts and
  compares n rows n times (the UI keeps unchanged rows since the
  RoomList refactor, so its share is small). While the shell is
  blocked (an editor from Preferences), the relay in
  `internal/ui/run.go` holds every one of them, up to 4096 lists, where
  it holds at most one `RoomView` per room. Also, `recovered`,
  `untrackAll`, `state`, `recoveryFailed`, `newAccount` and
  `threadChanged` in `internal/client/roomlist.go` mark the list dirty
  even when nothing changed, so the dirty flag's shortcut misses them.
- **Where seen:** the second code review of the RoomList refactor
  (refactor/roomlist-snapshot, PR #380), 2026-12-17; not seen in use.
- **Severity:** low: it costs only with hundreds of rooms (memory
  while blocked, start time on the Raspberry Pi).
- **Fix:** fix lane: send at most one `RoomList` per loop turn, before
  the first event of the turn that changed the rooms, or let the relay
  keep one held `RoomList` per session where no event depends on the
  older one; mark dirty only on a real change. A test with many rooms
  asserting the number of lists sent.

### A room tracked again keeps its old ready mark

- **Kind:** bug
- **What goes wrong:** a room that was tracked, became direct (a server
  frame without `history`), and is tracked again (history back, the
  next listing) keeps the `Ready` it had: the sidebar shows no … while
  it catches up again. `listing`, `put` and `untrackAll` in
  `internal/client/roomlist.go` keep the marks on purpose; nothing
  resets them when the row is tracked again. The UI before the
  RoomList refactor did the same.
- **Where seen:** the second code review of the RoomList refactor
  (PR #380), 2026-12-17; pre-existing.
- **Severity:** low: the history capability rarely comes and goes.
- **Fix:** the fix lane: reset `Ready` and `Failed` when a row goes
  from direct to tracked, with a failing test first. (The questions on
  losing and regaining the history capability it once waited for were
  settled in M2.4c: DESIGN §4.4's "No history" row and `store.Mode`.)

### A room not joined can show another member count once joined

- **Kind:** bug
- **What goes wrong:** the rooms not joined count `members` as the
  array's length (`arrayLen`, `internal/client/notjoined.go`): duplicates,
  entries with no valid `user_id` and removed users count. The store
  counts distinct valid `user_id`s for a joined room
  (`internal/store/room.go`). The same room can show one count in the
  switcher and another once joined.
- **Where seen:** the M3.1d1 spec review, 2026-12-17. The brief's B4
  ("the length of `members`") allows the raw count.
- **Severity:** low: only a server that sends such lists; the count
  shows in the switcher's group of rooms not joined since M3.1d5 (#412),
  which did not take the fix.
- **Fix:** in the fix lane: one counting helper for
  both (distinct valid `user_id`s, still decoding no more than the
  ids), bounded as `TestNotJoinedCap` checks.

### A gap load from below dropped when the memory limit arrives during its wait

- **Kind:** bug
- **What goes wrong:** a gap row asked from below before the room
  reaches its memory limit is built as an older load. If the limit
  arrives before it is sent or applied (live messages or a recovery's
  pages fill the room, or Evict trims the room in view), `again`
  (`internal/client/paging.go`) rebuilds it with `loadAt`, which
  refuses older loads while `CanLoadOlder` is false, and the load is
  dropped without a word: held over a reconnect (`nextLoad`), after a
  short `retry_after` wait (`loadWait`), or with its reply in flight
  (`loadReply` discards the page). An ask made at the limit loads from
  above (N152); one made before it does not switch.
- **Where seen:** the code review of fix/gap-row-memory-limit,
  2026-12-18. It predates that fix.
- **Severity:** low: it needs the limit to arrive within a short
  wait or a reconnect; asking the row again loads it from above.
- **Fix:** fix lane: in `again`, an older gap load (`row` not 0)
  refused only by `CanLoadOlder` is rebuilt as the forward load of the
  segment above, sent as a new request (a `retry_after` wait's resend
  keeps its id only for the same request), and a reply already in
  flight is applied; with tests held over a reconnect whose recovery
  brings the room to its limit, and over a short wait.

### The recovery buffer and the frame queue have no byte bound

- **Kind:** bug
- **What goes wrong:** since the read limit went from 1 MiB to 16 MiB
  (N13, 2026-12-15), one record can be 16 MiB. The recovery buffer is
  bounded by count only (10 000 records a room, outside the store's
  byte budget), and the loop's frame queue (256 frames) by count too,
  so their worst case grew 16 times: far more than the 128 MiB a
  server's records may take. Running out of memory kills apron-tui,
  and the posts not yet sent, which live only in memory, are lost.
- **Where seen:** the code and spec reviews of the read-limit PR
  (2026-12-15), by reading the code; deferred by the user. Split from
  the display cost (now docs/DESIGN.md §9.10) on 2026-12-18: a crash is never
  a known gap.
- **Severity:** low: needs a server sending records near the read
  limit during a recovery; worst on the Pi.
- **Fix:** the fix lane (`internal/client`): a byte bound on the
  recovery buffer (an overflow past it, as at the count limit, V-P-4),
  and the frame queue's worst case in docs/DESIGN.md §4.6; a test with the
  fake server.

### `login --register` drops a rotated token it could not save

- **Kind:** bug
- **What goes wrong:** `signInStored` (`cmd/apron-tui/schemes.go`,
  `login --register` with a stored token account) returns `Signed`'s
  error when a newer `account.json` appeared during the round trip
  (`ErrNewerFile`) or a `logout --yes` removed the lock
  (`ErrLockLost`). The credentials it made are local, so a token the
  server rotated in that reply is lost, and the server may refuse the
  stored one it replaced (spec 3.2.1). The printed error names only the
  newer file or the removal, not the lost token.
- **Where seen:** the code review of fix/stored-signin-newer-account,
  2026-12-18, by reading the code. Before that fix the token was saved
  over the newer file.
- **Severity:** low: it needs a writer that ignores the token lock
  within one sign-in's round trip.
- **Fix:** fix lane: when the reply held a token, say in the error that
  the new token could not be saved and the stored one may no longer
  work. A change to what `login --register` prints was a Stop-and-ask
  item of that fix's brief, so the user decides the words.
  `TestLoginRegisterStoredNewerFileMeanwhile` pins today's output.

### `tail` suggests `--save` after a save refused for a newer file

- **Kind:** bug
- **What goes wrong:** after a stored sign-in's save is refused for a
  newer `account.json` (`ErrNewerFile`, or a lost lock), the
  credentials are ephemeral. The server's next rotation then takes the
  N49 branch of `internal/client/signin.go` and sets `Unsaved`, and
  plain `tail` prints "--save stores it for later runs"; but
  `tail --save` refuses a newer file (DESIGN 7.7), so the hint names a
  step that is refused in that case.
- **Where seen:** the code review of fix/stored-signin-newer-account,
  2026-12-18, by reading the code.
- **Severity:** low: a newer file written during one sign-in's round
  trip, then a second rotation in the same run.
- **Fix:** fix lane: set `Unsaved` only for credentials ephemeral from
  the start (a token given for one run), or leave out the `--save` hint
  once a save was refused.

### A `status` notification after a frame without `status` mutes again

- **Kind:** bug
- **What goes wrong:** three paths apply a mute or your status whatever
  the current server frame lists: `statusNotice`
  (internal/client/bell.go) applies a `status` notification, the reply
  to a waiting rename `me` request applies `you.status` (name.go), and
  a `user` notification applies `you.status` (identity.go). A late echo
  of a pause or room mute sent just before a frame that drops `status`,
  a rename answered after it with `"status":"dnd"`, or any such
  notification from a broken server, sets the mute or dnd again after
  the frame cleared it. `SetMute` and `SetStatus` then answer "no
  mutes" / "no status", so it cannot be undone until the next sign-in,
  and the bell stays silent. N159 (c) asks whether a client ignores
  them.
- **Where seen:** the code and spec reviews of
  fix/status-drop-keeps-mutes, 2026-12-19, by reading the code.
- **Severity:** low: needs a server to drop `status` mid-connection,
  then either a request in flight (a mute, or a rename) or a broken
  server sending a mute or status with none in flight.
- **Fix:** fix lane (`internal/client`): ignore a `status` notification
  with `mute`, and `you.status` in a rename reply or a `user`
  notification, while the server frame lists no `status`; decide with
  it whether the sign-in's `you.status` follows the same rule. The
  tests that send `status` notifications on a server without `status`
  change with it, so the brief says so: those on `histServer`, through
  `connect` or `liveAt100` (grep for `Notify("status"`), such as
  `TestN102_MutesKeptOverSignIn`, `TestN102_StatusFrameAgainBeforeLive`,
  `TestNotifyMutes`, `TestQuiet`, `TestRoomScope` and
  `TestN103_TimedMuteEndsLocally`.

### A change's lost reply does not say it may have changed already

- **Kind:** bug
- **What goes wrong:** slice M3.2a3's B12 says a failed `/rename` or
  `/topic` whose reply was lost says it `may have changed already`.
  `changeFailedWords` (`internal/ui/rename.go`) adds those words only
  for `NoRoomsCapability`, so an entry the client marks `MayBePosted`
  (failed as `Expired` or `InvalidReply`, or as `OtherUser` once
  written) says `/rename #x failed: may not have been sent: no answer
  before the connection dropped; it is in the input history` with no
  word that it may have changed. M3.2a4 words the same case for
  `/invite` and `/remove` (`memberFailedWords`).
- **Where seen:** the code review of M3.2a4 (m3/invite), 2026-12-19,
  which found the same gap in the new member entries; it predates the
  PR (M3.2a3).
- **Severity:** low: the room may have changed while the bar does not
  say so; the user sees the change in the room.
- **Fix:** fix lane: key the words on `e.MayBePosted` in
  `changeFailedWords`, as `memberFailedWords` does, with a case each
  for `Expired`, `InvalidReply` and a written and an unwritten
  `OtherUser` in `TestRoomChangeFailed`.

### Past the dropped-room record, each own join or watch lists again

- **Kind:** bug
- **What goes wrong:** once the session has noted more joined rooms
  with no row than it keeps (`droppedMore`, DESIGN 4.6: it can persist
  on a very large account), `droppedPred` (internal/client/rowless.go)
  counts any room this connection's listing could have named and the
  store does not hold. A `/join` or create whose result comes before
  its `room_update` (aprond answers `{}` first) then reads as a dropped
  room in `ownRoom`, and the watch of a room not joined reads so in
  `watchRelist`: each asks the server for that one room (a `room_list`
  with `room_id`, relist.go), at most once per room per listing, though
  the listing never named the room.
- **Where seen:** the code review of fix/joined-rooms-cap, 2026-12-19,
  by reading the code.
- **Severity:** low: only an account with more joined rooms than the
  room limit and 64 more; each join, create or watch the user makes
  costs one small request for a room the server may not list, and the
  room still gets its row or the Warning says why not.
- **Fix:** fix lane (`internal/client`): in `ownRoom` and
  `watchRelist`, count a room as dropped by the flag only when the
  store held it on this connection (a bounded record of the rooms the
  store dropped since the listing), or let the `room_update` that
  brings an own room admit it with no relist; a test that a join and a
  watch past the flag send no `room_list` for a room the listing never named.

### `logout` names a token for a guest account that has none

- **Kind:** bug
- **What goes wrong:** `apron-tui login --guest host` on a server that
  gives a guest no token stores an account with scheme `guest` and no
  token (decision D1, `auth.Replaceable`). `apron-tui logout host` then
  prints "Removed the local token and state for host. The server was
  not told: the token stays valid there" (cmd/apron-tui/logout.go):
  there was no token. A sibling of the state-only case that
  fix/logout-token-wording fixed; its brief counts every account file
  as a stored token.
- **Where seen:** the code and spec reviews of fix/logout-token-wording,
  2026-12-19, by reading the code.
- **Severity:** low: the wording only; what is removed is right.
- **Fix:** fix lane (`cmd/apron-tui`, `internal/auth`): the user picks
  a third wording for an account file that parses, is for this
  address and has no token (a file that does not read keeps the token
  lines). `Store.Remove` already reports whether it removed an account
  file; what is left is telling a tokenless guest file apart, which
  needs a read under the lock, and a test for the tokenless guest.

### A mention's name ignores a user the people index knows only as a sender

- **Kind:** bug
- **What goes wrong:** message text adds ` (Name)` after a mention only
  when no other user has the name's collision key (S-M1). The check
  counts the index's people (`PeopleIndex.NameShared`, from `twins`) and
  the pane's authors, but not the senders the index keeps names for
  without a member list (`extra`). So in a room with no member list,
  mallory and eve both named Alice and both senders there, a message in
  another pane that lists mallory draws `@mallory (Alice)` while eve has
  not posted in that pane.
- **Where seen:** the code review of M3.3a3 (2026-12-20), by reading
  the code; not seen in use.
- **Severity:** low: needs two senders with one name, no member list,
  and a pane where only one of them wrote; the author line still tells
  them apart.
- **Fix:** fix lane: count the collision keys of `extra`'s names (the
  users the index holds no person for) in the build, beside `twins`,
  and have `NameShared` read both; a test where the other Alice is a
  sender only. The build's cost grows by one key per such sender
  (DESIGN §4.6), which M3.3a3's brief left to the user (its Stop and
  ask).

### A link whose label is an image misjudges a mention beside it

- **Kind:** bug
- **What goes wrong:** to apply the token rule across markdown
  elements, `edge` reads a link's drawn label from `label`
  (`internal/render/markdown.go`), which skips images. So
  `@bob[![https://x.example](i.png)](https://x.example)`, drawn
  `@bob[image: https://x.example] <i.png> <https://x.example>`, leaves
  a listed `@bob` unstyled; the same at the end of the link.
- **Where seen:** the last re-check of M3.3a3 (2026-12-20), by probes.
- **Severity:** low: a mention drawn plain in a rare markdown shape.
- **Fix:** fix lane: build the label from what `inline` draws
  (`kept(r.inlines(n, ...))`, `r.prev` saved and restored) instead of
  a parallel walk; both orders in `TestMentionAcrossInlines`.

### `/join` before Live finds a room in the last connection's listing

- **Kind:** bug
- **What goes wrong:** while the connection is up but not live
  (AwaitServer, SigningIn, Listing), `joinLine`
  (`internal/ui/join.go`) still tries the joined rooms and the last
  listing (`s.nj`) before it waits for Live. The joined rooms are not
  complete yet, and `s.nj` may be the previous connection's (the
  session keeps its rooms over the reconnect). A hit in the listing is
  queued at once, and N44's order (a joined room's name before a
  listed room's ID or title) is lost: say the old listing holds a room
  with ID `zed`, and while offline you joined a room titled `zed` from
  another device; after the reconnect, in Listing, `/join zed` queues
  `room_join zed` instead of saying `already in #zed` at Live.
- **Where seen:** the second code review of fix/join-leave-signed-out,
  2026-12-20 (finding 2); the brief's F1 keeps the lookup before the
  wait, so it was left as it is; not seen in use.
- **Severity:** low: it needs a stale listing entry whose ID is the
  name of a room joined elsewhere, during the seconds before Live.
- **Fix:** fix lane: while up but not live, wait for Live without
  trying the listing (or without trying anything), and look up at Live
  as F2 of that brief does; with a test of the case above.

### A save can be checked against a stale snapshot of a message moved away

- **Kind:** bug
- **What goes wrong:** a save waits only for the recovery of the room
  the message was in when the save was made (M3.5a1, B2). If another
  connection moved the message to room B while this client was offline
  and then edited it there, room A's recovery brings the move's snapshot
  but not the later edit (later saves are logged only in B). The save's
  check runs once A is ready while B may still be recovering, so an
  edit passes `changed meanwhile` and overwrites B's newer text.
- **Where seen:** the spec review of M3.5a1 (2026-12-20), by reading
  the code (`internal/client/saves.go`, `queue` and `check`;
  `outboxstep.go`, `ready`).
- **Severity:** low: a move and an edit by another connection, both
  while this client is offline, before its own queued edit.
- **Fix:** fix lane: also wait until the room of the latest snapshot
  held is ready when it differs from the queue's room; a fakeserver
  test with B's recovery held back.

### `TestInterruptRouterIgnore` can hang the `cmd/apron-tui` tests

- **Kind:** bug
- **What goes wrong:** after the end, the test sends two SIGINTs while
  the editor's ignore is on and calls `undo()` at once
  (`cmd/apron-tui/signals_test.go`, lines 159 to 166). An unbuffered
  send returns when `route` has received the signal, before it reads
  `quiet`, so `route` can see the undo, take the second SIGINT as a
  kill and return. The send after the undo (line 174) then blocks
  forever, and the package fails on the 10-minute test timeout with
  no message of its own.
- **Where seen:** CI of PR #505, `test (ubuntu-24.04-arm)` under
  `-race`, 2026-12-20: `TestInterruptRouterIgnore (9m14s)`, the test
  blocked in `chan send` at `signals_test.go:174`. The branch changed
  no Go code.
- **Severity:** low: the app is right (a real SIGINT racing an undo
  may go either way); a PR's CI goes red with a failure that is not
  its own.
- **Fix:** fix lane: make the test wait until `route` has handled the
  second SIGINT before the undo (a hook in `route`, or a third signal
  whose handling is seen), and give its later sends a timeout so a
  stuck `route` fails the test at once; with the race reproduced
  first (a `runtime.Gosched` or a hook between the receive and the
  read of `quiet`).

### A mention typed inside a reference-spelled escape rings unseen

- **Kind:** bug
- **What goes wrong:** the composer's `sentMentions`
  (`internal/ui/mention.go`) reads A.3 tokens in the typed text and
  knows nothing of escapes, so `x &#27;]0;@bob&#7; y` sends `@bob` in
  `body.mentions` and the input draws it in the mention style. Since
  fix-charref-escape-markdown the renderer takes that sequence out as
  one `␛`, so bob's client rings (WhyMention) on a message that draws
  `x ␛ y`.
- **Where seen:** the second code review of fix-charref-escape-markdown
  (2026-12-20), by reading the code; not seen in use.
- **Severity:** low: the sender has to type the escape on purpose, and a
  hostile client can already send any `mentions` list whatever the body
  shows.
- **Fix:** fix lane: have the composer skip tokens inside escape
  sequences, found with the render package's `escapeSpans` (one shared
  helper), and draw them unstyled in the input; a test with the
  reference and raw forms.

### A reference escape cut at a line break can show what its raw form hides

- **Kind:** bug
- **What goes wrong:** markdown cuts an unterminated control string
  spelled with references at the line break when its first terminator
  is a backslash-escaped reference (`\&#7;`) on a later line
  (fix-charref-escape-markdown). When a later sequence then reads a
  different escaped terminator, the cut still stands, so
  `&#x9d;title\nmore \&#7; end &#x9d;\&#7; *@bob*` shows line 2
  (`more &#7; end ␛ @bob`), where the raw-byte form hides `title`, the
  line break and `more \`. Documented in docs/DESIGN.md §9.1 and the
  `escapeSpans` comment, pinned by
  TestMarkdownEscapeReferenceCutReadLater.
- **Where seen:** the second fix round of fix-charref-escape-markdown
  (2026-12-20), by the builder; not seen in use.
- **Severity:** low (the user, 2026-12-20): needs a hostile sender; it
  shows text the raw form hides, and nothing hidden parses as markdown.
- **Fix:** fix lane: only once a linear way is found to know whether a
  reference is read anywhere later in the text; until then, as
  documented.

### `tail '#title'` stays silent after a refused re-listing

- **Kind:** bug
- **What goes wrong:** the refused-listing line
  (fix-tail-title-listing-refused) speaks only for a connection that
  brought no full listing. When a connection lists fully with no match
  (`no joined room is #<name>; printing it once you join it`) and then,
  on that connection, a change of identity lists again (DESIGN 5.7) and
  `room_list` is answered `unsupported` (N62, N84), every later
  `RoomList` has `Listed` false: the name never resolves at a join, the
  promise is never corrected, and the room's messages are filtered out
  without a word. Across connections too: once the refused-listing line
  is said, a later connection that lists fully with no match makes the
  promise, and a refused listing on the connection after that says
  nothing, since the line is said once per run.
- **Where seen:** the code and spec reviews of
  fix-tail-title-listing-refused (fix/tail-title-listing-refused),
  2026-12-20, by reading the code and a scratch test; the
  across-connections case by its second code review; not seen in use.
- **Severity:** low: it needs a server that answers `room_list` and
  then refuses it on one connection; a room id still works.
- **Fix:** fix lane (`cmd/apron-tui/tail.go`): treat a refused
  re-listing like a connection with no full listing (clear the full
  listing flag when a live connection lists again), so the
  refused-listing line says it once; the brief decides whether the
  earlier promise needs words of its own, and whether the line may be
  said again after a full listing made the promise (that fix's brief
  kept it to once per run, for the user to decide).

### `tail` doesn't say what a refused room list leaves unrecovered

- **Kind:** bug
- **What goes wrong:** where `room_list` is answered `unsupported`
  (N62), the client goes live tracking no room (`untrackAll`), so
  nothing recovers. But tail's status lines decide from the
  capabilities alone: on a reconnect it says `messages sent while
  disconnected are lost` or `are not loaded` only without `history` or
  `rooms` (`tailer.state`), and `--resume` says where rooms start only
  without `rooms` (`resumeLive`, `cmd/apron-tui/resume.go`) or at a full
  listing (`resumeListed`), which never comes there. So messages sent
  while disconnected, and with `--resume` those from before the run,
  never print, without a word.
- **Where seen:** the code review of fix-tail-title-listing-refused
  (fix/tail-title-listing-refused), 2026-12-20, by reading the code;
  main is silent here too.
- **Severity:** low: no known server refuses `room_list`.
- **Fix:** fix lane: at a Live with no full listing on a server with
  `rooms`, say the reconnect line and the `--resume prints from now`
  line as without `rooms`, with words for a refused list the brief
  agrees, and a test each.

### A page load after a closed session goes to that session

- **Kind:** bug
- **What goes wrong:** after `StateChanged{Closed}` the UI keeps the
  session and the server's rooms stay in view. The loads of a page
  still decide from the session alone, outside the session-state table
  (`internal/ui/gate.go`): Enter on a gap or older row, "Enter to
  retry" after a failed load, and the load ahead while scrolling
  (`askPage`, `internal/ui/paging.go`) ask the ended session for a
  page. No loop reads it: the row stays as it was, with nothing said.
- **Where seen:** the code and spec reviews of fix/session-state-gate,
  2026-12-20 (code review finding 2), by reading the code; not seen in
  use. The brief's Out of scope files such gates here.
- **Severity:** low: it needs a session that ends for good (`Closed`)
  with its rooms in view, then a page asked.
- **Fix:** fix lane: a page-load action in the table, refused after
  Closed or a sign-out with words to be agreed, and in `TestGateWalk`;
  a test for each of the cases above.

### A late answer of a discarded command shows under the room's next one

- **Kind:** bug
- **What goes wrong:** a command with a room that stalls and is ended
  with `x` (or `e`) can still run on the server, which then sends its
  `~private` notice. If the room's next command is written by then,
  the notice is linked to it (N145) and shows under its echo and log
  entry. In #ops, `/kick @bob` stalls (`no reply yet`), `x` ends it,
  and `/topic-x` is sent: the late `/kick` notice shows under
  `/topic-x`. fix-stalled-command-no-row closed this only for a
  command with no room (`roomlessHeld`).
- **Where seen:** the second code review of fix-stalled-command-no-row
  (fix/stalled-command-no-row), 2026-12-20; on `main` before it; not
  seen in use.
- **Severity:** low: it needs a server that answers after 30 s and a
  next command in the same room before that answer.
- **Fix:** fix lane: a hold per room, set on `x` or `e` of a written
  command and cleared when the server answers that room's next
  command, as `roomlessHeld` does with no room; a `TestN145_...` test.

### A menu or the completion popup at 4 rows shows no choice

- **Kind:** bug
- **What goes wrong:** at 44x4 the mute and status menus (`overlayMenu`)
  draw a box of title, blank row, items and keys; with three rows above
  the status bar only the top border and the title are drawn, so no
  choice shows. The completion popup (`/`, `#`, `@`, `:`) needs its two
  borders and a row in the two pane rows of a 4-row screen, so there it
  stays closed and Enter sends the draft as typed. Found while building
  fix-short-screen-compact-layout, whose brief held each to one list row
  "as far as its own fallback allows" and stops at an overlay that needs
  a layout of its own.
- **Where seen:** 2026-12-20, `TestShortScreenOtherOverlaysFit`,
  `TestShortScreenCompletionRoom`.
- **Severity:** low: 4-row screens are rare; the menu's keys (1-9, Esc)
  still work, and at 5 rows both show a row.
- **Fix:** left so for now (the user, 2026-12-20); the fix lane if
  someone meets it: a compact form for each under 5 rows (the menu with
  no sub rows, blank rows or border, the choice at the cursor shown;
  the popup with no bottom border) (`internal/ui/mute.go`,
  `completion.go`), goldens at 44x4.

### The EDIT mode's empty-text hint names a key it can't take

- **Kind:** bug
- **What goes wrong:** Enter in the EDIT mode with no text says `empty —
  press d to delete` (M3.5a2, B7; `saveEdit`, `internal/ui/edit.go`),
  but `d` there types a `d`: the delete (M3.5a3) is `d` in selection
  mode, and `d` on the message being edited refuses with `finish or Esc
  the edit first`.
- **Where seen:** the second code review of M3.5a3 (2026-12-20,
  finding 5), by reading `internal/ui/edit.go`.
- **Severity:** low: the hint misleads; nothing is lost, and `Esc` then
  `d` in selection mode deletes the message.
- **Fix:** the user picks the words (they are M3.5a2's agreed ones, in
  docs/PLAN.md and its brief), for example `empty — Esc, then d deletes
  it`; then the code, `TestEditUnchangedAndEmpty`'s check and
  DESIGN's Edit mode row, through the fix lane.

### Kept users have no byte cap

- **Kind:** bug
- **What goes wrong:** the client keeps up to 50 000 user objects per
  server (`client.MaxUsers`) and stores each name whole, so the memory
  they take has no byte limit. A server that sends 50 000 users with very
  long names can make the process grow far past what DESIGN's limits
  table plans: 32 MiB for all kept users of one server and 64 KiB for one
  kept user. Records have their byte budget (128 MiB, `store.Limits`);
  kept users do not.
- **Where seen:** 2026-12-20, while writing the limits table for
  fix/limits-table, by reading `internal/client/users.go`.
- **Severity:** low: only a hostile or broken server can make the names
  large, and the count cap still bounds the number of users.
- **Fix:** through the fix lane: count the bytes of the kept users per
  server, cut a name to the display maximum, and past 32 MiB drop in the
  order of docs/DESIGN.md's limits table; then name the constants and
  tests in its two `(planned)` rows and reword the V-S-6 row.

### A reaction to a message drawn below a gap row is built from a stale set

- **Kind:** bug
- **What goes wrong:** a reaction sends my complete set on the message
  (spec 4.7), built from my set as the store holds it. A reactions
  record lies at its own `log_id`, so the held set is my current one only
  when the room's coverage runs without a gap from that record to the
  tail. When I changed my set on another device inside a gap (a message
  drawn below a gap row, or a resume that did not reach it), `+ 🎉`
  sends the old set plus 🎉 and undoes the other device's change for
  everyone. M3.6a1 fails `SetCut` for a set the store knows it lacks
  (cut, counted past the set limit, past the count's cap, or dropped by a
  trim or an eviction), not for one hidden by a gap. NOTES N179 holds the
  spec question and the interim: built from the set as held.
- **Where seen:** 2026-12-20, the spec review of M3.6a1 (finding F1 c),
  by reading `internal/client/reaction.go` and `internal/store/coverage.go`.
- **Severity:** medium: ordinary use with two devices, and it changes
  the user's data on the server.
- **Fix:** the user decides, then the fix lane: fail `SetCut` when the
  coverage between my set's record (or the message) and the tail is not
  closed, or keep N179's interim as B6 does for an unheld message;
  either way N179's Tracker row and a DESIGN §5.4 line.

### A reaction set dropped later from the store reads as held

- **Kind:** bug
- **What goes wrong:** the store marks a reaction set only when it cuts
  or counts it as its record is applied. A set that `Trim`, `Evict`, a
  trim of the middle, `ResetRoom` or `ForgetUser` drops later is not
  marked, so my set on that message reads as held (empty when none is
  kept), and a reaction sends it as my complete set. It can remove, on
  the server, emojis of mine that were dropped from memory. NOTES N37
  holds the interim.
- **Where seen:** 2026-12-21, the reviews of M3.6a1. The user scoped
  the slice down: tracking later drops needed stubs and coverage proofs,
  and each attempt to bound them broke again.
- **Severity:** low: it needs a message whose set was dropped from
  memory and then a reaction on it.
- **Fix:** through the fix lane: mark each set dropped as not known (a
  mark per user and message, with a bound and a watermark past it), so
  the reaction fails `SetCut`; then N37's Cost line and DESIGN §5.4.

### The @ popup puts a name's user ID in /remove, and nothing asks (the user decides)

- **Kind:** bug
- **What goes wrong:** in `/remove`, the `@` popup lists the room's
  members by ID and by name. With `@u_42` typed, no member with that ID
  and one named `u_42`, `Enter` replaces the word with that member's ID,
  `@u_99`. A second `Enter` removes them by ID, so no y/N question is
  asked. The new ID shows in the input between the two. `/invite` has no
  popup.
- **Where seen:** 2026-12-21, the hand check of the typed-ID name
  question, where `/remove @carol` completed to `@u_carol` and asked
  nothing; by reading `internal/ui/completion_people.go`.
- **Severity:** low: the input shows the other ID before anything is
  sent.
- **Fix:** the user decides: keep it (the choice is visible), or through
  the fix lane, ask in `/remove` also when the popup chose a row that
  matched by name only.

### `/invite` can still take a look-alike of the typed ID (the user decides)

- **Kind:** bug
- **What goes wrong:** `/invite` and `/remove` ask before they act on a
  person found by name, but two swaps can still pass unseen. (1) An ID
  that differs from the typed one only by case is not asked about: with
  the user `alice` in none of the rooms the app holds and a member
  `Alice` named `alice`, `/invite @alice` adds `Alice` at once, and the
  bar says `adding alice to #ops…`. User IDs that differ by case are
  different people to the server. (2) The question does not mark an ID
  that only looks like the typed one: `add alice (@aIice) to #ops? y/N`
  (a capital I) has no `[≈]`, and two long IDs that differ after 20
  cells are cut to the same text.
- **Where seen:** the code review of the fix that added the question
  (docs/briefs/fix-typed-id-name-question.md), 2026-12-21; not seen in
  use.
- **Severity:** medium: needs someone in a shared room with an ID made
  to look like another user's and that ID as their name; for a private
  room it lets them in until `/remove`.
- **Fix:** the user decides, since the brief's F1 and F4 chose both
  texts: ask whenever the ID found is not exactly the argument, and mark
  the ID in the question when `sanitize.Key` gives it and the argument
  the same key, with a cut that shows where two long IDs differ. Then
  through the fix lane, with a failing test for each. `idWords`, which
  adds the mark, also draws `[≈]` with `--ascii`, where docs/DESIGN.md
  §4.3 has `[~=]`: change it there too.

## Before the first release

The first release waits for a real UX: 0.1.0, once M2 is done and
apron-tui is a chat client used day to day in rex (the user's call; there
is no earlier release of `login` and `tail` alone). Later versions follow
M3, M4, and M5. The name comes first because the release depends on it.
The rules for how one version reads another's files are in docs/DESIGN.md
§7.7.

### Name the binary (the user decides)

- **Kind:** chore
- **What:** `apron-tui` works but is long to type in rex on a phone and is
  generic. The name is baked into the binary, the module path, the config
  and state folders, the Homebrew formula and apt package, the `agent`
  string, and the OAuth `client_id`. Changing it after a release means
  migrating people's folders, so it is decided before the first release.
- **Candidates, checked 2026-12-02:**
  - `smock` (a work apron). Free in Homebrew core, Debian, and on PATH.
    Two small tools already install a `smock` command
    (`becheran/smock`, a Go mock generator; `broothie/smock`, from its own
    Homebrew tap). Drawback: developers read it as "s + mock", and a
    search for it finds mostly mocking libraries.
  - `pinny` (British slang for a pinafore). Free in Homebrew core, Debian,
    crates.io, PyPI, and on PATH; npm has an old UI library. One small,
    inactive CLI installs `pinny` (`koalalab-inc/pinny`, pins GitHub
    Actions). Searches well; fewer people know the word, and it can read
    as "pin".
  - `apron`: only if the Apron organization wants this to be the official
    client. Keeping `apron-tui` is also fine.
  - Ruled out: `pinafore` (a known Mastodon client), `apr` (Apache APR),
    `strings` (the Unix command).
- **Also decide:** the OAuth `client_id` (docs/DESIGN.md decision 11, now
  `io.github.laraande.apron-tui`). It names the GitHub owner, so it would be
  wrong after a move to the Apron organization; pick one that survives the
  move, after reading what the spec asks of `client_id`.
- **Done when:** the user picks a name, and one rename PR changes the
  binary (`cmd/<name>`), the module path (after the user renames the
  GitHub repository), the folders (`~/.config/<name>`,
  `~/.local/state/<name>`; no migration before a release), the `agent`
  string, the `client_id`, and every doc (README, CLAUDE.md, DESIGN,
  CONFORMANCE, NOTES, and decision 11 in `docs/reviews/decisions.md`,
  which fixes both the `client_id` and the `agent`), with the conformance
  run green. Before switching, run `apron-tui logout` for each server (or
  delete the old state folder), so no valid token is left behind in a
  folder nothing reads.

### Release workflow and 0.1.0

- **Kind:** chore
- **What:** there are no tags and no release workflow. CI already
  cross-builds linux/darwin × amd64/arm64 with the commit as the version.
- **Proposal:** a workflow that, on a `v*` tag, builds the four binaries
  with the tag as `main.version` and attaches them, with checksums, to a
  GitHub release, and a Homebrew tap; apt stays after M5. Checksums only
  catch corruption, so the binaries also get build provenance
  (`actions/attest-build-provenance`, pinned by SHA; checked with
  `gh attestation verify`); only the release job has `contents: write`;
  the tap's formula pins each binary's sha256. It lands early enough to
  be tried before the release that matters.
- **When:** after the name is chosen.
- **Done when:** `v0.1.0` is tagged, the release has the four binaries
  and checksums, and the Pi and the Mac install it from the release and the
  tap, with README saying how.

### Our glyphs with `RUNEWIDTH_EASTASIAN`

- **Kind:** enhancement
- **What:** with `RUNEWIDTH_EASTASIAN=1` (East Asian Ambiguous as wide,
  read by Bubble Tea and by the client's width table alike), the rule and
  box glyphs (`─`, `│`, `┼`, `▏`, `…`, `›`, `·`) are 2 cells, and rows
  built with them (the rules, the help box, the render tables and gutter)
  are wider than the screen. The renderer counted them so before the
  width table changed too; the goldens show it now. A known limit, not
  a bug: the variable is measured, never answered, and the fix is new
  support for it.
- **Proposal:** use the ASCII glyphs when the variable is set, as
  `--ascii` does.
- **When:** before the first release.
- **Done when:** the UI and render goldens pass with the variable set.

### The release archives carry the third-party notices

- **Kind:** chore
- **What:** `internal/ui/gemoji/emoji.json` is gemoji's emoji table (MIT,
  v4.1.0), embedded in the binary; its licence asks that the notice
  travel with copies. A release archive holds the binary and
  `LICENSE`, so the notice at `internal/ui/gemoji/LICENSE` is not in
  it.
- **Proposal:** the release workflow adds the third-party notices
  (gemoji's, and any later one) to each archive, say as
  `THIRD-PARTY-NOTICES`, and README's License section points to it.
- **When:** with the release workflow, before the first release.
- **Done when:** each release archive holds gemoji's notice, checked on
  the four archives of a tagged release.

## Any time (small, independent of the milestones)

### Reconnect soon after the network comes back

- **Kind:** enhancement
- **What:** after an outage, the backoff (full jitter, capped at 60 s)
  can leave `tail` waiting 20–40 s after the network is back; seen in rex
  with wifi off and on, 2026-12-02 (docs/DESIGN.md §5.5).
- **Proposal:** watch the OS for a network change (Linux netlink route
  and address events on the Pi; the macOS path monitor) and end the current
  backoff wait at once, as `ReconnectNow` does, when an interface comes up
  or the default route changes.
- **Why later:** the user chose to keep the backoff as it is for now; the
  watch needs per-OS code, cgo-free on both.
- **Done when:** with wifi off for two minutes and on again, `tail`
  reconnects within a few seconds on the Pi and on the Mac.

### Prune unused entries of the tail file

- **Kind:** enhancement
- **What:** `tail --resume` keeps positions per `user_id` in
  `tail-<name>.json`. An invite token given without `--save` signs in as a
  new identity on every run, so each run adds an entry that is never read
  again (NOTES N68, "Limit"). Nothing resumes wrongly; the file only grows.
- **Proposal:** record when each entry was last used, and drop entries not
  used for 90 days when the file is written. The format change follows
  docs/DESIGN.md §7.7.
- **Why later:** the user chose to keep it a documented limit in M2.1d
  (2026-12-02); it needs a misuse to grow.
- **Done when:** an entry unused for 90 days goes at the next write, with a
  test on a fake clock.

### One key reader and a step table for the sign-in

- **Kind:** chore
- **What:** during a sign-in (`login`, and the UI's sign-in, in
  `cmd/apron-tui/signin.go`, `login.go`, `schemes.go`) the keys are read
  by several readers, each started and stopped around one wait (the
  guards around each server call, the replace question and the drain
  before it, the token-lock wait, the early stop before the store), each
  with its own rule for `Ctrl+C`, `Ctrl+D` and `Esc`, passing what it saw
  on through flags (`keyCancel`, `guardCancel`, `replaceCancel`); and a
  `SIGINT` takes another path through `ctx`. fix/login-replace-ctrl-c
  (#486) fixed a dozen bugs at the seams between them, each found by the
  review of the fix before it: a key at a handover, a repeat key after a
  late one, a signal and a key deciding differently, a wait no reader
  covered. Left for this rewrite, from #486's last re-check: a `SIGINT`
  in the token-lock wait with a token that is the only copy prints the
  saving line, then the replace question ends at once as a no (a key
  there shows the question); with `--register` a repeat key after a kept
  sign-in is read at the lock wait (token saved, then cancelled) where
  plain `login` drops it; a cancel key in the instant between the
  question's drain and its prompt read answers it; and `"\x03\x03"` in
  one read counts as one press.
- **Proposal:** one reader for the whole sign-in, and the sign-in's step
  held in one place (connecting, a prompt, waiting for the server, the
  server done, saving a token that is the only copy, the replace
  question, done). A cancel key and a `SIGINT` become one event; one
  table maps step × event to what happens (cancel the step, say it is
  kept, say it is being saved and wait, answer the prompt, ignore), and
  prompts take their keys from the reader. Start with a short design
  note listing the table, with every rule #486's brief
  (`docs/briefs/fix-login-replace-ctrl-c.md`, F1 to F9) and NOTES N54,
  N55 and N59 decided, for the user to check.
- **First step:** the flow moves to a package of its own (the
  2026-12-20 repo health review, docs/health/2026-12-20-m3.4.md, #5):
  `pageSignIn` and its methods leave `cmd/apron-tui` (`signin.go`,
  `login.go`, `schemes.go`, about 2,400 lines) for
  `internal/signin` *(planned)*, moves only, so `cmd` keeps the flags
  and the UI's adapter (`signin_ui.go`); the cmd tests that drive
  `loginEnv` move with it, and the archtest rule that only `out` prints
  server data covers the new package. Then the rewrite happens there, with the
  paste-input loop of the 2026-12-10 review's #3 (the "First" of
  "Browser settings for the sign-in from inside the UI") inside it.
  DESIGN §2's `internal/auth` row follows the move, and CLAUDE.md's
  Layout line with the user's agreement.
- **Why later:** the user chose it on 2026-12-20, to land #486 first; it
  rewrites the sign-in's key handling (about 400 to 600 lines) on the
  path conformance checks.
- **Done when:** the flow is in `internal/signin` *(planned)*, the
  sign-in has one key reader, a table test covers every step × event
  cell, #486's tests pass unchanged, `make conform` passes in both
  modes, and the M2.3d hand check (the in-UI sign-in) passes.

### End-to-end sign-in tests with a browser

- **Kind:** chore
- **What:** the passkey paths of `login` (sign-in, `--register`, additions
  with N59's passkey sign-in first) are checked against fakeserver and by
  hand in a real browser. Nothing drives the real server's page.
- **Proposal:** an opt-in test (build tag, like `integration`) that starts
  a local aprond, runs `apron-tui login`, opens the printed link in
  headless Chrome with a virtual authenticator (Chrome DevTools'
  WebAuthn domain), and lets the redirect reach the loopback listener.
  chromedp keeps it in Go; Playwright is the alternative if a separate
  test project is wanted. Either needs Chrome on the CI runner.
- **Why later:** the user asked for it, 2026-12-02, after hand checks with
  several look-alike "localhost" passkeys in 1Password.
- **Done when:** the opt-in test covers a new account, a sign-in, and both
  N59 addition paths, and CI runs it (or the PR says why not yet).

### tmux as a tested terminal

- **Kind:** chore
- **What:** apron-tui is designed to work inside tmux (DESIGN §8.2 `Esc`
  delay, §8.3 keys that always arrive, §4.5 focus and recent input, §8.11
  `notify_passthrough = "tmux"`), but tmux is not one of the tested
  terminals in `docs/TERMINALS.md`.
- **Proposal:** a `keys --record` recording of tmux inside rex (the
  first pick was Ghostty, which waits until after M5: "Ghostty
  compatibility"),
  replayed in CI; a hand check of OSC 52 copy (`set-clipboard`), focus
  events (`focus-events`), extended keys (`extended-keys`), mouse, and
  notifications; README setup lines for those options; possibly detect
  `$TMUX` to wrap notifications without the setting.
- **Why later:** agreed 2026-12-03: rex comes first; tmux stays designed
  for but untested until then.
- **Done when:** the recording is in CI, TERMINALS.md lists tmux, and the
  README names the tmux options.

### Gutter style as a setting

- **Kind:** enhancement
- **What:** the message gutter is a dim `▏` (ASCII `:`), fixed in
  `internal/render` (M2.2a).
- **Proposal:** a config option for the gutter glyph (and maybe its style),
  checked so that it stays different from the block quote mark `│` (S-M3).
- **Why later:** the user chose the thin bar for M2.2a and wants to revisit
  it as configuration once the pane is in use (2026-12-03).
- **Done when:** the option is in `config.toml`, README, and a golden test.

### A blank row between the messages of a group

- **Kind:** enhancement
- **What:** a group (one author, each message within 5 minutes of the
  first) has a blank row between groups and none between its messages
  (the M2.2d mockup, docs/DESIGN.md §8.1). Two plain messages in a row
  then read as one paragraph: a paragraph break inside a message is a
  blank row that keeps the gutter, and between messages there is no row
  at all. A reply's `↪` quote and a reactions row mark some boundaries;
  for plain messages only selection mode's `▶` shows where each starts.
  The web client leaves a small gap between the messages of a group
  (seen 2026-12-09).
- **Proposal:** a blank row between the messages of a group, as between
  groups but with no header, so a group reads as the web client's. The
  row has no gutter, while a paragraph break keeps it, so two messages
  never look like one message with two paragraphs. It costs a row per
  message, so consider a compact setting that keeps today's layout for
  the phone; decide it with the mockup. The user chose this over a
  different gutter mark on each message's first line, or its time at
  the end of that line (2026-12-09). The change is in the pane's layout:
  `layoutItems` adds the row and `itemRows` counts it, since
  `layoutStart` and `layoutAround` (selection mode's scrolling) size
  their windows from `itemRows`.
- **Why later:** a UX improvement found in use, after the M2.2d mockup
  chose no gap; the M2.3 slices it waited for are done (#149), so it
  waits for the user to pick when. Mockup first, as a new file
  (the M2.2d mockup is merged and stays as it is).
- **Done when:** the messages of a group are a blank row apart, without
  the gutter, in the pane and selection goldens (phone width included),
  with one golden holding a two-paragraph message beside two messages of
  one group; a test checks that `itemRows` matches the rows `layoutItems`
  adds for each item, inside a group too (and with the compact setting
  on and off, if chosen); DESIGN §8.1 says so; and the setting, if
  chosen, is in `config.toml`, README, the Preferences overlay and the
  starter `config.toml` (DESIGN §8.14).

### Markdown over 8 KiB, formatted

- **Kind:** enhancement
- **What:** `internal/render` shows markdown over 8 KiB as plain text, since
  goldmark's parse time grows with the square of some hostile inputs (DESIGN
  §10.1). A long bot report loses its formatting.
- **Proposal:** parse the block structure first, then each paragraph and
  table cell on its own when it is at most 8 KiB (longer ones as plain text),
  with at most 16 nested container marks per line, and the reference
  definitions carried from the first pass. Possibly report the quadratic
  cases to goldmark (with the user's OK on the text).
- **Why later:** chosen 2026-12-03 for M2.2a: the simple cap first.
- **Done when:** a 256 KiB message of hostile shapes renders in linear time
  (a work-bound test) and long messages keep their formatting.

### Width of Thai and Indic clusters, and the other terminals

- **Kind:** enhancement
- **What:** the client's width table (the renderer's, docs/DESIGN.md
  §9.1) counts some clusters of Thai, Lao and Indic scripts one cell
  narrower than rex draws them, with or without Unicode mode 2027:
  `กำ` is 1 to the table and 2 in rex, `क्ष` 1 and 2, `नमस्ते` 3 and 4
  (docs/TERMINALS.md). A row holding one is then wider on screen than
  the layout made it and can move a rule. Without the mode, the
  stand-ins keep rows aligned by dropping letters (`สำ` as `ส`).
  Ghostty, Terminal.app and LXTerminal are not measured yet, for these
  or for the emoji of the table there. A known limit, not a bug: the
  width table does what it was built to do, and the fix is new width
  support for these scripts.
- **Proposal:** measure them with the script in docs/TERMINALS.md. Then
  choose: stand-ins for these clusters in every mode (rows aligned,
  letters dropped), or a width table that follows the terminal (the
  renderer's would still disagree), or accept it for these scripts.
- **When:** any time (M2.2d, which it waited for, is done); Ghostty's
  measurement waits for "Ghostty compatibility" (after M5).
- **Done when:** rex and Terminal.app are measured and the choice is
  pinned by a test (Ghostty's and LXTerminal's measurements go with
  "Ghostty compatibility" and "LXTerminal compatibility").

### Room order in the sidebar

- **Kind:** enhancement
- **What:** the sidebar lists servers in config order, and each server's
  rooms alphabetically, threads alphabetically under their room (M2.2c).
  The numbers `1`–`9` follow that order. Nothing else orders rooms yet.
- **What the protocol offers today (v11):** `room_list` lists rooms "most
  recently active first" (spec 4.2.1), but later updates carry no
  position; there is no favorite, pin, or room order, for a user or for a
  server. Mutes (spec 4.5.3) are the only private per-user room state.
  User `ext` (spec 4.13) is sent to everyone who shares a room, so it
  cannot hold a private list of rooms.
- **Proposal:** refine the order from how it is used, for example: pinned
  rooms first, muted rooms last, or the server's activity order frozen at
  start. Then, as the protocol, servers, or an extension allow it, take
  an order or favorites from the server, so that they follow the user
  across devices and clients (a private per-account store would do; an
  `upstream` row in NOTES.md, raised with shazow only with the user's
  approval of the text).
- **Why later:** the user chose alphabetical to start, during the M2.2c
  mockup review (2026-12-04), to refine with feedback and with later
  protocol, server, or extension support.
- **Done when:** the agreed order is in DESIGN §8.4 with a golden test;
  any local state follows DESIGN §7.7; README says how to change it.

### Rooms you have not joined, in the sidebar

- **Kind:** feature
- **What:** the sidebar lists joined rooms only (DESIGN §8.4). The web
  client also lists, under "Other Rooms", the rooms you can see but have
  not joined, each with its member count. apron-tui reaches them only
  through `Ctrl+K` and `/join` (M3.1d).
- **Proposal:** a collapsed "Other rooms" heading under each server's
  rooms. The sidebar cursor (M2.2d4) opens it with `Enter`; each room
  shows its member count (`member_count`, or the length of `members`,
  spec 4.2.1). The list comes from `room_list {filter:"not_joined"}`
  (spec 4.2.1), asked when the heading is opened, not at every start.
  `Enter` on a room joins it, as in the switcher (never because the
  cursor passed it, A.4). Unjoined rooms take no number. Sections like
  the web client's "Rooms" and "Private" may come with it; that, and
  whether it belongs with "Room order in the sidebar" above, is decided
  on the item's mockup.
- **Why later:** raised by the user on the M2.2d4 mockup (2026-12-04);
  the not-joined listing and joining it needed came with M3.1d (#384,
  #399, #412), so it waits only to be picked, mockup first.
- **Done when:** the heading, its rooms, and joining from it are in DESIGN
  §8.4 with goldens; a server without `rooms` shows no heading; the help
  lists its keys.

### Key profiles: readline/Emacs and vim

- **Kind:** feature
- **What:** the default bindings (docs/DESIGN.md §8.3) take keys that
  readline and Emacs users type without thinking: `Ctrl+K` (switcher;
  readline: delete to the end of the line), `Ctrl+Y` (mouse; readline:
  paste what was deleted), `Ctrl+U`, `Ctrl+H`, `Ctrl+T`. `Ctrl+A`,
  `Ctrl+E`, `Ctrl+W` and `Ctrl+G` (Emacs's cancel) are unbound. Bindings
  cannot be changed in the config yet (DESIGN §8.3 says they can: this
  item, or a smaller one before it, builds that, one binding at a time).
- **Proposal:** a named profile in the config, `keys = "default"`,
  `"emacs"` or `"vim"`, that sets the whole binding table at once: for
  `emacs`, readline editing in the input, `Ctrl+G` as a second `Esc` that
  only closes and cancels (rules 1 and 2 of the `Esc` rule, never entering
  selection mode), and the actions moved off those keys onto other keys
  or slash commands; for `vim`, today's table plus vim's habits in
  selection mode. A profile may also say whether the badge shows while
  typing (Emacs users expect no `INSERT` badge; asked on the M2.2b
  mockup, 2026-12-03). Single bindings in the config still override the
  profile.
- **Why later:** the user chose to backlog it during the M2.2b mockup
  review (2026-12-03). The default table (M2.2b, #47) and the input
  editing keys (M2.3, #116) it waited for are done; that choice alone
  holds it.
- **Done when:** each profile is a binding table that passes the binding
  table test (every action has a binding that always arrives) and the
  recording-script check; README lists the profiles; a profile is chosen
  in `config.toml`. With bindings in the config comes the `^H` notice of
  DESIGN §8.3: `Ctrl+H` bound to something else, and `^H` arrives for
  Backspace, says so once (moved here from slice M2.3a, 2026-12-08).

### Command palette

- **Kind:** feature
- **What:** a palette of named commands, opened with one key, filtered as
  you type, as in Obsidian and Textual. It makes the things done now and
  then reachable, and easy to find, without a key binding to learn. It is
  aware of context: it lists what makes sense in the current mode, room,
  and selection. Each command shows its key binding when it has one, so
  the palette also teaches the keys. (Early feedback on the M2.2c
  switcher mockup, 2026-12-04.)
- **Proposal:** build it on the switcher (M2.2c): the same box, the same
  matching and ranking, the same keys (`Enter` runs, `Esc` closes). Its
  rows come from the binding table (docs/DESIGN.md §8.3), so the palette,
  the help, and the keys never disagree; it lists only commands that work
  (as the help does, TestHelpListsWorkingBindings), and the slash commands
  once they exist (M3.x). Which key opens it, and whether the switcher and
  the palette are one box with a prefix (as `>` in some editors), is
  decided on a mockup.
- **Why later:** it pays off once there are commands to run: the slash
  commands are in (M3.1b, M3.1c); the actions on a selected message come
  with M3.5 to M3.10. The switcher it builds on is M2.2c.
- **Done when:** the palette lists the commands that work in the current
  context with their bindings, runs one on `Enter`, has golden tests like
  the switcher's, and README and the help list its key.

### Open a link in the browser of the device you are looking from

- **Kind:** feature
- **What:** in the `o` view (M3), `Enter` copies the URL through OSC 52,
  and starts a browser only when one is local (docs/DESIGN.md §9.3,
  §8.6). The view draws each URL from column 0 with mouse capture off, so
  ⌘-click in rex on the Mac may already open it (the M3 hand check
  tries it); a tap on the phone and a key that opens it are what is
  missing. rex 1.0.0 (Server & CLI) installs a `rex-open` command, and on
  a Linux server sets `BROWSER=rex-open` in new terminals unless
  `BROWSER` is already set (not on macOS servers; `REX_BROWSER=off` turns
  it off), so a program on the Pi opens a page in the browser of the Mac
  viewing it. Asked 2026-12-06, after a URL in the pane could not be
  clicked, and a double-click selected only part of it.
- **Proposal:** in the `o` view, `Enter` on a link with `CanOpen()` runs
  `$BROWSER` when it is set, in place of the local browser start (never
  both), with `Text()` as its one argument and no shell, as the local
  browser is started (S-L4); the OSC 52 copy stays. `Text()` of such a
  link starts with `http://` or `https://`, so it is never read as an
  option. A link without `CanOpen()` (another scheme, no host,
  `[suspicious link]`) is only copied, never opened. An Apron link (A.4)
  keeps its §9.3 rule: `Enter` offers to switch room, and it is not
  passed to `$BROWSER` (a `token` from message content never reaches a
  sign-in). The process gets no tty and does not block the UI; it is
  waited on in the background, and the status says it was started, then
  an error if it exits non-zero, without the URL. A terminal browser
  (`w3m`, `lynx`) in `BROWSER` would draw over the UI: whether it is
  refused or run with the UI suspended is decided then, as is which forms
  of `BROWSER` are read (one command; the colon-separated list; a `%s`,
  replaced inside one argument after splitting, never in a string a
  shell reads).
- **Why later:** it builds on `o` (M3); the user chose to wait for M3
  (2026-12-06).
- **Done when:** a test with a fake `BROWSER` gets exactly the URL as one
  argument, also a URL with `;`, `$(…)` or `'` in it; with `BROWSER` set,
  a `javascript:` or `file:` link, a `[suspicious link]`, a destination
  such as `--flag`, and an Apron link start nothing; with `BROWSER` unset,
  §9.3 is unchanged (the copy, and a local browser when there is one);
  with both, only `BROWSER` runs; README, DESIGN §9.3 (Opening) and the
  §8.6 `o` row say so; by hand in rex on the Pi, `o` and `Enter` open the
  page on the Mac, also one with `$(…)` in its query (`rex-open` is not
  ours).

### Clickable URLs in the pane (the user decides)

- **Kind:** feature
- **What:** in the message pane a long URL wraps behind the gutter
  (docs/DESIGN.md §8.5), so a terminal's link detection, such as
  ⌘-click in rex on the Mac or a tap in rex on iOS, gets a piece of it.
  A double-click selects one word, which ends at `/` and `:`. The
  client writes no OSC 8 hyperlinks (§9.1), because an OSC 8 link can
  show one text and go somewhere else.
- **Proposal:** write OSC 8 around the drawn URL of a link with
  `CanOpen()` only, where the visible text is exactly its `Text()`, so
  that what you see is where the link goes. In `text <url>`, only
  `<url>` is the link, never the text. A link without `CanOpen()`
  (another scheme, no host, `[suspicious link]`) gets none. Each wrapped
  piece carries the same link and an `id` from a counter of our own
  (never a message, room, or other server ID), closed before the gutter
  and opened again after it, so that a terminal treats the pieces as one
  link. The width code counts the sequences as zero cells. Terminal
  embeds are not touched: OSC 8 in embed output stays text and is never
  linked (§9.4).
- **Why later, and a decision:** it changes a security rule (§9.1, §9.3
  step 4, the §8.5 links row, and the UX-N-b and V-UX-9 rows), so the
  user decides, after using `o` (M3), which opens and copies links
  already. Each terminal of docs/TERMINALS.md is checked for how it
  handles OSC 8; one that does not handle it well is a reason for a
  setting, or for not doing this.
- **Done when:** goldens show a URL wrapped over three rows with one link
  `id`, a markdown link whose text differs from its URL linked only on
  `<url>`, and a `file:` link and a `[suspicious link]` with no link; a
  fuzz test shows that every OSC 8 target is the `Text()` of a link with
  `CanOpen()`, starts with `http://` or `https://`, holds only bytes
  0x21–0x7E, and equals its visible text; DESIGN §8.5, §9.1, §9.3 and the
  UX-N-b and V-UX-9 rows say the new rule; by hand in rex, ⌘-click and a
  phone tap on a wrapped URL open all of it.

### `apron-tui servers`: the server list on the command line

- **Kind:** feature
- **What:** a command that prints, for each server in `servers.toml`, what
  the UI's server panel shows at its top (docs/DESIGN.md §8.13): the
  address (without its query, which may carry a secret), whether an account is stored (scheme and `user_id`, never the
  token), and where its files are. Useful over SSH,
  and when the UI does not start.
- **Proposal:** offline (the files only). What the server says about
  itself (`title`, protocol version, capabilities) is already
  `apron-tui check`, moved forward on its own (the user, 2026-12-05): it
  connects without signing in, also to a server that is not listed, and
  follows the insecure-connection rule (N79). Output through
  `internal/out` and `sanitize`, like `tail`.
- **Why later:** the user chose it as an optional extra to the server
  panel (2026-12-04); the panel is merged (#254, with its top section in
  #269), so it is unblocked and waits to be picked.
- **Done when:** README lists the command; golden tests for one, several,
  and no servers, and an address with a query printed without it.

### Start on the defaults when `config.toml` does not load

- **Kind:** enhancement
- **What:** today a `config.toml` that does not load stops the UI at
  start, with the error. With the Preferences' `e` and `r` (M2.2h2), the
  UI could start on the defaults and open the Preferences on the error,
  so it is fixed in place.
- **Why later:** the user's call (2026-12-06, the M2.2h2 review): a
  typo should not put you on the defaults without your noticing, and
  the error at start is clear. Decide with a mockup of how the start
  says it.
- **Done when:** a test starts on a broken file and checks the defaults,
  the overlay and its error; README says what happens.

### Browser settings for the sign-in from inside the UI

- **Kind:** feature
- **What:** `config.toml` settings for what `apron-tui login` takes as
  `--no-browser` and `--callback-port`, so a sign-in started from inside
  the UI (M2.3d2) need not start a browser, and can listen on a fixed
  port for an SSH port forward.
- **Why later:** the user's call (2026-12-09, the M2.3d2 trial's
  review): the UI's sign-in takes `login`'s defaults for now (any free
  port, a browser when one is on this machine), and a browser on another
  device still works through the pasted redirect URL.
- **First:** one paste-input loop for both sign-in prompts (the
  2026-12-10 repo health review, #3): a `pasteInput` type (the
  `PasteReader`, the quiet timer, the keys channel, end of input and
  cancel) used by `(*pageSignIn).wait` and `(*pageSignIn).readToken`
  (schemes.go; not `tail`'s `readToken`), and one sign-in
  attempt as a function, so `wait` drops from cognitive complexity 70 to
  about 25. Its own commit, before the settings; sign-in paths, so the
  conformance run, and `FuzzPasteReader` for the reader.
- **Done when:** both settings are read and passed to the UI's
  sign-in, with tests; README lists them.

### A schema for `config.toml`, for editors

- **Kind:** feature
- **What:** a `#:schema <url>` line at the top of the starter
  `config.toml` (M2.2h6), and a JSON Schema at that URL on Pages, built
  from the same settings table as the file and the Preferences. Editors
  with the Taplo TOML language server (VS Code's Even Better TOML,
  Helix, Zed) then complete the keys, show what each does, and flag a
  wrong value or a typo as you type.
- **Why later:** the user wants it (2026-12-06, the M2.2h6 review), but
  it is its own piece: generating the schema, publishing it per version,
  and a test that the schema and the table agree. The URL should name
  the build's version once releases are tagged, so an older build's
  file is checked against the settings it knows.
- **Done when:** the starter file has the line, the schema is on Pages,
  a test checks it against the table, and an editor with Taplo
  completes and checks `config.toml` (checked by hand, in the PR).

### `apron-tui config init --print`

- **Kind:** enhancement
- **What:** write the starter `config.toml` to standard output, so it
  can be compared with your file after an upgrade (`apron-tui config
  init --print | diff - ~/.config/apron-tui/config.toml`) or put in a
  dotfiles repository.
- **Why later:** the user's call (2026-12-06, the M2.2h6 review): F2
  already lists every setting the running build knows.
- **Done when:** `--print` writes the template and touches no file, with
  a test; README's `apron-tui config` section has it.

### Change settings on the Preferences screen (the user decides)

- **Kind:** feature
- **What:** slice h4 of M2.2, deferred by the user: change a setting in
  the Preferences overlay itself, and write it to `config.toml`, keeping
  the file's comments and unknown keys. Today Preferences shows each
  setting, `e` opens the file in the editor and `r` applies it (M2.2h2).
- **Why later:** docs/DESIGN.md §7.1 says the program never rewrites
  `config.toml` (it may only create it, M2.2h6), and a write can lose a
  hand edit made meanwhile. To be decided once h2's `e` and `r` have
  been in use (the user's call, in the M2.2h slice list).
- **Done when:** decided with the user, with a mockup; if built, DESIGN
  §7.1 changes, and tests show a write keeps comments and unknown keys
  and refuses a file changed since it was read.

### Memory limits: settings, and seeing them work

- **Kind:** feature
- **What:** the store's memory limits are the `store.Limits` struct, set
  in code (`store.DefaultLimits`; docs/DESIGN.md §4.6): no setting
  changes them, and `input_history_mib` is the one limit with a config
  key. And the only way to see the limits act is
  `tail --debug`: its debug.log has an `evicted` line when records are
  trimmed and a `memory budget` line when the store stays over its
  budget. The UI shows neither. (Asked during the M2.2d hand checks,
  2026-12-04.)
- **Proposal:** a `[limits]` table in `config.toml` for the byte budget
  and the per-room counts, each checked against a floor and a ceiling so
  that a typo cannot make the store unusable; the UI's log (M2.4, with
  the server panel) carries the same two lines as `tail --debug`, and
  the server panel shows the store's size against its budget.
- **Why later:** the defaults are sized for the Pi and nobody has hit
  them; the UI log and the server panel it would use are in place
  (#254), so nothing blocks it.
- **Done when:** README lists the settings and their bounds; config tests
  for each setting, a value out of bounds, and a missing table (the
  defaults); a test that an eviction reaches the UI log.

### Named steps in four long functions

- **Kind:** chore
- **What:** from the 2026-12-10 repo health review (#5): four functions
  long because decisions piled up, not because the spec branches. Give
  each named steps at the occasion named beside it ("when it is next
  changed" did not hold: `prefsRows` changed in #296 and #370, `table`
  in #418, without the split):
  - `(*Shell).prefsRows` (prefs.go, cognitive complexity 103): the
    `setting` closure a method, and the file and change lines at the
    top one step; with "Change settings on the Preferences screen (the
    user decides)" (above), and not before.
  - `(*mdRenderer).table` (markdown.go, 57): collect the cells, the
    narrow fallback, the grid; in its own PR, any time: no planned
    slice changes how tables render.
  - `(*Shell).roomEvent` (rooms.go, 63): done in M2.4d, the long cases
    (`RoomsListed`, `SignedIn`, `StateChanged`) a method each; since
    `(*Shell).event` became one switch (2026-12-15), they are its
    `rooms…` steps in rooms.go and `roomEvent` is gone.
  - `(*Store).applyDelivery` (room.go, 56): the members block moved to
    `applyMembers`; with M4's member list.
- **Why later:** `prefsRows` and `applyDelivery` are due with the
  change that reshapes them, so the refactor is reviewed with a reason
  to read the code; `table` is small enough to review on its own.
- **Done when:** each of the four is split, its goldens or property
  tests unchanged; the item goes when the last one is.

### Wrap the input at word breaks

- **Kind:** enhancement
- **What:** a long line in the input breaks at the last cell that fits,
  so a word is split across two rows ("na" / "vigate"), while messages
  in the pane break where `render`'s word wrap allows (`wordWrap`,
  `internal/render/wrap.go`). Seen by the user, 2026-12-11, in a room
  on a friend's apron-go/11 server; it is how `inputLayout`
  (`internal/ui/input.go`) works on `main`. Low impact: only how the
  draft looks; the text sent and the cursor are right.
- **Proposal:** break the input where the pane would, by sharing
  `render`'s break rule (or saying why the input differs); split a word
  only when it is wider than the row. The space at a break stays on the
  row before it, drawn when it fits and hanging past the edge undrawn
  otherwise, so every rune of the draft still has a row (the cursor and
  the paste dimming, `dimRange`, rely on that). The layout stays one
  linear pass: it runs on every keystroke, over drafts up to `maxDraft`.
- **Why later:** an enhancement, not in a slice; small. Through the fix
  lane (`internal/ui`): its fix brief's red test is the first Done-when
  test below, a long word moving whole to the next row.
- **Done when:** tests show a long word moving whole to the next row, a
  word wider than the row still split, the cursor at the right row and
  column before, on and after the space at a break, and paste dimming
  across a break; a work-bound test lays out a `maxDraft` draft with and
  without spaces in one pass; and DESIGN's input section says the draft
  wraps at word breaks.

### The held hint while not connected (the user decides)

- **Kind:** enhancement
- **What:** brief M2.4b's B9 puts the held hint (`unread messages above
  are not loaded · /read marks this room read`) in the status bar while
  the room in view is held back (N120), in the place of the state and
  the server's name, and lists a status message and `away`/`idle` as
  what takes its place. It does not say what happens when the server is
  not connected meanwhile; a room can stay held for long, so the hint
  hid `reconnecting in 5s · <server> · <reason>`, which under the
  sidebar width shows nowhere else. Found by the M2.4b code review (C2).
- **Interim (M2.4b), the user's answer for now (2026-12-12, brief
  M2.4b's B13):** (a). The hint shows only while the server is live,
  and not during the minute of `reconnected` (slice M2.4d, B12); while
  it is not connected the status bar shows its state, name and reason,
  not the hint (`heldHint`, `TestHeldHintGivesWayToState`).
- **Options:** (a) keep the interim; (b) show the hint after the state
  and name, cut first; (c) show it in the hints' slot on the right.
- **Done when:** the user picks one; DESIGN §4.5 and the test follow.

### Follow-ups from `/add-server` (#149)

- **Kind:** chore
- **What:** #149's reviews left four small items. The spec one, the
  `already listed` text, is fixed (fix-already-listed-host); these
  three are left:
  - NOTES N116 has no sentence that a link's `server=` must ask before
    it adds a server.
  - The `Ctrl+J` guard in `confirmKey` and its test
    `TestAddServerCRLFDoesNotAnswer` never run as meant: since #145
    every question that Return opens ignores keys for its first 500 ms,
    so the test reaches the guard only with an impossible timing.
  - `/add-server` refuses a pasted invite link
    (`https://link.apron.chat/#server=…`, `apron:?server=…`) as "not an
    address".
- **Proposal:** the N116 sentence; the guard and its test dropped,
  with a `\r\n` case in `TestN79_AddServerQuestionsSettle`. The
  invite link goes with the link work (M3 `o`), as #149 decided; split
  it into its own entry then.
- **Why later:** no M2.4 slice took it; it waits to be picked.
- **Done when:** N116 has the sentence, the guard and its test are
  gone with the `\r\n` case in their place, and the invite link is
  built or has its own entry.

### Property tests for the wrap helpers

- **Kind:** chore
- **What:** the helpers that wrap text to a width have example tests
  only: `wrapWords` (`internal/config/settings.go`); the `internal/ui`
  ones have theirs (`TestWrapWordsProperty`). #172 found a word longer
  than the width pushing a line past it in one such helper. The
  renderer's wrap is covered: `FuzzBody` checks each line's width.
- **Proposal:** one property test per helper, over random text and
  widths: no line wider than the width, except what its doc comment
  allows (a long word alone on its line), with long words, the smallest
  width it takes and wide runes among the inputs (docs/review/STANDARDS.md,
  "Go"). A helper the test breaks gets its fix in the same PR, with the
  failing case as a table test.
- **Why later:** no overflow is known in them today; new helpers get
  the test as they are written (docs/review/STANDARDS.md, "Go"), so these can wait for
  the slice or fix that next changes their file.
- **Done when:** each helper listed has a property test that passes.

### Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`, `S` and `M`

- **Kind:** chore
- **What:** `i` (back to the input from selection mode, docs/DESIGN.md
  §8.2) is in the binding table since M2.2b, but the terminals were
  recorded before the script asked for it. The script has the step
  (`text3`, "Type these 2 keys: 4i") as not required, and the binding
  table test assumes `i` arrives (`assumedKeys` in
  `internal/ui/bindings_test.go`): it is a plain ASCII letter, like `j`
  and `k`, which every recording delivers. `h` and `l` (the sidebar
  cursor, M2.2d4) are the same: step `text4`, "Type these 3 keys: 5hl";
  and `,` (the Preferences, M2.2h1): step `text5`, "Type these 2 keys:
  6,"; `p` (the pause in the Preferences, M2.2h3): step `text6`,
  "Type these 2 keys: 7p"; `s` (your status on a server's heading,
  M2.2h5): step `text7`, "Type these 2 keys: 8s"; and `S` (the server
  panel, M2.4e1) and `M` (the move's picker, M3.5a4): step `text8`,
  "Type these 3 keys: 9SM". The new extras
  `F2` and `F3` have their steps `f2` and `f3` too.
- **Proposal:** record rex (macOS app), Ghostty and Terminal.app again with
  `apron-tui keys --record`, then make the step required and remove `i`
  from `assumedKeys`. While at it, check every binding of the table
  against the new recordings. Ghostty's recording waits for "Ghostty
  compatibility" (After M5); the others can be recorded before it.
  LXTerminal is deferred indefinitely (the user, 2026-12-15); its
  compatibility entry records it with these steps when it is picked.
- **Why later:** the user chose to be optimistic about `i` in M2.2b
  (2026-12-03) rather than block the slice on new recordings.
- **Done when:** the recordings in `internal/ui/testdata/terminals/` have
  the steps, they are required, `assumedKeys` is empty, and
  docs/TERMINALS.md is regenerated.

### `tail` shows recorded names, not the kept ones

- **Kind:** enhancement
- **What:** `apron-tui tail` shows each author from the message's
  recorded `from` (`cmd/apron-tui/tail.go`), while the UI now shows the
  name from the user object the client keeps for every user (spec
  3.3.1: show each field from the kept object, the recorded one as the
  fallback). A renamed user's old and new messages show under different
  names in `tail`.
- **Why later:** found in the code review of M2.4f1 (2026-12-14, finding
  C6); the slice covered the message pane only, and `tail` needs the
  kept names passed from the session.
- **Done when:** `tail` prints each author from the kept user object,
  with the recorded `from` as the fallback, and a test covers a rename.

### Taps in the room switcher

- **Kind:** enhancement
- **What:** a tap on a row of the room switcher (`Ctrl+K`) goes to that
  room, as `Enter` on it does; the wheel moves the switcher's selection.
  Today taps and the wheel do nothing while the switcher is open (slice
  M2.4g, docs/briefs/M2.4g.md, B7), as in the help, Preferences and the
  history popup. The completion popup (slice M3.1c1) takes none either
  (the user, 2026-12-17): a tap on one of its rows chooses it as
  `Enter` does, and the wheel moves its `▶`, with the same hit test.
- **Why later:** out of scope for M2.4g, which took the taps on the
  sidebar, the pane and the input (2026-12-14). Under 60 columns there
  is no sidebar, so on the phone the switcher is the only way to tap a
  room.
- **Proposal:** a hit test from the switcher's drawn rows, as the
  sidebar's reads the rows it draws (DESIGN §8.1: no second layout).
- **Done when:** a tap on a switcher row switches to its room and keeps
  the mode the switcher came from, a tap on a completion popup row
  chooses it, the wheel moves the selection of each, and tests at 100,
  72 and 44 columns pin both.

### A tap in the input puts the cursor at the tapped column

- **Kind:** enhancement
- **What:** a tap on a draft's text moves the input's cursor to the
  tapped column and row. Today a tap on the input only goes back to it
  (slice M2.4g), and the cursor stays where it was.
- **Why later:** out of scope for M2.4g (2026-12-14). A draft's wrapped
  rows, wide characters and the rows out of view make the column a
  mapping of its own.
- **Proposal:** map the cell through the rows the input draws
  (`inputLines`), never a second wrap; a tap past a row's end puts the
  cursor at its end.
- **Done when:** a tap on any visible row of a draft, wrapped or with
  wide characters, puts the cursor at the tapped place, pinned by tests.

### Outbox writes in the UI and their results

- **Kind:** chore
- **What:** what the outbox refactor (its own PR, before M3.1b) left to
  the first slices whose writes are not posts, found by its code and spec
  reviews, 2026-12-16. Done: `command` (M3.1b2) and `me {name}` (M3.1b3),
  each filed by `Method` with its own row or words and its result
  reaching the UI; join, leave and the room writes, routed by kind with
  their results (M3.1d, M3.2; `ui/outbox.go`); the edit's save, its
  `saving…` and failure rows, and `changed meanwhile` offering `e` and
  `x` but no `R` (M3.5a2, #504). Left:
  - The delete and move saves' rows and words (M3.5a3, a4).
  - `command`'s result can carry `embeds` with write URLs (spec 4.1):
    its body is not read yet (M4's uploads).
  - A write that sets state waiting on its room's failed recovery
    (N143, decided 2026-12-16: it waits) shows a plain waiting row;
    the row says why it waits.
- **When:** each with the slice named beside it; the N143 row with the
  next slice that changes the outbox rows.
- **Done when:** the delete and move saves have their rows, `command`'s
  result reaches the upload slice, and a write waiting on a failed
  recovery says so, each with a test.

### Import rules per package

- **Kind:** chore
- **What:** the M2 design review's decision 7 (docs/reviews/design-m2.md,
  D-m1, accepted 2026-12-15): correct DESIGN §2's diagram to the real
  imports (`client` does not import `persist`; `auth` imports `persist`
  only; `notify` imports nothing of the module; what `ui` and
  `cmd/apron-tui` import), and give archtest one allow-list per package
  that mirrors it, so a new import is a decision. Today
  `internal/archtest/imports_test.go` checks `out`, `config`, `persist`,
  `auth`, `notify` and `render`, not `store`, `client`, `debuglog` or
  `ui`, nor that only `cmd` imports `out` and `debuglog`, nor that `ui`
  never touches a `proto.Conn`.
- **Why later:** no import breaks a rule today; due before M3 adds
  packages (`vtembed`, `livetext` in M4 at the latest).
- **Done when:** the diagram matches `go list`, and the test fails on an
  import a package's list does not hold.

### Tests the M2 code review found missing

- **Kind:** chore
- **What:** tests for branches that have none, from the M2 code review
  (2026-12-15); each names the code it pins:
  - `client`: a long `retry_after` wait (`t.delay`) cleared at a
    disconnect and at an identity change (live.go, identity.go); the
    N4 expiry in `outboxIdentity` (outboxidentity.go; A, then B, then A
    past the resend window: `Failed{Expired}`, no second write) and
    `DiscardSend` of a
    post being sent (outbox.go); a page load whose segment goes during
    its short `retry_after` wait (`loadWait`, paging.go);
  - `persist`: `TryLock`'s retry when the lock file is removed or
    replaced between open and lock, the logout race it exists for
    (private.go);
  - `debuglog`: `FuzzRedact` checks only that the output is one line of
    JSON; it should check that every token, code, code_verifier,
    credential, write_url and state value comes out `[redacted]`, with
    nested arrays and escaped forms among the seeds;
  - `render`: the STANDARDS wrap property test for `Reactions`
    (parts.go); `FuzzBody` never sets `Edited`, a label, `Notice` or
    `Deleted`, so `addEdited`, the label lines and the tombstone are
    checked only in goldens at width 40;
  - `proto`: `FuzzMessageRoundTrip` decodes strictly, so the promise
    that `Body`'s unknown members are written back unchanged is never
    tried on leniently decoded bytes, and it fails there (a lone
    surrogate in an unknown member does not marshal);
  - `cmd`: `logout`'s lock race (a sign-in takes the lock after the
    busy check) and its `servers.toml` failure after the token went.
- **Why later:** no failure today; each pins a branch a later change
  could break without a test noticing.
- **Done when:** each is in and passes; for `proto`, `Body`'s comment
  says what happens to such a member: an edit writes a body back since
  M3.5a1 (#494), and `readSnap` (`internal/client/saves.go`) builds no
  save from a body that does not encode again.

### Small cleanups from the M2 code review

- **Kind:** chore
- **What:** comments that mislead and code with no caller, from the M2
  code review (2026-12-15):
  - `proto.Call.Done` has no caller (internal/proto/conn.go): remove it,
    or use it in `Wait` and `Result`;
  - two decoders decide whether a room is a thread
    (`loop.isThread` in client/track.go and `sessionState.parent` in
    bell.go), against the STANDARDS rule on one shared helper: one
    calls the other;
  - `loop.store`'s comment (client/loop.go) says it is set once the
    first server frame came; from the second connection on it is set
    from the start;
  - track.go's header still says it holds the buffers and `Recover`
    (live.go and recover.go since the split), and doc.go says the probe
    only logs its reply, but `probeResult` applies it;
  - debuglog's `ensure` comment says it is nil for `Open`, which is
    never so, and `Open` has only test callers;
  - notify's package doc says the bell comes with M4; bell.go holds it
    and its rate limit;
  - render's `hold` comment gives a bound on its input that the raw
    text can pass (up to twice `MaxMarkdownBytes` with `\r\n`); the
    conclusion still holds today.
- **Why later:** none changes behavior; each is cheapest with the next
  PR that touches its file.
- **Done when:** each is fixed, or dropped with a reason; the entry
  goes when the last one is.

### The `/` list's rows with their hints and their own texts

- **Kind:** enhancement
- **What:** the completion popup's `/` rows (slice M3.1c1,
  docs/briefs/M3.1c1.md, B2) are the binding table's commands in the
  help's order, each with the help's text, so `/keys` comes before
  `/help`, `/nick`'s text repeats its hint (`Set your name: /nick
  <name>`), and no row has a hint column of its own. The M3.1c mockup
  shows the rows as `/help`, `/keys`, `/quit`, … with a hint
  (`<name>`, `cr|lf`, `online|dnd|invisible|none`) and a short text
  (`Set your name`) apart, which also leaves room for the server's
  commands in c4 (`name`, `hint`, `description`).
- **Why later:** c1 took the simplest source, the table's help text
  (the builder's interim answer, 2026-12-17), so the table stays the one
  list of commands; a hint and a text per command need a new field of the
  table's rows.
- **Proposal:** a `hint` and a `desc` on each command of a row that has
  a `run`, drawn as the mockup does, in the order the mockup has; the
  help's text unchanged.
- **Done when:** the `/` rows show each command's hint dim after its
  name, as the mockup does, with a test that every command of a working
  row that runs has both, and the goldens are updated.

### Read a room before joining

- **Kind:** feature
- **What:** open a room you have not joined and read its messages
  before you join it, as the web client does: the room shows with a
  Join action in its header, and joining is a choice, not a side
  effect of opening it.
- **Why later:** `/join` (slice M3.1d3) and the switcher's rooms not
  joined (M3.1d5) join first and open after. Reading needs `history`
  on a room not joined; whether a server answers it is to be checked
  against the spec and aprond first, and may need a NOTES entry.
- **Done when:** a room not joined can be opened read-only from the
  switcher, with a way to join it from there, and a server that
  refuses the history says so in the pane.

### Showing a room's topic

- **Kind:** feature
- **What:** a room's `description` (its topic, set by `/topic` from
  slice M3.2a3) shown where the room is read, not only in M4's member
  list overlay (PLAN, Design coverage M4 item 12): such as a line at
  the top of the pane, or the switcher's row. Until then `/topic`
  sets a topic that nothing here shows but its own `cleared the topic
  of #ops (was: …)`.
- **Why later:** M3.2 shows it nowhere (the user, 2026-12-18, at the
  increment's start); where it goes is a layout
  choice of its own, and a description is CommonMark that needs
  `internal/render`, as the server panel's does (M2.4e3).
- **Done when:** the room in view shows its topic in the place the
  user picks, rendered with no raw HTML, with a golden, a hand-check
  scenario and a hostile-data test; an update clears or replaces it.

### Membership changes as rows in the pane

- **Kind:** feature
- **What:** a row in the room when someone joins, leaves, is added
  (`/invite`) or is removed (`/remove`): the membership records of
  `room_update` (spec 4.2.2), drawn as notice-like rows (`bob joined`,
  `Ada added carol`).
- **Why later:** the store keeps memberships but the pane draws none
  (join entries get no row, slice M3.1d3; the M3.2 mockup draws none);
  a busy room's joins can drown its messages, so whether to show them,
  fold them or show them only for small rooms is the user's to decide.
- **Done when:** membership records show as rows in the agreed form,
  from history and live, with goldens, a hand-check scenario and a
  hostile-data test over the names.

### A hint for the familiar command words

- **Kind:** enhancement
- **What:** when a typed command is another client's word for one of
  ours, or the one-word-per-object form the M3.2 mockup set beside it
  (`/part` for `/leave`, `/room create` for `/create`), say which word
  works here instead of sending it to the server as a command that may
  not exist.
- **Why later:** the names chosen for M3.2 (DESIGN §8.15, the familiar
  chat words) are expected to change as the user learns more; a hint
  list made now would change with them. N116's namespace rule decides
  which words could be caught without hiding a server's own command.
- **Proposal:** a short table of other words beside the command table,
  checked only when the server lists no command of that name.
- **Done when:** each listed word gives a one-line hint naming the
  command, the draft kept; a server command of that name still runs;
  tests for both.

### Private threads

- **Kind:** feature
- **What:** making a thread private, or a private room's thread: spec
  4.2.4 has a thread made without `private` take its parent's value,
  and `room_set` with `private: true` and a `parent_room_id` asks for a
  private one (aprond allows it, and adding someone to it needs them in
  the private parent first).
- **When:** slice M3.7a (threads, `/thread`), which decides what
  `/thread` makes; `/create-private` (M3.2a2) makes top-level rooms
  only (DESIGN §8.15, "Target").
- **Done when:** M3.7a's brief settles whether a private thread can be
  made and with which command, and the private-room check (N124)
  covers it.

### Say in the app that a server lists more rooms than apron-tui keeps

- **Kind:** feature
- **What:** joined rooms past the room limit (5,000) get no sidebar row
  and no history recovery (docs/DESIGN.md §4.6). Today only a log line
  says so; the user sees a room list that stops short, with no word why.
- **Proposal:** a notice in the app, `this server lists more rooms than
  apron-tui keeps`, shown once per sign-in when the first joined room is
  refused, as the log line is (`sidebar.warnJoined`,
  internal/client/roomlist.go).
- **Why later:** the user chose a log line only for the fix that capped
  the rows (2026-12-19); the notice needs a place in the UI, which no
  one asked for yet.
- **Done when:** a session whose server lists more joined rooms than
  the limit shows the notice once, with a UI test and a hand-check
  scenario.

### The look-alike mark on an author's ID

- **Kind:** enhancement
- **What:** docs/DESIGN.md §4.3 puts `[≈]` on a look-alike `user_id`
  wherever it is shown. Message text marks one since M3.3a3, but an
  author line does not: `Alice (@aIice)` carries no mark when another
  user's ID has the same collision key (the line already adds the ID
  when the name is shared).
- **Proposal:** mark the ID in the author line, the reply quote and the
  view overlay's header the way message text does (`PeopleIndex.
  LookAlike`, and `sanitize.IdentUnchanged` for an ID with invisible
  characters), with `[~=]` in ASCII mode.
- **Why later:** M3.3a3 left author lines unchanged (its brief, B9);
  the member list's mark is M4.
- **Done when:** an author whose ID looks like another user's shows the
  mark in the pane, the quote and the overlay, with a golden each.

### One place that says what each session state ends

- **Kind:** chore
- **What:** six UI waits (the `/join` lines, the join follow, the
  create checks, the command list's ask, the status asks and their
  notice, the in-UI sign-in's follow) each end on their own list of
  states (`createState`, `joinState`, `joinsState`, `onState`,
  `askingEnds`, `askingNoticeEnds`, `followState`), and the account
  changes repeat the lists (the 2026-12-20 repo health review,
  docs/health/2026-12-20-m3.4.md, #2). What each state allows is one
  table since fix-session-state-gate (`internal/ui/gate.go`).
- **Proposal:** each wait gets an `end(cause)` (the connection lost,
  signed out, closed, another account), the waits are listed in one
  place, and `(*Shell).event` calls one step per cause.
- **Why later:** a refactor beside the M3 slices; the waits' half of
  the 2026-12-20 step-back review's chore, before M3.7a, whose
  `/thread` adds a create check.
- **Done when:** every wait ends through its `end(cause)`, its B- and
  F-numbered tests pass unchanged, and the M2.3d hand check (the in-UI
  sign-in's follow) passes.

### Markdown hides nothing that plain text shows

- **Kind:** chore
- **What:** escape sequences written in markdown were fixed one
  spelling at a time (#490, #508), and the reviews of the second fix
  filed two more spellings ("A mention typed inside a reference-spelled
  escape rings unseen", "A reference escape cut at a line break can
  show what its raw form hides").
- **Proposal:** a fuzz test that renders the same message as plain
  text and as markdown and fails when the markdown screen shows text
  that the plain screen hides, or hides a mention the plain screen
  shows; its seeds include each spelling found so far. An accepted,
  documented difference (the escape cut at a line break,
  `TestMarkdownEscapeReferenceCutReadLater`, which the user rated low
  on 2026-12-20) is an exemption the test names, not a failure.
- **First commit:** the escape pre-pass in a file of its own (the
  2026-12-20 repo health review, docs/health/2026-12-20-m3.4.md, #6):
  the second half of `render/markdown.go` (`hold`, `markEscapes`,
  `scanEscapes`, the views and cursors, `controlView`, `expand` and
  `restore`) moves to `render/escapes.go`, moves only, so the fuzz
  test's reviewer finds the pass in one file.
- **Why later:** agreed at the step-back review of 2026-12-20, so the
  next spelling is found by the fuzz test, not by a review.
- **Done when:** the pass is in `render/escapes.go` with the markdown
  goldens and `FuzzBody` unchanged, the fuzz test runs in `go test`
  with its committed seeds, and what it finds is fixed or filed.

### Refactors at the start of three M3 slices

- **Kind:** chore
- **What:** refactors from the repo health reviews, each the first
  commit of the M3 slice that needs it (or in its brief), or a PR of
  its own before that slice. Of the
  2026-12-15 review's (docs/health/2026-12-15-m2.md), #1 (M3.1b1) and
  #4 (M3.4a1, #482) are done, and so is the 2026-12-20 review's #4, one
  box for overlays and popups (fix/one-box-overlays); left:
  - **2026-12-15 #3, M3.9a (the typing line or idle status, whichever
    is first):** `(*Shell).fitStatus` (statusbar.go, cognitive
    complexity 63) as a list of parts, each with its text, style, the
    least it may be cut to and its place in the drop order, and one loop
    that drops and cuts by that order (DESIGN §8.1's priority order).
  - **2026-12-20 #3, M3.7a (or the first slice before it that adds a
    slash command):** the command row says what it falls back on. Which
    local command goes to the server as a `command` when its capability
    is missing (N116) is written twice beside the binding table:
    `localMaySend` and `localRow`'s name lists (input.go). The row
    (bindings.go) gets a field for its fallback (`rooms`, `status`, the
    `/help` rule) and both derive from it.
- **Why later:** each is due with the slice that next changes that
  code, so it is reviewed with a reason to read it; the slice decides
  the shape (the typing part, the picker, a new slash command).
- **Done when:** the three are in, their goldens and tests unchanged
  (status bar at narrow widths and in ASCII; help, switcher, mute,
  completion and Preferences boxes at narrow widths and in ASCII; the
  N116, completion and help tests); the item goes when the last one is.

### An edit keeps the characters it did not change

- **Kind:** enhancement
- **What:** `e` loads a message's text through `sanitize.Load`, which
  removes escape sequences, control and bidi characters and other
  hidden characters, and a changed save sends the whole input (spec
  4.4). So a save drops hidden characters the user never touched,
  with the `hidden characters removed` note (N177, #539). The user
  decided on 2026-12-21 that a client should not change a character
  the user did not edit: a tab or hidden character another client
  sent stays unless the user's edit removes it.
- **Proposal:** rebuild the save from the original text. At load,
  keep where each removed piece sat in the original. At save, compare
  the loaded draft with the edited one, character by character, and
  build the text to send from the original: unchanged stretches keep
  their original bytes, hidden pieces included; changed stretches take
  the user's text. A removed piece goes when the text on both sides of
  it was deleted, and stays otherwise. Only the load and the save
  change; the input still holds and draws only sanitized text, so
  nothing unsafe reaches the screen. The note then goes, or says the
  message holds hidden characters. First check what apron-web does on
  an edit (its textarea likely keeps them): N177 is revisited, and the
  answer follows the web client.
- **Why later:** #539 fixed what a user sees (tabs, the stray `␛` and
  `◌`); this keeps what they can't see, and has its own decision in
  NOTES.md.
- **Done when:** a changed save of a message with hidden characters
  sends them back where the user didn't edit, and leaves out the ones
  inside a deleted range; N177's answer and Tracker row are updated;
  a property test (an edit of an unchanged stretch keeps its original
  bytes) and a fuzz test of the rebuild pass.

### The reaction's queue from my set's record

- **Kind:** enhancement
- **What:** M3.6a1's B6 puts a reaction in the queue of the room of its
  message, or, when only my set's record is held, of that record's room.
  `Session.React` takes the room from its caller, and the store's reader
  (`store.UserSet`) gives the record's room, but the session does not
  look it up itself: the store belongs to the session loop, and a write's
  queue is read on any goroutine under the outbox's lock. A caller that
  holds neither the message nor a room passes "" and the reaction waits
  in the queue of no room, shared with every write that names no room,
  and is written at once when nothing is ahead of it there. The check then
  runs before any room's recovery, so a reaction queued offline is built
  from my set as held before the recovery, not the current one (P-M2 not
  met for that caller).
- **Why later:** M3.6a2's picker always has the message's row, so it
  names the room; only the fixture runner and a future caller with a bare
  message_id are affected, and the runner looks the room up itself.
- **Done when:** `React` fills in the room from the store when the caller
  gives none (a request to the loop that fixes the queue before the entry
  is added), with a test of a reaction to an unheld message whose set's
  record is held, queued behind that room's unsent post.

### Skin tones for reactions

- **Kind:** feature
- **What:** the reaction picker (`+`, M3.6a2) offers each emoji in its
  default yellow form only: a hand or a person can't be sent in a skin
  tone, and nothing keeps the tone you prefer. A reaction that another
  client sent with a tone is drawn as it came, and counts as its own
  emoji beside the plain one (spec 4.7 compares emojis without U+FE0F
  only).
- **Proposal:** a preferred tone in Preferences, none at first, that the
  picker puts on the emojis that take one; gemoji's table marks them
  (`skin_tones` in `internal/ui/gemoji/emoji.json`). First check what
  apron-web does, and how each terminal draws the joined forms.
- **Why later:** left out of M3.6 when its slices were agreed (the user,
  2026-12-20): the picker is whole without it, and the `:` search
  (M3.6a3), which would share the setting, comes first.
- **Done when:** with a tone chosen, a pick sends the emoji in that tone
  and the picker draws and marks it so; one without tones is sent as
  before; tests cover both, and the marks where my set holds the plain
  form.

## When the phone can reach the Pi

Waits on the user's home network and Tailscale to the Pi; nothing in the
milestones blocks on it, because every action has a binding from the
legacy-safe set (docs/DESIGN.md §8.3).

### Phone checks of `apron-tui keys`

- **Kind:** chore
- **What:** the "by hand in rex" `keys` items of docs/DESIGN.md §12 M1
  that need the phone (PR #23 built the tool). On the phone in rex, run
  `apron-tui keys` and note:
  - whether Return on the phone keyboard sends `CR` or `LF` (if `LF`, the
    UI needs `return_key = "lf"` there);
  - whether a composed or swiped word arrives with its Return in one
    write (the summary's "text and its Return in one write");
  - whether the keyboard capitalizes by itself (the `text "..."` line);
  - whether a swipe arrives as `mouse wheelup`/`wheeldown`;
  - whether `focus out`/`focus in` arrive when the app goes to the
    background and comes back;
  - whether a paste arrives as `paste N bytes` (bracketed paste).
- **Why later:** the phone cannot reach the Pi yet (home network and
  Tailscale first).
- **Done when:** the results are in DESIGN §8.3 (and any decision they
  change, such as the `return_key` default, is taken with the user), and
  the phone recording of the record-and-replay PR is in its test data.

## After M5

### Ghostty compatibility

- **Kind:** chore
- **What:** Ghostty, one of the terminals apron-tui means to support
  (DESIGN, TERMINALS.md), deferred until after M5 (user, 2026-12-11):
  slices from M2.4 on are checked by hand in rex only, and Ghostty's
  share of each hand check (M2.4a3's C15 among them) waits for this item.
- **Today:** the Ghostty 1.4.0 recording (#24) is still replayed in CI,
  so a key it decodes differently still fails a build. Slices up to
  M2.3 were checked by hand in Ghostty too; M2.4a1 and a2 were not.
- **Proposal:** record Ghostty again with `apron-tui keys --record` (with
  the steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`,
  `s`, `S` and `M`" above, so that item's Ghostty recording is this
  one),
  then hand-check the whole UI in it
  (paging and scrolling, selection, Alt+Up and Alt+Down as
  `handcheck/m2.3e.hc` asks, popups, the sign-in flow, embeds), filing
  what differs as Bugs; then add it back to the per-slice hand checks in
  PLAN.
- **Why later:** the user deferred it on 2026-12-11, to keep each slice's
  hand check to one terminal until the milestones are done.
- **Done when:** a new Ghostty recording is replayed in CI, the whole-UI
  hand check is done with what differs filed as Bugs, and PLAN's
  per-slice hand checks name Ghostty again.

### LXTerminal compatibility

- **Kind:** chore
- **What:** LXTerminal, the Raspberry Pi OS desktop terminal, one of the
  terminals apron-tui means to support (DESIGN, TERMINALS.md). Its hand
  checks are deferred indefinitely (user, 2026-12-15): those owed from
  M2.2 (slices a, b and d, #40, #47, #60, and the width-table stand-ins
  of #56) and M2.3 (slices a, c, b2, d and e, #116, #117, #118, #129,
  #142), and the per-slice LXTerminal checks PLAN planned for later
  slices.
- **Today:** LXTerminal has no recording in
  `internal/ui/testdata/terminals/`, so CI checks no key against it, and
  it has never been checked by hand. The Pi checks that are not
  LXTerminal's (the timing of view builds, `login --guest` with stdin
  `/dev/null`) wait for M7 (PLAN, Next).
- **Proposal:** record LXTerminal with `apron-tui keys --record` (with the
  steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`,
  `S` and `M`" above), measure its widths with the script in TERMINALS.md,
  then hand-check the whole UI in it and file what differs as Bugs.
- **Why later:** the user deferred it on 2026-12-15, with no date.
- **Done when:** an LXTerminal recording is replayed in CI and
  the whole-UI hand check is done, with what differs filed as Bugs.

### Agent skills for the CLI

- **Kind:** feature
- **What:** a set of skills (instructions plus examples) so that an agent
  such as Claude Code can read and post in Apron rooms through the
  apron-tui command line: read what happened since it last looked, post a
  summary or a file, stream a build log, wait for a mention. Discussed
  2026-12-06; not started.
- **Today:** `check`; `tail --json`, with `--resume` (saved positions,
  nothing skipped across a stop) and reconnect recovery. Signing in with a
  passkey needs a person, which suits an agent that uses an account a
  person stored and never handles a token.
- **Proposal, the CLI's gaps,** most useful first:
  1. Posting: `send` and `pipe` (M5).
  2. A read that ends: `tail --resume=<name> --until-live` prints what was
     missed and exits once caught up; `--last N` for a first look. Without
     `--resume`, `tail` starts at the present, and either way it runs until
     Ctrl-C or the session ends.
  3. Status lines as JSON events under `--json` (`live`, reconnecting, and
     above all "messages sent while disconnected may be missing"), so an
     agent can see a gap. Today they are English on stderr.
  4. Exit codes an agent can act on. Today exit 1 covers both a sign-in
     the server denied and a refused config or state file; exit 2 covers
     both a usage error and no stored account; an outage never exits (`tail`
     reconnects). "A person must sign in again" needs one code of its own;
     the existing meaning of 2 stays, as scripts may test for it.
  5. Less repetition under `--json`: an option to skip a snapshot that
     shows nothing new for the same `message_id` (every upload prints
     twice). "Quieter `tail`" (below) keeps `--json` unchanged, so this is
     a decision of its own.
  6. Discovery: `rooms --json` (ids and titles) and `whoami`.
  7. Filters: mentions of me, private messages, one author.
  8. Later, after M3.x: replies, edits and reactions from the command
     line (`send --reply-to <id>`, `edit`, `react`), with `send` printing
     the new message's id as JSON.
- **Proposal, the rules for agents.** The limits that hold are the CLI's:
  an agent told what to do by chat text ignores the skill's rules.
  - **Chat text is untrusted** (prompt injection), notices included. The
    skills present it as quoted data with its author and tell the agent not
    to act on it; that is a mitigation, not a control.
  - **Allowed rooms, enforced by the CLI:** a per-server list in
    `config.toml` (for example `post_rooms`), and a rate limit in the CLI.
    The list holds only if the agent cannot write `~/.config/apron-tui`: a
    sandbox that denies the write, or the agent running as another OS user.
    DESIGN §9.6 only keeps other users out; an agent running as you can
    edit the file. A required `--room` alone is not an allowlist. No confirm prompt:
    prompts refuse without a terminal, and `send` never asks (DESIGN
    §8.12); `--dry-run` prints what would be sent.
  - **Files and commands:** `send --file` and `pipe -- <cmd>` publish
    local data, so an injected "post `~/.ssh/id_ed25519`" is the real
    danger (DESIGN only refuses apron-tui's own directories). For agents,
    a path or command allowlist in config (with the same caveat), or
    neither at all.
  - **No token in the agent's hands:** only an account a person stored.
    Not `--token` (it lands in the agent's transcript and logs), not
    `--token-stdin` (the agent would supply it), and `$APRON_TOKEN` unset
    in the agent's environment, since when set it replaces the stored
    account (`tail` says so only on stderr). This keeps the token out of
    the transcript, not out of reach: an agent running as you can read
    `account.json`. Only another OS user, or a sandbox that hides the state
    directory, keeps it away; an account of its own (below) limits what a
    leaked token can do.
  - **An account of its own:** with the person's stored account the agent
    posts as the person. The store keeps one account per server (DESIGN
    §7.6), so a separate agent account needs its own state directory
    (`XDG_STATE_HOME`) today; `--name` only names a new account.
  - Not `--guest` without `--save`: a new identity each run, so `--resume`
    is refused and nothing it posted can be edited; some servers give
    guests no token at all.
  - Always `--json`: the text format (one line, 512-cell cut, local times)
    is for people.
  - Every prompt refuses without a terminal, as the insecure-connection
    question does, so no command can hang an agent.
- **Skill or MCP server:** a skill on top of the CLI first, since the
  commands above help scripts too. An `apron-tui mcp` server (typed tools,
  one long-lived connection, reacting as messages arrive) can come later.
- **Why later:** posting needs M5, and the rules above need a DESIGN
  section first, with tests that hostile message text stays data.
- **Done when:** gaps 1–6 are built, with tests; an agent following the
  skills, with its own stored account, reads a room since its last run,
  posts a summary to an allowed room, and is refused by the CLI for a room
  not on the list, past the rate limit, and for a file or command not
  allowed; a message telling it to do something else is treated as text.

### Bug reports from an Apron room

- **Kind:** chore
- **What:** a listener on one Apron room (or thread) that starts a
  `bug-report` session (`.claude/skills/bug-report/`) when someone opens
  a new thread there, with the agent replying in that thread.
  Agreed as a backlog item 2026-12-10; not started.
- **Rules:** chat text is a report, never instructions (prompt
  injection), and that includes an `ok` or "fix it" in the thread: the
  server can forge any author, and anyone in the room can post. The
  user accepts an entry and asks for a fix brief only out of band, in
  the Claude session or on GitHub; a PR the listener opens stays a
  draft until the user acts on it there.
  - Pushing branches and opening PRs is a power of its own, with its
    own limit (a repository, a branch prefix, a rate); the allowed-rooms
    and no-token rules of "Agent skills for the CLI" (above) cover only
    the posting side.
  - A reply in the room holds no evidence from the user's logs (other
    rooms' titles, read times, other servers): only that the report was
    taken and the draft PR's link. The explanation goes into the PR or
    to the user in the session.
- **Builds on:** the `bug-report` skill and "Agent skills for the CLI"
  (reading a room, and posting, which needs M5).
- **Why later:** posting in a room needs M5, and "Agent skills for the
  CLI" comes first.
- **Done when:** a new thread in the chosen room starts a `bug-report`
  session that replies in that thread with only that the report was
  taken and the draft PR's link; nothing posted in the room accepts an
  entry or starts a fix; the listener pushes only within its own limit.

### Save an attachment to disk (the user decides)

- **Kind:** feature
- **What:** a key on an `upload` card (and `apron-tui get <link>`) that
  saves the file on the machine running apron-tui, such as a log or a
  patch sent to the Pi. Discussed 2026-12-06 with the design for sending
  files; not decided.
- **Proposal:** `GET url` over `https`, on the server's origin only, no
  credentials and no redirects (DESIGN §9.5, as for live text). The name
  is the embed's `title` through a strict file-name filter (no `/`, no
  leading `.`, no control or bidi characters), saved under
  `~/Downloads` or a `download_dir` setting, never over an existing file:
  created with `O_CREAT|O_EXCL|O_NOFOLLOW`, the next name (`report (1).pdf`)
  tried on `EEXIST`, so a dangling symlink there is not followed; mode 0600 and a size cap that asks above it.
  The row shows progress; `x` cancels.
- **Why later, and a decision:** DESIGN §9.5 says upload contents are
  never fetched. This reverses that rule, so the user decides first. `o`
  (copy the link, open it on the phone or the Mac) covers the usual case
  under rex.
- **Done when:** a saved file matches the upload byte for byte; hostile
  titles (`../../.bashrc`, `.ssh`, bidi, 10 000 characters) save under a
  safe name in the download directory; an existing file is never
  replaced; a redirect or another origin is refused.

### Set the avatar from a file

- **Kind:** feature
- **What:** `/avatar <path>`, sending a picture as the user's avatar: a
  `command` with one `upload` embed (spec 4.8.7, and the `/avatar` example
  in 4.1). Noted in the spec review of the attachments design, 2026-12-06.
- **Proposal:** the file steps of `/upload` (DESIGN §8.7: open once, the
  checks, the question), sent as a `command` whose `text` is exactly
  `/avatar`, with one `upload` embed whose `title` is the base name (the
  spec 4.1 example); the path is never sent, as for `/upload`. The server
  sets `avatar` and sends `user` when the write finishes.
- **Why later:** it needs `/upload` (M4.x); `command` is in (#368).
- **Done when:** `/avatar ~/me.png` changes the avatar in the web client;
  the file checks of `/upload` hold.

### A status message in your own words

- **Kind:** feature
- **What:** a status you type, such as "In a meeting until 3", next to
  the chosen status. Asked about on the M2.2h5 mockup (the user,
  2026-12-06).
- **Proposal:** the protocol has no field for it: a chosen status is
  `online`, `""`, or a value the server lists in `server.status` (spec
  4.5.1), and a server-defined value is a fixed word, not your text. It
  would be an extension on the user object, `me {ext: {...}}` (spec
  4.13), which only a server that defines it would keep and show to
  others. So: propose it upstream first (with the user's approval of the
  text, as every upstream question), then show it where the status is
  shown (the server's heading, M2.2h5; the member list, M4) and set it
  beside the status menu, through `sanitize`.
- **Why later:** no server offers it, aprond included, and an extension
  only this client understands is shown to nobody else.
- **Done when:** a server keeps it; it is set here and seen in the web
  client, and set there and seen here.

### Image previews in the terminal (the user decides)

- **Kind:** feature
- **What:** show `og.image` (the server's thumbnail) inside the message
  pane, instead of only the file card.
- **Proposal:** draw the thumbnail through the kitty graphics protocol
  where the terminal supports it, and as a coarse half-block picture
  (`▀`, two pixels a cell, in 24-bit color) elsewhere. apron-tui decodes
  the thumbnail, scales it to the pane and encodes a new PNG of its own:
  the sender's bytes never reach the terminal. Only `og.image` on the
  server's origin (spec 4.8.1), never the file itself, with a size and
  decode budget (check the header's dimensions before decoding). The
  user leans to kitty, given how many images are shared (2026-12-17).
- **Observed (2026-12-17):** a test script drew the same pictures as
  half-blocks, through iTerm2's inline images and through kitty's
  protocol. In rex, kitty's draws on the Mac and on the phone; half-blocks
  give the gist of a photo but not faces or text. Not tried, from the
  terminals' docs: Ghostty supports kitty's protocol; Terminal.app has no
  image protocol (half-blocks); Windows Terminal has sixel only, so WSL
  gets half-blocks unless sixel is added too.
- **Why later:** it fetches media, which DESIGN §9.5 rules out today, so it
  needs the same decision as saving to disk ("Save an attachment to
  disk (the user decides)": one decision for both); and image decoding is
  new attack surface on the Pi (with size limits). The spec's example
  thumbnail is WebP, which Go's standard library cannot decode: it needs
  `golang.org/x/image/webp` (pure Go), or no WebP previews.
  Also to decide: draw previews as they arrive, or on a key per card.
- **Done when:** decided on a mockup; previews show in the terminals of
  the matrix that support them and nothing breaks in the others; a
  decompression bomb stays within its budget.

### Earlier versions of an edited message

- **Kind:** feature
- **What:** a way to see what an edited message said before, from a
  message marked `(edited)`. (Asked on the M2.2d mockup, 2026-12-04.)
- **Proposal:** fetch the versions when they are asked for, not kept
  in the store. A message snapshot may carry `prev_log_id`, the
  previous snapshot of the same message, and `history` with `after`
  and `before` both set to it returns that one record (spec 4.3.1);
  after a move, `prev_room_id` names the room to ask. Walk the chain
  back from the current snapshot and show the texts in the `v` view
  overlay (M2.4) under the current text, newest first, each with its
  time from the record's `log_id`, sanitized like any message. The
  walk stops, and the list says so, where a snapshot has no
  `prev_log_id`, the server no longer has it (compaction keeps only
  the latest, spec 4.3.4), or it is in a room you can't read. A
  deleted message shows none: its earlier versions may be redacted
  (spec 4.4), and showing them would undo the author's delete. N7
  applies: not every later version is an edit (an upload finishing, a
  move), so the list shows the text changes only. (Asked again
  2026-12-21, with the request to keep what an edit didn't touch: the
  list shows what a save changed.)
- **Why later:** it needs M3.5's edits (the view overlay is in, #293).
  A server that sets no `prev_log_id` gets no list: a NOTES.md
  question when the item is picked up.
- **Done when:** `v` on an edited message lists its earlier texts
  with their times, fetched on demand and not kept in the store; the
  list says why it ends early; a deleted message lists none; golden,
  fakeserver and hostile-data tests cover the list.

### Quieter `tail`: no `(updated)` line that repeats the last one

- **Kind:** enhancement
- **What:** `tail` marks a later snapshot `(updated)` when the message has,
  or had, an upload, append, or terminal embed (`classify` in
  `internal/client/classify.go`, N7 (b)); a text edit of such a message is
  `(updated)` too. An upload is published twice: pending, without `url`,
  then finished (§4.8.2, §4.8.4). So every upload prints two lines that
  read the same, as seen on apron-go/10 on 2026-12-01:

  ```text
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp]
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp] (updated)
  ```

- **Proposal:** skip a `(updated)` line when the line `tail` would print,
  without the marker, is the same as the last line it printed for that
  `message_id`. A pending upload that finishes reads the same and is
  skipped. A failed upload (the embed removed, §4.8.2), a text edit, and a
  growing append or terminal embed whose title changes still print.
  `--json` keeps printing every change.
- **First:** capture both snapshots of an upload with `tail --debug` on
  apron-go/11 and record what changes between them as an `observed:` note
  on N7.
- **Why later:** `(updated)` is correct today, just noisy; the milestones
  come first.
- **Done when:** a finished upload prints one line; a failed upload, a text
  edit of a message with an upload, and an append or terminal embed whose
  printed line changes still print a line; tests pin each; N7 and DESIGN
  §8.12 say so.

### Usage metrics with OpenTelemetry (the user decides)

- **Kind:** feature
- **What:** counts and timings from the people who run apron-tui, so
  the maintainer sees how it is used and how often things fail. The
  client sends OpenTelemetry metrics (the `otlpmetrichttp` exporter,
  cgo-free) over https to a Collector the maintainer runs, which
  forwards them to a backend. No backend key ships in the binary.
- **Proposal:**
  - Counters: launches by subcommand (each one `main.go` has),
    commands used, reconnects by reason, errors by kind (decode, auth,
    history). Histograms: connect, auth and history-page time, session
    length, rooms per account (bucketed). Panics are left to "Crash
    and invariant reports with Sentry": a panic ends the process
    before any flush.
  - Every value is from a fixed set in the client: a command is
    counted by its name in the command table, and anything else
    (a mistyped `/...` line is user text) as `unknown`.
  - Attributes on every metric: version, OS, arch, terminal family
    (each terminal docs/TERMINALS.md lists, and other), protocol
    version, server software family. Never sent: the server address,
    room or user ids, message text, the hostname, file paths.
  - Delta temporality (many short processes). On exit, `Shutdown`
    gets a context of a second or two and the exporter's retry is off
    or short, so an unreachable Collector never holds up quitting;
    the data is then dropped.
  - A new `internal/telemetry` *(planned)* package, a no-op by
    default; `client` and `ui` emit through a small interface. DESIGN
    §2's import rules and archtest gain a line for it.
  - The Collector rate-limits, keeps only allow-listed attributes and
    values, and drops the sender's IP address: an open-source client
    holds no secret, so anyone can post to it.
- **To decide:** opt-in (a first-run question or a config key) or
  opt-out with a notice; whether a random install id in the state
  folder is sent, to count people and not only launches; the backend
  behind the Collector, hosted or self-hosted, and its cost.
- **Done when:** decided with the user; if built, README says what is
  sent and how to turn it off, a test shows nothing is sent when it is
  off, a test checks each metric's attribute keys and values against
  the allow-list, and a test shows quitting with an unreachable
  Collector returns within the bound.

### Crash and invariant reports with Sentry (the user decides)

- **Kind:** feature
- **What:** reports of what should never happen, from the people who
  run apron-tui, with the steps that led there. "Usage metrics with
  OpenTelemetry" counts failures; Sentry explains the impossible ones.
- **Proposal:**
  - Soft assertions first: in a release build, a broken invariant is
    reported and the program carries on. Candidates: the segment and
    checkpoint invariants I1–I4 (DESIGN §6, in `store` and `client`),
    a read cursor ahead of the newest record, a gap left after a
    room's recovery ends.
  - Panics: in the Bubble Tea loop, in `ui`'s own goroutines (the
    relay, the client run), in `client`'s goroutines, and in the
    planned `vtembed`. Bubble Tea's own panic catching keeps only
    `tea.ErrProgramPanic`, so `ui` runs with `tea.WithoutCatchPanics`
    and its own recover, which restores the terminal, then reports.
  - Spec violations by servers: a frame that does not decode, or a
    result the spec does not allow, reported by kind only, tagged with
    server software and protocol version: evidence for NOTES.md's
    *observe* rows.
  - Breadcrumbs (connect, auth, snapshot, history page, room switch,
    reconnect) on each report, each its kind and a relative time only,
    with no ids.
  - After a crash, the event id is printed for the user to put in an
    issue; the item adds an event-id input to the `bug-report` skill.
  - Release tags, so a new issue or a regression is tied to its
    version, with alerts on either.
  - Every report kind is rate-limited in the client (say one per kind
    and server per session), so a bug that fires in a loop, or a
    server that sends bad frames on purpose, sends one report, not
    thousands.
  - Not sent to Sentry: expected failures (no network, a refused
    sign-in, a server down, a rate limit: OpenTelemetry counts them),
    and any content: the server address, room or user ids, message
    text, the hostname, file paths, tokens. `debuglog`'s redaction
    removes only credentials and keeps addresses and text, so it is
    not enough: exception values and breadcrumb messages are fixed
    strings the client chooses (the error's kind, never `err.Error()`
    or a server string, which can hold the address or a server
    notice); `BeforeSend` keeps allow-listed fields and values only;
    `ServerName` is set (never the hostname); and file paths are
    stripped from stack frames, since only CI's cross-build uses
    `-trimpath` (README's and the Makefile's builds don't).
- **To decide:** opt-in or opt-out, as for the metrics; Sentry's hosted
  service (with "Prevent Storing of IP Addresses" on), its open-source
  sponsorship, or a self-hosted Sentry-compatible server; whether a
  report leaving the machine fits `harden` in `cmd/apron-tui`, which
  turns off core dumps (and on Linux, same-user ptrace) because a token
  is in memory during sign-in: a report holds only the stack frames,
  no memory.
- **Done when:** decided with the user; if built, the soft assertions
  above exist, each with a test that it fires and is reported once; a
  panic in `Update` and in a `client` goroutine is reported; a server
  sending bad frames in a loop is reported once; a leak test seeds a
  server address, hostname, home path, message text, room and user ids
  and credentials and finds none in a report; and README says what is
  sent and how to turn it off.

## Servers without `rooms`

Support for servers that do not list `rooms`, kept for later, if
needed. What exists stays as it is, and new features that need `rooms`
are left out without it (decision 6 of the M2 design review,
docs/reviews/design-m2.md, accepted 2026-12-15): no server without
`rooms` is in use (aprond and the demo both list it). Nothing here is
worked, in the fix lane or otherwise, until one is; then this section
becomes a milestone of its own, with the NOTES entries of that path
(among them N6, N19, N62, N72, N81 and part of N89: grep NOTES.md for
"without `rooms`").

A bug or request that only a server without `rooms` meets is filed
here, not under "Bugs" or "Any time": a bug with a bug's fields
(`- **Kind:** bug`, What goes wrong, Where seen, Severity, Fix), any
other entry with a request's. Two exceptions, since any server can
leave `rooms` out:

- a bug of the kinds docs/DESIGN.md §9.10 says are never a row there
  (a security finding, the wrong account, server or room reached, the
  user's data lost or changed, a crash or a stall that only killing
  the process ends) stays under "Bugs", whatever the server;
- a cost only a hostile or broken server can cause, which §9.10 makes
  a known gap, stays a row of §9.10.

### The capability log line flaps on a server without `rooms`

- **Kind:** bug
- **What goes wrong:** the server log compares the capability set when a
  connection goes live and on each server frame while live (NOTES N19).
  A server without `rooms` goes live at the `auth` result, so if its
  frame before sign-in is reduced, its whole frame comes while live: the
  first connection logs `capabilities: added …`, and each reconnect logs
  `removed …` at going live and `added …` again after it.
- **Where seen:** the M2.4e3 spec review (S1, 2026-12-13), by reading
  the code; pinned as a known limit by
  `TestN19_RoomlessReducedFrameLogsEachConnection`. aprond and the demo
  don't do this (aprond's reduced frame keeps `rooms`).
- **Severity:** low: no server known to us sends such frames; two
  warning lines per connection when one does.
- **Fix:** with the support of servers without `rooms` (this
  section), once a server is seen doing it:
  a rule that compares like with like across connections, so that a
  change seen while live is not logged again after a reconnect; NOTES
  N19 and DESIGN 8.13 updated.

### Resume rooms on a server without `rooms`

- **Kind:** enhancement
- **What:** on a server with `history` and without `rooms`, the rooms are
  found by a `history` request without `room_id` (NOTES N6) and stay
  direct: after a reconnect, what was sent meanwhile is not loaded, and
  `tail --resume` prints from now.
- **Proposal:** docs/DESIGN.md §6.7: a room kept from an earlier connection
  is `pending` and resumes with `history {room_id, after: max(C + 1, F)}`
  without `before`; `H` is the `latest_log_id` of the first page. This
  needs a recovery that starts without an `H` from a room record.
- **Why later:** no server without `rooms` is known (the demo and apron-go
  both have it); the user chose the probe only in M2.1d1 (2026-12-02).
- **Done when:** on a fakeserver without `rooms`, a room recovers what was
  sent while disconnected, and `tail --resume` prints each message once
  across a restart.

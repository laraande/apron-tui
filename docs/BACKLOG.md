# Backlog

Work that is agreed but not part of the milestones of `docs/PLAN.md`
(M0–M5): small items that can be done any time, and items scheduled
after M5. Each item says why it waits and what done means. When one is
picked up, it becomes a PR like any other: tests, reviews, NOTES.md.
Distribution through Homebrew core and apt is after M5; release binaries
and a Homebrew tap come earlier, with the first release (below).

File an item under the section whose heading it fits: only bugs go
under "Bugs", and an item tied to the first release, to the phone
reaching the Pi, or to after M5 goes in that section, not under "Any
time".

Each entry starts with its kind, the line under its title: `- **Kind:**`
then `bug` (something broken: only under "Bugs", and every entry there),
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
Kind is unknown, on a `bug` outside "Bugs", and on another Kind under it.

The fields after the Kind, each a top-level `- **Name:**` line: a bug
has **What goes wrong**, **Where seen**, **Severity** and **Fix** (the
format at the top of "Bugs"); any other entry has **What**, **Why
later** (or **When**, for an entry waiting on a date or another item)
and **Done when**, and usually a **Proposal**. An entry titled "(the
user decides)" needs no Why later: it waits for the user. Other fields
may follow. `TestBacklogFields` (`internal/archtest`) fails on an entry
without the fields its section needs.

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

### `/read` can end with no status message when its mark is dropped

- **Kind:** bug
- **What goes wrong:** `/read` saves the line to the input history and
  clears the draft before it asks the session to mark. The session
  keeps at most 16 mark asks while it connects (`maxMarks`,
  internal/client/unread.go); past that it drops the ask, and the
  status bar answers only the ask it waits on. If that one was already
  answered, or belongs to another server, nothing is said.
- **Where seen:** the M2.4b slice-build code review (run 3, deferred
  C3), on PR #206.
- **Severity:** low: it needs 16 asks queued during one connection
  attempt; nothing is marked wrongly, only the message is missing.
- **Fix:** fix lane: when an ask is dropped and nothing waits on this
  server, say so (a status text to agree), or keep the draft.

### `tail --resume` tests can stop before the last checkpoint is reported

- **Kind:** bug
- **What goes wrong:** some `tail --resume` tests stop `tail` as soon
  as a message prints, or as soon as it says `tail: live`, then check
  the saved position. The client reports a message's position just
  after delivering it, and drops the report once the run is stopping,
  so a saved position never passes what was delivered: `moved` in
  `internal/client/recover.go` skips it, and `emit` in
  `internal/client/loop.go` may drop one already on its way. A stop
  that lands in between leaves the older position in the file, and the
  test fails. `tail: live` comes before a room's first position is
  reported, so a stop there can miss it the same way. Users aren't
  affected beyond the lag README describes: a message printed just
  before Ctrl+C may print again on the next `--resume`.
- **Where seen:** CI on #214 (2026-12-12), Linux amd64 with `-race`:
  `TestN68_RoomSavesOnlyThatRoom` found `general` at 100, not 300.
  A re-run of the job passed. The same race is in
  `TestN68_TokenResumesAcrossRestart` (both runs) and
  `TestN68_GuestWithTokenSaves` (`cmd/apron-tui/resume_test.go`), and
  `TestN70_TailCopiesPositionsToNewUserID`
  (`cmd/apron-tui/identity_test.go`).
- **Severity:** low: a flaky test in CI, no lost data.
- **Fix:** in those tests, before stopping, poll the file until it
  holds the checkpoint the test expects (not until it exists: some
  tests write it first). With the tests' fixed clock only the first
  position is saved at once; later ones wait for the 2-second save
  tick, so each test may wait up to about 2 s, or the tick can be made
  a test setting. A `fix/` PR through the fix lane (fix-brief); tests
  only.

### A gap row at the memory limit offers a load that does nothing

- **Kind:** bug
- **What goes wrong:** when a room is at its memory limit (the store
  allows no older pages, `CanLoadOlder` false), a gap row reached from
  below still reads `Enter to load`. Enter asks for nothing:
  `loadAt` in `internal/client/paging.go` returns false for an older
  load, and nothing on screen says why. The older row at the top
  already reads `memory limit reached` in this state; the gap row
  doesn't.
- **Where seen:** the code and spec reviews of M2.4c (memory limits
  and history loss, m2/history-loss, #225), 2026-12-12. It predates
  the PR; the PR's middle trim makes a gap at the byte budget easier
  to reach.
- **Severity:** low: a load that silently does nothing; no message is
  lost, and moving onto the gap row from above it (from the older
  messages) loads it.
- **Fix:** fix lane: the gap row reads `memory limit reached` (or the
  ask loads newer instead) while the store refuses older pages, with a
  test of the row and of Enter on it.

### After history goes, an untracked room's counts read exact

- **Kind:** bug
- **What goes wrong:** when a server stops offering `history` and the
  client reconnects, an untracked room that was Covered keeps exact
  counts, though messages sent while it was disconnected are missing.
  `lower` in `internal/client/unread.go` checks only the tip in
  Covered mode and never `Incomplete`, so the counts don't show as a
  lower bound (`5+`). M2.4c makes the gap visible as a row; the counts
  still read exact.
- **Where seen:** the code review of M2.4c (memory limits and history
  loss, m2/history-loss, #225), 2026-12-12. It predates the PR.
- **Severity:** low: unread counts too low after a rare server change;
  the gap row shows that messages are missing.
- **Fix:** fix lane: `lower` also reports a lower bound for a Covered
  room whose messages after `r` are incomplete, with a test of a
  reconnect without history.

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

### A failed write inside a server's `retry_after` wait skips the wait

- **Kind:** bug
- **What goes wrong:** when the server sends an id-less `retry_after`
  (`Server at capacity`, 30 s) and a request write fails before the
  read side reports the close, the connection ends as `connection lost`
  with no wait and no short reason (`internal/client/loop.go`, the
  write-failure ends, and `identity.go`): the client reconnects at
  once instead of waiting, and the status bar shows `connection lost`
  rather than the server's message. The close and the dead-connection
  ends keep both (slice M2.4d).
- **Where seen:** the re-check of #244's fixes (2026-12-12), on code
  already in `main`; not seen in a real run.
- **Severity:** low: only a write that fails within the wait, before
  the close is read; one early reconnect, which the server refuses
  again.
- **Fix:** end those paths with `l.retryLeft()` and `l.retryBrief`, as
  the close and the dead-connection ends do, with a test per path. The
  fix lane (`internal/client`).

### The server panel's work per draw grows with a hostile server's data

- **Kind:** bug
- **What goes wrong:** the server panel (slice M2.4e3) builds and fits
  every row of its page on each draw, the description's rendered lines
  and the capabilities included, and B2 put no cap on the description.
  A hostile server's 16 MiB `description` (the read limit since N13's
  change, 2026-12-15; 1 MiB before) makes each key with the panel open
  rebuild about 8M rows; about 2M capability names make each key
  sanitize, sort and wrap all of them again.
- **Where seen:** the M2.4e3 spec review (P1, 2026-12-13), by reading
  `panelRows`; deferred from the slice as a refactor.
- **Severity:** low: only a hostile server, and only while its panel is
  open; likely many seconds per key on the Pi.
- **Fix:** the fix lane (`internal/ui`): bound the work per draw, by
  caching the fitted description rows and the capabilities' text by
  frame and width, or by building only the visible rows, with a test
  that asserts the work bound (rows built and names sanitized per draw),
  not time.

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
- **Fix:** the fix lane (`internal/ui`), once a server is seen doing it:
  a rule that compares like with like across connections, so that a
  change seen while live is not logged again after a reconnect; NOTES
  N19 and DESIGN 8.13 updated.

### Your own pending and sent rows never tell your name apart from a twin's

- **Kind:** bug
- **What goes wrong:** when another author in the room has your name,
  your delivered messages show `Name (@user_id)`, but your own pending
  and sent rows (the outbox) still show the bare `Name`. They call
  `authorName(..., false)` (`internal/ui/outbox.go`), so the pane's
  twin check never runs for them, while the pane counts you among the
  owners of a name.
- **Where seen:** the code review of M2.4f1, the kept user object
  (`m2/view-overlay`, 2026-12-14, finding C5), on code already in
  `main`; the slice put the outbox rows out of scope.
- **Severity:** low: only when someone in the room shares your name,
  and only until your message is delivered.
- **Fix:** the fix lane (`internal/ui`): the outbox rows use the pane's
  twin check (`p.twin`), with a test where another author has your name.

### A tap can act on a row that moved under it between press and release

- **Kind:** bug
- **What goes wrong:** a tap is a left-button press and release in the
  same cell; the hit test runs at the release (`internal/ui/mouse.go`,
  `tap`), against the layout at that moment. When the pane moves between
  the two, say a message arrives in a room followed at the bottom, the
  release hits the row now in that cell: another message is selected,
  or a gap row asks for its page.
- **Where seen:** the code review of slice M2.4g (PR #296, 2026-12-14).
  Not seen by hand.
- **Severity:** low: a press and release within one redraw usually, so
  the window is short; a wrong selection is undone by a second tap, and
  a stray page load is harmless.
- **Fix:** the fix lane: resolve the target at the press (item key and
  part, or the sidebar row) and act at the release only if the same
  cell still holds it, with a test that moves the pane between the two.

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

### A combining mark right after styled text shows a dotted circle

- **Kind:** bug
- **What goes wrong:** markdown such as `**e**\u0301` (a combining mark
  just after bold or italic text) is drawn as `e◌́`: the mark starts a
  new leaf, and render sanitizes each leaf alone (`sanitize.Block`'s
  base for a mark at the start of a string), so the mark gets a dotted
  circle instead of joining the letter before it, and the line is one
  cell wider. The same happens in the chat view, in the server panel's
  description and on the sign-in screen's welcome.
- **Where seen:** the code review of `fix/signin-welcome-markdown`
  (2026-12-15), on render code already in `main`; checked by hand there
  with a probe test.
- **Severity:** low. Rare in real text (a mark typed right after a
  style ends), nothing is lost, and the result stays safe.
- **Fix:** render sanitizes the text of a run of leaves as a whole (as
  `Line.Spans` does for a line) before splitting it by style, so a mark
  at a style edge keeps its base; and `out.Lines`, which passes each
  span through `sanitize.Block` alone, does the same for the line's
  text, or it adds the circle back on the sign-in welcome. A render
  golden and an `out` test with a mark and a joiner at a style edge.
  Fix lane.

### A hostile server's records can be 16 MiB each

- **Kind:** bug
- **What goes wrong:** since the read limit went from 1 MiB to 16 MiB
  (N13, 2026-12-15), one record can be 16 MiB. The UI renders and wraps
  a message body of that size whole (nothing caps body text for
  display; only our own draft is capped), and a terminal `output` can
  be that large. The recovery buffer is bounded by count only (10 000
  records a room, outside the store's byte budget), and the loop's frame
  queue (256) by count too, so their worst case grew 16 times.
- **Where seen:** the code and spec reviews of the read-limit PR
  (2026-12-15), by reading the code; deferred by the user.
- **Severity:** low: only a hostile or broken server. A view build over
  one 16 MiB body takes about 16 times the old worst case, worst on the
  Pi; the buffer can hold far more than the 128 MiB a server's records
  may take.
- **Fix:** the fix lane: a display cap on a message's body text (cut,
  with a marker, as for other long server strings), with a golden; a byte
  bound on the recovery buffer (an overflow past it, as at the count
  limit, V-P-4); and the frame queue's worst case in DESIGN §4.6.

### A probe reply above the read limit is asked for again on every reconnect

- **Kind:** bug
- **What goes wrong:** on a server with `history` but without `rooms`,
  each connection sends one `history` request without `room_id` (the
  probe, N6) at the full page of 200 records. Its reply is not one of
  the requests N13 halves, so a reply above the read limit closes the
  connection, and the next connection asks for the same page again: a
  reconnect loop, slowed only by the backoff.
- **Where seen:** the re-check of the read-limit PR (2026-12-15), by
  reading `probe` (internal/client/identity.go); not caused by that PR
  (the same at 1 MiB).
- **Severity:** low: no server without `rooms` is known, the path is
  frozen (the M2 design review, decision 6), and at 16 MiB the reply must
  pass 16 MiB.
- **Fix:** the fix lane: halve the probe's limit on such a close, as for
  a room's request, or give up the probe at the least limit; a test with
  the fake server.

### R can stay on "retrying the history" when the command queue is full

- **Kind:** bug
- **What goes wrong:** `Session.Retry` (internal/client/recover.go)
  drops the ask without a word when 16 commands already wait on the
  session loop. The UI has already marked the failure row "retrying the
  history…", and R does nothing while that mark is set
  (`(*Shell).selRetry`, internal/ui/states.go), so the row stays that
  way until the connection changes or the room recovers another way.
  `SetMute` and `SetStatus` answer `false` when the queue is full;
  `Retry` returns nothing. `LoadOlder`, `LoadNewer` and `LoadGap` drop
  their asks the same way, but they set no mark: the next scroll or
  Enter asks again.
- **Where seen:** the M2 design review (docs/reviews/design-m2.md,
  "D-m4. UI-to-client commands come in three shapes"), and the
  `refactor/client-request` build (2026-12-15), by reading the code;
  never seen in use, since the queue rarely fills.
- **Severity:** low: the queue holds 16 one-off asks, which the loop
  takes as it runs, but a stuck row has no way out but a reconnect.
- **Fix:** the fix lane: `Retry` answers `false` when the queue is
  full, as `SetMute` does, and the UI sets the retrying mark only when
  it answered `true`; a test with a full queue, and doc.go's command
  shapes updated (D-m4: a queue that answers `false` for the rest).

### A stored sign-in writes over a newer account file made under the lock

- **Kind:** bug
- **What goes wrong:** `Grant.Signed` (internal/auth/store.go) for
  stored credentials saves a rotated token or a new identity without
  reading the file again: `Acquire` read it under the same token lock.
  A file of a newer apron-tui written in between, by a writer that
  does not take the lock (a restore or sync of the state directory),
  is written over, which docs/DESIGN.md §7.7 says never happens. The
  given-account path (`tail --save`) checks again since
  `fix/tail-save-unreadable`, and `login`'s `saveAccount` reads the
  file again under the lock.
- **Where seen:** the re-check of `fix/tail-save-unreadable`'s fixes
  (2026-12-15), by reading the code; never seen in use. A second case
  from the M2 code review (2026-12-15): `logout --yes` while a stored
  sign-in waits for its reply removes the directory and its lock, a new
  `login` makes both again and saves another account, and the old
  sign-in's `Signed` then writes its token over it. The UI's state
  writer checks `lock.Holds` before it writes for this case
  (cmd/apron-tui/state.go); `Signed` does not.
- **Severity:** low: it needs a writer that ignores the token lock,
  within one sign-in's round trip.
- **Fix:** the fix lane: `Signed` reads the file again before a save
  of stored credentials and keeps a newer one, with the result in
  memory and the existing warning; a test that writes the newer file
  after `Acquire`, as `TestSavingKeepsNewerAccountUnderLock` does.
  For the second case, `Signed` also checks that its lock still holds
  the path before the save, with a test that removes the directory and
  locks it again between `Acquire` and `Signed`.

### A busy tail --resume promises saved positions it then drops

- **Kind:** bug
- **What goes wrong:** when another `tail --resume` holds the lock and
  the positions file was written by a newer apron-tui, tail prints
  "this one starts from the saved positions but saves none", then
  "... was written by a newer apron-tui; printing from now, and saving
  no positions": two lines that disagree. A file that cannot be read
  at all gets the same first line, then the read error and exit 1.
  `openResume` (cmd/apron-tui/resume.go) prints the busy line before it
  knows whether the file read.
- **Where seen:** the code review of `refactor/command-setup`
  (2026-12-15), by reading the code; the old code did the same.
- **Severity:** low: only the wording; what tail does (prints from now
  and saves nothing, or stops on a file it cannot read) is right.
- **Fix:** the fix lane: print the busy line only once the file read
  (the Loaded and Discarded paths), with tests for busy with a newer
  file and busy with an unreadable one.

### A status or mute asked as the session signs out stays "asking…"

- **Kind:** bug
- **What goes wrong:** `SetStatus` and `SetMute` queue their command and
  the UI marks the server or room as asking. If the session signs out
  in that moment (an id-less `denied`, or your account removed, N71),
  `Run` returns on the SignedOut path and nothing reads the queue again
  (internal/client/session.go): no result comes, and the UI's
  `askingStatus` and `askingFor` are never cleared, not even by a new
  sign-in. The status and that room's mute menu answer "asking…" until
  a restart.
- **Where seen:** the M2 code review (2026-12-15, seams pass), by
  reading the code.
- **Severity:** low: needs a sign-out within the same moment; a
  restart clears it.
- **Fix:** the fix lane (`internal/client`, `internal/ui`): answer
  each queued command as not live before `Run` returns for good, or
  clear both on connect and on SignedOut; a test that queues
  `SetStatus` just before a `denied`.

### On a server without `rooms`, the UI's room list grows without bound

- **Kind:** bug
- **What goes wrong:** each message from a new room id on a server that
  does not list rooms adds a sidebar room (`roomLearned`,
  internal/ui/rooms.go), and each addition sorts every room of every
  server again. The store drops untracked rooms past its room limit
  (5,000); the UI keeps them all. A hostile server sending cheap
  messages from 100,000 room ids stalls the Bubble Tea goroutine; the
  relay then fills and blocks the session.
- **Where seen:** the M2 code review (2026-12-15, seams pass), by
  reading the code. A bound on the frozen no-`rooms` path (design-m2
  decision 6), not a new feature.
- **Severity:** low: a hostile or broken server only.
- **Fix:** the fix lane (`internal/ui`): stop learning rooms from
  messages past the store's room limit, with a log line, or learn only
  the rooms the session reports.

### A server frame without `status` keeps a pause in force

- **Kind:** bug
- **What goes wrong:** after you pause everything (or mute a room), a
  later `server` frame on the same connection that drops the `status`
  capability clears your chosen status but not your mutes
  (`applyServer`, internal/client/loop.go). Nothing rings, the quiet
  mark stays on, and you cannot undo it: `SetMute` now answers "no
  mutes". It lasts until the next sign-in. §3.1: a later server frame
  replaces the last one whole.
- **Where seen:** the M2 code review (2026-12-15, `client`), by reading
  the code.
- **Severity:** low: needs a server to drop `status` mid-connection;
  you miss bells until a reconnect.
- **Fix:** the fix lane (`internal/client`): clear the mutes in the
  same branch and mark them changed; a test beside
  `TestStatusDroppedWithCapability` that pauses first.

### Status notifications and `rooms` toggles grow client state without bound

- **Kind:** bug
- **What goes wrong:** two per-connection lists that only grow, in
  internal/client:
  - `statusNotice` (bell.go) stores the room of every `status`
    notification with `mute`, without checking the id (not
    `ValidOpaqueID`), whether the room exists, or a cap; each one also
    makes the next turn walk every store room;
  - `l.timers` (loop.go) keeps every request timeout until the
    connection ends; a server frame that toggles `rooms` sends a
    `room_list` again each time, so a hostile server grows it by one a
    frame (view.go avoids this for the same reason).
- **Where seen:** the M2 code review (2026-12-15, `client`), by reading
  the code.
- **Severity:** low: a hostile server only; memory and CPU grow for one
  sign-in.
- **Fix:** the fix lane (`internal/client`): ignore an invalid room
  id and cap the muted rooms (with a log line); keep each timer with
  its request, or in a map cleared on reply or timeout.

### The sign-in listener can cut off the redirect's "go back" page

- **Kind:** bug
- **What goes wrong:** the loopback listener (internal/auth/listener.go)
  counts connection state changes, not connections. With a second,
  idle connection from the browser open while the redirect is served,
  `Close` closes the idle one, its StateClosed takes the redirect
  connection's count to zero, and `Close` resets the redirect mid-reply:
  the browser shows a connection error instead of the page that says
  to go back to the terminal, which `closeWait` exists to prevent. The
  sign-in itself succeeds.
- **Where seen:** the M2 code review (2026-12-15, `auth`, `persist`,
  `config`, `debuglog`), by reading the code against net/http's
  idle-connection rules.
- **Severity:** low: the wording in the browser only.
- **Fix:** the fix lane (`internal/auth`): keep each connection's state
  in a map and count only active ones; a test with an idle keep-alive
  connection open while a redirect is served when `Close` runs.

### `tail '#title'` with no match never finds the room later

- **Kind:** bug
- **What goes wrong:** when no joined room has the title, `tail host
  '#general'` says it will print the room's messages if any arrive,
  but pins the title as a room id (cmd/apron-tui/tail.go). After you
  join the room, the next listing says "#general is not among your
  joined rooms now", and none of its messages print.
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code.
- **Severity:** low: restart `tail` after joining.
- **Fix:** the fix lane (`cmd/apron-tui`): leave the room id empty until
  a listing resolves the title; a `TestN44_` case.

### `tail host '#'` tails every room

- **Kind:** bug
- **What goes wrong:** a `#` with no name after it, or an empty
  `--room`, gives an empty room name, and `tail` prints every room
  without a word (cmd/apron-tui/tail.go).
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code.
- **Severity:** low: a typo prints more than asked.
- **Fix:** the fix lane (`cmd/apron-tui`): exit 2 with "the room name
  is empty"; a test.

### `tail` loses the `)` of "(moved from #room)" for a long title

- **Kind:** bug
- **What goes wrong:** the `)` is inside the `sanitize.Ident` that cuts
  `#` + title at 64 cells (cmd/apron-tui/tail.go), so a message moved
  from a room with a 70-character title prints `(moved from #…` with no
  closing parenthesis.
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code.
- **Severity:** low: the wording only.
- **Fix:** the fix lane (`cmd/apron-tui`): add the `)` after the cut
  title; a test with a long title.

### `logout` says it removed a token that was never stored

- **Kind:** bug
- **What goes wrong:** after `tail --token-stdin --resume host`, which
  stores state but no account (N68), `apron-tui logout host` prints
  "Removed the local token and state for host. … the token stays valid
  there" (cmd/apron-tui/logout.go): there was no token.
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code.
- **Severity:** low: the wording only.
- **Fix:** the fix lane (`cmd/apron-tui`): say "token and state" only
  when an account was stored, "state" otherwise; a test for each. With
  it, README's `logout` section gets the exit status every other
  command's section has.

### The UI's sign-in names `--insecure`, a flag the user never typed

- **Kind:** bug
- **What goes wrong:** after a yes to the UI's question for a ws://
  server, its sign-in runs `login` with `--insecure`
  (cmd/apron-tui/signin_ui.go), so the sign-in screen prints "login:
  insecure connection to ws://… (--insecure): …", naming a development
  flag.
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code.
- **Severity:** low: the wording only.
- **Fix:** the fix lane (`cmd/apron-tui`): pass the yes to
  `loginOutcome` as a field of `loginEnv`, not a flag, and print a
  plain line for it.

### `servers.toml` over 1 MiB is cut, and the cut is saved

- **Kind:** bug
- **What goes wrong:** `decode` (internal/config/config.go) reads at most
  1 MiB without saying so. Cut at a line break, the file parses, the
  later servers are missing, and the next `login`, `logout` or `tail
  --save` writes the shortened list back: those entries are lost.
  `readLimited` cuts the same way, so a change past 1 MiB is not seen.
  `persist.ReadPrivate` refuses an oversized file instead.
- **Where seen:** the M2 code review (2026-12-15, `auth`, `persist`,
  `config`, `debuglog`), by reading the code.
- **Severity:** low: a very large hand-written or generated file only,
  but the loss is silent and kept.
- **Fix:** the fix lane (`internal/config`): read one byte more than
  the limit and refuse a larger file, in both; a test.

### `check` cuts a long sign-in row and measures runes, not cells

- **Kind:** bug
- **What goes wrong:** `wrapList` (cmd/apron-tui/check.go) wraps the
  capabilities by rune count, so wide runes make a line twice the
  width; and the sign-in and sign-up rows are not wrapped at all, so a
  server listing eight or more long schemes gets the row cut at 512
  cells with an ellipsis, which the capabilities' wrap was added to
  prevent. `wrapList` has no property test (STANDARDS, Go: a function
  that wraps text to a width).
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code.
- **Severity:** low: `check`'s layout only.
- **Fix:** the fix lane (`cmd/apron-tui`): measure in cells, wrap the
  sign-in and sign-up rows the same way, and the STANDARDS property
  test.

### Help lists keys under "Anywhere" that some screens ignore

- **Kind:** bug
- **What goes wrong:** with the mute or status menu open, `Ctrl+L` does
  not redraw and `Ctrl+T` does not reconnect (`menuKey` takes only
  `Ctrl+C` and `Ctrl+Y`): a garbled screen on the phone cannot be fixed
  while the menu is up. `Ctrl+K` does nothing in the history popup, and
  `Shift+Up`/`Down` and `PgUp`/`PgDn` do nothing in ROOMS
  (internal/ui/mute.go, keymap.go). The help lists only what works.
- **Where seen:** the M2 code review (2026-12-15, `ui`), by reading the
  code.
- **Severity:** low: the key does nothing; `Esc` and press it again.
- **Fix:** the fix lane (`internal/ui`): the menus run redraw and
  reconnect as the other popups do, and `Ctrl+K` in the popup is
  decided; or the help notes the screens that ignore them.

### A long word in an outbox row's error can never be read

- **Kind:** bug
- **What goes wrong:** `wrapWords` (internal/ui/states.go) keeps a word
  longer than the width whole, though its comment says it is cut; the
  caller's fit then ends it in `…`. In an outbox row, a server's error
  with one long word (`failWords` → `wrapFirst`, outbox.go) loses its
  end, and `openView` refuses outbox rows, so the text cannot be read
  anywhere. `wrapWords`, `breakAt` (which adds ` ·` to a line that may
  already be too wide), `wrapFirst` and `wrap` have no property test
  (STANDARDS, Go: a function that wraps text to a width).
- **Where seen:** the M2 code review (2026-12-15, `ui`), by reading the
  code.
- **Severity:** low: a server error word longer than the pane.
- **Fix:** the fix lane (`internal/ui`): cut long words as the comment
  says (or wrap them over lines), or fold the four into one tested
  wrapper; the STANDARDS property test.

### The conformance adapter answers a redirect after its login ended

- **Kind:** bug
- **What goes wrong:** once a `login` has ended, its process stays in
  `a.login` (cmd/apron-conform-adapter/adapter.go), so a later
  `redirect --paste` replies `done`, then writes to the closed stdin
  and replies `error: pasting the redirect: broken pipe` for the same
  command: the driver gets two replies.
- **Where seen:** the M2 code review (2026-12-15, `cmd`), by reading
  the code; the conformance suite does not send that order today.
- **Severity:** low: the test driver only.
- **Fix:** the fix lane (`cmd/apron-conform-adapter`): reply "no sign-in
  is waiting" when the login has ended; a test.

### Ctrl+C at `login`'s replace question is a no, not a cancel

- **Kind:** bug
- **What goes wrong:** at "Replace it with @ada? [y/N]" (the question
  over another user's account, and over an account file that cannot be
  read), the `Ctrl+C` key is read as a no (`askReplace`, signin.go):
  `login` ends with exit 1 and "not stored: the stored account of @bob
  was kept" (or "the account file was kept"), and the UI's sign-in shows
  that as a failure, not as cancelled. docs/DESIGN.md §7.1 says the
  raw-mode prompts read `Ctrl+C`, `Ctrl+D` and `Esc` as cancel. A
  `SIGINT` at the question does cancel. Nothing is stored either way.
- **Where seen:** the fix-login-replace-unreadable run (2026-12-15),
  checking its brief's "Ctrl+C at the question is cancelled".
- **Severity:** low: the wording and the UI's outcome only; the file
  is kept.
- **Fix:** the fix lane (`cmd/apron-tui`): `askReplace` returns a
  cancel for `Ctrl+C`, `Ctrl+D` or a lone `Esc`, and `finishLogin`
  prints "sign-in cancelled" for it; tests at both questions.

### A Return on the welcome screen does not end the `/set return lf` hint

- **Kind:** bug
- **What goes wrong:** in legacy mode (no keyboard enhancements), the
  Return that signs in on the welcome screen goes to `welcomeKey`
  before `key` (internal/ui/keymap.go) notes that a `\r` came
  (`sawCR`). After the sign-in, the first `Ctrl+J` for a new line in
  the input shows `Return made a new line? /set return lf`, though a
  `\r` already came. docs/DESIGN.md §8.3, "The hint", shows it only
  while no `\r` has arrived in this process.
- **Where seen:** the second code review of the
  fix-crlf-enter-switcher-popup run (2026-12-16), by reading the code;
  that brief keeps the welcome screen unchanged.
- **Severity:** low: a wrong hint in the status bar, once, until the
  next Return.
- **Fix:** the fix lane (`ui`): set `sawCR` for a legacy-mode `enter`
  on the welcome screen too; a test that signs in with Return, then
  presses `Ctrl+J` in the input and sees no hint.

### A message with many reactions makes every view build slow

- **Kind:** bug
- **What goes wrong:** `Reactions()` (internal/store/reactions.go)
  rebuilds and sorts the totals of a message on every view build. Since
  the emoji cap (N37) one set keeps at most 256 emojis, but one message
  can still keep 1,000 sets (`Limits.ReactionSets`) of 256 distinct
  emojis each: up to 256,000 totals, built into a map and sorted on the
  session loop each time the message is shown. One compacted history
  record or a burst of notifications can carry that (about 2-3 MB, under
  the read limit).
- **Where seen:** the code and spec reviews of the
  fix-reactions-many-emojis-stall run (2026-12-16); not timed.
- **Severity:** low: a hostile or broken server only, and far below the
  15 s stall that fix removed, but paid again on each view build, slower
  on the Pi.
- **Fix:** the fix lane (`internal/store`): a cap on distinct emojis per
  message (§4.7 lets servers limit them too), or totals cached until the
  message's sets change; a test that bounds the work in counted steps.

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

### `TestPasteTap` fails now and then under a loaded `go test -race`

- **Kind:** bug
- **What goes wrong:** `TestPasteTap` (internal/ui/paste_tap_test.go)
  failed in 2 of 3 runs of the whole suite with `go test -race ./...`
  on a busy Mac: its "hello cr sends" case got `""` where it wants
  `"hello\r"`. The test runs the paste tap on a fake clock, so load
  should not change what it reads; the cause is not known.
- **Where seen:** three runs of `go test -race ./...` made to find a
  `make check` failure whose output was lost, on the branch of the log
  epoch fix (PR #363), 2026-12-16. That branch does not touch the paste
  tap. The later `make check` runs there passed.
- **Severity:** low: a red `make check` or CI run that passes again;
  no sign of a fault in the app.
- **Fix:** fix lane: first make it fail on purpose (`go test -race
  -count=50 -run TestPasteTap ./internal/ui` with the other packages
  running beside it), then find what in the tap or the test still
  depends on real time or on scheduling.

### A failed post is sent again on its own after a sign-in round trip

- **Kind:** bug
- **What goes wrong:** a post that failed (rejected by the server, or
  rate limited three times) is failed again as another user's when
  someone else signs in: `otherUser` (internal/client/outbox.go)
  replaces its cause. When its own user signs in again, `back()`
  returns every entry failed as another user's to queued or
  unconfirmed, so the post goes out again, with no `R`. Writes that set
  state, failed as `changed meanwhile`, would take the same path.
- **Where seen:** the second code review of the outbox refactor
  (refactor/outbox-writes), 2026-12-16; from before that branch.
- **Severity:** low: it needs a sign-in as another account and back
  while a post shows failed; the post the server refused may go again.
- **Fix:** fix lane: `otherUser` keeps an earlier failure's cause (or
  `back()` restores it), so only an entry failed for its user goes
  back.

### A written command or `/nick` with no row and no answer can't be ended

- **Kind:** bug
- **What goes wrong:** a command with no room (slice M3.1b2, B9) or a
  `/nick` name write (M3.1b3, B1) that was written and gets no answer
  stays Sending in the outbox. It has no row, so there is nothing to
  press `R` or `x` on; the status bar shows `1 unsent · no reply`. A
  stalled `/nick` also holds its queue, so every later `/nick` waits
  behind it, until the connection drops (or `/reconnect`), or the user
  quits with `quit and drop 2 unsent, 1 may still post?`.
- **Where seen:** the code review of slice M3.1b3 (m3/local-commands),
  2026-12-16; the command with no room has behaved so since M3.1b2.
- **Severity:** low: it needs a server that never answers a written
  request on a connection that stays up.
- **Fix:** fix lane: end such an entry after `StalledAfter` as a
  failure that `commandsFailed` reports (it is discarded, its line in
  the input history), or let `R` and `x` reach an entry with no row,
  for example from the status bar.

### `/help` says "This help" where the server answers it

- **Kind:** bug
- **What goes wrong:** the help and the completion popup describe
  `/help` as "This help", but on a server whose `server` frame lists
  `command`, a bare `/help` goes to the server (`localRow`, M3.1b2),
  which answers with its command list as notices; the help overlay
  does not open.
- **Where seen:** the code review of slice M3.1c1 (m3/completion),
  2026-12-17; the help has shown this text since M3.1b2.
- **Severity:** low: the text is wrong, not the action; the server's
  answer is shown.
- **Fix:** fix lane: give `/help` a text that covers both cases (the
  help here, or the server's commands), or a row text that follows the
  server's frame.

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

### A server command's name has no length limit in the `/` popup

- **Kind:** bug
- **What goes wrong:** the `/` popup cuts a server command's hint and
  description to 200 characters once, when the answer comes, but not
  its name: a name that passes the extension's shape rules can be as
  long as the frame (256 KiB). The box runs `sanitize.Line` over the
  name of every kept row (at most 200) on each draw, not only the 8
  shown, so a hostile server can make each key press sanitize up to
  the whole frame. `Enter` on such a name inserts nothing and closes
  the popup with no word (the draft's limit, the entry above). The
  extension sets no length limit, and slice M3.1c4's brief none of its
  own (B2).
- **Where seen:** the spec review of slice M3.1c4
  (m3/completion-server-commands), 2026-12-17; traced from the code,
  not run.
- **Severity:** low: only a hostile or broken server sends such names;
  the work is bounded by the frame, and the screen shows nothing
  unsafe.
- **Fix:** fix lane, once the user picks the rule (a product decision):
  a name over a limit (200 characters, say) is not listed, or is a
  `[≈]` row that inserts nothing; or the name column's text is built
  once per answer, as the hint is. Add a long-name case to
  `TestCompletionServerCap` and a line to N149 or the brief's B2.

### Ctrl+C while the Preferences' editor runs can quit apron-tui

- **Kind:** bug
- **What goes wrong:** `e` on the Preferences gives the terminal to
  the editor, but SIGINT still ends apron-tui: only the UI's sign-in
  diverts it (`interruptRouter`, cmd/apron-tui/signals.go). A `Ctrl+C`
  reaches apron-tui as a signal whenever the terminal is not in raw
  mode: with an editor that keeps ISIG on (`code -w` waiting for its
  window, `emacsclient`), or in the moment between Bubble Tea letting
  the terminal go and vi or nano going raw. apron-tui then quits with
  the editor still running.
- **Where seen:** the code review of fix-editor-gets-terminal
  (2026-12-17), by reading the code; that brief's by-hand check covers
  vi and nano, which turn ISIG off.
- **Severity:** medium: the app quits under the user, with a window
  editor still open; nothing is lost but the session.
- **Fix:** the fix lane (`cmd/apron-tui`, `ui`): divert SIGINT to a
  no-op while the editor runs, as the sign-in does (an option the UI
  calls around `editPrefs`' exec); a test that sends SIGINT during the
  exec and sees the UI keep running.

### The paging rows' hand check fails at its first check

- **Kind:** bug
- **What goes wrong:** `make handcheck` fails `handcheck/m2.4a2.hc`
  at its first check, "scrolling to the top loads the page before,
  under the older row": its last step, `see-not "m020"`, finds `m020`
  on screen, since the whole history had loaded by then. The cause is
  not confirmed: it may be the load ahead while scrolling (slice
  M2.4a3, PR #187, 2026-12-11), which loads the next page when `g`
  reaches the top, added after the scenario was written (2026-12-10).
  Then the scenario is stale and the app is right; otherwise the pane
  loads more than one page on `g`, a product bug.
- **Where seen:** the hand check of the RoomList refactor
  (refactor/roomlist-snapshot, PR #380), 2026-12-17; it fails the
  same way on main (PR #378's head).
- **Severity:** low: the paging works; the hand check of a PR that
  runs this scenario reports a failure that is not its own.
- **Fix:** fix lane: find which it is (the `--debug` frame log shows
  each history request the pane makes on `g`); then change the
  scenario's checks to what the load ahead shows, or fix the extra
  load with a failing test first.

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
- **Fix:** with the deferred questions on losing and regaining the
  history capability (M2.4): reset `Ready` and `Failed` when a row goes
  from direct to tracked, with a failing test first.

### A join or leave in the outbox would show as an empty post

- **Kind:** bug
- **What goes wrong:** the UI's outbox rows know posts, commands and
  name writes only (`entryRoom` and `postsAt`, `internal/ui/outbox.go`).
  A `room_join` or `room_leave` entry (slice M3.1d1) has no post and no
  command, so it maps to the server's first room and would show there
  as a blank pending row, or a blank failed row after a third
  `retry_after`, which `x` discards.
- **Where seen:** the M3.1d1 code review, 2026-12-17. Latent: no UI
  code calls `JoinRoom` or `LeaveRoom` until slice M3.1d2.
- **Severity:** medium once d2 lands: a blank row in an unrelated room.
- **Fix:** in slice M3.1d2, which draws these entries: leave join and
  leave entries out of `postsAt` and the failed-entry lists, and show
  them as d2's brief decides, with a test.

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
- **Severity:** low: only a server that sends such lists; d3 is the
  first to show the count.
- **Fix:** in slice M3.1d3, or the fix lane: one counting helper for
  both (distinct valid `user_id`s, still decoding no more than the
  ids), bounded as `TestNotJoinedCap` checks.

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
  the tap's formula pins each binary's sha256. It can land
  late in M2 so it is tried before the release that matters.
- **When:** after the name is chosen, once M2 is near done.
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

### N3's interim answer says R is kept

- **Kind:** chore
- **What:** N3's interim says "Keep the read cursor" on a restart on
  another log, but N96, N101 and the code (`restartRead`) forget it,
  and the read-state log says `restarted-log`. Found by the read-state
  log's spec review.
- **Proposal:** correct N3's text to the code's behavior (a NOTES answer
  change, so with a spec review), or decide R should be kept.
- **Why later:** a NOTES answer change, outside the log's PR.
- **Done when:** N3 and the code agree, with a test pinning it.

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
  not joined, each with its member count. From M3.x, apron-tui reaches
  them only through `Ctrl+K` and `/join`.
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
- **Why later:** it needs the not-joined listing and joining that come
  with the commands (M3.x); raised by the user on the M2.2d4 mockup
  (2026-12-04).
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
  commands and the actions on a selected message come in M3. The switcher
  it builds on is M2.2c.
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
- **What:** docs/DESIGN.md §4.6 says all memory limits are configurable,
  but only the built-in defaults exist (`store.DefaultLimits`); no
  setting changes them. And the only way to see the limits act is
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
  each named steps when it is next changed, in that PR:
  - `(*Shell).prefsRows` (prefs.go, cognitive complexity 103): the
    `setting` closure a method, and the file and change lines at the
    top one step; with "Change settings on the Preferences screen (the
    user decides)" (above).
  - `(*mdRenderer).table` (markdown.go, 57): collect the cells, the
    narrow fallback, the grid; when `render` is next changed.
  - `(*Shell).roomEvent` (rooms.go, 63): done in M2.4d, the long cases
    (`RoomsListed`, `SignedIn`, `StateChanged`) a method each; since
    `(*Shell).event` became one switch (2026-12-15), they are its
    `rooms…` steps in rooms.go and `roomEvent` is gone.
  - `(*Store).applyDelivery` (room.go, 56): the members block moved to
    `applyMembers`; with M4's member list.
- **Why later:** each is due with the change that next touches it, so
  the refactor is reviewed with a reason to read the code.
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
  only: `wrap` (`internal/ui/keys.go`), `wrapFirst`
  (`internal/ui/outbox.go`), `breakAt` and `wrapWords`
  (`internal/ui/states.go`), `wrapWords` (`internal/config/settings.go`)
  and `wrapList` (`cmd/apron-tui/check.go`). #172 found a word longer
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

### Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s` and `S`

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
  panel, M2.4e1): step `text8`, "Type these 2 keys: 9S". The new extras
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
  reviews, 2026-12-16. Done for `command` in slice M3.1b2 (its row, its
  filing by `Method`, its words, its result reaching the UI as
  `OutboxChanged.Commands`) and for `me {name}` in slice M3.1b3 (no post
  row, filed by `Method`, its result and its error reaching the UI as
  `OutboxChanged.Names`, its words in the status bar); left for the other
  writes:
  - The UI draws every other outbox entry as a post: `postsAt` files it
    by `Post.RoomID` (zero for another write, so the server's first
    room), its row and `e` take `Post.Text` (empty), and `failWords` has
    no words for `Changed`. Route by `OutboxEntry.Method`, as `command`
    now is (DESIGN §5.4).
  - A write's result is dropped: `outboxReply` removes the entry and
    keeps nothing, for every write but `command`. `command`'s result can
    carry `embeds` with write URLs (§4.1, M4's uploads: its body is not
    read yet), `room_set` without `room_id` the new room (§4.2.4).
  - A write that sets state waiting on its room's failed recovery
    (N143, decided 2026-12-16: it waits) shows a plain waiting row;
    the row says why it waits.
  - `R` on an entry failed as `changed meanwhile` checks it against the
    same base and fails it again at once, while the UI offers `R` on
    every failed row. DESIGN §5.4 names only `e` for it: decide what `R`
    does there, or hide it.
- **When:** the rest with the first slice whose write is not a post, a
  command or `me {name}`; `R` on `changed meanwhile` and the N143 row with
  the first slice whose write sets state in a room (e or h): `me {name}`
  is never `changed meanwhile` and waits in no room's queue (M3.1b3, B4).
- **Done when:** a non-post entry has no post row and its failure is a
  local notice, its result reaches the slice that needs it, `R` on a
  `changed meanwhile` row does what DESIGN §5.4 says, and a write waiting
  on a failed recovery says so, each with a test.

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

### Refactors at the start of three M3 slices

- **Kind:** chore
- **What:** from the 2026-12-15 repo health review
  (docs/health/2026-12-15-m2.md), three refactors, each the first
  commit of the M3 slice that needs it (or in its brief). #1, the
  binding table as the one list of commands, is done (M3.1b1); two are
  left:
  - **#3, the M3 slice with the typing line or idle status, whichever
    is first:** `(*Shell).fitStatus` (statusbar.go, cognitive complexity
    63) as a list of parts, each with its text, style, the least it may
    be cut to and its place in the drop order, and one loop that drops
    and cuts by that order (DESIGN §8.1's priority order).
  - **#4, M3's replies slice:** `(*paneData).build` (pane.go, 52) in
    named steps (items from the view's rows, owners of names, notices
    and outbox rows merged in, the cache trim), and a reply target
    parsed once and kept in the `log_id` cache instead of unmarshalled
    on every build and draw.
- **Why later:** each is due with the slice that next changes that
  code, so it is reviewed with a reason to read it; the slice decides
  the shape (the typing part, a reply's quote).
- **Done when:** #3 and #4 are in, their goldens and tests unchanged
  (status bar at narrow widths and in ASCII, pane); the item goes
  when the last one is.

### Tests the M2 code review found missing

- **Kind:** chore
- **What:** tests for branches that have none, from the M2 code review
  (2026-12-15); each names the code it pins:
  - `client`: a long `retry_after` wait (`t.delay`) cleared at a
    disconnect and at an identity change (live.go, identity.go); the
    N4 expiry in `outboxIdentity` (A, then B, then A past the resend
    window: `Failed{Expired}`, no second write) and `DiscardSend` of a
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
  or the encoder says what happens to such a member, with a NOTES entry
  before M4's edit slice writes a body back.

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

### UI tests feed `RoomList` themselves

- **Kind:** chore
- **What:** the RoomList refactor (2026-12-17) kept the UI tests'
  inputs: a test stand-in, `sideSim` (`internal/ui/roomlist_test.go`),
  turns the old room events into `RoomList` as the session did, so the
  goldens were proven unchanged. It is a second copy of the session's
  room rules in test code: the UI's rule tests (`TestRoomEvents`,
  `TestEllipsisFollowsTracked`) exercise the copy, and the real rules
  are pinned only by `internal/client/roomlist_test.go`.
- **When:** before or in M3's rooms-not-joined slice (PLAN, M3 item
  14), which changes what a room row is (decided 2026-12-17).
- **Done when:** each UI test feeds `client.RoomList` (a helper that
  builds rows), `sideSim` and the `simMsg` inputs are gone, the UI's
  rule tests that only checked the session's rules move to or are
  covered by client tests, and the goldens are unchanged.

### Run `membership.json`'s `users` expectation

- **Kind:** chore
- **What:** the fixture runner (`internal/client/fixture_test.go`) leaves
  out the `users` expectation of `membership.json`: at its step 27 it
  expects no user for carol, who joined by a live membership, while the
  session keeps the name a joining member's membership gives (N85,
  slice M2.4f1 B4), and the wire README says a recorded object never
  merges into the kept users. Found by slice M3.1d1, whose brief names
  it in Stop and ask. The rest of the fixture runs.
- **Why later:** either the session stops keeping those names (a change
  to N85's interim answer, with the people names of private rooms) or
  the deviation is written as a NOTES entry with a test; the user
  decides, and `users.json` needs the same state (M3).
- **Done when:** the user decided; `fixtureIgnored` has no entry for
  `membership.json`, and `TestSessionFixtures` checks its `users`.

### The users of the rooms not joined are not kept

- **Kind:** chore
- **What:** the answer to `room_list {filter:"not_joined",
  members:true}` carries `users`, the complete current objects of its
  members (spec 4.2.1), which the spec says clients merge (spec 3.3.1)
  and the joined listing does (`noteNames`). The session reads only
  `not_joined` (`internal/client/notjoined.go`, `parse`) and drops
  `users`, so a newer name there is lost until another frame brings it.
  Found by the M3.1d1 spec review; the brief's B4 lists only the rooms,
  and recording the choice as a NOTES entry is a Stop-and-ask item.
- **Why later:** the user decides: merge them, bounded by the kept
  users' cap (1,000 rooms of 1,000 members on the Pi), or write the
  drop as a NOTES entry with a `TestNxx_` test.
- **Done when:** the user decided, and the code or NOTES says so.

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
  `s` and `S`" above, so that item's Ghostty recording is this one),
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
  `/dev/null`) wait for M5 (PLAN, Next).
- **Proposal:** record LXTerminal with `apron-tui keys --record` (with the
  steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`
  and `S`" above), measure its widths with the script in TERMINALS.md,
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
- **Why later:** it needs `command` (M3.x) and `/upload` (M4.x).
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
- **Proposal:** keep the earlier versions a session sees, live or in a
  history page, beside the record store: the store keeps only the latest
  (the replay rule, docs/DESIGN.md §2.3), and its byte accounting
  (DESIGN §4.6) would have to count them. Show them in the `v` view
  overlay (M2.4) under the current text, oldest last, each with its time
  from the record's `log_id`, sanitized like any message. Earlier
  versions are records of their own in the log (spec 4.4), so history
  returns them until the server compacts old history, which keeps only
  the latest (spec 4.3.4); there is no request for one message's
  versions, so the list holds only what was loaded, and says so. A
  deleted message shows none: its earlier versions may be redacted
  (spec 4.4), and showing them would undo the author's delete. N7
  applies: not every later version is an edit (an upload finishing, a
  move), so the list shows the text changes only.
- **Why later:** it needs edits (M3.x) and the view overlay (M2.4), and
  it adds memory per message. Whether a protocol request for a message's
  versions is worth asking upstream is a question for NOTES.md when the
  item is picked up.
- **Done when:** `v` on an edited message lists the earlier texts the
  session has, with their times; a deleted message lists none; the
  versions count toward the store's byte budget and are evicted with it;
  golden and hostile-data tests cover the list.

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

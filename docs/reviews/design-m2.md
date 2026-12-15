# Design review of the code at the M2 → M3 boundary

Reviewer angle: does the code still have the shape `docs/DESIGN.md` gives
it, and is that shape still the simplest one that works, with M3 next.
Worked from `protocol/PROTOCOL.md` (submodule `52d7bd6`, text v11) and main
at `c1470a98` (after #320). "§x" is the spec; "D§x" is `docs/DESIGN.md`;
code is cited as file:line at that commit. This is step 2 of the M2 review
(docs/PLAN.md, Next). It starts from the repo health review of 2026-12-15
(`docs/health/2026-12-15-m2.md`) and does not repeat it. Every finding was
read in the code; what was not checked is listed at the end.

## Verdict

**The design holds. Nothing blocks M3.** The package walls of D§2 stand in
the real imports. The store is pure. Server text reaches the screen only as
`sanitize.Safe`. The reconnect and recovery code follows D§6 step by step,
and D§6 follows §4.3.5. The connection states, the phases, the limits and
the invariants I1 to I4 are in the code as written.

What drifted is at the edges of `client`, not in its core. Four places are
built in a shape that M3 will multiply: who owns the saved positions, how
the UI learns about rooms, what the outbox can hold, and how a request
waits and retries. Each is cheap to settle now and costly after five M3
slices have copied it.

Counts: **0 blockers, 4 major, 9 minor, 4 nits.**

The v10 and v11 question has one answer for recovery: nothing in §4.3
differs between them (D§1), so one model serves both. "Fallback" here means
a missing capability (`history`, `rooms`), not a version.

---

## Major

### D-M1. The saved positions have three owners

- **Design:** D§6.2 "When it advances": "the session loop marks the file
  dirty whenever a room's `C`, `T`, or `R` changes". D§5.7 step 1: the
  session writes the old user's entry and copies it for the same account
  under a new `user_id`. The same section then describes what the code
  does instead ("What the UI writes", M2.2f3). The two paragraphs disagree.
- **Code:** `R` is the session's (`internal/client/unread.go:50`,
  `readState`). It reaches the file by a loop through three layers: the
  session sends `Unread`, the UI calls `saveRead`
  (`internal/ui/state.go:141`, called from `unread.go:323` and
  `markread.go:75`), which calls `ui.State.SetRead`, which `cmd`
  implements (`cmd/apron-tui/state.go:107`). At its next start the session
  reads the same file back through a callback that skips the UI
  (`client.Config.SavedReads`, `internal/client/session.go:95-103`, wired
  in `cmd/apron-tui/ui.go:180`). The copy for a new `user_id` (D§5.7
  step 1, N70) is done by the UI (`internal/ui/state.go:40-49`).
- **What it costs:** N132 is a known limit that exists only because of
  this split: the session may settle before the UI has copied the entry
  (NOTES.md, N132). N101 says "revisit with M3". The rules for where `R`
  starts are spread over 41 `N96` cites, 35 in `client` and 5 in `ui`.
- **M3:** its first PR saves `C` and `T` in the same file (PLAN, M3 item
  13). Its read-cursor slice adds the server's cursor as a fourth source
  (D§4.5, §4.6). Each lands on the loop above.
- **Recommendation:** before the M3 checkpoints slice, give the session
  one injected store for what it owns: `Reads(user)`, `SetRead`,
  `SetCheckpoint`, and the copy of D§5.7 step 1. `cmd`'s `uiState` already
  has the locking and the timed write for it. The UI keeps `active_room`
  only, and gets the last run's cursor for its divider in the `Unread`
  event. `tail` keeps `CheckpointMoved`: it must save after it prints
  (I3). `client` still imports no `persist`. This removes N132 and the
  merge code in `ui/state.go`. It also settles the interface that the
  accepted `persist.OpenPositions` (health 2026-12-10 #1) should return.
  Decision 1.

### D-M2. The UI rebuilds room state from deltas; D§3 says snapshots

- **Design:** D§3: "Events carry immutable snapshots", among them
  `RoomList` ("sidebar rows with unread counts and loading flags").
- **Code:** only the pane is a snapshot (`RoomView`). The sidebar's rooms
  are a second model in the UI, kept in step by hand from six event types
  (`internal/ui/rooms.go:256-300`): `RoomsListed`, `RoomsUpdated`,
  `RoomRecovered`, `RoomRecovery`, `RoomRestarted`, and `MessageApplied`
  for a server without `rooms`. `ready` and `failed` are copied from
  events the store already knows as flags. `client` has 25 event types
  (`internal/client/events.go:250-264` and seven more files).
- **Why it matters:** this is the cause behind health #2 (seven handlers,
  `StateChanged` in all seven). A delta the UI misses is silent. The
  relay also moves a room's view behind later events
  (`internal/ui/run.go:118-124`), so a view and the deltas of the same
  change can arrive in either order when the UI is busy.
- **M3:** members, typing, rooms not joined (item 14) and room management
  (item 15) all change what a room row is. Each will pick deltas or a
  snapshot.
- **Recommendation:** make D§3's rule the rule again. What the UI draws
  comes as a snapshot per thing (the room list of a server, a room's
  view, later members and typing). Record events (`MessageApplied`,
  `CheckpointMoved`) stay for `tail` and for rings. Convert the sidebar to
  one `RoomList` snapshot in its own PR after the accepted event switch
  (health #2), before M3's item 14. Decision 2.

### D-M3. The outbox holds posts only; D§5.4 sends every write through it

- **Design:** D§5.4: "Every write goes through the outbox: `message`
  (create and save), `command`, `reactions`, `room_set`, `room_join`,
  `room_leave`, `me {name}`", with writes that set state "stored as
  intents" and checked against the current state before they are sent
  (V-P-6).
- **Code:** an entry is a `Post` and its `postParams`
  (`internal/client/outbox.go:206-241`); `Send` encodes
  `proto.MethodMessage` (`outbox.go:265-284`); the queue is per room by
  `post.RoomID`. Nothing in the 826 lines takes another method or an
  intent. That was right for M2.3.
- **M3:** the commands slice (second PR) sends `command`. Edit, delete,
  reactions, room management and `me {name}` follow. Without a decision,
  each slice adds its own case to a post-shaped queue, or a one-shot
  request beside it, as `status` and `mute` are now (D§5.4 excepts those
  two on purpose).
- **Recommendation:** generalize the entry once: a method, a builder of
  params from the current state, and the "already holds" and "changed
  meanwhile" tests of D§5.4. Do it as its own PR before the first M3 slice
  that adds a write, with the outbox tests unchanged. Decision 3.

### D-M4. Three request lifecycles, and four answers on `retry_after`

- **Spec:** §1.1 gives `retry_after` and says what to do only for the one
  without an `id`. §1.2: a retry keeps its `id`. The rest is open: N61,
  N65, N113, N119.
- **Code:** a recovery's request, a page load and an outbox entry each
  carry their own timer, wait flag, kept `id` and count:
  `recovery{req, reqID, timer, waiting, lastID, resend}`
  (`internal/client/recover.go:157-189`), `pageLoad{req, reqID, lastID,
  timer, waiting, sends}` (`paging.go:63-80`), `entry{reqID, retryAt,
  retries, rewrite}` (`outbox.go:206-241`). `track` holds nine more fields
  for waits (`recover.go:104-146`: `delay`, `waits`, `delayed`,
  `loadWaits`, `loadUntil`, `untilTimer` and others). The rules differ in
  small ways: history fails on the fourth wait in a row
  (`recover.go:834-842`), a post on `MaxRetryAfters` (`outbox.go:709-712`);
  a wait holds one room's loads only (N119).
- **Already accepted:** one classifier for a history reply
  (`historyReply` and `loadReply`, `retryAfter` and `loadRetryAfter`;
  health 2026-12-10 #2).
- **Recommendation:** widen that item by one step. One small request
  type owns send, timeout, the kept `id`, the clamped wait and the count,
  and recovery, page loads and the outbox use it. What each does when it
  gives up stays its own. Behavior and the N-answers do not change. M3
  adds about eight request kinds; they should not bring a fourth copy.
  Decision 4.

---

## Minor

### D-m1. D§2's diagram does not match the imports, and archtest checks half

- **Real imports** (`go list`, non-test): `client` imports `auth`,
  `proto`, `store`, and no `persist` (the diagram has
  `client ──> persist`); `auth` imports `persist` only (the diagram has
  `auth ──> proto`); `notify` imports nothing of the module (the diagram
  has `notify ──> sanitize`); `ui` also imports `proto`, `store`, `auth`
  and `sanitize`; `cmd/apron-tui` also imports `client`, `auth`,
  `persist`, `proto`, `store`, `sanitize`, `notify` and `debuglog`. None
  of these breaks a rule in spirit: `ui` uses `proto` for types and never
  a `proto.Conn`, and `client` got its persistence injected.
- **Enforced** (`internal/archtest/imports_test.go:76-140`): no Charm and
  no `ui`, `render`, `vtembed` under the core packages; `proto` standard
  library only; `sanitize`, `config`, `persist` leaves; allow-lists for
  `out`, `auth`, `notify`, `render`; tools; testutil; `cmd` output.
- **Not enforced:** "`ui` never touches a `proto.Conn`"; what `store`,
  `client`, `debuglog` and `ui` may import; that only `cmd` imports `out`
  and `debuglog`.
- **Recommendation:** correct the diagram, and give archtest one
  allow-list per package that mirrors it, so a new import is a decision.
  Decision 7.

### D-m2. N13 costs more machinery than its case needs

- **Code:** 26 cites outside tests, 25 in `client` and 1 in `cmd`. A close
  on a frame above 1 MiB (`internal/client/ws.go:23`) halves the page
  limit of every room with a request pending, over up to six connections;
  a room at 10 runs alone and holds every other room and page load
  (`paging.go:411-417`, `recover.go:325`); page loads keep a second limit
  for the process (`sessionState.loadLimits`); `track.tooLarge` and
  `track.loadTooLarge`.
- **Evidence:** NOTES N13: a local apron-go/11 returned 200 messages of
  8 KB as one 1.6 MiB frame. Long messages are normal where bots write.
  Each such page now costs a reconnect of the whole server.
- **Spec:** §1 asks to accept 256 KiB; it sets no upper limit for a
  client. A page of 200 records of legal size can reach tens of MiB.
- **Recommendation:** raise the read limit to a size a real page fits
  (8 or 16 MiB, measured on the Pi), keep one halving rule, and drop the
  run-alone rule and the second limit: at 10, the rooms pending fail with
  the too-large reason and `R` retries. This changes N13's interim
  answer. Decide it before the `client` split, which would otherwise move
  this code. Decision 5.

### D-m3. `Config.Checkpoints` means two things

- **Code:** the flag makes the session report `C` (`recover.go:1035`). It
  also turns on seeding from the positions known in the process
  (`recover.go:1082-1085`, called at each sign-in: `session.go:1196`,
  `identity.go:54`, `identity.go:226`).
- **M3:** the checkpoints slice will set it in the UI. A user who comes
  back in the same process (a sign-in as another user and back) then
  resumes from `C` under a page cap, which D§6.2 rules out ("in the UI
  `C0` is never a resume point") and the `PageCap` comment warns against
  (`session.go:107-113`). No message is lost; the room opens with only
  what is new.
- **Also:** `Start`, `Rebuild`, `OpenThreads`, `Positions`, `Checkpoints`,
  `PageCap` and `SavedReads` are seven knobs for two callers
  (`cmd/apron-tui/ui.go:177-180`, `tail.go:230-240`). `New` checks none of
  the pairs (`session.go:199-217`).
- **Recommendation:** in the M3 checkpoints brief: reporting must not
  seed; `New` refuses `Positions` with `PageCap`; a test pins that the UI
  never resumes from a known position. No decision needed.

### D-m4. UI-to-client commands come in three shapes

- **Design:** D§3: methods "enqueue a `client.Command`"; the session loop
  "owns all state ... No locks".
- **Code:** there is no `Command` type. Latest-wins state sits behind
  three mutexes on `Session` (`session.go:171`, `session.go:180`,
  `outbox.go:244`) with a poke. One-shot asks are closures on a 16-slot
  channel (`session.go:216`). A full channel returns `false` for some
  (`mute.go:93`, `status.go:106`) and drops others without a word
  (`recover.go:528` `Retry`, `paging.go:150`).
- **Recommendation:** the code's shapes are sound; write them into D§3
  (and the accepted `client/doc.go`) as the rule: a mailbox for what the
  UI repeats, the outbox for every write, a queue that answers `false`
  for the rest. Make `Retry` answer too.

### D-m5. D§3 names commands and events the code does not have

- D§3 lists `Save`, `React`, `Join`, `Leave`, `SetRead`, `SetTyping`,
  `Me`, `RunCommand`, `Discard`, and the events `ConnState`, `ServerInfo`,
  `RoomList`, `Members`, `Typing`, `Outbox`. The code has `Send`,
  `RetrySend`, `DiscardSend`, `Read`, `MarkRead`, `Scrolled`, `SetMute`,
  `SetStatus`, and `StateChanged`, `ServerChanged`, `OutboxChanged`.
- **Recommendation:** the code's names are fine. Replace D§3's lists with
  a pointer to `client/doc.go` once the split writes it, and name M3's
  methods there as they land.

### D-m6. "Failed" is kept in three places

- `track.phase == PhaseFailed`, `track.failed` (true also while the room
  is pending again, `recover.go:93-95`) and the store's flag
  (`store/view.go:112`), which "can be cleared by a reset meanwhile".
  `PhasePending` and `PhaseRecovering` differ only in whether a request
  runs, which `recovery.queued` and `recovery.slot` also say.
- **Recommendation:** no change to behavior is needed, and D§6.3's five
  phases are the documented model. If the `client` split makes it free,
  keep "failed" in the store only. Otherwise drop this.

### D-m7. A server without `rooms` has a growing special path

- **Spec:** §3.4 requires that a client works without `rooms` and learns
  a room from its messages. That part is small and must stay.
- **Code:** the `history` probe without `room_id` (N6) adds
  `RoomsListed.Partial` and branches in `client`, `ui` and `tail` (19
  cites), with N62, N72 and N81 around it. NOTES: no such server is
  known.
- **Recommendation:** freeze it. Keep what exists and its tests. M3
  features that need `rooms` (threads, rooms not joined, room management)
  are left out without it, and no M3 slice extends the probe. Decision 6.

### D-m8. DESIGN has become a log of slices

- 5,185 lines. Rules cite the slice and brief that changed them (D§4.4,
  D§4.5, D§6.4), one table cell in D§4.4 is over 900 characters, and
  D§6.2 holds two answers to one question (D-M1).
- **Recommendation:** no rewrite. A rule for M3 on: DESIGN states the
  rule as it is now; the brief and NOTES hold how it got there; a section
  loses its slice references when a slice next touches it. Decision 8.

### D-m9. "Slow work never runs on the Bubble Tea goroutine" is not built

- **Design:** D§3: markdown of large texts runs "in workers with a
  budget".
- **Code:** `internal/ui` starts two goroutines, neither a worker
  (`run.go:94`, `terminals.go:264`). Markdown is bounded by size instead
  (N75, 8 KiB), and the pane decodes messages in `build` on the UI's
  goroutine (health #4).
- **Recommendation:** the code is right for M2 and M3. Say in D§3 that
  rendering is bounded by N75 and that the worker comes with `vtembed`
  (M4), where it is needed.

---

## Nits

- **D-n1.** D§4.4 says "there are three" display modes; the store has
  four (`store/view.go:9-27`, `Loading`). The bullet below the table
  already describes it. Fix the count.
- **D-n2.** `internal/debuglog`'s package comment names only `--debug`
  (`redact.go:1-2`); the package also writes `reads.log`. The health
  review says `client` imports `debuglog`: it only names it in two
  comments (`session.go:68`, `session.go:73`) and one test.
- **D-n3.** D§2's table lists `tools/pages-index` only; `tools/handcheck`,
  `tools/repo-health` and `tools/roi` exist.
- **D-n4.** The diagram's `notify ──> sanitize` is not a real import
  (archtest's comments at `imports_test.go:112` and `124` repeat it).
  Keep the arrow as the rule for M4: when `notify` gains OSC 9 and 777
  with message text, its functions should take `sanitize.Safe`.

---

## The package boundaries (D§2)

They hold. `proto` is standard library only. `store` imports `proto` and
does no I/O, starts no goroutine and reads no clock. `client` imports no UI
package, no `persist` and no `config`: files and logs are injected
(`Config.Log`, `ReadLog`, `Frames`, `SavedReads`). `ui` draws through
`seg{text sanitize.Safe}` (`internal/ui/line.go:121-130`) and never holds a
`proto.Conn`. `cmd` prints through `out`, and every route in `out` passes
`sanitize.Block` (`internal/out/out.go:46-160`).

Logic in the wrong layer: one case, D-M1 (the copy of saved cursors for a
new `user_id` is in `ui`).

**The D§2 rows (health #6).** `internal/out` already had its row, and it is
correct: it imports `sanitize` and `render` only, and archtest enforces
that. `internal/debuglog` had none. Added: its row in the table, its arrows
in the diagram, and a paragraph under "Why the extra packages". It imports
`persist` and `sanitize`, which are the right two: the private-file rules
(D§9.6) and the escaping of each redacted line. Only `cmd` imports it.
`go test ./internal/archtest` passes; archtest does not read the table.

---

## Design debt from interim answers

All but three NOTES rows are open, as expected: most are "ours" or wait
for the spec's authors. Five groups have grown into flags and branches
that one decision would shrink.

| Group | Rows | Where it shows | One decision |
|---|---|---|---|
| Where `R` starts and who saves it | N96, N101, N128, N131, N132; held back: N120 to N123 | `client/unread.go` (873 lines), `ui/state.go`, `ui/unread.go:253`, `cmd/apron-tui/state.go` | D-M1: the session owns the saved positions. With M3's server cursor, `R` starts at the greatest of the saved and the server's value (D§4.5). |
| `retry_after` | N61, N65, N113, N119 | `recover.go:834-889`, `paging.go:331-377` and `702-723`, `outbox.go:700-715`, nine `track` fields | D-M4: one request type; the rules stay. |
| Pages above the read limit | N13 | 26 cites outside tests; `track.limit`, `tooLarge`, `loadTooLarge`, `loadLimits`, the run-alone rule | D-m2: a larger read limit, one halving rule. |
| A server without `rooms` | N6, N62, N72, N81, part of N89 | `RoomsListed.Partial`, `identity.go:266-300`, `tail.go:395`, `512`, `603` | D-m7: freeze. |
| Where `tail` starts and resumes | N20, N63, N68, N69 | `Config.Start`, `Rebuild`, `OpenThreads`, `Positions`, `Checkpoints` | D-m3: split the flag, check the pairs. |

Not debt, though they cite many sites: N79 (44 cites) is a feature with
its own screen; the identity rows (N70, N83, N84, N94, N114) follow
§3.3.3's `old` and need their branches; N37 and N92 are the memory limits
of D§4.6.

---

## The reconnect and recovery model

**It holds, and it is close to the least that the decisions allow.**
Checked against §4.3.5, not only D§6:

- Step 1, buffer from `auth` or a join: `beginBuffering`, `trackJoined`
  (`recover.go:243`, `414`). Only `pending` and `recovering` rooms buffer
  (P-B2).
- Step 2, `H` from the room record of this connection, keep only what is
  above it: `recover.go:654-660`, `966-969` (N15 is the spec's own words).
- Step 3, forward from `C + 1` with `before: H`; next position from
  `last_log_id` only: `recover.go:732-739`, `957` (§4.3.2).
- Step 4, apply the buffer, `C := H`: `complete`, `recover.go:963-1010`.
- "Clears the state of the room": `recover.go:677-683`, `899-908`. The
  newest page after a clear is the named deviation of D§6.8 (N20).

What goes beyond the spec, and why it should stay:

- **Segments and the page cap** are decision 3. Gap rows, `LoadNewer` and
  the held loads all follow from it.
- **`C` moves page by page** (I2d, N67). Safe by §4.3.2: a forward slice
  has no hole and its bounds are taken before compaction. The cap needs
  it, and a drop during a long catch-up resumes instead of starting over.
- **A new recovery when a frame shows a head above `C`** costs one request
  and covers N64 (order across kinds).
- **Five phases:** `direct` and `failed` are needed for a server without
  `history` and for V-P-1. See D-m6 for the one overlap.

Simplifications, in order of value:

1. One request type for recovery and page loads (D-M4, with the accepted
   split).
2. N13 with a larger read limit (D-m2).
3. The session's seven knobs checked as two profiles (D-m3).

What M3 needs from it:

- **Checkpoints** (item 13): no new machinery. `CheckpointMoved` and
  `persist.Positions.SetCheckpoint` exist. Mind D-m3, and decide D-M1
  first.
- **Threads:** `T` is `C` of a tracked thread; `open`, `openWatched` and
  N91 are in place (`recover.go:373-412`).
- **Edits, deletes, reactions:** incoming ones are the replay rule
  already. Outgoing ones need D-M3; the outbox already waits for the
  room's recovery (`outbox.go:559`).
- **Read cursor sync:** one more input to `R` (D§4.5). It does not touch
  recovery. It lands on D-M1.

---

## How this bears on the step 3 refactors

- **The `client` split** (2026-12-10 #2): decide D-m2 first, so the split
  does not move code that goes. Widen its classifier to D-M4. Its
  `doc.go` is the home for D-m4 and D-m5.
- **One set-up for the commands** (2026-12-10 #1): `persist.OpenPositions`
  should return what D-M1 decides.
- **The event switch** (2026-12-15 #2): keep it "moves only". D-M2's
  snapshot is a PR after it.
- **The key dispatch** (2026-12-15 #5): no bearing.

---

## Decisions for the owner

| # | Decision | Options | Recommendation | Decision |
|---|---|---|---|---|
| 1 | Who writes `R`, `C` and `T` to `state.json` (D-M1) | (a) the session, through one injected store, before the M3 checkpoints slice; the UI keeps `active_room`; `tail` keeps its event. (b) as now: the UI writes `R`, and adds `C` and `T` from `CheckpointMoved`; N132 stays. | **(a)**. (b) is less work now and leaves the loop for the read-cursor slice. | (a), accepted 2026-12-15 |
| 2 | How the UI learns what it draws (D-M2) | (a) snapshots per thing, as D§3 says: every new M3 event, and the sidebar as one `RoomList` in its own PR after the event switch. (b) snapshots for new M3 events only; the sidebar stays on deltas. (c) deltas, with the one switch as the guard. | **(a)** | (a), accepted 2026-12-15 |
| 3 | When the outbox learns other writes (D-M3) | (a) once, in its own PR before the first M3 slice that adds a write. (b) in each slice, as its write comes. (c) posts only; other writes are one-shot requests like `status`, and D§5.4 is changed to say so. | **(a)** | (a), accepted 2026-12-15 |
| 4 | How far the accepted history-reply classifier goes (D-M4) | (a) one request type for recovery, page loads and the outbox; behavior unchanged. (b) as accepted: history replies only. | **(a)** | (a), accepted 2026-12-15 |
| 5 | Pages above the read limit, N13 (D-m2) | (a) keep. (b) a read limit of 8 or 16 MiB (measured on the Pi), one halving rule, no run-alone rule, no second limit; decided before the `client` split. | **(b)** | (b), accepted 2026-12-15 |
| 6 | A server without `rooms` in M3 (D-m7) | (a) every M3 feature gets a path without `rooms`. (b) freeze: what exists stays; M3 features that need `rooms` are left out without it. (c) remove the probe of N6 and keep only rooms learned from messages. | **(b)** | (b), accepted 2026-12-15 |
| 7 | D§2's import rules (D-m1) | (a) correct the diagram and give archtest an allow-list per package, as a tooling-size PR in step 3. (b) correct the diagram only. (c) leave both. | **(a)** | (a), accepted 2026-12-15 |
| 8 | DESIGN as the record of slices (D-m8) | (a) from M3 on, DESIGN states the current rule; a section loses its slice references when next touched. (b) leave it. | **(a)** | (a), accepted 2026-12-15 |

No decision is needed for D-m3, D-m4, D-m5, D-m9 and the nits: they are
doc fixes or lines for a brief. D-m6 is "with the split, or dropped".

## Not checked

- Every drawing path in `internal/ui` line by line. The boundary was
  checked at the type (`seg`, `sanitize.Safe`) and by the 39 uses of
  `testutil/hostile` in the tests, not by reading each view.
- D§7 (sign-in), D§8 (UX) and D§9 beyond the boundary: only spot checks.
  The sign-in paths have the conformance run; the UX has the hand checks.
- The sizes in decision 5 on the Pi. No frame was measured.
- How many lines D-M1 and D-m2 would remove. The cite counts are exact;
  the savings are estimates.
- No test beyond `go test ./internal/archtest` was run: this review
  changed docs only.

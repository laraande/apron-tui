# fix-closed-app-unread: messages from while the app was closed get no unread mark

Agreed: 2026-12-12
Kind: fix

## Symptom

Messages posted in a room while apron-tui was closed show under the
`new messages` divider when you open the room, but the sidebar never
marks the room unread (no `●`, no mention count). At start, a tracked
room's first recovery counts all it holds as read (`settle`,
`internal/client/unread.go`): R starts at the room's newest message. The
cursor the last run saved (state.json's `read`) places only the divider
(`divFor`, `internal/ui/state.go`). Both follow N96's interim answer,
pinned by `TestN96_SavedReadPlacesDividerOnly`: "counting from the saved
`read` waits for M3's read cursor sync". The user decided on 2026-12-12
that this is a bug to fix now, before M3 (BACKLOG Bugs entry, #245).

Found in `reads.log` (2026-12-12, the public demo, aprond v11, #General):
the run's first `saved` line for the room had the last run's cursor; its
`r-set` had `"why":"first-recovery"`, `"count":0`, R the room's head; the
`divider` line had `"why":"opened"`, `"unread":0`, and `"saved"` below
`"r"`. Severity: medium. The sidebar hides the messages that came between
runs, which is the main reason to look at it.

The saved cursors live in the UI's state (`ui.State.Reads`, by user_id,
implemented by `uiState` in `cmd/apron-tui/state.go`), not in the client.
The client gets them through a new `Config.SavedReads`, as it gets
`tail`'s saved checkpoints through `Config.Positions`.

## Reproducing test

`TestN96_SavedReadStartsCount` (`internal/client/unread_test.go`) fails
at the brief commit; it doesn't build, since `Config.SavedReads` doesn't
exist yet:

```
unread_test.go:1271:6: c.SavedReads undefined (type *Config has no field or method SavedReads)
```

It starts a session whose `SavedReads` gives user `ada` saved cursors
for rooms a, b, d and e, and lists five rooms with ids k*1000+80 to
k*1000+120 (one id range per room: the same id in two rooms would be a
move). Each room's first recovery brings five messages, the fourth a
mention of you. It wants:

- a (saved at 90): R 90, 3 unread, 1 mention;
- b (saved at 90, your own message at 100): R 100, 2 unread, 1 mention
  (N128: a message you posted from another client means you read up
  to it);
- c (no saved cursor): R at the newest message, nothing unread, as today;
- d (saved above the newest message): the same, as today;
- e (saved at 50, below the oldest message held, with more history
  before the page): R 50, 5 unread, 1 mention, `Lower` (the count is a
  lower bound);
- no `Notify`: a first recovery rings nothing.

Rooms c and d are the unchanged cases the fix newly reaches. They pass
with today's code and are there so that a fix that takes the saved cursor
without comparing it fails. The test was checked against a throwaway
implementation before this commit: every room matched. The builder may
tighten it, never weaken it.

## Intended behavior

- **F1** When a tracked room settles after its first recovery (`settle`:
  why `first-recovery`, `failed-recovery`, `was-direct` or
  `thread-opened`), R starts at the lower of the R it would start at
  today and the saved start. The saved start is the cursor
  `Config.SavedReads(userID)` gives for the room, raised to your newest
  message (the current `user_id`) held in the room with an id above it
  and at or below today's R (N128). With no saved cursor (nil
  `SavedReads`, no entry, 0), or one at or above today's R, R starts as
  today.
- **F2** The count then follows from R as for any R: messages after it
  count, mentions of you as mentions, your own messages not. When the
  room doesn't hold every message after R, `Lower` says the count is a
  lower bound, as `lower` already decides. The sidebar shows it with no
  change in the UI: `●`, or `(n)` / `(n+)` for mentions.
- **F3** Settling from a saved cursor rings nothing: a first recovery
  rings nothing, as today (`missed`). The user's choice, 2026-12-12.
- **F4** Unchanged: a room joined while running (`joinedRead`, R from 0
  or what was read of it while direct), direct rooms and their
  watermark, `Read` moving R forward only, and later recoveries (a
  reconnect) leaving R where it is.
- **F5** A room whose log started over in this process (N3,
  `restartRead`) never takes a saved cursor again in this process: the
  old log's ids don't fit the new one. After a change to another account
  (`resetReads`), each tracked room settles again from the new user_id's
  saved cursors.
- **F6** The UI passes its saved cursors: `cmd/apron-tui/ui.go` sets
  `Config.SavedReads` from the server's saved state (`Reads`). `tail`
  and the other commands don't set it.
- **F7** The `r-set` line in `reads.log` says when a saved cursor set R:
  a `saved` field with the cursor used (0 when none was used), so a later
  log shows why the count started where it did.
- **F8** The divider keeps its rule (`divFor`, N128); with R now at the
  saved start, it sits at R. `TestN96_SavedReadPlacesDividerOnly` no
  longer holds ("no mark"): it is renamed and rewritten to what is now
  true (the divider at the saved cursor, the mark from the client's
  count), or replaced by a UI test that does. The rename goes in the
  Tracker.
- **F9** Docs: NOTES N96's paragraph on the saved cursor (it "places the
  divider, not the count", "counting waits for M3") says the saved
  cursor now starts the count (F1), with the user's decision of
  2026-12-12; N96's Tracker row names the new tests and drops or renames
  the old one. DESIGN §4.5's text on M2.2f3 ("to place the divider after
  a restart, not to count ... the count does not change") and the
  comment above `loadState` ("Counts start as before (N96)") say the
  same. README's "Unread messages" says that messages that came while
  apron-tui was closed count as unread.

## Code

- `internal/client/session.go`: `Config.SavedReads func(userID string)
  map[string]store.LogID`, documented next to `Positions` (F1, F6);
  read-only, called from the session's goroutine.
- `internal/client/unread.go`: `settle` takes the saved start (F1); the
  room's restart (`restartRead`) keeps it from being used again (F5);
  `newRead`'s `r-set` line gets `saved` (F7).
- `cmd/apron-tui/ui.go`: sets `SavedReads` from the server's `uiState`
  (F6). `uiState.Reads` takes its lock, so it is safe to call from the
  session.
- `internal/ui/state.go`, `internal/ui/state_test.go`: the comment above
  `loadState`, and `TestN96_SavedReadPlacesDividerOnly` (F8).
- `NOTES.md` (N96 and its Tracker row), `docs/DESIGN.md` §4.5,
  `README.md` (F9). The NOTES change is the PR's `docs(notes)` commit;
  DESIGN and README go with the code.
- Tests: the reproducing test, and those the checklist names.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN96_SavedReadStartsCount` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestN96_SavedReadStartsCount |
| C2 | A thread opened while running (`thread-opened`) and a room that was direct and is now tracked (`was-direct`) also start at the lower of their usual R and the saved start; live messages counted before the recovery stay unread | F1 | test |
| C3 | A failed first recovery (`failed-recovery`) with a saved cursor below its R starts there, with `Lower` | F1; F2 | test |
| C4 | Your newest message after the saved cursor raises the start; one at or below the saved cursor, or above today's R, does not | F1 | test |
| C5 | A room joined while running starts as today with a saved cursor present (R 0), and a reconnect's recovery doesn't move R back to a saved cursor | F4 | test |
| C6 | After the room's log starts over (N3), its settle ignores the saved cursor; after a change to another account, rooms settle from the new user_id's cursors, and not from the old one's | F5 | test |
| C7 | `ui.go` sets `SavedReads`, and the UI's sessions get the cursors of the signed-in user | F6 | test |
| C8 | The `r-set` line has `saved`: the cursor used, or 0 | F7 | test |
| C9 | The UI test that replaces `TestN96_SavedReadPlacesDividerOnly` checks the divider at the saved cursor and no longer expects "no mark" | F8 | test |
| C10 | N96's paragraph and Tracker row updated: the saved cursor starts the count, the user's decision of 2026-12-12, the new tests named, the old one dropped or renamed | F9 | notes N96 |
| C11 | DESIGN §4.5, the `loadState` comment and README's "Unread messages" say what F1 says | F9 | design 4.5; readme Unread messages |
| C12 | Hand check: a room with a saved cursor, and a message from someone else after it posted while apron-tui is not running, shows `●` in the sidebar at start and opens with the divider above that message (new `handcheck/closed-app-unread.hc`, set up as `m2.2f3.hc` and `own-message-divider.hc`) | F1; F2 | hc closed-app-unread.hc |
| C13 | Settling from a saved cursor rings nothing, for a room with mentions among the messages it counts | F3 | test TestN96_SavedReadStartsCount |
| C14 | The whole suite passes with `-race` | F4 | test |

## Out of scope

- Reading or sending the server's read cursor (spec 4.6 `activity`):
  M3.x.
- Direct rooms (threads not opened, servers without history): their
  watermark rules (N96) stay. They hold nothing from between runs to
  count.
- Ringing for messages from between runs (F3: the user chose no bell).
- Saving the cursor at your own message at start.
- `tail`'s checkpoints (`Positions`).

## Stop and ask

- If `cmd/apron-tui/ui.go` makes the session before the server's saved
  state can be read, so `SavedReads` can't reach it at construction,
  stop: don't call the UI's state from the client in another way.
- If F1 seems to need the UI's `savedRead` map (this run's cursors as
  well as the file's) instead of the saved state's `Reads`, stop.
- If a same-account change of user_id (N70) seems to need the old
  user_id's cursors at settle, stop.
- If an existing test other than `TestN96_SavedReadPlacesDividerOnly`
  has to change what it expects, stop and name it.

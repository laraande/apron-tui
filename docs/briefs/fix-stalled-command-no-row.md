# fix-stalled-command-no-row: a rowless entry with no answer can't be ended

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "A written command or `/nick`
with no row and no answer can't be ended".

A command with no room (slice M3.1b2, B9) or a `/nick` name write
(M3.1b3, B1) that was written and gets no answer stays Sending in the
outbox. It has no row, so there is nothing to press `R` or `x` on; the
status bar shows `1 unsent · no reply`. A stalled `/nick` also holds
its queue, so every later `/nick` waits behind it, until the connection
drops (or `/reconnect`), or the user quits with `quit and drop 2
unsent, 1 may still post?`. Found by the code review of slice M3.1b3,
2026-12-16. Severity low: it needs a server that never answers a
written request on a connection that stays up.

The same holds for every other rowless kind that `commandsFailed`
(`internal/ui/command.go`) already ends on a failure: a leave, a join,
a create, a change of a room, and an add or remove of someone. The user
chose (2026-12-20) to cover all of them, to end them at the stall
rather than give `R` and `x` a way to reach them, and the words below.

The client already marks a Sending entry `Stalled` at
`client.StalledAfter` (30 s after it was written,
`internal/client/outbox.go`, `outboxStep`), and sends an
`OutboxChanged`. Today only a post's row reads it (`no reply yet`, with
`R` and `x`); a rowless entry is listed, counted, and never ended.
`Session.DiscardSend` already discards a Sending entry and forgets its
request, so a late answer is dropped.

## Reproducing test

These fail at the brief commit (`internal/ui/stalled_test.go`):

- `TestStalledNickDropped`: a `/nick Ada` entry, written, then listed
  as stalled. Wants the bar line (F2), the entry discarded through the
  session (`discards` = [201]), and nothing left unsent. Fails today
  with `bar "› /nick Ada"`, `discards []`, `still 1 unsent`.
- `TestStalledRoomlessCommandDropped`: a roomless `/help`, stalled.
  Wants the bar line, its server-log entry `(no room) › /help — no
  reply in 30 s` (F3), and that the same stalled entry listed
  again is not discarded or said again (F1).
- `TestStalledUnsavedLine`: an unsaved line's bar has no `; it is in
  the input history` (F2).
- `TestStalledRowlessKindsDropped`: a leave, a join, a create, a change,
  an add and a remove, each stalled, each discarded with the words.
- `TestStalledJoinEndsFollow`: a stalled `/join lab` ends its follow, so
  the room's row arriving later does not open it (F4).
- `TestN145_NoLinkAfterStallDrop`: a roomless `~private` notice while
  the command is written stays under its entry; one after the drop is
  not (F5).
- `TestN142_NickAfterStallDrop`: after the drop, `/nick Lars` (the name
  held) says `your name on Example Chat is already Lars; nothing sent`
  and sends nothing (F7).

The "listed again" case of the second test is a real test only if the
second `OutboxChanged` still lists the entry after the shell dropped it
(a session event already in flight): the test feeds it so. The test
file also holds TestStalledRowEntriesKept (F6), which passes today and
must still pass.

## Intended behavior

- **F1** On an `OutboxChanged`, each rowless entry (the kinds
  `commandsFailed` handles: a command with no room, a name write, a
  leave, a join, a create, a change, an add or remove) that is Sending
  and `Stalled`, and was not stalled in the outbox before the event, is
  discarded through the session (`discardPost`) and dropped from the
  shell's outbox (`dropOut`), so it no longer counts as unsent and no
  longer holds its queue. It is said once: an entry the session no
  longer holds (`discardPost` reports false) is not said again.
- **F2** The status bar says, in the warning style, the entry's line as
  `commandsFailed` builds it (`/nick Ada`, `/join #Lab`, the change's
  and the member's lines), then:

  ```text
  <line>: dropped, no reply in 30 s; the server may still do it; it is in the input history
  ```

  with `; it is in the input history` left out for an unsaved line (as
  for a failure). The bar cuts it to the width left, as it cuts a
  failure's line today; at 44 columns the start (`/nick Ada: dropped,
  no reply in 3…`) shows, which the user agreed (2026-12-20, after the
  run found the first words cut to `dropp…`).
- **F3** A command with no room gets its server-log entry, warning
  style: `(no room) › /help — dropped, no reply in 30 s`. The other
  kinds get no log entry, as on a failure.
- **F4** A dropped join or create ends its follow (`joinFailed`), as a
  failure does.
- **F5** N145: the link from roomless `~private` notices to the command
  ends at the drop; notices linked while it was written stay under its
  entry; a later one is a notice of its own.
- **F6** An entry with a row (a post, a command with a room) is
  unchanged at the stall: its row says `no reply yet`, with `R` and `x`;
  nothing is discarded.
- **F7** N142: once dropped, a name write no longer waits
  (`nameWaits`), so a `/nick` of the name held says it is already so.

- **F8** A silently dead link drops nothing (the user, 2026-12-20,
  after the run's reviews): the drop of F1 fires only once the server
  has been heard (a frame or a pong, the wire's `lastHeard`) after the
  entry was written. The client gives the entry a flag for that (a new
  `OutboxEntry` field set when it is Stalled and the server was heard
  since its write; the name is the builder's), and the UI drops on that
  flag, never on `Stalled` alone. On a link that died silently the
  entry stays Sending until the dead-link check ends the connection;
  it then becomes Unconfirmed and is sent again under the same id
  after the reconnect, as before this fix (N4). A post's `Stalled` and
  its `no reply yet` row are unchanged.

## Code

- `internal/ui/command.go`: `commandsFailed` (or a sibling it calls)
  ends the stalled rowless entries as F1-F5 say; the shared parts (the
  line, `; it is in the input history`, `joinFailed`, `delete(s.cmds)`)
  are not copied twice.
- `internal/client/outbox.go`: the F8 flag on `OutboxEntry`, set in
  `outboxStep` from the wire's `lastHeard`; a frame heard after the
  30 s mark sets it at the next step. Client tests: written, nothing
  heard for 30 s and more: Stalled, flag unset; then a frame: flag
  set; a connection that drops first: Unconfirmed and sent again with
  the same id (a fakeserver test). The BACKLOG entry "A rowless write
  on a link not yet found dead is dropped, not sent again" that the run
  filed is removed (this fix closes it), and DESIGN 5.4's sending row
  no longer names that cost.
- The red tests' `stalledAt` helper also sets the F8 flag (needed by
  the new rule, not a weakening); a UI test that an entry Stalled
  without the flag is not dropped.
- `internal/ui/outbox.go`: `outboxEvent` already calls `commandsFailed`
  with the outbox before the event; no change expected there.
- NOTES.md: N145's text says the stalled command now ends at 30 s
  (no more "until the connection drops"), and its BACKLOG reference
  goes; its Tracker row adds `TestN145_NoLinkAfterStallDrop`. N142's
  Tracker row adds `TestN142_NickAfterStallDrop`.
- `docs/BACKLOG.md`: the entry named in the Symptom is removed.
- `handcheck/fix-stalled-command-no-row.hc` (C11).
- Tests: the reproducing tests; a golden of the status bar with the
  F2 line at 44 columns and at 100.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The seven reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Each rowless kind, stalled, is discarded once and no longer counted as unsent; listed again in flight, not said again | F1 | test |
| C3 | The bar's words exact, warning style, saved and unsaved | F2 | test |
| C4 | A golden of the status bar with the F2 line at 44 columns (cut with the ellipsis) and at 100 | F2 | golden |
| C5 | The roomless command's log entry exact | F3 | test |
| C6 | A stalled join and a stalled create end their follow | F4 | test |
| C7 | N145's entry and Tracker row updated; the test named | F5 | notes N145 |
| C8 | A stalled post and a stalled command with a room keep their rows, nothing discarded (TestStalledRowEntriesKept) | F6 | test |
| C9 | N142's Tracker row names TestN142_NickAfterStallDrop | F7 | notes N142 |
| C10 | The BACKLOG entry is removed | Symptom | test |
| C11 | `handcheck/fix-stalled-command-no-row.hc`, against aprond: a `/nick` and a `/join` that aprond answers end as before (the name shown, the room opened); after a 31 s wait the bar shows no `dropped` and the unsent count is gone | F1, F6 | hc fix-stalled-command-no-row.hc |
| C12 | Hostile data: the line in the bar and the log goes through `sanitize` as a failure's does (`say`, `oneLine`, `logCommand`); a test with a hostile `/nick` name and a hostile command text, stalled | F2, F3 | test |
| C13 | A client test: Stalled with nothing heard since the write leaves the flag unset; a frame heard after it sets it; a dropped connection sends the entry again with the same id (fakeserver) | F8 | test |
| C14 | A UI test: a rowless entry Stalled without the F8 flag is not dropped | F8 | test |

The stall itself has no hand-check scenario: it needs a server that never
answers on a connection that stays up, which a local aprond can't give (a
paused aprond drops the connection at the 30 s ping). C4's golden shows
the bar; C11 checks by hand that answered entries are never dropped.

## Out of scope

- Letting `R` or `x` reach a rowless entry (the option the user did not
  pick).
- A changed `StalledAfter`, or a stall mark for entries not yet
  written.
- Any client change beyond F8's flag (the stall mark's time,
  `DiscardSend`, the dead-link check).

## Stop and ask

- Any change to the words in F2 or F3, or to which kinds are dropped.
- A need to change `internal/client` beyond F8's flag.

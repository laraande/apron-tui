# fix-tail-refused-status: tail stays silent, or gives a wrong hint, after a refusal

Agreed: 2026-12-23
Kind: fix

## Symptom

Three low bugs in the status lines of `tail` (`cmd/apron-tui/tail.go`),
one PR (the user's trial of fix batches, 2026-12-23; the low-bug hold is
lifted for these three only). All were found by code reviews, by reading
the code; none was seen in use. It fixes these `docs/BACKLOG.md` Bugs
entries:

1. "`tail '#title'` stays silent after a refused re-listing". After a
   full listing with no match, `tail` promises `printing it once you join
   it`. If the server then answers `room_list` with `unsupported` (N62),
   no join can resolve the name, and nothing corrects the promise. Two
   causes: `fullList` is cleared only at `Backoff`, so a listing again on
   the same connection (DESIGN 5.7) keeps it; and `saidRefused` is never
   cleared, so a promise made after the refused line is never corrected.
2. "`tail` doesn't say what a refused room list leaves unrecovered". The
   client goes live tracking no room, so nothing recovers. The reconnect
   lines (`tailer.state`) and the `--resume` line (`resumeLive`,
   `cmd/apron-tui/resume.go`) look at the capabilities alone, not at
   `fullList`, so messages are missed without a word.
3. "`tail` suggests `--save` after a save refused for a newer file". A
   refused save makes the credentials ephemeral (`Grant.Signed`), so the
   next rotation takes the N49 branch of `internal/client/signin.go` and
   sets `Unsaved`. `tail` then prints `--save stores it for later runs`,
   but `--save` refuses that file too (DESIGN 7.7).

Bugs 1 and 2 share a cause: `tail` does not act on a refused list. Bug 3
has its own cause, in the same file.

## Reproducing test

In `cmd/apron-tui`. Each fails at the brief commit; the builder may
tighten them, never weaken them.

- Bug 1: `TestN44_RefusedAfterJoinPromise` (`tail_test.go`) compares
  every line that names the room, over seven orders of listings and
  refusals. `TestN44_ListingRefusedLineCases` has one case changed, from
  0 lines to 1: "listed, then refused again on the same connection".
- Bug 2: `TestN62_TailRefusedListSaysNotLoaded` (`identity_test.go`)
  compares all lines but the live and reconnecting ones, over ten orders,
  with and without `--resume`.
- Bug 3: `TestN49_RefusedSaveNoSaveHint` (`token_test.go`), over the fake
  server: a newer `account.json` is written while the sign-in is in
  flight, the save is refused, the connection drops, and the next sign-in
  rotates again. Cases: a stored token, a stored guest, and `--save`.

The cases that pass today (a listing again that succeeds, a matched name,
no `history`, a first connection) reach the new checks and must still
pass.

## Intended behavior

- **F1** A new listing on a live connection starts with no full listing:
  if it is refused while the name is unresolved, the refused line prints:

  ```text
  tail: this server refused the room list, so #<name> prints only if it is a room id, not a title
  ```

- **F2** The refused line prints once, and once more after each line that
  promises `printing it once you join it` (the no-match line, or the
  lost-title line). The no-match line is said once per run and the
  lost-title line only after a match, so a server that lists and refuses
  in turn adds no line per reconnect. The promise needs no words of its
  own.
- **F3** At the first `Live` after a reconnect, on a server with
  `history` and `rooms` and no full listing on the connection, each time:

  ```text
  tail: this server refused the room list; messages sent while disconnected are not loaded
  ```

  Without `history` or without `rooms`, today's lines print instead.
- **F4** With `--resume` and saved positions in use, at a `Live` on a
  server with `rooms` and no full listing, while this user's start was
  not reported yet:

  ```text
  tail: this server refused the room list; --resume prints from now
  ```

  Once per run, sharing `toldNoList` with the line of a server without a
  room list. A later full listing still says where each room starts.
- **F5** `--save stores it for later runs` prints only in a run whose
  account was given for that run alone (`--token`, `--token-stdin`,
  `$APRON_TOKEN` or `--guest`, without `--save`). In any other run the
  warning line prints alone. `storedToken` cannot decide this: it is
  false for a stored guest.

What the connection does, against what `tail` knows (`rooms` offered):

| At | Full listing on this connection | Refused |
|---|---|---|
| first Live | as today | F1/F2 line; F4 |
| Live after a reconnect | as today | F1/F2 line; F3; F4 |
| listing again, then Live | as today | F1/F2 line; F4; no F3 |

## Code

- `cmd/apron-tui/tail.go`: clear `fullList` at `client.Listing` (F1; the
  client sends it before each `room_list`, and `RoomsListed` after it);
  clear `saidRefused` where a promise prints, in `resolve` and `lose`
  (F2); the third case of the reconnect switch (F3); a field set when the
  tailer is made, for F5.
- `cmd/apron-tui/resume.go`: `resumeLive` (F4).
- `internal/client` does not change.
- `docs/COMMANDS.md`: the reconnect paragraph drops its "known bug"
  words and says that `tail` says so where the room list is refused.
- `docs/DESIGN.md` 8.12: the refused line is no longer once per run (F2);
  the reconnect and `--resume` lines where the list is refused.
- `NOTES.md`: N44 (F1, F2; it cites the BACKLOG entry today), N49 (F5)
  and N62 (F3, F4), with their Tests lists and Tracker rows.
- `docs/BACKLOG.md`: the three entries go.
- Commits: one per bug, in the order 1, 2, 3, each with its code, docs
  and BACKLOG entry; then `docs(notes)`. The tests of the three bugs are
  in three files, so that each can move into its own bug's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN44_RefusedAfterJoinPromise`, `TestN44_ListingRefusedLineCases`, `TestN62_TailRefusedListSaysNotLoaded` and `TestN49_RefusedSaveNoSaveHint` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A refused re-listing on one connection prints the refused line; one that succeeds prints none | F1 | test |
| C3 | The refused line comes again only after a new promise; listing and refusing in turn adds none | F2 | test |
| C4 | The F3 line, as quoted, at each reconnect with a refused list; not on a first connection, after a full listing, or without `history` | F3 | test |
| C5 | The F4 line, as quoted, once; a later full listing still says `resuming` | F4 | test |
| C6 | No `--save` hint after a refused save, for a stored token, a stored guest and `--save`; `TestN49_EphemeralNewTokenWarns` passes unchanged | F5 | test |
| C7 | COMMANDS.md no longer calls the silence a known bug, and says what `tail` prints | F3 | readme |
| C8 | N44 names its two tests, in the entry and its Tracker row | Reproducing test | notes N44 |
| C9 | N62 names its test, in the entry and its Tracker row | Reproducing test | notes N62 |
| C10 | N49 names its test, in the entry and its Tracker row | Reproducing test | notes N49 |

## Out of scope

- A recovery still running when a listing again is refused: its missed
  messages are not loaded, and `tail` cannot tell from its events whether
  any were left.
- The words of the refused-save warning, and how the client sets
  `Unsaved`.
- What the UI shows where `room_list` is refused (N84).
- A `denied` reply to `room_list`: it signs out (N62).

## Stop and ask

- Any change to the words of a line quoted here, or to how often it
  prints.
- Any change to when a name resolves (N44).

# fix-read-dropped-mark: a dropped `/read` ends with no status message

Agreed: 2026-12-17
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "`/read` can end with no status
message when its mark is dropped".

`/read` and `/read all` (`markLine`, `internal/ui/markread.go`) save
the line to the input history and clear the draft, then `markRead`
asks the session to mark (`Session.MarkRead`,
`internal/client/unread.go`). The session keeps at most 16 such asks
waiting for its loop (`maxMarks`); past that it drops the ask and
returns false. `markRead` then returns nil: it does not wait on the
dropped ask (B12 of the M2.4b brief, `docs/briefs/M2.4b.md`), and it
says nothing. The status bar answers only the ask it waits on
(`m.marking`), so when none waits, or the one waiting belongs to
another server, the user sees nothing at all. `m` on a gap, older or
failure row goes through the same `markRead` and has the same gap.

Found by the M2.4b slice-build code review (run 3, deferred C3), on
PR #206. Severity low: it needs 16 asks queued while the session loop
is busy (during one connection attempt); nothing is marked wrongly,
only the message is missing.

The user decided (2026-12-17, at this brief): say it on every dropped
ask, whether or not an earlier ask waits; B12 stands, so an earlier
ask that waits is still waited on and its answer, when it comes,
replaces the notice. The draft is not kept: the line is in the input
history already, and Up brings it back.

## Reproducing test

`TestMarkReadDroppedSaysSo` (`internal/ui/markread_test.go`) fails at
the brief commit:

```
markread_test.go:421: "/read", nothing waits: notice "", want "not marked: too busy; mark it again"
markread_test.go:437: "/read", one waits: notice "", want "not marked: too busy; mark it again"
markread_test.go:421: "/read all", nothing waits: notice "", want "not marked: too busy; mark them again"
markread_test.go:437: "/read all", one waits: notice "", want "not marked: too busy; mark them again"
markread_test.go:454: m: asks 1, notice "", want "not marked: too busy; mark it again"
```

It uses the test hook `markHook` (`recordMarks` with `drop` set), which
answers false as `MarkRead` does past `maxMarks`, so the code under
test, `markRead`'s branch for a dropped ask, is the one that meets it.
For `/read` and `/read all` it checks two cases: nothing waits (the
notice is the drop text, and `m.marking` stays empty), and an earlier
`/read` waits (the drop text shows at once, and the earlier ask's
`Marked` answer then says `marked read`). Then `m` on a selected gap
row with a dropping hook. The builder may tighten it, never weaken it.
The existing TestMarkReadDroppedNotWaited (B12) keeps passing
unchanged.

## Intended behavior

- **F1** When the session drops a mark ask (`MarkRead` returns false),
  the status bar says at once, plain style (`stPlain`), as the other
  `not marked:` texts:

  ```text
  not marked: too busy; mark it again
  ```

  for `/read` and `m`, and for `/read all`:

  ```text
  not marked: too busy; mark them again
  ```

- **F2** A dropped ask is still not waited on: `m.marking` keeps the
  last ask queued (B12 of M2.4b), and that ask's answer, when it comes,
  is said as today and replaces the F1 notice.
- **F3** The rest stays as it is: the `/read` line is saved to the
  input history and the draft cleared before the ask (B1, B12), and
  `not connected` / `no room open` come first, as today, keeping the
  draft.
- **F4** README's `/read` paragraph and DESIGN §4.5 ("Marking read on
  purpose", next to `not marked: the room changed; mark it again`) name
  the F1 text and when it shows.

## Code

- `internal/ui/markread.go`: `markRead`, the branch where `queued` is
  false, says the F1 text (by `all`); the doc comments of `markRead`
  and of B12's rule there say so.
- `README.md` and `docs/DESIGN.md` (F4).
- Tests: the reproducing test; no other test changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMarkReadDroppedSaysSo` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A dropped `/read` or `m` says `not marked: too busy; mark it again`, a dropped `/read all` `not marked: too busy; mark them again`, plain style, whether or not an ask waits | F1 | test |
| C3 | A dropped ask leaves `m.marking` as it was, and the waited ask's answer still shows; `TestMarkReadDroppedNotWaited` passes unchanged | F2 | test |
| C4 | `not connected` and `no room open` still come first and keep the draft; a dropped `/read` is in the input history (`TestMarkReadNotConnected` unchanged, and a history check in the reproducing test or beside it) | F3 | test |
| C5 | README's `/read` paragraph gives the F1 text and when it shows | F4 | readme |
| C6 | DESIGN §4.5 gives the F1 text next to the other `not marked:` texts | F4 | design |
| C7 | `handcheck/m2.4b.hc` passes unchanged: `/read` and `/read all` still say `marked read` and `marked read: 1 room on` when the ask is queued | F3 | hc m2.4b.hc |

No new hand-check scenario: the drop needs 16 asks queued between two
turns of the session loop, which takes them at its next turn, and the
runner cannot arrange that; the test hook stands in for the session (as
`TestMarkReadDroppedNotWaited` does). C7 checks the queued path by
hand.

## Out of scope

- The other session commands that drop an ask on a full queue
  (`Session.Retry`, `LoadOlder`, `LoadNewer`, `LoadGap`) and an ask
  left "asking…" at sign-out: their own Bugs entries ("R can stay on
  \"retrying the history\" when the command queue is full", "A status
  or mute asked as the session signs out stays \"asking…\"").
- `maxMarks` and the session side of `MarkRead`: unchanged.
- An earlier ask's answer that names no server (`marked read`) after a
  drop on another server: as today.

## Stop and ask

- Any change to the F1 words, or to keeping or saving the draft.
- Anything that would change `internal/client` (the session already
  reports the drop).

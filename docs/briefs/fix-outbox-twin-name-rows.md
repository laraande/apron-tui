# fix-outbox-twin-name-rows: your outbox rows don't tell a twin apart

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Your own pending and sent rows
never tell your name apart from a twin's".

When another author in the room has your name, your delivered messages
show `Name (@user_id)`, but your own pending and sent rows (the outbox)
still show the bare `Name`. `Shell.outLines` (`internal/ui/outbox.go`)
names you with `authorName(&proto.User{UserID: s.youID, Name:
proto.Some(s.youName)}, false)`. Two things are wrong there:

- the twin flag is always `false`, so the pane's twin check
  (`paneData.twin`, `internal/ui/pane.go`) never runs for these rows,
  while the pane counts you among the owners of a name;
- the name is the signed-in one (`s.youName`), while the pane names
  your delivered messages, and counts you, under your kept name where
  the room's view has one (N86, since M2.4f1: `paneData.shown`). Kept
  as "Lars B", with another author kept as "Lars", your delivered
  messages say "Lars B" but your pending row says a bare "Lars", which
  looks like the other author's.

The user decided (2026-12-18): the outbox rows name you as the pane
names your messages, through `paneData.author`: your kept name where
the view has one, else the signed-in name, followed by `(@user_id)`
when it is a twin's. Pending, sent and delivered rows then match.

Found by the code review of M2.4f1 (`m2/view-overlay`, 2026-12-14,
finding C5), on code already in `main`. Severity: low. It needs
someone in the room who shares your name, and lasts only until your
message is delivered.

N86 is on this path: the outbox rows join the pane's way of naming
authors and counting you.

## Reproducing test

`TestOutboxRowsToldApartFromTwin` and `TestN86_OutboxRowsUnderKeptName`
(`internal/ui/outbox_test.go`) fail at the brief commit:

```
outbox_test.go:697: your row "Lars  sent · it shows here when the room reloads" is not named Lars (@lars)
outbox_test.go:697: your row "Lars  sending…" is not named Lars (@lars)
outbox_test.go:724: your row "Lars  sent · it shows here when the room reloads" is not named Lars B
outbox_test.go:724: your row "Lars  sending…" is not named Lars B
```

Both sign in as Lars (`lars`) in #general (`outShell`), feed a view,
then one OutboxChanged with a post still sending and one sent
(`ownPosts`). Each test first checks that the pane's own headers are as
expected, so the case is reached:

- `TestOutboxRowsToldApartFromTwin`: another author `lars2` is named
  "Lars" and has no kept name. The other author's header is
  `Lars (@lars2)`, and both of your rows must start `Lars (@lars)`.
- `TestN86_OutboxRowsUnderKeptName`: the view keeps you as "Lars B" and
  author `x` as "Lars". The headers say `Lars B` and `Lars`, and both
  of your rows must start `Lars B` with no `(@`.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** A pending, failed or sent row of yours names you as
  `paneData.author` names you as an author: your kept name from the
  room's view where it has one, else the signed-in name. It is followed
  by `(@user_id)` when another user_id among the pane's owners has that
  name, and in the cases `authorName` already has (a name that starts
  with `~`, `@` or `#`, or reads as `apron-tui`).
- **F2** Unchanged: with no `user_id` known yet, the row says `you`. A
  row made as another user (`client.OtherUser` with `MadeAs`) is named
  by that `user_id`. The name's color follows the same rules as now.
- **F3** With no twin and no kept name, the rows stay as they are now
  (`TestOutboxGolden`'s goldens and the outbox tests are unchanged).

## Code

- `internal/ui/outbox.go`: in `outLines`, the `s.youID != ""` branch
  names you with `p.author` (F1).
- Tests: the two reproducing tests; a hostile kept name in an outbox
  row (C5).
- NOTES N86: a line that your outbox rows name and count you as the
  pane does, and the two tests in its test list and Tracker row, in
  the PR's `docs(notes)` commit (`TestN86_OutboxRowsUnderKeptName` pins
  it).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestOutboxRowsToldApartFromTwin` and `TestN86_OutboxRowsUnderKeptName` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A failed row (`denied`) of yours with a twin in the room is named `Lars (@lars)` too | F1 | test |
| C3 | With no `user_id` yet the row says `you`; an `OtherUser` row with `MadeAs` keeps its user_id name, with a twin of that name in the room | F2 | test |
| C4 | No twin, no kept name: `TestOutboxGolden` and the other outbox tests pass unchanged | F3 | test |
| C5 | Hostile data: a hostile kept name for you reaches the pending row with no control, escape or bidi control (`hostile.Check`, as `TestKeptNameHostile`) | F1 | test |
| C6 | N86 names the outbox rows and the two tests, in its text and its Tracker row | F1 | notes N86 |
| C7 | A hand-check scenario `handcheck/fix-outbox-twin-name-rows.hc` against a local aprond, rate limited (`server --messages-per-minute 1`), with another user named as you (`user` with that display name, or `/nick` to theirs, which the builder checks works with the runner). Your first post's header and your second, rate-limited, post's row both show `(@`, and the other user's header shows `(@` too | F1 | hc fix-outbox-twin-name-rows.hc |

## Out of scope

- `nameDone`'s status line (`internal/ui/localcmd.go`, "your name is
  …"), which also passes `false`: it names you to yourself, with no
  other author beside it. If the builder thinks it should change, leave
  it and say so.
- Counting your outbox rows' name among the pane's owners: you already
  count (`paneData` builds owners with you).
- Telling apart against every kept user of the server (N86's open
  question).

## Stop and ask

- An existing test or golden that changes for a reason other than F1
  (a twin or a kept name in the room's view): leave it and ask.
- If `p` can be nil or hold another room's view in `outLines` when an
  outbox row is drawn: don't add a fallback name, ask.

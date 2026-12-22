# fix-invite-look-alike-id: the question shows an ID that is not the typed one

Agreed: 2026-12-21 (F5 to F8 the same day, by the user on the draft PR)
Kind: fix

## Symptom

The Bugs entry "The `/invite` question does not mark a look-alike of the
typed ID". `/invite` and `/remove` ask before they act on a person found
by name (docs/briefs/fix-typed-id-name-question.md), but the question
doesn't say when that person's ID only looks like the typed one:
`/invite @alice` that finds someone named alice with the ID `aIice` (a
capital I) asks `add alice (@aIice) to #ops? y/N`. Two long IDs that
differ after 20 cells are cut to the same text (`idWords`,
`internal/ui/invite.go`). So a `y` may go to the wrong person, who can
then read a private room until `/remove`.

`idWords` also draws its mark as `[≈]` with `--ascii`, where
docs/DESIGN.md §4.3 has `[~=]`.

Found by the code review of the fix that added the question, 2026-12-21;
not seen in use. Severity: medium. The user decided the same day that it
is a fix of its own.

The person found by name always has a name equal to the argument, case
ignored (`PeopleIndex.Find`), so the question's name says what was typed
and its ID is the only part that can tell the two apart.

## Reproducing test

`TestInviteQuestionMarksLookAlike` and
`TestInviteQuestionShowsDifference` (`internal/ui/invite_test.go`) fail
at the brief commit:

```
invite_test.go:1440: ascii false:
    question "add alice (@aIice) to #ops? y/N",
    want "add alice (@aIice [≈]) to #ops? y/N"
invite_test.go:1484: at the end, ascii false:
    short "add @3f2a9c10-7b1e-4c55-…? y/N",
    want "add @3f2a9…2-aa10ffee1235? y/N"
```

The first types `/invite` and `/remove` of a name whose holder's ID is a
look-alike of it, and reads both forms of the question and the waiting
text, with and without `--ascii`. Its two unmarked cases (`Carol` for
`carol`, `u_42` for `u_99`) pass today and must reach the new
comparison: each is found by name, with an ID that is not the argument.
The second does the same with long IDs; its case that differs before the
cut passes today, and reaches the new cut the same way.

## Intended behavior

"The typed one" is the argument, one leading `@` dropped (`memberArg`).

- **F1** The ID of a person found by name carries the mark when it looks
  like the typed one: `sanitize.Key` gives both the same key and they
  differ by more than the case of ASCII letters. An ID that
  `sanitize.Ident` changes is marked as today; there is never more than
  one mark. Case alone is no look-alike here (the user, 2026-12-21):
  `/invite @Carol` that finds the ID `carol` asks as today. "ASCII
  letters", since other case pairs can draw the same: the Kelvin sign is
  marked against `K` (planner, 2026-12-21).

  ```text
  add alice (@aIice [≈]) to #ops? y/N
  add @aIice [≈]? y/N
  ```

- **F2** The ID of a person found by name that is wider than 20 cells is
  cut so that its first difference from the typed one shows (the user,
  2026-12-21), when the cut of today would hide it. The two are compared
  as `sanitize.Ident` shows them, cluster by cluster, case included.
  The cut is the ID's first 5 cells, `…`, and in the cells left a part
  that starts 4 cells before the first difference, with `…` at its end
  when more follows. When all from there to the end fits, the part is
  instead as much of the ID's end as fits. An ID that is the start of
  the typed one differs at its end, which shows. At most 20 cells in
  all, both ellipses included (each is three cells, `...`, with
  `--ascii`); a cluster that doesn't fit is left out, never the first
  one that differs.

  ```text
  typed:  3f2a9c10-7b1e-4c55-9d02-aa10ffee1234
  found:  3f2a9c10-7b1e-4c55-9d02-aa10ffee1235
  shown:  3f2a9…2-aa10ffee1235
  ```

  An ID whose first difference today's cut shows, and one that
  `sanitize.Ident` shows the same as the typed one (marked, F1), is cut
  as today.
- **F3** With `--ascii` the mark is `[~=]`, as in the popups
  (`compMark`), in every text `idWords` is in: also `matches 2 people:
  use the user_id (...)`.
- **F4** The waiting, done and error texts name the person as the
  question did, so F1 to F3 hold there too (as today: `memberNote.user`
  serves all; planner, 2026-12-21). The IDs of the `matches N people`
  text are compared with nothing: their cut stays, and only F3 changes
  them. A person found by ID, and an ID no one has, are named as today.

- **F5** A look-alike early in the ID does not hide a plain difference after
  it. The two IDs, as `sanitize.Ident` shows them, are walked together,
  cluster by cluster. A step is the same cluster, a difference of the case
  of ASCII letters alone, a look-alike (`sanitize.Key` gives both sides the
  same key, as many clusters on either side as the longest look-alike takes:
  `rn` looks like `m`, and the one character `ﬃ` like `ffi`), or a plain
  difference, where the walk stops. One ID ending before the other is a
  plain difference there. When the whole IDs have different keys and the
  walk stops at a plain difference, F2's cut goes around that one instead of
  the first, and is needed only when today's cut would hide it; the ID is
  marked when a step before it was a look-alike and at least 5 cells of it
  come before the plain difference, so that an unrelated ID that only begins
  with a look-alike has no mark (`0193af…` of someone named Olivia; the
  user, 2026-12-21). A blank (one whose key alone is empty: white space,
  U+2800) that only one side has is a look-alike too. A walk that ends with
  no plain difference is one of IDs that look the same: marked when a step
  was a look-alike, however short, and cut as F2 says. A case difference
  before it gives no mark. When the whole keys are equal, F1 and F2 hold as
  they are.

  ```text
  typed:  alice-on-call-rotation-1
  found:  aIice-on-call-rotation-2
  asks:   add @aIice…all-rotation-2 [≈]? y/N
  ```

- **F6** A found ID that holds an ellipsis of its own is marked, whatever
  its length, since it reads as a cut one: `…` in both modes, and `...`
  too with `--ascii`. The `…` that `sanitize.Ident` puts at its own cut
  is not one of its own.
- **F7** A found ID that `sanitize.Ident` cuts at 64 cells
  (`sanitize.IdentCut`) is marked, also when it differs plainly earlier.
- **F8** On a narrow bar the short form is never cut at its end while
  the app draws (from 30 columns): when it does not fit even without the
  badge, its ID gets only the cells that are left, so that the mark and
  `? y/N` show whole. The ID is cut to that room by the rules of F2 and
  F5; when the room is too small for them, the cells before the
  difference go first and then those of the ID's start, as many as it
  takes for the first cluster of the difference to show. The room is that
  of the bar when it is drawn, so a resize while the question is open
  cuts it anew. Where the short form fits, it is as F1 to F7 give it, and
  the long form and the other texts don't change with the width.

There is never more than one mark, whichever of F1 and F5 to F7 give it,
and F4 holds for F5 to F7 too: the matches text gets none of them.

The short form is at most 37 cells, 38 with `--ascii` (`remove @`, 20,
` [~=]`, `? y/N`), so it is still whole in a status bar of 44 columns,
without the badge when it needs the room. The long form that doesn't fit
gives way to it, as today (`askStatus`).

No state, key or order of events changes: when the question opens, what
answers it and what `y` sends stay as fix-typed-id-name-question's table
says. Only the texts change, so this brief has no table.

## Code

- `internal/ui/invite.go`: `idWords`, `personWords`, `askMember` and
  `memberCmd`: the ID as the texts show it, given the typed one. The
  short form uses the same words as the long one.
- `internal/ui/statusbar.go` (`askStatus`) and `confirmState`: the short
  form for the bar's width (F8); every other question is drawn as today.
- `internal/ui/completion.go`: `compMark` has the mark, with a space
  after it.
- Tests: the reproducing ones and those of the Checklist; the `ascii`
  golden of TestInviteQuestionGolden changes only from `[≈]` to `[~=]`.
- `handcheck/fix-invite-look-alike-id.hc`, new.
- `docs/DESIGN.md` §8.15 (Arguments; the `/invite` and `/remove`
  question), `README.md` "Adding and removing people",
  `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestInviteQuestionMarksLookAlike` and `TestInviteQuestionShowsDifference` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestInviteQuestionMarksLookAlike |
| C2 | The done and error texts after `y` name the ID as the question did, for a look-alike and for a long ID that differs after the cut | F4 | test |
| C3 | A long look-alike whose difference is past the cut has both the new cut and the mark; a long ID that differs only by case past the cut has the new cut and no mark; one that `sanitize.Ident` shows the same as the typed one is cut as today, with one mark | F1; F2 | test |
| C4 | A fuzz test over the typed ID and the found one: the cut is at most 20 cells, is unchanged by `sanitize.Ident`, and holds the first cluster that differs; wide and joined clusters, IDs past 64 cells and `--ascii` are in its seeds | F2 | test |
| C5 | At 44 columns the short form is whole for an ID at its widest with the new cut and the mark, for `/invite` and `/remove`, also with `--ascii`; at 100 the long form | F1; F2; F3 | golden |
| C6 | `matches 2 people` with an ID `sanitize.Ident` changes has `[~=]` with `--ascii` and `[≈]` without, its cut unchanged | F3; F4 | test |
| C7 | A person found by ID, and an ID no one has, are named without a mark and without the new cut, also when long | F4 | test |
| C8 | `hostile.All` in the typed name and in the found ID, the ID long and different from the typed one only past the cut, is drawn safe in both forms of the question and the waiting text | F1; F2 | test |
| C9 | Against aprond: `/invite @alice` for a person named alice with the ID `aIice` asks with `[≈]`, and `n` says `nothing sent`; a long ID that differs only at its end shows its end (aprond takes a requested ID of up to 64 characters that starts with a letter) | F1; F2 | hc fix-invite-look-alike-id.hc |
| C10 | DESIGN §8.15 says when the ID is marked, how it is cut, and the short form's 37 and 38 cells | F1; F2; F3 | design §8.15 |
| C11 | The README says what the mark in the question means, with `[~=]` for `--ascii`, and that a long ID is cut to show where it differs | F1; F2; F3 | readme |
| C12 | A long ID with an early look-alike (one letter, and `rn` for `m`) and a later plain difference shows the plain one and has the mark, in both forms, the waiting and the done text; with an early case difference instead it has no mark; with equal whole keys the texts are as before F5 | F5 | test |
| C13 | An ID with its own `…` is marked in both modes, one with `...` only with `--ascii`, short and long; one mark when F1 gives one too | F6 | test |
| C14 | An ID over 64 cells is marked, once, when it goes on from the typed one and when it differs earlier; the matches text gets no mark for F6 and F7 | F7; F4 | test |
| C15 | The fuzz test of C4 also takes the room as an input, down to the least F8 can give: the cut is never wider than the room and holds the first cluster of the difference F5 names | F5; F8 | test |
| C16 | At 30 columns the mark and `? y/N` of the short form are whole for `/invite` and `/remove`, also with `--ascii`, for a long marked ID; a resize from 30 to 100 columns and back while the question is open redraws it for each | F8 | golden |
| C17 | DESIGN §8.15 gives F5 to F8, the README says what the mark means for each and no longer says that a difference past the 64th cell is not marked, and the Bugs entry for these gaps is gone | F5; F6; F7; F8 | design §8.15 |
| C18 | `oﬃce-on-call-rotation-2` (one `ﬃ`) for `office-on-call-rotation-1`, `ho℡-…-2` for `hotel-…-1`, and an ID with a U+2800 more in front and a later plain difference show that difference and are marked; IDs that differ only by such a blank are marked | F5 | test |
| C19 | A plain difference after 5 cells with a look-alike before it is marked and one after 4 is not, in a short and in a long ID; `0193af…` for `Olivia` has no mark; IDs that look the same as a whole are marked at any length | F5 | test |

## Out of scope

- A mark for an ID that looks like another held person's, not like the
  typed one (`/invite @Bob` that finds `aIice` while `alice` is held),
  and marks on author lines: the BACKLOG enhancement "The look-alike mark
  on an author's ID".
- Two IDs in the `matches N people` text that are cut to the same text:
  nothing is sent from it.
- `sanitize.Key` and its table, `PeopleIndex.Find`, when the question is
  asked, and its keys.

## Stop and ask

- Any text on screen that F1 to F8 do not give.
- A test on main, other than the golden named under Code, that needs
  another expectation.

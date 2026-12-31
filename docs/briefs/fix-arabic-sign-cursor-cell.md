# fix-arabic-sign-cursor-cell: the input measures what it draws

Agreed: 2026-12-31 (planner)
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "An Arabic number sign in the draft puts
the cursor one cell off". Severity: low. Found by `FuzzInputLayout`,
2026-12-30, whose check of the rows' width was then loosened (`min` of two
widths) until this fix.

`measuredLayout` and `rowPlace` (`internal/ui/input.go`) count the cells of
each grapheme cluster of the draft as typed (`sanitize.Clusters`). `dimRange`
draws the row through `sanitize.Line`, which drops the prepended concatenation
marks (U+0600 to U+0605, U+06DD, U+070F, U+08E2 and their kind) and U+FEFF, and
makes U+2028 and U+2029 a space. A mark and the digit after it are one cluster
that the width table counts 0 cells, and the digit is drawn; a U+2028 is
counted 0 and drawn as one cell. So the cursor stands left of the text it is
after, a tap finds the character beside the tapped one, and a row can be drawn
wider than the input and lose its end.

The message pane doesn't draw these marks either (`sanitize.Block`), and the
message is sent as typed.

## Reproducing test

All in `internal/ui/inputmarks_test.go`, and all fail at the brief commit.

- `TestInputCursorAfterDrawnText`: at each place the cursor can stand, its cell
  is where the drawn text before it ends, for eight drafts with such marks.
- `TestInputTapFindsDrawnCharacter`: a tapped cell gives the character drawn
  there.
- `TestInputRowsFitAsDrawn`: no row draws more cells than the input has.

```
inputmarks_test.go:36: cursor before rune 4: cell 2, the text before it ends at 3
inputmarks_test.go:56: "ab\u06dd12", cell 2: rune 4, want 2
inputmarks_test.go:71: "ab\u2028cd\u2028ef\u2028gh": row "ef\u2028gh" draws 5 cells of 4
```

## Intended behavior

- **F1** The input's layout counts, for each piece of the draft, the cells that
  the row draws for it: the cursor stands right after the drawn text it is
  after, a tap finds the character drawn at its cell, and rows wrap by what is
  drawn. This holds for every draft, not only for the marks named above: what
  the drawing drops or changes (`sanitize.Line`), what then joins across a
  dropped character (two flag letters, or an emoji sequence, with a mark or
  U+FEFF between them), a ◌ put under a mark with no base, and a loaded tab.
- **F2** Nothing the draft holds changes: the marks stay in it, are sent as
  typed, and are still not drawn. Taking them out as they are typed, as
  `sanitize.Load` does for an edit, would change what is sent, such as the
  verse sign in a quotation (planner, 2026-12-31).
- **F3** The places the cursor stops at, and what Backspace, Delete and the
  word keys take, don't change (`bounds`): a mark and the digit after it stay
  one character. A place between two characters that are drawn as one shows the
  cursor where that one starts, as a place inside a cluster does now.
- **F4** U+2028 and U+2029 are drawn as a space, as now, and take one cell as
  any character does. At a row's end one that doesn't fit starts the next row:
  only the space bar's space is left undrawn there (planner, 2026-12-31).
- **F5** The layout still measures each cluster a few times at most, whatever
  the text (`TestInputLayoutWork`), and a draft with no such character is laid
  out as it is today.

## Code

- `internal/ui/input.go`: `measuredLayout`, `rowPlace`, `rowEnds`, `cellRun`,
  `drawnWidth`, `based`, `dimRange`. The removal rules stay in
  `internal/sanitize` alone: `internal/ui` holds no list of the marks. If the
  layout needs to know what `Line` draws for a rune, `internal/sanitize` gets a
  small exported function that `cleanTrace` uses too, or a test ties to `Line`
  for every rune.
- `internal/ui/input_test.go`: `FuzzInputLayout` checks the drawn width alone,
  without the `min`; its corpus gets seeds with the marks, U+2028 and U+FEFF.
  It also checks F1's rule for the cursor.
- `internal/ui/completion.go` and `mouse.go` use the layout, and need no change
  of their own.
- `docs/DESIGN.md` 8.2, where it says what typed and pasted text keeps: that
  these characters stay, and are measured as drawn. `docs/GUIDE.md` only if it
  says something this makes false.
- `docs/backlog/bugs/arabic-number-sign-puts-the-cursor-one-cell-off.md` goes.
- NOTES.md: no new question; N177 (an edit's load) stays as it is.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestInputCursorAfterDrawnText`, `TestInputTapFindsDrawnCharacter` and `TestInputRowsFitAsDrawn` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `FuzzInputLayout` checks the drawn width with no `min`, and the cursor's cell against the drawn text before it at a place where a drawn cluster starts; a run of five minutes or more finds nothing, and what it found on the way is in the corpus | F1 | test |
| C3 | Two flag letters with U+FEFF or a mark between them, an emoji and ZWJ with one between, a mark with no base after one, and a loaded tab next to one: cursor, tap and width as drawn | F1 | test |
| C4 | The draft with a mark, U+2028 and U+FEFF is sent as typed, and `bounds`, Backspace and Delete are what they were | F2; F3 | test |
| C5 | A U+2028 that doesn't fit at a row's end starts the next row; a space there is still left undrawn | F4 | test |
| C6 | `TestInputLayoutWork` passes unchanged, and also holds for a long draft of such marks; no golden changes | F5 | test |
| C7 | Every rune `sanitize.Line` drops or changes is measured as `Line` draws it, over all of Unicode | F1 | test |
| C8 | A mention drawn in its style, and the completion list's column, after a mark in the draft: in the drawn place | F1 | test |
| C9 | A new scenario: a draft of digits, each after U+06DD, longer than a row at 44 columns, wraps with every digit on the screen, and is sent | F1; F2 | hc fix-arabic-sign-cursor-cell.hc |
| C10 | DESIGN says what the code does; the backlog entry is gone | F1; F2 | design |

## Out of scope

- Drawing these marks, in the input or in a message.
- What an edit loads (N177), and what `sanitize.Outgoing` sends.
- The other one-line prompts and lists that measure text already sanitized.

## Stop and ask

- A case where the drawn text can be matched only by changing how
  `sanitize.Line` cleans text.
- More than about 150 lines of product code, comments included.

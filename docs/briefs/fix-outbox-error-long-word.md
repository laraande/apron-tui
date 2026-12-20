# fix-outbox-error-long-word: a long word in an outbox row's error is cut

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "A long word in an outbox row's
error can never be read" (found by the M2 code review, 2026-12-15, by
reading the code; severity low).

`wrapWords` (`internal/ui/states.go`) keeps a word longer than the
width whole, though its comment says the word is cut; the caller's fit
then ends the line in `…`. In an outbox row a server's refusal whose
message holds one long word (`failWords` → `wrapFirst` → `wrapWords`,
`internal/ui/outbox.go`) loses its end, and `openView` refuses outbox
rows, so the text cannot be read anywhere. Its siblings have the same
gap: `breakAt` (states.go) adds ` ·` to a line that may already be too
wide, and `wrap` (`internal/ui/keys.go`) keeps a long word whole on
purpose. None of the four has the property test that
`docs/review/STANDARDS.md` (Go: a function that wraps or breaks text to
a width) asks for.

`wrapSafe` (`internal/ui/serverpanel.go`) already breaks a word longer
than the width between its clusters, on top of `wrapWords`, and has
that property test (TestWrapSafeProperty): the behavior this fix moves
into `wrapWords` itself.

Other callers of `wrapWords` whose long words change from cut to
broken over lines: `prefs.go` (the Preferences box, where a value wider
than its column wraps under itself), the no-room screen's reason
(`states.go`, `noRoomLines`), and the pane's local rows through
`breakAt`. Callers of `wrap`: the welcome screen (`view.go`) and the
key recorder (`keys_record.go`, `keys.go`).

## Reproducing test

`TestWrapWordsProperty` and `TestOutboxLongErrorWordReadable`
(`internal/ui/wrap_test.go`) fail at the brief commit:

```
wrap_test.go:75: wrapWords width 1: "字字xé漢a漢🙂longerwordthanmost字字" is 35 cells (...)
wrap_test.go:78: wrap width 1: "字字xé漢a漢🙂longerwordthanmost字字" is 35 cells (...)
wrap_test.go:83: wrapFirst (later lines) width 1: "字字xé漢a漢🙂longerwordthanmost字字" is 35 cells (...)
wrap_test.go:87: breakAt width 1: "漢é ·" is 5 cells (...)
wrap_test.go:112: 71 of the word's 150 runes on the screen
```

`TestWrapWordsProperty` has one subtest per function (`wrapWords`,
`wrap`, `wrapFirst`, `breakAt`), each over 3000 random texts of short
words, words longer than the width, runs of spaces and wide runes
(`breakAt`'s also hold ` · ` separators), at widths 1 to 25 and now and
then 0 and -1. Each line is at most the width (below 1 counts as 1),
except a single cluster wider than it alone on its line; the lines
joined hold the input's characters in order, spaces aside. For
`wrapFirst` the first line is held to `w1`, the later ones to `w2`.

`TestOutboxLongErrorWordReadable` draws a post refused with error 4711
whose message is one 150-rune word, at 100 columns, and wants all 150
runes and `(error 4711)` on the screen.

The builder may tighten them, never weaken them. If `wrap` is folded
into `wrapWords` (F3) and removed, its subtest goes with it: that is
the same function, not a weakening.

## Intended behavior

- **F1** `wrapWords` breaks a word wider than the width between its
  grapheme clusters, filling each line, as `wrapSafe` does today; only a
  single cluster wider than the width stands alone on a line wider than
  it. Its comment says so. Words that fit wrap at spaces as today.
- **F2** `wrapFirst` and `breakAt` keep every line within their widths
  under the same rule. `breakAt` keeps the separator's dot at the end of
  a line where it fits; at a width too small for a word and the dot, the
  dot may go to a line of its own. No character is lost.
- **F3** `wrap` (keys.go) follows F1: it becomes `wrapWords`, or calls
  it. `wrapSafe` keeps its behavior and may become a plain call of
  `wrapWords`.
- **F4** An outbox row whose failure words hold a word longer than the
  pane shows the whole word over its continuation lines (indented as
  today), and the words after it.

## Code

- `internal/ui/states.go`: `wrapWords` (F1), `breakAt` (F2).
- `internal/ui/outbox.go`: `wrapFirst` (F2): its second-line remainder
  must still be right when the first line ends inside a word.
- `internal/ui/keys.go`: `wrap` (F3). `internal/ui/serverpanel.go`:
  `wrapSafe` (F3).
- `handcheck/fix-outbox-error-long-word.hc`: C6. No aprond path refuses
  a post with a long word, and the runner cannot narrow the pane, so the
  scenario shows the shared `wrapWords` through the Preferences value
  column; the outbox row itself is `TestOutboxLongErrorWordReadable`.
- Tests: the reproducing tests; TestWrapSafeProperty still passes. Any
  golden that changes shows a word once cut now broken: the builder says
  which and why.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestWrapWordsProperty` and `TestOutboxLongErrorWordReadable` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `wrapWords` breaks a long word between clusters; a wide cluster alone at width 1; a word that fits is never broken (a unit case each) | F1 | test |
| C3 | `wrapFirst` with the first line ending inside a long word: the second line starts at the next character, none dropped or doubled | F2 | test |
| C4 | `breakAt` at widths 1 and 2 with a separator: no line wider, the dot kept | F2 | test |
| C5 | `wrap`'s callers (welcome screen, key recorder) and `wrapSafe` keep their tests green; TestWrapSafeProperty unchanged | F3 | test |
| C6 | By hand: a room whose name is one word wider than the Preferences value column, muted with `/mute`; Preferences show the whole name, broken over lines under itself, with no `…` | F1 | hc fix-outbox-error-long-word.hc |
| C7 | An outbox row with a hostile failure message (controls, bidi, ESC) and a long word: the broken pieces stay safe (`hostile.Check`) | F4 | test |

## Out of scope

- `openView` on outbox rows (a way to read a row's whole text): a
  BACKLOG request if wanted, not this fix.
- The other wrappers (`line.split`, `wrapPieces`), which already have
  their property tests.
- Other Bugs entries in `internal/ui`.

## Stop and ask

- A golden or hand-check scenario that changes for a text with no word
  longer than its width: something else moved; stop and say what.
- aprond refuses a room name long enough for C6: say what length it
  takes, and leave C6 for the user to settle.
- Any change to what a line says (its words), as opposed to where it
  breaks.

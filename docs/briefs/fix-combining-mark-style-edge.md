# fix-combining-mark-style-edge: a mark after styled text gets a circle

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A combining mark right after
styled text shows a dotted circle".

Markdown such as `**e**\u0301` (a combining mark just after bold or
italic text) is drawn as `e◌́`, one cell wider than the text. The
renderer sanitizes each run of inline text alone: `mdRenderer.inlines`
(`internal/render/markdown.go`) flushes its text at each child that is
not a text node, such as an `ast.Emphasis`, and `textSpans` and
`Options.block` (`internal/render/links.go`) pass that piece through
`sanitize.Block` (or `sanitize.BlockShown` with `Options.Placeholders`).
Block puts U+25CC before a mark at the start of a string (design 9.1,
step 6), so a mark that starts a piece gets a circle even though the
server's text has a letter right before it. The same happens with a
joiner (ZWJ, ZWNJ) and with a mark at the start of a bold run
(`e**\u0301x**`).

It shows in the chat view, the view overlay (`Placeholders`), the server
panel's description, and on the sign-in screen's welcome. The welcome
goes through `out.Printer.Lines` (`internal/out/out.go`), which passes
each span through `sanitize.Block` alone again, so it would add the circle
back even once render stops adding it.

Found by the code review of `fix/signin-welcome-markdown` (2026-12-15),
on render code already in `main`, and checked by hand there with a probe
test. Severity: low. It is rare in real text, nothing is lost, and the
result stays safe.

Design 9.1, step 6, gives the rule the fix must keep: a mark with no
base gets U+25CC "so that it cannot attach to our own delimiter"
(S-L8). So a mark joins only the **server's text** just before it. It
never joins one of our glyphs (a code span's tick, `~~`, a link's
bracket or URL, the `␛` that Block leaves, S-M3), and never joins
across a line end.

`Line.Spans` (`internal/render/parts.go`) already shows the way: it
sanitizes the line's text as a whole, then cuts it with `sanitize.Split`.
Wrap (`clusters`, `internal/render/wrap.go`) gives a cluster that
crosses runs the attributes of the run its base is in.

## Reproducing test

`TestMarkAtStyleEdge` (`internal/render/styleedge_test.go`) and
`TestLinesMarkAtStyleEdge` (`internal/out/styleedge_test.go`) fail at
the brief commit:

```
styleedge_test.go:37: placeholders=false "**e**́ ok": text "e◌́ ok", want "é ok"
styleedge_test.go:40: placeholders=false "**e**́ ok": width 5, want 4
styleedge_test.go:72: "**é̂**̃̄̅̆ ok": "é̂◌̃̄̅̆ ok" has a U+25CC
styleedge_test.go:81: "**é̂**̃̄̅̆ ok": 6 marks on the base, want 4
styleedge_test.go:22: "**e**́ ok" styled=true: "\x1b[1me\x1b[m◌́ ok\n" has a U+25CC
```

`TestMarkAtStyleEdge` renders with `render.Markdown`, with and without
`Placeholders`. It covers a mark after bold, after italic, after
bold-italic, at the start of a bold run, a ZWNJ between two Arabic
letters across a bold edge, and two marks in two styled runs on one
base. Each must come out as the text with no U+25CC and the text's
width. Its keep cases pass now and must still pass: a mark after a code
span's tick, after `~~`, after a link, at the start of the text, and
after the `␛` from `&#27;`. Each one keeps its U+25CC. Its MaxMarks case
puts two marks inside bold and four after it. At most four may stay on
the base, with no U+25CC. This is the case that shows the limit counts
across the edge.

`TestLinesMarkAtStyleEdge` renders `**e**\u0301 ok` and the ZWNJ case,
then writes them with `Printer.Lines`, styled and plain. Neither output
may hold a U+25CC. Fixing render alone leaves the styled case red,
because `Lines` makes each span safe alone. That reaches the `out` half
of the fix.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** A combining mark, ZWJ, ZWNJ, variation selector, tag character
  or skin-tone modifier that comes right after the server's text in the
  same line of markdown joins it, whatever style either side has: no
  U+25CC, and the line's `Width` is the cells of its text. With
  `Placeholders`, the result is the same (no `Base` piece there).
- **F2** Where the character before the mark is one of our glyphs (a
  tick, `~~`, a link's bracket or a URL as drawn, `␛`, a list or quote
  prefix), or nothing (the start of a line), the mark keeps its U+25CC
  as now (design 9.1, step 6; S-L8, S-M3).
- **F3** The limit of `sanitize.MaxMarks` marks on one base counts
  every mark on it, across style edges.
- **F4** The joined cluster is drawn in the style of its base: `é` from
  `**e**\u0301` is bold as a whole, and wrap never breaks a line inside
  it.
- **F5** `out.Printer.Lines` draws each line with no U+25CC that render
  did not draw. Its final pass makes the line's text safe as a whole and
  then splits it by span, as `Line.Spans` does, and every span's text
  still goes through `sanitize.Block`. For clean text the output stays
  what `Line.Styled` draws (the existing `TestLines` keeps passing).

## Code

- `internal/render/markdown.go`, `links.go`: in `inlines` (or the code
  that joins its pieces), sanitize the server's text of one line of an
  inline run as a whole before splitting it by style. The builder picks
  how; `sanitize.Split` exists for the split. Code spans, links, URLs
  and our marks stay pieces of their own (F2).
- `internal/out/out.go`: `Lines`, F5.
- Tests: the two reproducing tests; a golden in
  `internal/render/testdata/TestGolden` with a mark at a style edge
  (the `inline` case or a new one); goldens and tests that change
  because a circle goes, each named in the PR.
- `internal/render` fuzz tests (`FuzzBody`) keep
  passing, with a seed that puts a mark and a joiner at a style edge.
- No spec question: no NOTES entry is on this path (N77 is about IDs
  that emphasis takes, unchanged here).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMarkAtStyleEdge` and `TestLinesMarkAtStyleEdge` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A mark or joiner after the server's text joins across bold, italic and both, at a run's end and at its start, with and without `Placeholders` | F1 | test |
| C3 | The keep cases (tick, `~~`, link, start of line, `␛`) still have their U+25CC, each reached through the new code path | F2 | test |
| C4 | A mark after a list item's or a quote's prefix, and on the line after a soft break, keeps its U+25CC | F2 | test |
| C5 | At most `MaxMarks` marks on one base across an edge | F3 | test |
| C6 | Wrap at a width that falls at the joined cluster keeps it whole, in its base's style | F4 | test |
| C7 | `Printer.Lines` styled and plain: no U+25CC that render did not draw; `TestLines` unchanged | F5 | test |
| C8 | Hostile data: a fuzz seed with marks, joiners, `&#27;` and C1 at style edges; `checkSpans` and the Safe invariants hold | F1 | test |
| C9 | A render golden with a mark at a style edge, its width right | F1 | test |
| C10 | A hand-check scenario `handcheck/fix-combining-mark-style-edge.hc` posts `**e**\u0301 and *a*\u0301` to a room against a local aprond. The message row shows `é and á`, with no `◌` and the `é` bold. | F1, F4 | hc fix-combining-mark-style-edge.hc |

## Out of scope

- The plain-text body (not markdown): it is one piece already.
- Identity fields (`sanitize.Line`, `Ident`): not styled.
- Any change to `sanitize`'s rules (step 6 stays as written). A helper
  added there to sanitize a whole and split is fine.

## Stop and ask

- A case where the mark would join something that is neither the
  server's text nor one of our glyphs: leave it with its U+25CC and ask.
- A golden or test outside `internal/render` and `internal/out` that
  changes for a reason other than a circle going.

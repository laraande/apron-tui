# fix-markdown-hides-nothing: a fuzz test for hidden text, and its first find

Agreed: 2026-12-21
Kind: fix

## Symptom

This is the BACKLOG "Any time" chore "Markdown hides nothing that plain
text shows", and the bug its fuzz test found while this brief was
written (2026-12-21). The PR removes the chore's entry.

The bug: in a code span over more than one line, an escape sequence
that is a control string with no terminator hides the rest of the span.
`` `a <ESC>]0;t `` and, on the next line, `` @bob b` `` draw as
`` `a ␛` ``; plain text draws `@bob b` too. It happens with raw bytes
and with character references (`&#27;`), and in a link's label. The
`v` view draws the text whole.

The cause is the `*ast.CodeSpan` case of `(*mdRenderer).inline`
(`internal/render/markdown.go`). A control string with no terminator
ends at the line end, so `escapeSpans` leaves the line end out of the
sequence's marker. The case then turns each line end into a space
(CommonMark 6.1) before `Options.block` puts the sequence back, and
sanitize, which sees no line end any more, takes everything after the
sequence as part of it.

Severity: low. It needs such a sequence inside a multi-line code span,
as in terminal output pasted between backticks, or a hostile sender.
Text and mentions are hidden, nothing unsafe is drawn. Not seen in use.

After the bug was patched for a trial, 48 million runs of the fuzz test
found nothing else.

Added 2026-12-21, on the user's word, after the reviews: the bug they
found and first deferred, "A carriage return reference does not end an
open escape". `a &#27;]0;t&#13;@bob b` draws only `a ␛`; with a raw
carriage return, or `&#10;`, the string ends there and `@bob b` shows.
`viewCursor.newline` (`internal/render/escapes.go`) ends a string at a
\n only. A raw \r is a \n before that scan (`normalizeEOL`); one read
from a reference is not. Severity: low, as above.

## Reproducing test

`TestCodeSpanLineBreakAfterOpenEscape`
(`internal/render/hides_test.go`) fails at the brief commit:

```
hides_test.go:131: "`a \x1b]0;t\n@bob b` c": drew "▏ `a ␛` c\n",
    want "▏ `a ␛ @bob b` c\n"
```

It draws code spans that hold an open control string, raw and as
references, two in one span, and one in a link's label. Its last case, a
string whose terminator is on the next line, passes now and must go on
passing: there the sequence takes the line end in. The two view cases
pass now too.

The same file, in the same commit, holds the chore's fuzz test
(FuzzMarkdownHidesNothing), red now on one seed only, the bug above,
and a test of what markdown's own syntax leaves undrawn
(TestMarkdownOwnHiddenText), which passes. The builder may tighten the
three, never weaken them.

How the fuzz test decides, as the entry's words "the same message as
plain text" don't work for references (plain text shows `&#27;` as
written, rightly): it puts a mention into the text, writes the control
references as raw bytes with a decoder of its own (`rawForm`), and
draws that as plain text. Markdown must show the mention exactly when
that does. It leaves out two accepted differences: a control string cut
at a line break (the entry's exemption), and link titles, link
reference definitions and a table row's extra cells, which markdown
itself never draws. A third, accepted by the user on 2026-12-21: a link
that opens, or is marked `[suspicious link]`, though its URL holds a
control character (`net/url` takes a C1 in the path, any after `#`) is
drawn percent-encoded, so text inside the escape shows. The test leaves
out that case only, and only the "shows what plain text hides" half of
it.

## Intended behavior

- **F1** In a code span, a control string with no terminator ends at the
  line end, as in plain text: the ␛ is drawn, then the line end's space,
  then the rest of the code, all in the code style. The same in a link's
  label and in a reply's quote.
- **F2** A code span with no such string draws exactly as today: a line
  end is one space, a sequence that takes a line end in is one ␛, and a
  combining mark at the start of a line of code joins or doesn't join as
  it does now.
- **F3** The escape pass is in a file of its own,
  `internal/render/escapes.go`, moved from `markdown.go` with no other
  change.
- **F4** The fuzz test runs in `go test` with its seeds.
- **F5** In markdown, a control string with no terminator ends at a
  carriage return written as a reference (`&#13;`, `&#x0d;`), as it does
  at `&#10;`: in text, a code span, a code block, a bare URL, a link's
  label and a destination, in the pane and the `v` view. One that a
  backslash escapes does what `\&#10;` does (N173): it ends an open
  string it sits in, and is no line end for the cut rule. In a
  destination, `&#10;` ends the string as `&#13;` does. A
  string with a terminator still takes such a reference in, and a raw
  carriage return is read as before, in the pane and the view. The
  scan stays linear.

## Code

- `internal/render/markdown.go`: the code span case (F1). The builder
  picks how, for example by drawing each line of the code by itself with
  a space between. `label` builds the same code text for `edge`; it
  must keep agreeing with what `inline` draws.
- `internal/render/escapes.go` (F3): `held`, `hold`, `usedRunes`,
  `escMarks`, `markEscapes`, `escSpan`, `escapeSpans`, `escCut`,
  `scanEscapes`, `isEscaped`, `unreadView`, `viewCursor`,
  `controlView`, `backslashEscape`, `referenceAt`, `expand`, `hasMark`
  and `restore`, with their comments and methods.
- `internal/render/escapes.go` (F5): where `scanEscapes` ends a string
  at a line end. `rawForm` in `internal/render/hides_test.go` reads the
  same, so the fuzz test sees the case and its comment no longer names
  it.
- `docs/BACKLOG.md` (F5): the entry "A carriage return reference does
  not end an open escape" goes; `docs/DESIGN.md` §9.1 no longer names
  it as an exception.
- Commits: the fix first, then the move as its own
  `refactor(render)` commit, moves only, then the docs.
- `docs/BACKLOG.md`: the chore's entry goes.
- `docs/DESIGN.md` §9.1: a control string in a code span ends at the
  line end though that is drawn as a space. §9.3, "Copying": a table
  row's cells past the header's join the list of text not drawn.
- `handcheck/fix-markdown-hides-nothing.hc`: the C8 scenario.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestCodeSpanLineBreakAfterOpenEscape` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | FuzzMarkdownHidesNothing passes on its seeds, not weakened, and in a run of 5 minutes with `-fuzz`; the PR gives the count of runs | F4 | test FuzzMarkdownHidesNothing; by-hand the fuzz run's last line |
| C3 | A code span over two lines whose second starts with a combining mark, with and without a sequence before the line end, draws the mark as at the brief commit when there is no sequence | F2 | test |
| C4 | A reply's quote of a message with such a code span shows the text after the ␛ | F1 | test |
| C5 | A mention right after a link whose label ends with such a code span is styled, or not, by the character drawn before it | F1 | test |
| C6 | Every golden, FuzzBody's seeds and the TestMarkdownEscape tests pass unchanged | F2 | test |
| C7 | `escapes.go` holds the functions listed under Code; the refactor commit changes no line but the moved ones, the imports and the file's head | F3 | by-hand `git show --color-moved` of that commit |
| C8 | Typed in the client: a code span of two lines, the first ending in `&#27;]0;t`, shows the second line's text after the ␛ | F1 | hc fix-markdown-hides-nothing.hc |
| C9 | Hostile data: FuzzBody gains the reproducing test's inputs as seeds, and its checks hold | F1 | test FuzzBody |
| C10 | DESIGN §9.1 and §9.3 say what Code lists | F1 | design |
| C11 | `TestCarriageReturnReferenceEndsOpenEscape` fails without the F5 change and passes with it: each place F5 names, both spellings, `&#13;&#10;`, an escaped reference, a string with a terminator after the reference, and a raw carriage return in the pane and the view | F5 | test TestCarriageReturnReferenceEndsOpenEscape |
| C12 | FuzzMarkdownHidesNothing sees the case: it has seeds that fail without the F5 change, and its comment and `rawForm` no longer except it | F5 | test FuzzMarkdownHidesNothing |

## Out of scope

- "A mention typed inside a reference-spelled escape rings unseen" and
  "A reference escape cut at a line break can show what its raw form
  hides": both stay in the BACKLOG. The first is in the composer, the
  second is the documented exemption.
- "A link whose label is an image misjudges a mention beside it" stays
  too, though it is in the code beside this.
- Drawing link titles or a table row's extra cells.

## Stop and ask

- The fuzz test finds another difference: a fix in the same code span
  case is made here; anything else is returned with its input, not
  exempted in the test.
- A golden or an existing test has to change.

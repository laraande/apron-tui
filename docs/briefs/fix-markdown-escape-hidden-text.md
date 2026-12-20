# fix-markdown-escape-hidden-text: markdown draws what an escape hid

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Markdown can draw text hidden
inside an escape sequence". Found by the last re-check of M3.3a3
(2026-12-20) with probes; it is older than that slice, which fixed plain
text. Severity: medium. It needs a hostile sender, and the hidden text
can show as a mention or as an openable link. No raw byte reaches the
terminal.

Plain text sanitizes the whole text at once: `sanitize.Block` removes
each escape sequence (spec 3.5.2) whole and leaves one `␛` (S-M3,
docs/DESIGN.md §9.1 step 2), and `textSpansNear`
(`internal/render/links.go`) takes no URL that is in or touching one.
Markdown (`markdown`, `internal/render/markdown.go`) lets goldmark parse
the raw source first, then sanitizes each text node apart. An escape
sequence that crosses a markdown element is cut into pieces, and only
the piece holding the ESC or C1 introducer is removed. The rest is
drawn, and styled by the markdown around it. Probes at the brief
commit, Options.Placeholders off:

- `x \x1b]0;*@bob*\x07 y` draws `x ␛` and then `@bob`, styled as a
  mention, in italics.
- `x \x1b]0;[@bob](https://e.example/)\x07 y` draws an openable
  `<https://e.example/>`.
- `see https://x.example/\u009d0;title\u009c ok` links to
  `https://x.example/%C2%9D0;title%C2%9C`: `bareURL` and `bareWWW` take
  any non-space run, C1 controls included.
- `see https://x.example/\x1b]0;title\x07 ok` draws no `␛` at all.
- An OSC with a blank line or a list marker inside it starts a heading
  or a list item, and one that runs over a fenced block's closing fence
  draws the text after that fence.

Plain text draws `x ␛ y`, `see https://x.example/␛ ok` and so on.
docs/DESIGN.md §4 (the mention rule) already says "Nothing inside an
escape sequence is styled (what sanitize removes with one stays removed,
drawn as one `␛`)". In the view overlay (Options.Placeholders, DESIGN
§8 `v` row), "an escape sequence shows its ESC as `⟨ESC⟩` and the rest
as text". Markdown shows the rest after its markdown is applied
(`]0;@bob`, the `*` gone, `@bob` in italics, the link's URL openable).

## Reproducing test

`TestMarkdownEscapeDrawnAsPlain` and `TestMarkdownEscapeOverFence`
(`internal/render/render_test.go`) fail at the brief commit:

```
render_test.go:579: "x \x1b]0;*@bob*\a y", placeholders false:
    markdown [... {text:x ␛ attr:0} {text:@bob attr:32770} {text: y attr:0}]
    plain    [... {text:x ␛ y attr:0}]
render_test.go:593: placeholders false: "hidden" drawn as text in "▏ hidden"
```

The first draws eight texts as markdown and as plain text, with and
without Options.Placeholders, and wants the two drawings equal span for
span (text and attributes). Each text has no markdown outside its escape
sequence, so plain text's drawing is the target: one `␛`, or with
placeholders the ESC's placeholder (attrHole, attrShown, attrEsc) and
the rest of the sequence as written (attrShown), `*`, `[`, `` ` `` and
line breaks included. The second wants no text after a fence that lies
inside an escape drawn as kept text (without attrShown). The builder may
tighten these tests, never weaken them.

## Intended behavior

- **F1** Before goldmark parses a markdown body, each escape sequence of
  its source (`sanitize.EscapeRanges`, after `hold`) is replaced by one
  marker that no markdown element can start, end or split. So emphasis,
  links, code spans, headings, list items, tables and fences start and
  end only outside escape sequences, as in a source with no escapes.
- **F2** The marker is drawn as plain text draws its escape sequence:
  one `␛` (attrEsc where the plain drawing has it). With
  Options.Placeholders it is drawn as `sanitize.BlockShown` draws the
  sequence's own bytes, which are the placeholder and then the rest as
  written, never parsed as markdown. Where a marker falls inside a
  styled element (`**a\x1b[1m**b`, a code span, a heading, a table
  cell), it takes that element's style, as the `␛` does today.
- **F3** A URL (bare, `www.`, or an autolink) that holds or touches a
  marker is no URL, as in plain text (`textSpansNear`): it is drawn as
  text and cannot be opened. A link's destination (`[a](...)`) keeps
  today's handling. The marker is put back to its bytes before
  `sanitize.URL` reads the destination, so such a link draws and opens
  as it does now.
- **F4** The mention rule reads a marker as plain text reads its
  sequence: a mention just before or after an escape is still one
  (`hi @bob\x1b[31m x`, `\x1b[1m@bob\x1b[m`), and a CSI that takes `@`
  as its final byte takes it in markdown too. `*x\u009b*@bob` is drawn
  `*x␛bob` with no mention, as plain text draws it. Today markdown draws
  `x␛` in italics and `@bob` as a mention, and TestMentionNotInEscape
  pins that. That test's case changes to the new drawing (the user's
  decision, 2026-12-20: markdown follows plain text). Its other case,
  `*x\x1b*[@bob`, keeps its mention (drawn `*x␛@bob`).
- **F5** Everything else is unchanged: a source with no escape sequence
  draws byte for byte as today (every golden unchanged), and so do text
  over MaxMarkdownBytes (N75: shown as written), code blocks, and the
  stand-ins of `hold` (a lone `\r` and NUL with placeholders). The
  marker never collides with the text: a source that already holds the
  marker character, as itself or as a character reference, draws that
  character as today.
- **F6** docs/DESIGN.md §9.1 says that markdown removes each escape
  sequence before it parses, so an escape is drawn as in plain text. The
  §9.10 row on unterminated control strings counts the new pass over the
  source, and that row's numbers are not worse than one more linear pass
  on a text without such strings.

## Code

- `internal/render/markdown.go`: the marker step before
  `md.Parser().Parse` (with `hold`, or beside it), and the marker's
  drawing where text nodes, code spans, code blocks and the info string
  go through `Options.line`, `textSpansNear` and `shown` (F1, F2).
  `bareURL` and `bareWWW`, and the autolink path, refuse a URL that
  holds or touches a marker (F3). The destination path puts the bytes
  back (F3).
- `internal/render/links.go` and `internal/render/mention.go`: the
  marker read as its sequence by the URL split and the mention scan
  (F3, F4).
- `docs/DESIGN.md` §9.1 and the §9.10 row (F6).
- Tests: the two reproducing tests; TestMentionNotInEscape's
  `*x\u009b*@bob` case (F4); FuzzBody seeds for the probes above. Every
  other test and golden stays as it is.
- `handcheck/fix-markdown-escape-hidden-text.hc`: the C13 scenario.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMarkdownEscapeDrawnAsPlain` and `TestMarkdownEscapeOverFence` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | An escape inside emphasis, a code span, a heading and a table cell is one `␛` in that element's style, and with placeholders its rest is as written; `**a\x1b[1m**b` draws bold `a␛` and `b` as today | F1, F2 | test |
| C3 | Placeholders: the marker's drawing equals `sanitize.BlockShown` of the sequence's bytes, attrEsc on the ESC placeholder, for a 7-bit and an 8-bit sequence and one holding a line break | F2 | test |
| C4 | A bare URL, a `www.` URL and an autolink touching or holding an escape are not openable (no attrURL span), and draw as plain text does | F3 | test |
| C5 | `[a](https://x.example/\x1b[1m)` draws and opens exactly as at the brief commit (the destination path newly reached, kept unchanged) | F3 | test |
| C6 | `hi @bob\x1b[31m x`, `hi \x1b[31m@bob x` and `*x\x1b*[@bob` keep their mention; `*x\u009b*@bob` has none and draws `*x␛bob`; TestMentionNotInEscape changes only that case | F4 | test |
| C7 | N77: `TestN77_IDsFollowCommonMark` and `TestN77_EmphasizedMentionNotStyled` pass unchanged; an emphasized ID beside an escape follows N77 | F4 | test |
| C8 | A source holding the marker character, as itself and as `&#x...;`, draws it as at the brief commit; with and without a lone `\r` or NUL (the `hold` stand-ins) | F5 | test |
| C9 | Text over MaxMarkdownBytes with escapes draws as at the brief commit (N75); every golden unchanged | F5 | test |
| C10 | Hostile data: FuzzBody gains seeds for each probe of the Symptom, and its checks hold; `hostile.All` as a markdown body draws no raw control and no attrMention, attrURL or attrLink span from inside an escape | F1, F2, F3 | test |
| C11 | N1: `TestN1_ViewShowsPlaceholders` passes unchanged | F2 | test |
| C12 | docs/DESIGN.md §9.1 and the §9.10 row say what F6 says | F6 | design |
| C13 | Ordinary markdown typed in the client draws as before: `**bold**` in bold, a code span, `[docs](https://example.com/d)` as `docs <https://example.com/d>`, a bare URL, and `@<bob's id>` as a mention (with `mention`), in the pane and in the `v` view | F5 | hc fix-markdown-escape-hidden-text.hc |

The hand check covers F5 only. The runner posts plain text, its strings
hold no escape (only `\n`, `\r`, `\t`), and the client's input cannot
type one, so no scenario can send an escape in a markdown message. The
unit tests draw the same `render` code that the pane and the view
overlay use.

## Out of scope

- Character references that make an escape (`&#27;]0;*@bob*&#7;`):
  goldmark resolves them in each text node, so they still draw the
  hidden text as at the brief commit. TestMentionNotInEscapeReference
  keeps passing. It goes to a Bugs entry of its own, which the planner
  adds to docs/BACKLOG.md in this PR (the user's decision, 2026-12-20).
- BACKLOG "A link whose label is an image misjudges a mention beside
  it": the same file, a different bug.
- The quadratic scan of unterminated control strings (§9.10 row): not
  fixed here, only counted (F6).

## Stop and ask

- If any test or golden other than TestMentionNotInEscape's
  `*x\u009b*@bob` case has to change what it expects, stop: that is a
  decision for the user.
- If keeping link destinations unchanged (F3) needs the marker to reach
  `sanitize.URL`, or changes what a destination opens, stop and describe
  the case.
- If a markdown shape draws an escape's bytes in a way that F2 does not
  cover (a link title, an image's alt text, a reference definition),
  leave it as at the brief commit and say which.

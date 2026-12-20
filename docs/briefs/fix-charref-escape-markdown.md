# fix-charref-escape-markdown: a reference escape shows what it hides

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A character reference can make an
escape that markdown draws the inside of". Found by a probe in the build
of fix-markdown-escape-hidden-text (2026-12-20); older than that fix.
Severity: medium (the user, 2026-12-20). It needs a hostile sender, who
can type `&#27;` as easily as a raw ESC, and the hidden text can show
as a mention or an openable link. No raw byte reaches the terminal.

`markEscapes` (`internal/render/markdown.go`, called from `bodyText` in
`message.go`) takes each escape sequence out of a markdown source before
goldmark parses it, so markdown draws one as plain text does (docs/DESIGN.md
§9.1). It finds them with `sanitize.EscapeRanges` on the raw bytes. A
sequence spelled with character references (`&#27;`, `&#x9d;`, `&#7;`)
has no raw ESC or C1 introducer, so no range is found, and goldmark parses
the inside. It resolves the references later, in each text node
(`unescape`). Probes at the brief commit, Options.Placeholders off:

- `x &#27;]0;*@bob*&#7; y` draws `x ␛`, then `@bob` as a mention, in
  italics. The same sequence in raw bytes draws `x ␛ y`.
- `x &#x1B;]0;[@bob](https://e.example/)&#x07; y` draws an openable
  `<https://e.example/>`.
- `x &#x9d;0;*@bob*&#x9c; y` (C1 references) draws like the first.
- Mixed: `x &#27;]0;*@bob*\x07 y` (a reference, then a raw BEL) too.
- With placeholders, the view shows `⟨ESC⟩]0;` and then `@bob` with
  the `*` gone, where the raw sequence shows `⟨ESC⟩]0;*@bob*⟨U+0007⟩`.

The ESC itself is still removed as one `␛` (TestMentionNotInEscapeReference
pins that, and keeps passing): only the elements around it were parsed
with its inside in view.

## Reproducing test

`TestMarkdownEscapeReferenceAsRaw` (`internal/render/escmark_test.go`)
fails at the brief commit, in all 16 of its cases:

```
escmark_test.go:366: "x &#27;]0;*@bob*&#7; y", placeholders false:
    reference [{spans:[{text:▏  attr:128} {text:x ␛ attr:0}
               {text:@bob attr:32770} {text: y attr:0}]}]
    raw       [{spans:[{text:▏  attr:128} {text:x ␛ y attr:0}]}]
```

It draws eight markdown texts, each with and without Options.Placeholders.
Each text has an escape sequence spelled at least in part with references
(decimal, hex, leading zeros, C1, a reference with a raw byte either way
round). The test wants each one drawn span for span as the same text with
the sequence written as raw bytes. That target is what the earlier fix
already draws: one `␛`, or with placeholders the ESC's placeholder and the
rest as written. The texts hold no reference outside their sequence, and
none inside but the control ones, so the raw drawing is exact. The builder
may tighten the test, never weaken it.

## Intended behavior

- **F1** Before the marker step, the escape sequences of a markdown
  source are found in a view of it where each character reference to a
  C0 control, DEL or a C1 control (U+0000 to U+001F, U+007F, U+0080 to
  U+009F: numeric, decimal or hex, as `reference` reads them) is read as that
  character. A `&` after a backslash escape (`\&#27;`) starts no
  reference, as in `unescape`'s scan from the left (`\\&#27;` does).
  Each sequence found, written with references, raw bytes or both, is
  replaced by one marker, as a raw sequence is. A reference outside every
  sequence stays in the source as written, so goldmark resolves it as it
  does today: `a &#10; b` and a lone `&#7;` draw as at the brief commit.
- **F2** A marker from references is drawn as a raw sequence's: one `␛`;
  with placeholders, `sanitize.BlockShown` of the sequence with its
  control references read as their characters and every other byte as
  written. So `&#27;]0;*@bob*&#7;` shows `⟨ESC⟩]0;*@bob*⟨U+0007⟩`, like
  its raw form, and `&amp;` inside a sequence shows as `&amp;`, as it does
  inside a raw one.
- **F3** This applies wherever the reference is, as the raw case does
  (the user's decision, 2026-12-20: one pass, no second parse). Where
  markdown keeps references as written, a reference that makes an escape
  changes: `` `&#27;[1m` `` (a code span) and the same in a fenced or
  indented code block draw one `␛` in code style, where they now draw
  `&#27;[1m`. A bare URL or autolink holding `&#27;[` is no longer
  openable: it draws as a raw escape there does (F3 of
  fix-markdown-escape-hidden-text). A backslash-escaped `\&#27;` keeps
  today's drawing (F1). A lone control reference in code (`` `&#7;` ``)
  starts no sequence and is unchanged.
- **F4** A link destination that holds a reference escape
  (`[a](https://x.example/&#27;[1m)`) draws and opens as at the brief
  commit: the marker is put back as the sequence's bytes, with the
  references read, before `sanitize.URL` reads it, as `unescape`
  resolves them there today.
- **F5** The mention rule reads a marker from references as it reads a
  raw one: `&#27;[@bob` (a CSI whose final byte is `@`) has no mention,
  and `hi @bob&#27;[31m x` keeps its mention.
- **F6** Everything else is unchanged: a source with no control
  reference draws byte for byte as today (every golden unchanged), as do
  text over MaxMarkdownBytes (N75: shown as written) and the stand-ins of
  `hold`. The marker rune is still one the source holds neither as itself
  nor as a reference.
- **F7** docs/DESIGN.md §9.1's markdown row says that a sequence spelled
  with control references is taken out with the raw ones, names the code
  span and bare URL shapes of F3, and drops the "known gap" sentence. The
  §9.10 row on unterminated control strings still holds for the view
  (no longer than the source, and the marker bound unchanged), and says
  so if its words need it.

## Code

- `internal/render/markdown.go`: `markEscapes` finds the ranges in the
  view of F1 and maps them back to source offsets; the sequence it keeps
  for each marker is the view's bytes (F1, F2). `reference` and the
  backslash rule are reused, not copied.
- `internal/render/mention.go` and `links.go` only if the mention scan or
  the URL split reads the source's raw ranges where they should read the
  markers (F5).
- `docs/DESIGN.md` §9.1 and, if needed, the §9.10 row (F7).
- Tests: the reproducing test; tests for F1 to F6; FuzzBody seeds for the
  Symptom's probes. Every other test and golden stays as it is.
- `handcheck/fix-charref-escape-markdown.hc`: the C11 scenario.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestMarkdownEscapeReferenceAsRaw` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | `\&#27;]0;*@bob*&#7;` draws as at the brief commit; `\\&#27;]0;*@bob*&#7;` draws as its raw form; `a &#10; b`, a lone `&#7;` and `&amp;` outside any sequence draw as at the brief commit | F1, F6 | test |
| C3 | Placeholders: `&#27;]0;*@bob*&#7;` shows `⟨ESC⟩` (attrEsc), `]0;*@bob*`, `⟨U+0007⟩`; `&#27;]0;a&amp;b&#7;` shows its rest as `]0;a&amp;b` | F2 | test |
| C4 | `` `&#27;[1m` ``, a fenced block and an indented block holding it draw one `␛` in code style; `` `&#7;` `` is unchanged; a bare URL, a `www.` URL and an autolink holding `&#27;[` have no attrURL span | F3 | test |
| C5 | `[a](https://x.example/&#27;[1m)` draws and opens exactly as at the brief commit (the destination path newly reached, kept unchanged) | F4 | test |
| C6 | `&#27;[@bob` and `&#x9b;@bob` have no mention; `hi @bob&#27;[31m x` and `&#27;[1m@bob&#27;[m` keep it; TestMentionNotInEscapeReference passes unchanged | F5 | test |
| C7 | N77: `TestN77_IDsFollowCommonMark` and `TestN77_EmphasizedMentionNotStyled` pass unchanged | F5 | test |
| C8 | A source holding the marker character as itself and as a reference, with a reference escape, draws that character as at the brief commit; with a lone `\r` or NUL (the `hold` stand-ins) too | F6 | test |
| C9 | Text over MaxMarkdownBytes with reference escapes draws as at the brief commit (N75); every golden unchanged | F6 | test |
| C10 | Hostile data: FuzzBody gains seeds for each probe of the Symptom, and its checks hold; no attrMention, attrURL or attrLink span comes from inside a reference escape | F1, F3 | test |
| C11 | Typed in the client in rex: `x &#27;]0;*@bob*&#7; y` draws `x ␛ y`, no `@bob` in cyan; in the `v` view, `⟨ESC⟩]0;*@bob*⟨U+0007⟩`; `**strong**` still bold | F1, F2, F6 | hc fix-charref-escape-markdown.hc |
| C12 | N1: `TestN1_ViewShowsPlaceholders` passes unchanged | F2 | test |
| C13 | docs/DESIGN.md §9.1 (and §9.10 if needed) say what F7 says | F7 | design |

Unlike a raw ESC, a reference can be typed in the client, so the hand
check sends the real case.

## Out of scope

- BACKLOG "A link whose label is an image misjudges a mention beside
  it": the same file, a different bug.
- The quadratic scan of unterminated control strings (§9.10 row): not
  fixed here.
- Named references: the only HTML5 names for a control are `&Tab;` and
  `&NewLine;`, which neither start nor end a sequence. They stay unread
  in the view; at most an unterminated string then runs past a
  `&NewLine;` where it would stop at a raw line break, which hides more,
  not less.

## Stop and ask

- If any test or golden other than ones this brief names has to change
  what it expects, stop: that is a decision for the user.
- If keeping link destinations unchanged (F4) needs a different path
  than putting the bytes back before `sanitize.URL`, or changes what a
  destination opens, stop and describe the case.
- If a markdown shape draws a reference escape in a way F2 and F3 don't
  cover (a link title, an image's alt text, a reference definition's
  label), leave it as the raw case draws it and say which.

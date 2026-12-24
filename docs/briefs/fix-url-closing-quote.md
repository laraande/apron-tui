# fix-url-closing-quote: a closing quote is taken into a URL

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "A closing quote after a URL is taken as part
of its host". `https://chat.example` in curly quotes is drawn, listed by
`o` and opened with the host `chat.xn--example-b46c`, which the sender did
not write. After a path the quote is percent-encoded instead:
`“https://chat.example/”` opens `https://chat.example/%E2%80%9D`.

Two places end a URL in running text, and both know only ASCII marks:

- `trimURL` (`internal/render/links.go`), for plain text, code (for the
  list), and the markdown text that linkify did not take, such as a URL
  right after a `“`;
- goldmark's linkify, which trims by itself after `bareURL` or `bareWWW`
  (`internal/render/markdown.go`) matched, for a URL after a space:
  `“see https://chat.example/”`. It has no option for what it trims.

Found by a probe in the second code review of fix-unopenable-url-host.
Severity: low: the link leads nowhere. Not seen in use, but anyone who
writes a URL in curly quotes meets it. The user lifted the hold on low
bugs for this one on 2026-12-23, and settled that day what F1 to F3 say:
which marks, what a path may end in, and the French space.

## Reproducing test

`TestURLClosingPunctuation` (`internal/render/urlclosing_test.go`) fails at
the brief commit, in each of its cases, in plain text and in markdown:

```
drew "▏ “see <chat.xn--example-b46c> z\n", want "“see <chat.example>” z"
listed ["<chat.xn--example-b46c>"], want "<chat.example>"
```

(`<host>` stands for `https://` and the host, here only.)

Each case checks what the pane draws and what `o` lists. The cases with
`see ` before the URL reach linkify in markdown; the first one, with the
quote right before the URL, reaches `trimURL` in both formats. The builder
may tighten it, never weaken it.

## Intended behavior

A *closing mark* is one of these characters outside ASCII:

| Mark | Its opening marks |
|---|---|
| `”` U+201D | `“` U+201C, `„` U+201E |
| `’` U+2019 | `‘` U+2018, `‚` U+201A |
| `“` U+201C | `„` U+201E |
| `‘` U+2018 | `‚` U+201A |
| `»` U+00BB and `«` U+00AB | each other |
| `›` U+203A and `‹` U+2039 | each other |
| `〞` U+301E, `〟` U+301F | `〝` U+301D |
| `）` `］` `｝` `｣` (U+FF09, FF3D, FF5D, FF63) | `（` `［` `｛` `｢` |
| `〉` `》` `」` `』` `】` (U+3009 to U+3011, odd) | the one before it |
| `〕` `〗` `〙` `〛` (U+3015 to U+301B, odd) | the one before it |
| `…` U+2026 | none |

- **F1** A closing mark at the end of a URL in running text is not part of
  the URL: it is drawn after it as the text it is, and `o` neither lists,
  opens nor copies it. This holds after a host, a port, a path, a query and
  a fragment, for `http://`, `https://`, `ftp://` and `www.`. It is dropped
  in turn with the ASCII marks dropped today, in any order and number
  (`”.`, `.”`, `)”`, `’”`).
- **F2** As with an ASCII `)` today, a closing mark stays when its opening
  mark is inside the URL: it is dropped only while the URL holds more of
  that mark than of its opening marks together. So
  `https://en.example/“Heroes”` and
  `https://ja.example/東京（曖昧さ回避）` open as today. A closing quote
  (the table's first seven rows, so no bracket) also stays when the URL
  holds an even number of it and none of its other opening marks: Swedish
  and Finnish open and close with the same mark, and
  `https://sv.example/”Heroes”` opens as today. One more after such a pair
  is dropped. A `…` is always dropped.
- **F3** No-break spaces (U+00A0, U+202F) right before a closing mark that
  is dropped are dropped with it: `« https://chat.example/ »` typed the French
  way. One that no dropped closing mark follows stays as today.
- **F4** Plain text and markdown give the same URL where the end that is
  dropped holds a closing mark: also before a `;` or a `]`, which linkify
  leaves on a URL. In markdown an entity reference at the end
  (`&amp;”`) is dropped whole or kept whole, never cut in two. Where no
  closing mark is dropped, each format trims as today, and what follows the
  URL is parsed as markdown as today (`**see https://chat.example/”**` is
  bold).
- **F5** All else stays: a closing mark inside a URL
  (`https://chat.example/”—see`), the destination of a markdown link, an
  image or `<...>`, a URL that runs into an escape sequence, `wss://` and
  other hosts that are only shown, `apron:?` in running text, and every
  other character outside ASCII at the end (`。`, `，`, `！`, `？`, `™`, an
  emoji).

## Code

- `internal/render/links.go`: `trimURL`, with its comment (F1 to F3). Its
  work stays linear. `pasteURLs` uses it too, and follows it: what it
  leaves off is only marks at a URL's end.
- `internal/render/markdown.go`: linkify's result is shortened (F4). One
  way: an inline parser of ours around `extension.NewLinkifyParser`, at
  linkify's priority, that makes the autolink again with the shorter
  segment and sets the reader back to its end. One rule for both
  formats, not a second list of the marks. The comment on `bareURL` ("The
  linkify parser drops trailing punctuation itself") follows.
- `docs/DESIGN.md` §9.3, "In running text": what a URL's end drops, F1 to
  F3, in a few lines, with what stays (F5's last part).
- `docs/BACKLOG.md`: the entry goes.
- `handcheck/fix-url-closing-quote.hc`: new, for C9.
- Tests: the reproducing test and those of the checklist. No other test is
  expected to change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestURLClosingPunctuation` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Every mark of the table is dropped after a host and after a path, in both formats | F1 | test |
| C3 | Every pair of the table inside a URL's path stays whole, in both formats, the URL as today; with one more closing mark after it, only that one goes | F2 | test |
| C4 | A no-break space stays as today with no closing mark after it, and with one that stays (F2); several before a dropped one all go | F3 | test |
| C5 | In markdown: `”` and then `**`, `*` or `~~` still closes the emphasis; `&amp;”` and `&rdquo;”` are not cut in two; the text after the URL keeps a mention and a second URL | F4 | test |
| C6 | Each case of F5 is drawn and listed as at the brief's base, in both formats | F5 | test |
| C7 | The `https` form of an Apron link (DESIGN §9.3) that ends in `#room=ops`, in curly quotes, is listed without the quote, so `o` reads it as the link to `ops` | F1 | test |
| C8 | Hostile data: a URL followed by 65536 closing marks, one by 65536 no-break spaces and a `”`, and one with 65536 pairs in its path are trimmed in linear work, as the `trimURL` case of TestPlainTextURLs has it; the new inputs are seeds of FuzzLinks and FuzzMarkdownHidesNothing, and a `-fuzz` run of 1 minute each finds nothing | F1, F2, F3 | test; by-hand the fuzz runs' last lines |
| C9 | Typed in the client: `https://chat.example` in curly quotes after `“see `, and `“https://chat.example/”`, are drawn as typed, and `o` lists `https://chat.example` and `https://chat.example/`, with no `xn--` and no `%E2` | F1, F4 | hc fix-url-closing-quote.hc |
| C10 | DESIGN §9.3 says F1 to F3; the BACKLOG entry is gone | F1 | design |
| C11 | Each quote of the table, twice in a URL's path around a word (`”Heroes”`), stays whole, in both formats, the URL as today; with one more after it, only that one goes; two brackets such as `））` with no opening one both go | F2 | test |

## Out of scope

- `。`, `，`, `！`, `？` and other full-width marks that end a sentence: the
  user left them out on 2026-12-23. No BACKLOG entry for them.
- Other URL forms, and a mark in the middle of a URL.
- What each format trims of ASCII alone: linkify keeps a `]` and a `;`
  that `trimURL` drops.
- A character that draws nothing after the closing mark (`”` then U+200B):
  the URL ends with it, as today.
- Two of the same quote at a URL's end with nothing between them
  (`https://chat.example/””`): an even number, so both stay. Accepted by
  the user on 2026-12-23 with the rule for `”Heroes”`.
- The no-break space French puts before `!`, `?`, `;` and `:`: it stays on
  the URL, as today.
- `/‘it’s’`: the apostrophe counts as a closing mark, so the last `’` is
  dropped. Known and accepted, as counting is the rule for `)` too.

- A library for finding URLs. `mvdan.cc/xurls/v2` (v2.7.0) was tried on
  2026-12-23: it drops most of the marks, but cuts the last `”` off
  `https://en.example/“Heroes”` (F2), and drops `。`, which the user left
  out. It would replace how URLs are found, not only where they end, and
  with it what earlier fixes pinned for look-alike hosts and escapes.

## Stop and ask

- A test or golden that is on main has to change.
- A fuzz test finds a difference that this fix makes: return the input,
  don't exempt it in the test.
- The markdown part can't be done without a copy of goldmark's linkify.

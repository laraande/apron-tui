# fix-unopenable-url-host: a look-alike host drawn as written

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "A URL that cannot be opened can show a
look-alike host as written". A URL that opens shows a host such as
`exаmple.com`, its `а` the Cyrillic U+0430, as punycode
(`xn--exmple-4nf.com`). One that cannot be opened shows it as written,
so it reads as another site's address:

- a link or image destination that starts with an escape sequence, or a
  URL that holds a control character such as a BEL. `url.Parse` refuses
  it, and `URL` (`internal/sanitize/url.go`) returns the cleaned text;
- an `ftp://` URL. It parses, but only `http` and `https` get past the
  scheme check. The entry doesn't name it; the user said on 2026-12-21
  to look at it with this fix;
- a host that IDNA refuses, such as one with a label ending in a hyphen;
- a bare URL that runs into an escape sequence. `textURLs`
  (`internal/render/links.go`) takes it as no URL, so it is drawn as
  ordinary text.

Found by probes in the reviews of fix-markdown-hides-nothing and
M3.10a1. Severity: low: a hostile sender can make a link look like
another site's, but nothing opens. Not seen in use. The user lifted the
hold on low bugs for this one on 2026-12-23.

## Reproducing test

`TestURLTextHost` (`internal/sanitize/url_test.go`) fails at the brief
commit, in each of its cases:

```
url_test.go:25: ftp: URL("ftp://exаmple.com/a/é") =
    "ftp://exаmple.com/a/é", want "ftp://xn--exmple-4nf.com/a/é"
```

`TestUnopenableURLHost` (`internal/render/urlhost_test.go`) fails in
each case, in the pane and in the `v` view:

```
urlhost_test.go:49: www. into an escape, placeholders false: drew
    "▏ www.exаmple.com/␛ z\n", want "www.xn--exmple-4nf.com/␛ z"
```

`TestURLAfterEscape` (`internal/render/hides_test.go`) is an older test.
Its last case pinned the old drawing of a URL that runs into an escape;
the brief commit changes that case alone, which is now red.

The builder may tighten the three, never weaken them.

## Intended behavior

- **F1** Where `sanitize.URL` gives a URL only as text, the host that
  the cleaned text names is shown in ASCII when it has a character
  outside ASCII: as `asciiHost` gives it. The host is what follows the
  first `://`, up to a `/`, `?`, `#`, `\`, white space or the end,
  without the userinfo (up to the last `@`) and the port. Whatever
  stands before the `://` counts, in any scheme, except where it holds a
  `?` or `#`: an Apron link's `server` address stays as written. The
  rest of the text stays as today, and so does an ASCII host, its
  capitals included.
- **F2** A host that `asciiHost` refuses, or maps to one that holds a
  character that ends or splits a host (such as `?` from `⁇`), is shown
  as punycode without IDNA's checks (`idna.Punycode`), and
  percent-encoded if that fails too. So the host of a URL shown as text
  is always ASCII.
- **F3** The `v` view shows the same host as the pane. What sanitizing
  removes from a host that F1 changes is shown right after the host,
  before a port, as for a URL that opens (`hostHoles`); what it removes
  elsewhere, and from an ASCII host, stays in its place.
- **F4** A bare URL that runs into an escape sequence shows its host by
  F1 and F2, up to the sequence. It is still no URL otherwise: plain
  text, not listed by `o`, no `[suspicious link]`, no `http://` put
  before a `www.`. A `www.` counts only where one starts a URL today
  (`wwwStart`). A mention in it is found or not as today.
- **F5** Nothing else changes. No URL that cannot be opened today opens,
  and `Host()` stays empty for one. Code spans and code blocks are drawn
  as written, as today. The `o` view lists and copies the text F1 gives,
  so two addresses that give the same text are one row.

## Code

- `internal/sanitize/url.go`: `URL`'s text fallback (F1, F2). Its
  comment, steps 1 and 3, says the new rule. The render package needs
  the same conversion for F3 and F4: one exported helper that returns
  `Safe` text, not a second copy of the rule.
- `internal/render/links.go`: `urlText` with `Placeholders` (F3);
  `textURLs` and `textSpansNear` (F4), with their comments.
- `docs/DESIGN.md` §9.3, steps 1 and 3, and the §9.1 table row that says
  a URL that runs into an escape is no URL.
- `docs/BACKLOG.md`: the entry goes.
- `handcheck/fix-unopenable-url-host.hc`: new, for C9.
- A `docs(backlog)` commit of its own, after the fix, on the user's word
  of 2026-12-23. It removes the Bugs entry on page loads after a closed
  session, because the case cannot occur: a session ends `Closed` only
  before its first sign-in (`endsSignedOut`), when it has no room in
  view, which TestPermanentOnlyBeforeFirstSignIn pins. The sentence of
  DESIGN §8.7 that names the entry gives that reason instead.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestURLTextHost`, `TestUnopenableURLHost` and `TestURLAfterEscape` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | An ASCII host in a URL shown as text keeps its bytes, capitals included; an Apron link whose `server` has a non-ASCII host, and a `mailto:` address, give the text they give today | F1 | test |
| C3 | A host whose mapping holds `?`, `/`, `#` or `@` (`⁇`, `／`, `＃`, `＠`), and a right-to-left label IDNA refuses, show as punycode with none of those characters | F2 | test |
| C4 | Hostile data: FuzzURL also checks that the host in every text it gives is ASCII, by a finder of its own, and that `URL` of that text gives it again; it has the inputs of the reproducing tests as seeds and a `-fuzz` run of 2 minutes finds nothing | F2 | test FuzzURL; by-hand the fuzz run's last line |
| C5 | The kept text of the `v` view equals the pane's for every input of `TestUnopenableURLHost`, and for one with a port and a character removed from the host | F3 | test |
| C6 | A URL that runs into an escape is not listed by `Links`, with an ASCII host and with a look-alike one, also with userinfo | F4 | test |
| C7 | `me@www.exаmple.com` before an escape, and a look-alike host in a code span, are drawn as today | F4, F5 | test |
| C8 | Every other test and golden passes unchanged, among them TestURL, TestViewURLPlaceholders, TestMarkdownEscapeURLs, TestMentionURLInEscape, FuzzLinks and FuzzMarkdownHidesNothing | F5 | test |
| C9 | Typed in the client: `[a](&#27;[31mhttps://exаmple.com/)` and `ftp://exаmple.com/` show `xn--exmple-4nf.com` in the pane and in the `v` view | F1, F3 | hc fix-unopenable-url-host.hc |
| C10 | The work stays linear: a message of many URLs that each run into an escape, and one URL with a host of 256 KiB, are read a bounded number of times | F4 | test |
| C11 | DESIGN §9.1, §9.3 and §8.7 say what Code lists; both BACKLOG entries are gone | F1 | design |

## Out of scope

- Drawing code spans in another way than as written.
- A host in ASCII that imitates another (`examp1e.com`), and percent
  signs in a host.
- A URL that opens, or is marked `[suspicious link]`: unchanged, also
  one whose mapped host holds a percent-encoded `?` or `/`.
- "A link whose label is an image misjudges a mention beside it" stays
  in the BACKLOG, though it is in the code beside this.

## Stop and ask

- An existing test or golden other than the last case of
  `TestURLAfterEscape` has to change.
- FuzzMarkdownHidesNothing or FuzzLinks finds a difference that this fix
  makes: return the input, don't exempt it in the test.

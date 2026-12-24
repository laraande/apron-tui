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

Widened on 2026-12-23, after the reviews of the first build, on the
user's word: the odd forms of a URL that still showed a look-alike host
(other slashes, a later `://`, a scheme in capitals, the userinfo; F6
and F8), and a host that IDNA maps to one with a space, a `/` or the
like, which opened and showed two ways (F7). Both had become Bugs
entries on this branch only.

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

Three more came with the widening, also red at the brief commit, in each
of their cases: `TestURLOddForms` (F6) and `TestURLMappedHostSplits`
(F7), both in `internal/sanitize/urlforms_test.go`, and
`TestURLRunningTextForms` (F4, F8; `internal/render/urlforms_test.go`):

```
urlforms_test.go:32: one slash: URL("https:/exаmple.com/") =
    "https:/exаmple.com/", want "https:/xn--exmple-4nf.com/"
urlforms_test.go:61: a slash: ... open true, host "a/b.example",
    want text only
urlforms_test.go:35: ftp in capitals, markdown false, placeholders
    false: drew "▏ see FTP://exаmple.com/ z\n",
    want "see FTP://xn--exmple-4nf.com/ z"
```

The builder may tighten the six, never weaken them.

## Intended behavior

"ASCII form" below is F2's. An Apron link is a text that starts, in any
case, as `readApron` (`internal/ui/apronlink.go`) reads one: `apron:?`,
or `link.apron.chat` after `https://`, then `/#` or `#`.

- **F1** Where `sanitize.URL` gives a URL only as text, every host that
  the cleaned text names (F6) is shown in its ASCII form when it has a
  character outside ASCII, and so is the userinfo before it (up to the
  last `@`), each part between `:` on its own. A host ends at a `/`,
  `?`, `#`, `\`, white space or the end; its port stays. The rest of the
  text stays as today, an ASCII host with its capitals too. An Apron
  link stays as written, whole: its `server` is an address to join.
- **F2** The ASCII form is what `asciiHost` gives. For a host it
  refuses, it is punycode without IDNA's checks (`idna.Punycode`), and
  percent-encoded if that fails too. So every host of a URL shown as
  text is ASCII.
- **F3** The `v` view shows the same hosts as the pane. What sanitizing
  removes from a host or userinfo that F1 changes is shown right after
  that part, before a port or the `@`; what it removes elsewhere, and
  from an ASCII host, stays in its place.
- **F4** A bare URL that runs into an escape sequence shows its host by
  F1, F2 and F6, up to the sequence. It is still no URL otherwise: plain
  text, not listed by `o`, no `[suspicious link]`, no `http://` put
  before a `www.`. A `www.` counts only where one starts a URL today
  (`wwwStart`). Here and in F8, the characters outside ASCII at the end
  of a host that are no letter, mark or digit (a closing `”`, `…`, `。`)
  are not part of it and stay as written; one inside it is. A mention
  that runs into a host that changes is plain text, without its name
  and its `[≈]`; any other mention, also one beside an ASCII host, is
  found or not as today.
- **F5** No URL that cannot be opened today opens, but for a scheme in
  capitals (F8), and `Host()` stays empty for one. Code spans and code
  blocks are drawn as written, as today. The `o` view lists and copies
  the text F1 gives, so two addresses that give the same text are one
  row, and the one that opens, or is a followed Apron link, is the one
  kept: also when it is the label of a link whose destination is only
  text, drawn once for both.
- **F6** A text names a host, each time and not only the first:
  1. right after a `://`, whatever stands before it, a `?` or `#` too;
  2. after `http:`, `https:`, `ws:`, `wss:` or `ftp:`, in any case, and
     any run of `/` and `\`, of any length; with no slash at all only at
     the start of the text. A browser reads these as `://`;
  3. at the start of the text, after two or more of `/` and `\`, and
     from a `www.` in any case.

  White space and characters that draw nothing (`isIgnorable`) between
  the `:`, the slashes and the host are passed over and kept. Not a
  host: a bare `exаmple.com/`, a path (`/é`, `a//é`), what follows
  `file:///`, and `mailto:`.
- **F7** An `http` or `https` URL whose host, not ASCII as written, maps
  to one that holds a character no browser takes in a host (a control
  character, a space, or one of `# % / : < > ? @ [ \ ] ^ |`), a `{`, a
  `}` or a backtick, or to one that IDNA refuses when it reads it again
  (`0ℵ`), is taken as one whose conversion failed: text only, its host as
  F2's punycode, not openable, no `[suspicious link]`. A host
  written in ASCII, an IP address and every other host open as today.
- **F8** In running text, plain or markdown:
  - `http://`, `https://` and `ftp://` in any case start a URL, as in
    lower case today: drawn, listed and opened alike. So
    `Https://Chat.Example/a` is drawn as `https://chat.example/a` and
    opens;
  - the host right after any other `://`, and from a `www.` in capitals
    where a small one would start a URL, is shown in its ASCII form. It
    is no URL otherwise, as in F4. What is found as a URL today stays
    one (`git+https://chat.example/`). An Apron link stays as written;
  - F6's other forms (`//exаmple.com`, `https:/exаmple.com`, white space
    after the slashes) stay as written there: ordinary text such as
    `// комментарий` looks the same.

## Code

- `internal/sanitize/url.go`: `URL`'s text fallback (F1, F2). Its
  comment, steps 1 and 3, says the new rule. The render package needs
  the same conversion for F3 and F4: one exported helper that returns
  `Safe` text, not a second copy of the rule.
- `internal/render/links.go`: `urlText` with `Placeholders` (F3);
  `textURLs` and `textSpansNear` (F4), with their comments.
- `internal/sanitize/url.go` again: `TextHost` finds one host, F6 needs
  all of them; `asciiHost`'s caller in `URL` (F7).
- `internal/render/links.go`: `textURL` and `wwwStart` (F8), `rehost`
  (F1, F3, F4), `linkForm` and `hostShown` (F5); `bareURL` in
  `internal/render/markdown.go` (F8); `Links` in
  `internal/render/message.go` and `linksOf` in `internal/ui/links.go`
  (F5).
- Tests of the first build that say otherwise, changed with the code:
  in TestURLTextHostKept, `x:#server=…` and `ftp://é@Example.COM/` now
  change; FuzzURL's own finder (`namedHost`) finds what F6 does.
- `docs/DESIGN.md` §9.3, steps 1 and 3, the §9.1 table row that says a
  URL that runs into an escape is no URL, and its `http://`, `https://`
  and `ftp://` in any case (F8). The two passages on `R` that describe
  rows of a `Closed` session say that the case is only defensive.
- `docs/BACKLOG.md`: the entry goes, and so do the two this branch
  added: "An odd form of a URL still shows a look-alike host as written"
  and "A host that IDNA maps to a space, `?`, `/` or `@` shows two ways".
  One new entry: a URL that opens takes a closing `”` or `…` right after
  its host as part of the host (a URL in curly quotes), as on main.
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
| C1 | The six tests of Reproducing test fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | An ASCII host in a URL shown as text keeps its bytes, capitals included; an Apron link in each of its three forms whose `server` has a non-ASCII host, and a `mailto:` address, give the text they give today | F1 | test |
| C3 | A host whose mapping holds `?`, `/`, `#` or `@` (`⁇`, `／`, `＃`, `＠`), and a right-to-left label IDNA refuses, show as punycode with none of those characters | F2 | test |
| C4 | Hostile data: FuzzURL also checks that every host F6 names, and its userinfo, is ASCII in every text it gives, by a finder of its own, and that `URL` of that text gives it again; it has the inputs of the reproducing tests as seeds and a `-fuzz` run of 2 minutes finds nothing | F2 | test FuzzURL; by-hand the fuzz run's last line |
| C5 | The kept text of the `v` view equals the pane's for every input of `TestUnopenableURLHost` and TestURLOddForms, and for one with a port and characters removed from the host and from the userinfo | F3 | test |
| C6 | A URL that runs into an escape is not listed by `Links`, with an ASCII host and with a look-alike one, also with userinfo | F4 | test |
| C7 | `me@www.exаmple.com` before an escape, and a look-alike host in a code span, are drawn as today | F4, F5 | test |
| C8 | Every other test and golden passes unchanged, among them TestURL, TestViewURLPlaceholders, TestMarkdownEscapeURLs, TestMentionURLInEscape and FuzzLinks; FuzzMarkdownHidesNothing changes only as Stop and ask says | F5 | test |
| C9 | Typed in the client: `[a](&#27;[31mhttps://exаmple.com/)` and `ftp://exаmple.com/` show `xn--exmple-4nf.com` in the pane and in the `v` view; `HTTPS://bаnk.example/` and `wss://bаnk.example/` (a Cyrillic а) show `xn--bnk-6cd.example` in the pane, and `o` lists the first alone | F1, F3, F8 | hc fix-unopenable-url-host.hc |
| C10 | The work stays linear: a message of many URLs that each run into an escape, one of many `wss://` hosts, one URL that names many hosts, and one with a host of 256 KiB; the tests count the work or say that they bound the memory only | F1, F4, F8 | test |
| C11 | DESIGN §9.1, §9.3 and §8.7 say what Code lists; the BACKLOG entries that Code names are gone, the new one is there | F1 | design |
| C12 | Not a host, each as written: `exаmple.com/`, `/é`, `ftp://a.example/x//é`, `file:///é/x`; and in running text `// é`, `https:/exаmple.com`, `https:// é` | F6, F8 | test |
| C13 | Still open, with the same text and host: `https://dev_box.example/`, `https://bаnk.example/`, one with a `<` written in its host, `https://[::1]/`, a host with a U+3002 or a fullwidth dot | F7 | test |
| C14 | A URL running into an escape after `”`, `…` or `。` on an ASCII host is drawn as written; `—see` inside a look-alike host stays in it | F4 | test |
| C15 | `[https://bаnk.example/](https://bаnk.example/&#7;)` and the Apron link form of it are drawn once, and `o` keeps the entry that opens or is followed; a label equal to its destination is drawn once also with the escape right after the host | F5 | test |
| C16 | A mention with `[≈]`, by its ID and by its mark, that runs into a changed host loses it; `@https://id.example/é` before an escape keeps its name and style | F4 | test |
| C17 | `HTTPS://` and `Https://` in running text open and are listed, also after `*`, `_` and `(` in markdown and in a code span's listing; a mention inside one is not found | F8 | test |
| C18 | `git+https://bаnk.example/` and `me@www.exаmple.com` are drawn and listed as today; an Apron link with `HTTPS://` and capitals in its host, in running text, is followed as an Apron link | F8 | test |

## Out of scope

- Drawing code spans in another way than as written.
- A host in ASCII that imitates another (`examp1e.com`), and percent
  signs in a host.
- A URL that opens, or is marked `[suspicious link]`: unchanged, but for
  F7 and F8. So a closing `”` right after its host stays part of it (the
  new BACKLOG entry).
- `[suspicious link]` after an address that is only text and has
  userinfo (`ftp://a@b.example/`): not marked, as today.
- "A link whose label is an image misjudges a mention beside it" stays
  in the BACKLOG, though it is in the code beside this.

## Stop and ask

- A test or golden that is on main, other than the last case of
  `TestURLAfterEscape` and the change to FuzzMarkdownHidesNothing below,
  has to change.
- FuzzMarkdownHidesNothing or FuzzLinks finds a difference that this fix
  makes: return the input, don't exempt it in the test. Decided on
  2026-12-23: FuzzMarkdownHidesNothing takes a name that stands in a host
  or userinfo F1 changes (`//a@name…`) as shown when its ASCII form is;
  the input found is a seed.

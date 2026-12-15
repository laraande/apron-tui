# fix-signin-welcome-markdown: the sign-in screen shows the welcome's markdown raw

Agreed: 2026-12-15
Kind: fix

## Symptom

The sign-in screen prints `server.welcome` as plain text, so its
CommonMark shows raw. Seen by hand on 2026-12-15 against apron-go/11: the
welcome showed as `**Rædar is invite-only.**` and `**Passkey**`, with the
asterisks. The spec says the welcome is "user-readable CommonMark details
and auth instructions" for the sign-in screen (spec 3.2).

The code is `pageSignIn.header` (`cmd/apron-tui/signin.go`). It prints
`sanitize.Block(srv.Welcome)` through the `out.Printer` on stderr. The
same code runs for `apron-tui login` on its own and when the UI runs the
sign-in on the plain terminal (`tea.Exec`, through `uiLoginEnv`, which
calls `defaultLoginEnv` with the real stderr).

DESIGN 7.2 says the welcome "is shown as plain text: it is CommonMark
(§3.2), rendered once `internal/render` exists (M2.2)". `internal/render`
exists, and `render.Markdown(s, Options)` is for exactly this kind of
text (the server's description, slice M2.4e3): no gutter, no raw HTML,
every leaf sanitized. The rendering was owed from M2.2 (PLAN, Next, "Owed
from M2.2"; Design coverage M2 item 21).

`out.Printer` passes every line through `sanitize.Block`, which removes
ESC, so `render.Line.Styled`'s SGR cannot go through `Printf`.

Severity: low. Nothing is lost, but the first screen a new user sees
looks broken on any server whose welcome uses emphasis or a list.

## Reproducing test

`TestLoginWelcomeMarkdown` (`cmd/apron-tui/login_test.go`) fails at the
brief commit:

```
login_test.go:623: lacks "\x1b[1mRædar is invite-only.\x1b[m Ask a member.\n": ...
login_test.go:628: has "**": ...
login_test.go:641: paragraph in 1 lines, want 2: ["one two three ... seventeen"]
login_test.go:645: line wider than 80: "one two three ... seventeen"
```

It runs `login` against a fakeserver whose welcome has a bold sentence,
a list with a bold item and a link, and a paragraph longer than 80
columns. It runs five cases:

- **styled**: `LANG=en_US.UTF-8`, stderr a terminal (the harness sets
  `env.tty`). It expects render's own SGR: bold text, the dim `• `
  bullet, the URL in blue. No `**` is left.
- **no color**: also `NO_COLOR=1`. Bold stays, the URL is underlined, and
  there is no colour SGR.
- **ascii locale**: `LANG=C`. The bullet is `* `.
- **config overrides locale**: `LANG=C` with `ascii = false` in
  config.toml. The bullet is `• `.
- **not a terminal**: `noTTY` (`env.tty` nil). These are the plain lines
  of `Line.Text()`, with no SGR at all.

In every case the long paragraph comes out as two lines, neither wider
than 80 cells. The test has no terminal with a size, so this is the
80-column default.

The builder may tighten the test, never weaken it. If render's exact
styles differ from what the test expects (say, a different SGR for the
bullet), the test follows render, as long as the case still proves
styled output, colour off under NO_COLOR, and the ASCII glyphs.

## Intended behavior

- **F1** The welcome is rendered with `render.Markdown` under the header
  line, after one empty line, as now. A welcome that renders to nothing
  (`Markdown` returns nil: empty, spaces only, a thematic break only)
  prints nothing, and no empty line either, as an empty welcome does now.
- **F2** A new `out.Printer` method writes rendered lines:
  `Lines(lines []render.Line, o render.Options)`, or a name the builder
  prefers. On a terminal it draws each line from `Line.Spans()`: each
  span's text goes through out's own final `sanitize.Block` pass, as
  every `out` line does, wrapped in that span's `Style.SGR(o.NoColor)`.
  It never writes `Line.Styled`'s finished string, which would skip that
  pass (agreed with the user 2026-12-15: server text keeps both layers,
  render's leaf sanitizing and out's last pass; only SGR from render's
  fixed style table skips it, as in the UI's pane,
  `internal/ui/pane.go`). Off a terminal it writes each `Line.Text()`
  through the same pass, with no SGR. Each line ends like a `Printf` line
  (`\r\n` in raw mode). "stderr is a terminal" is the test
  `defaultLoginEnv` already makes for `env.tty`, or an equivalent flag on
  the env.
- **F3** Width: the terminal's width, at most 80 columns. When stderr is
  not a terminal, or its size cannot be read, the width is 80. The width
  is read once, when the header is printed.
- **F4** `ASCII` is config.toml's `ascii` when set, otherwise the locale
  (`ui.ASCIILocale`), as `uiOptions` decides it for the UI. `NoColor` is
  set when `NO_COLOR` is set and non-empty. In the UI's sign-in these
  come from the same env the UI uses (`uiLoginEnv` sets `getenv` and
  `configDir`).
- **F5** No limit on a long welcome: every line is printed, as now. Text
  over `render.MaxMarkdownBytes` is shown as written, which is render's
  own rule.
- **F6** Hostile data: a hostile welcome reaches stderr only through
  `render` (sanitized leaves). The only escape sequences in the output
  are our own: the prompt, bracketed paste, and render's SGR.

## Code

- `cmd/apron-tui/signin.go`: `header` renders the welcome (F1, F3, F4).
  The width and ASCII inputs reach it through `loginEnv` (a width func
  that is nil in tests means 80, or similar) and the config `login`
  already loads. The builder decides how.
- `cmd/apron-tui/login.go`: `defaultLoginEnv` reads the stderr
  terminal's width (`golang.org/x/term` `GetSize`, already imported
  there) (F3).
- `internal/out/out.go`: the new method (F2). `out` imports `render`
  (agreed with the user 2026-12-15): `internal/archtest/imports_test.go`'s
  `leafOf` gives `out` both `sanitize` and `render`, and its comment says
  why (render draws only sanitize.Safe text and its own SGR, and only
  render builds a Line). DESIGN 2's package diagram and line 92's
  `internal/out/` entry say the same.
- `docs/DESIGN.md`:
  - 7.2: the welcome sentence says what F1–F5 say, replacing its
    "shown as plain text" and the M2.2 promise after it.
  - 2 (the `out` paragraph, V-S-5): `out` also writes `render.Line`s,
    with render's own SGR on a terminal.
  - 9.1's `out` row, if it needs the same words.
  - The 7.3 text block keeps its welcome line ("The welcome line is
    `server.welcome`, sanitized" becomes "rendered as in D§7.2").
- Tests:
  - the reproducing test;
  - `TestLoginHostileServerPrintsNoEscapes` passes with render's SGR
    allowed (`hostile.Check`'s allowedSGR holds exactly the sequences
    render writes, not a blanket SGR pass), with its hostile welcome also
    given as markdown;
  - a test that F3 takes the terminal's width when it is under 80, and 80
    when it is wider;
  - a test for F1's nil case;
  - a unit test of the new `out` method, terminal and not, raw and not;
  - `TestLoginTextGolden` stays as it is: its plain welcome renders the
    same.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLoginWelcomeMarkdown` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A welcome that renders to nothing prints neither lines nor the empty line before them; tested with a welcome of only spaces and one of only `***` | F1 | test |
| C3 | The `out` method draws from `Spans` (span text through out's final `sanitize.Block`, wrapped in the span's SGR) on a terminal and `Text` otherwise, with `\r\n` in raw mode; unit-tested in `internal/out`, including that its output equals `Line.Styled` for clean text | F2 | test |
| C4 | The width is the terminal's when it is under 80 (a test with 40 wraps at 40) and 80 when wider (a test with 120 wraps at 80); 80 when stderr is no terminal (the reproducing test) | F3 | test |
| C5 | ASCII follows config.toml over the locale, and NO_COLOR drops colour but keeps bold and underline (the reproducing test's cases) | F4 | test |
| C6 | `TestLoginHostileServerPrintsNoEscapes` passes with only render's own SGR allowed, and its welcome holds markdown around the hostile payloads | F6 | test |
| C7 | `TestLoginTextGolden` passes unchanged | F1 | test |
| C8 | DESIGN 7.2, 7.3's welcome line, the 2 `out` paragraph and diagram, line 92's entry (and 9.1 if needed) say what the code does | F1–F5 | design |
| C9 | archtest's import rule lets `out` import `sanitize` and `render` only, and still fails on any other import of this module | F2 | test |
| C10 | By hand in Terminal.app (Claude drives it), against a local aprond started with `--welcome` holding a bold sentence, a two-item list with a link, and a heading: `apron-tui login ws://127.0.0.1:<port>/ws` with a UTF-8 `LANG` shows the bold, the `•` bullets and the coloured link, with no `**`; with `NO_COLOR=1` the same without colour; with `ascii = true` in a scratch config.toml, `*` bullets. Ctrl+C each time, at the prompt. Scratch `XDG_CONFIG_HOME` and `XDG_STATE_HOME`, echoed in the pane first | F1–F4 | by-hand |
| C11 | By hand in rex, the UI against the same aprond, after the UI is up: `/add-server ws://127.0.0.1:<port>/ws` runs the sign-in on the plain terminal and the welcome shows rendered under `Signing in to …`; Ctrl+C returns to the UI | F1, F2 | by-hand |

## Out of scope

- `tail`, which prints message markdown raw (`tail_test.go`'s
  `Welcome to *demo*`): a separate decision. If it seems wrong, a BACKLOG
  entry, not this fix.
- `server.labels`, the title, and the welcome screen of the UI (the
  first-run address screen, D§7.1), which does not show
  `server.welcome`.
- The status bar's welcome notice (N89, N134): a `~private` message, not
  `server.welcome`.
- A cap on a long welcome (F5).
- docs/PLAN.md: the planner removes the Next bullet "Owed from M2.2" and
  marks Design coverage M2 item 21 done in the PR. The builder never
  changes PLAN.md.
- A hand-check scenario: no step of the scenario language reaches the
  hand-check server's sign-in screen (its port is new on every run, and
  no step signs a server out), so C10 and C11 check it by hand and the
  PR says why there is no scenario (agreed with the user 2026-12-15;
  the missing step is parked in docs/TOOLING.md).
- `internal/render` in the sign-in paths (`SIGNIN_PATHS` in the
  Makefile, the conformance workflow's filter, docs/CONFORMANCE.md):
  protected paths, changed by the tooling PR
  `chore/signin-paths-render`, merged before this branch is rebased
  onto main. Without it `TestSigninPathsCoverSignin` fails here.
- Any change to `internal/render`'s rendering. `Markdown` is used as it
  is.

## Stop and ask

- If `out` would need any import of this module other than `sanitize`
  and `render`: return the question.
- If `render.Markdown` needs a new option or behavior for this screen
  (another width rule, no link URL): don't add it, return the question.
- If F4's ASCII choice can't be shared with `uiOptions` without moving
  code out of `internal/ui`: say where the shared code would go, and
  return the question.

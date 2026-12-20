# fix-welcome-return-hint: a Return on the welcome screen is no \r

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "A Return on the welcome screen does not
end the `/set return lf` hint".

In legacy mode (the terminal granted no keyboard enhancements, so
Return is `\r` and `Ctrl+J` is `\n`), `Shell.key`
(`internal/ui/keymap.go`) hands every key on the welcome screen to
`welcomeKey` before the block that marks a Return: there,
`m.sawCR, m.lfHint = true, false` runs only past the welcome screen.
So the Return that signs in from the welcome screen leaves `sawCR`
false, and after the sign-in the first `Ctrl+J` in a room's input
shows `Return made a new line? /set return lf` in the status bar,
though a `\r` already came. docs/DESIGN.md §8.3, "The hint", shows it
only while no `\r` has arrived in this process. The welcome screen's
question (N79) already marks its Return: it takes keys before the
welcome screen, through the marked path.

Found by the second code review of the fix-crlf-enter-switcher-popup
run (2026-12-16), by reading the code. Severity low: a wrong hint in
the status bar, once, until the next Return.

## Reproducing test

`TestWelcomeReturnEndsLFHint` (`internal/ui/input_test.go`) fails at
the brief commit:

```
input_test.go:900: Ctrl+J after a Return on the welcome screen: draft "hi\n", hint true, bar " INSERT  live · Example Chat   ...   Return made a new line? /set return lf"; want a new line and no hint
```

It starts on the welcome screen in legacy mode, types `chat.example`,
signs in with Return (a fake sign-in that succeeds), brings the server
live with one room, then types `hi` and `Ctrl+J` in the room's input:
it wants the new line and no hint, by `lfHint` and by the drawn bar.

`TestWelcomeReturnMarksCR` (same file) fails at the brief commit:

```
input_test.go:926: legacy, no address: sawCR false, hint false; want sawCR true, no hint
input_test.go:926: legacy, an address that does not parse: sawCR false, hint false; want sawCR true, no hint
```

A Return with an empty field, or under an address `auth.Normalize`
refuses, starts no sign-in but is still a `\r`: it reaches the new
code only on the welcome screen, with no question open. Its case
with keyboard enhancements passes today and must keep passing: there
Return is no `\r` and marks nothing (the unchanged case the fix newly
reaches). The reviews added cases: a hint already showing, and
Alt+Enter (ESC and a `\r`), which marks the `\r` in legacy mode and
starts no sign-in, as it did not before (F3).

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** In legacy mode, every `enter` on the welcome screen (no
  question open) marks a `\r` as past it: `sawCR` true and `lfHint`
  false, whether or not the address parses and a sign-in starts.
- **F2** With keyboard enhancements, a welcome-screen `enter` leaves
  `sawCR` as it was, as past the welcome screen.
- **F3** Nothing else on the welcome screen changes but F4 and F5:
  the other keys, the question's keys (N79), and the `\r\n` handling
  of the question's Return (TestCRLFEnterWelcomeQuestion).
- **F4** (decided 2026-12-20, after the reviews) Alt+Enter on the
  welcome screen signs in as Return does (Esc then Return; Esc does
  nothing there), and is a `\r` as F1 and F2 say. Its Return is marked
  for `\r\n` (`justCR`, `lastEnter`), and the `\n` right after it is
  dropped, as past the welcome screen.
- **F5** (decided 2026-12-20, after the reviews) With
  `return_key = "lf"` in legacy mode, a `\n` on the welcome screen
  signs in as Return does, and is no `\r`: `sawCR` and `lfHint` stay
  as they were. With `"cr"`, or with keyboard enhancements, it does
  nothing there. DESIGN §8.3 names the welcome screen in both lists,
  and the README's note that the welcome screen ignores `"lf"` goes.

## Code

- `internal/ui/keymap.go`: in `key`, the welcome screen's branch (or
  `welcomeKey`'s `enter` case) sets `m.sawCR, m.lfHint = true, false`
  when `!m.enhanced`, with a comment citing §8.3's hint (F1, F2). One
  shared helper for both places is fine.
- `handcheck/welcome-return-hint.hc`: a first run (no `me`): Return
  under an empty field stays on the welcome screen; `ws://localhost:1/ws`
  and Return shows `connection refused` under the kept address, as
  `m2.3d2.hc` does; no `/set return lf` anywhere (F3).
- `docs/BACKLOG.md`: the entry removed.
- Tests: the two reproducing tests. No other test should change; if
  one must, Stop and ask.
- No NOTES rule is reached (no N-entry covers the hint), so no Tracker
  row changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestWelcomeReturnEndsLFHint` and `TestWelcomeReturnMarksCR` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A legacy Return under an empty field and under an address that does not parse marks a `\r` | F1 | test |
| C3 | With keyboard enhancements a welcome Return marks nothing | F2 | test |
| C4 | The welcome screen's existing tests (TestSignInFromWelcome, TestN79_UIAsksBeforeSignIn, TestCRLFEnterWelcomeQuestion) pass unchanged | F3 | test |
| C5 | `handcheck/welcome-return-hint.hc` passes with `make handcheck`: Return under an empty field keeps `No servers yet`; under `ws://localhost:1/ws` it shows `connection refused` below `Address › ws://localhost:1/ws`; `/set return lf` is never on screen | F3 | hc handcheck/welcome-return-hint.hc |
| C6 | By hand, in Terminal.app (no keyboard enhancements: Return is `\r`), with empty `XDG_CONFIG_HOME` and `XDG_STATE_HOME` echoed in that pane and a local aprond running: start `apron-tui`, type the aprond address on the welcome screen, Return, sign in; once a room is open, type `hi` and press `Ctrl+J`: a new line, and the status bar's right side shows the key hint, not `Return made a new line? /set return lf` | F1 | by-hand |
| C7 | The BACKLOG Bugs entry removed | F1 | by-hand read the diff |
| C8 | A welcome-screen Alt+Enter marks the `\r` in legacy mode, nothing with keyboard enhancements, and starts no sign-in in either | F1 | test |
| C9 | Alt+Enter under an address signs in, in legacy mode and with keyboard enhancements (TestWelcomeReturnMarksCR's two cases flipped) | F4 | test |
| C10 | A legacy `\n` with `"lf"` signs in and marks no `\r`; with `"cr"` or enhancements it does nothing; a welcome Return is marked for its `\n` (TestWelcomeLFSignsIn) | F5 | test |
| C11 | DESIGN §8.3 and README say F4 and F5; the two BACKLOG entries the reviews filed for them are removed | F5 | by-hand read the diff |

The hand-check runner can't make the terminal legacy (rex grants
keyboard enhancements, where `Ctrl+J` never shows the hint), and can't
sign in from the welcome screen (it can't type the server's port), so
C6 is by hand; C5's scenario checks only that the welcome screen's
Returns do what they did (F3).

## Out of scope

- The other welcome-screen keys and the hint's words.

## Stop and ask

- Any change to a test other than the two reproducing tests.
- Any change to what a welcome-screen key does beyond marking the
  `\r`, F4 and F5.

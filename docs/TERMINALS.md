# Terminals

apron-tui runs in rex (the phone and the macOS app), macOS Terminal.app,
Ghostty, and the Raspberry Pi OS desktop terminal (LXTerminal). On Windows
it runs in WSL. This page says what it needs from a terminal, how a
terminal is checked, and what each recorded terminal sends.

## The baseline

What a terminal sends for a key is not one standard, but four documents
cover it: ECMA-48 (the grammar of escape sequences), the DEC VT100/VT220
keys, xterm's "Control Sequences" (legacy keys, bracketed paste, focus
reports, SGR mouse), and the kitty keyboard protocol. apron-tui asks for the
optional parts and uses what the terminal grants (docs/DESIGN.md §8.3).

- **Required: the legacy-safe keys.** Return, Tab, Esc, the arrows,
  Backspace, Space, the Ctrl+letter bindings Ctrl+J, K, N, P, U, T, Y, R,
  L, C, and every plain key the UI binds: the digits 1–9, `?`, `+`, `/`, and
  the selection keys `j k g G b m e r d t y o v x R`. Every action has a
  binding from this set. A recorded terminal that does not deliver one of
  them fails CI, until the client gets a fallback binding or the gap is
  accepted with a reason (`knownGaps` in `internal/ui/terminals_test.go`,
  with the user's OK). A required key that a recording lacks fails too:
  when the list grows, every terminal is recorded again.
  - **Return as `\n`** (some phone keyboards) is such a gap: the reason is
    the `return_key = "lf"` setting. `\r\n` is one press and passes.
  - **Backspace as `^H`** passes: it arrives as Ctrl+H, which deletes
    backward by default (a binding the config can change).
- **Optional: the extras.** Shift+Return, Alt+key, Shift+Tab, Shift+arrows,
  F1, Page Up/Down, Home/End, bracketed paste, focus reports, mouse wheel
  and clicks. A binding that needs one of these always has a legacy-safe
  twin, and the help shows only the extras that arrive.

These are defaults: `return_key` and every key binding can be changed in
the config (docs/DESIGN.md §8.3).

## Recording a terminal

```sh
go build -o apron-tui ./cmd/apron-tui
./apron-tui keys --record internal/ui/testdata/terminals/<terminal>.txt
```

Before you start, copy two lines of any text: the paste step near the end
pastes them (it waits 60 seconds, so you can still copy something then).
It asks for one key at a time, about 40 in all, and takes 3 to 5 minutes.
The key to press is in a box that stays in place; press it once and wait
for the next prompt. The two typing steps also show the whole text in a
row, with an arrow under the next key; take your time. Each step keeps
only its own kind of input, so a stray click, scroll, or window switch
does not end a key step. A key that does nothing counts as missing after
15 seconds, which is a result too: some terminals keep a key for
themselves.

Mistakes can be fixed:

- **Ctrl+B** (no step asks for it) undoes the latest input: it starts the
  current step over, or, when the current step has nothing yet, goes back
  to the step before.
- In a typing step, **Backspace** after a wrong key starts the step over.
- **At the end**, a review lists every step that did not arrive as
  expected, all marked. Space unmarks one (a key the terminal really does
  not deliver), Enter records the marked ones again, and `s` saves as it
  is. After the redo, the review comes back if a step is still not as
  expected. A wrong key never shows as ✓, so the review catches every
  slip.

- The terminal's name comes from `$TERM_PROGRAM` and `$TERM_PROGRAM_VERSION`,
  and the screen shows it. Inside a multiplexer (tmux, or rex started from
  another terminal) they may name the outer terminal: then use
  `--name "LXTerminal 0.4.0"`.
- `--skip paste,wheel,click` leaves out steps that cannot be done; they show
  as "not recorded".
- Ctrl+C quits without saving, except at the Ctrl+C step.
- The file holds the bytes of each key, the terminal's replies to the
  program's start-up queries, `$TERM`, and the name. A paste is saved as
  x's (its markers and line breaks kept), never its text, and a paste at any
  other step is dropped. What you type at the two typing steps is saved as
  typed. Read the file before you commit it.

Name the file after the terminal (`ghostty.txt`, `terminal-app.txt`,
`lxterminal.txt`, `rex-macos.txt`, `rex-ios.txt`). Then run
`go test ./internal/ui -update` to regenerate the table below, and
`go test ./internal/ui` to see whether every required key arrived.

## Setup notes

Known from the terminals' documentation; each is unconfirmed until a
recording shows it.

- **macOS Option key.** Terminal.app types characters with Option (`≈` for
  Option+x) unless told otherwise, so Alt bindings do not arrive:
  Settings → Profiles → Keyboard → "Use Option as Meta key". Ghostty
  treats Option as Alt by default on the U.S. and U.S. International
  layouts (the Ghostty 1.4.0 recording, U.S. layout, no setting) and types
  characters on other layouts; `macos-option-as-alt = true` in its config
  makes it Alt on every layout.
- **Terminal.app** (the 488.9 recording, "Use Option as Meta key" on) has
  no kitty protocol and sends the legacy bytes; every required key arrives.
  - Shift+Return arrives as Esc Return, the same as Alt+Return. Both insert
    a newline, so nothing is lost.
  - Shift+Up/Down arrive as plain Up/Down, so they cannot scroll; Page
    Up/Down and the selection keys do.
  - A paste's line breaks are `\r` (Ghostty sends `\n`); in text each is
    one line break (docs/DESIGN.md §8.3).
  - It answers none of the start-up mode queries.
  - Page Up/Down and Home/End scroll Terminal.app's own scrollback; with
    Shift held they reach the program, as plain Page Up/Down and Home/End
    (the recording was made that way). Scroll apron-tui with Shift+Page
    Up/Down, or with the selection keys.
- **Mac laptop keyboards** have F1, Page Up/Down, Home and End only with
  fn (fn+F1, fn+Up, fn+Down, fn+Left, fn+Right).
- **Kitty keyboard protocol.** Ghostty and rex grant it, so Ctrl+letters,
  Esc, Shift+Return and Alt+key arrive as `CSI u` sequences that cannot be
  confused. Terminal.app and LXTerminal (VTE) are not known to; they send
  the legacy bytes, where Shift+Return is the same as Return.

## What each terminal sends

`✓` arrives as expected; `→ x` arrives as `x` instead; `missing` nothing
arrived; `not recorded` the step was skipped or is newer than the recording.

The `rex-send-key` recording was driven by `rex send-key` from a script,
not typed on a keyboard: it shows how rex encodes keys, but not what the
macOS app or the phone keyboard deliver, and it has no paste or mouse
steps (rex cannot send those from a script).

<!-- recordings:begin (generated by go test ./internal/ui -update) -->

| Key | Required | ghostty 1.4.0 | rex 0.1.0-preview.20 (driven by rex send-key) | Apple_Terminal 488.9 |
|---|---|---|---|---|
| `enter` | yes | ✓ | ✓ | ✓ |
| `tab` | yes | ✓ | ✓ | ✓ |
| `esc` | yes | ✓ | ✓ | ✓ |
| `up` | yes | ✓ | ✓ | ✓ |
| `down` | yes | ✓ | ✓ | ✓ |
| `left` | yes | ✓ | ✓ | ✓ |
| `right` | yes | ✓ | ✓ | ✓ |
| `backspace` | yes | ✓ | ✓ | ✓ |
| `space` | yes | ✓ | ✓ | ✓ |
| `text` | yes | ✓ | ✓ | ✓ |
| `text2` | yes | ✓ | ✓ | ✓ |
| `ctrl+j` | yes | ✓ | ✓ | ✓ |
| `ctrl+k` | yes | ✓ | ✓ | ✓ |
| `ctrl+n` | yes | ✓ | ✓ | ✓ |
| `ctrl+p` | yes | ✓ | ✓ | ✓ |
| `ctrl+u` | yes | ✓ | ✓ | ✓ |
| `ctrl+t` | yes | ✓ | ✓ | ✓ |
| `ctrl+y` | yes | ✓ | ✓ | ✓ |
| `ctrl+r` | yes | ✓ | ✓ | ✓ |
| `ctrl+l` | yes | ✓ | ✓ | ✓ |
| `ctrl+c` | yes | ✓ | ✓ | ✓ |
| `shift+enter` |  | ✓ | ✓ | → alt+enter |
| `alt+enter` |  | ✓ | ✓ | ✓ |
| `alt+x` |  | ✓ | ✓ | ✓ |
| `alt+1` |  | ✓ | ✓ | ✓ |
| `alt+up` |  | ✓ | ✓ | ✓ |
| `alt+down` |  | ✓ | ✓ | ✓ |
| `shift+tab` |  | ✓ | ✓ | ✓ |
| `shift+up` |  | ✓ | ✓ | → up |
| `shift+down` |  | ✓ | ✓ | → down |
| `f1` |  | ✓ | ✓ | ✓ |
| `pgup` |  | ✓ | ✓ | ✓ |
| `pgdown` |  | ✓ | ✓ | ✓ |
| `home` |  | ✓ | ✓ | ✓ |
| `end` |  | ✓ | ✓ | ✓ |
| `paste` |  | ✓ | not recorded | ✓ |
| `focus` |  | ✓ | ✓ | ✓ |
| `wheel` |  | ✓ | not recorded | ✓ |
| `click` |  | ✓ | not recorded | ✓ |

| Recording | `TERM` | Keyboard enhancements | Recorded | apron-tui |
|---|---|---|---|---|
| ghostty 1.4.0 | xterm-ghostty | disambiguate | 2026-12-02 | dev |
| rex 0.1.0-preview.20 (driven by rex send-key) | xterm-256color | disambiguate | 2026-12-02 | dev |
| Apple_Terminal 488.9 | xterm-256color | none (legacy keys) | 2026-12-02 | dev |

<!-- recordings:end -->

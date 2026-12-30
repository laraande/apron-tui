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

- **Required: the legacy-safe keys.** Return, Tab, Esc, the arrows, Backspace,
  Space, the Ctrl+letter bindings Ctrl+J, K, N, P, U, T, Y, R, L, C, and the
  plain keys: the digits 1–9, `?`, `+`, `/`, and the selection keys
  `j k g G b m e r d t y o v`. `x` and `R` are no longer keys, but stay in the
  recording step `text2` and are still checked with it, until the terminals are
  recorded again. Every action has a slash command, a binding from this set, or
  a key that counts as always arriving without being required yet, but the four
  named below, a retry (`Enter` and the message menu run it), and a move and the
  copy of a message's link (the menu runs them; `c` copies only a room's or a
  server's link). The keys that count without being required yet are
  `i h l , p s n c`, Ctrl+O, A, E and W, and `Delete`; they become required when
  the terminals are recorded again. A recorded terminal that does
  not deliver a required key fails CI, until the client gets a fallback binding
  or the gap is accepted with a reason (`knownGaps` in
  `internal/ui/terminals_test.go`, with the user's OK). A required key that a
  recording lacks fails too: when the list grows, every terminal is recorded
  again.
  - **Return as `\n`** (some phone keyboards) is such a gap: the reason is
    the `return_key = "lf"` setting. `\r\n` is one press and passes.
  - **Backspace as `^H`** passes: it arrives as Ctrl+H, which deletes
    backward.
- **Optional: the extras.** Shift+Return, Alt+key, Shift+Tab, Shift+arrows, Ctrl
  with an arrow, Ctrl+/, F1–F3, Page Up/Down, Home/End, bracketed paste, focus
  reports, mouse wheel and clicks. A binding that needs one of these has a
  legacy-safe twin, but for a word left and right and the start and end of the
  row on screen (docs/DESIGN.md §8.3), and the help shows only the extras that
  arrive.

`return_key` can be changed in the config (docs/DESIGN.md §8.3); the key
bindings can't be changed yet.

## Recording a terminal

```sh
go build -o apron-tui ./cmd/apron-tui
./apron-tui keys --record internal/ui/testdata/terminals/<terminal>.txt
```

Before you start, copy two lines of any text: the paste step near the end
pastes them (it waits 60 seconds, so you can still copy something then).
It asks for one key at a time, about 65 steps in all.
The key to press is in a box that stays in place; press it once and wait
for the next prompt. The typing steps also show the whole text in a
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
  other step is dropped. What you type at the typing steps is saved as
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
- **Terminal.app** (the 489.11 recording, "Use Option as Meta key" on) has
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
  - Ctrl+/ does not arrive. F1 opens the help.
- **macOS takes Ctrl+Left and Ctrl+Right**, to change spaces, before any
  terminal sees them; Option+Left and Option+Right arrive. To get them,
  turn off "Move left a space" and "Move right a space" in System Settings →
  Keyboard → Keyboard Shortcuts → Mission Control. rex on the phone sends
  them.
- **Option+Left and Option+Right** arrive as Alt+b and Alt+f in rex on the Mac
  and in Terminal.app, and as Alt+Left and Alt+Right in rex on the phone.
- **Mac laptop keyboards** have F1, Page Up/Down, Home and End only with
  fn (fn+F1, fn+Up, fn+Down, fn+Left, fn+Right).
- **Kitty keyboard protocol.** Ghostty and rex grant it, so Ctrl+letters,
  Esc, Shift+Return and Alt+key arrive as `CSI u` sequences that cannot be
  confused. Terminal.app and LXTerminal (VTE) are not known to; they send
  the legacy bytes, where Shift+Return is the same as Return.

## Cluster widths and Unicode mode 2027

Bubble Tea asks the terminal for Unicode mode 2027 at start-up, except in
Apple's Terminal and over SSH (unless `TERM` names Ghostty, kitty, WezTerm,
Alacritty or Rio). When the terminal answers that it knows the mode, Bubble
Tea turns it on and measures by grapheme cluster, as apron-tui's layout
does. Otherwise it measures each code point on its own, and so does the
terminal; apron-tui then draws a stand-in for each cluster the two measures
disagree on, and for every flag (docs/DESIGN.md §9.1).

rex (2026-12-04) knows the mode and has it off until asked. What the
cursor moved for each cluster:

| Cluster | Mode on | Mode off | Stand-in (mode off) |
|---|---|---|---|
| family (👨, ZWJ, 👩, ZWJ, 👧) | 2 | 6 | 👨 |
| man, ZWJ, mahjong tile | 2 | 4 | 👨 |
| 中 | 2 | 2 | (none) |
| ❤ with VS16 | 2 | 1 | ❤ and a space |
| 🇺🇸 flag | 2 | 4 (the renderer counts 2) | `US` |
| 👍 with a skin tone | 2 | 4 | 👍 |
| keycap `#` | 2 | 1 | `#` and a space |
| rainbow flag (🏳, VS16, ZWJ, 🌈) | 2 | 3 | 🏳 and a space |

Some Thai and Indic clusters rex draws wider than the table counts, in
both modes (docs/BACKLOG.md):

| Cluster | Table | rex, mode on | rex, mode off |
|---|---|---|---|
| Thai `กำ` | 1 | 2 | 2 |
| Hindi `क्ष` | 1 | 2 | 2 |
| Hindi `नमस्ते` | 3 | 4 | 4 |
| Malayalam `ൎക` | 1 | 2 | 2 |
| Korean `각`, decomposed | 2 | 2 | 2 |

To measure another terminal, print each cluster at the start of a line,
ask for the cursor position (`printf '\e[6n'`), and read the column; then
again after `printf '\e[?2027h'`. `printf '\e[?2027$p'` asks whether the
terminal knows the mode (`;1$y` on, `;2$y` off, no answer: unknown).

## Terminal links (OSC 8)

apron-tui writes a web address it can open as a terminal link over the
address itself (docs/GUIDE.md, "Terminal links"; docs/DESIGN.md §9.3), and
detects no terminal: one that does not know OSC 8 should ignore it.
`terminal_links = false` turns it off for a terminal that handles it badly.

| Terminal | Result |
|---|---|
| rex (app 1.0.2 on the Mac, 1.0.4 on iOS; 2026-12-26) | A `⌘`-click on the Mac and a tap on iOS on either row of a wrapped address opens all of it. On the Mac a plain click goes to the program and opens nothing; on iOS the tap does not reach the program. |
| Terminal.app | not tried yet |
| Ghostty | not tried yet |

rex's result is from a small test program that drew one address over two
rows behind a gutter, with one `id` on both pieces and apron-tui's mouse
reporting.

## What each terminal sends

`✓` arrives as expected; `→ x` arrives as `x` instead; `missing` nothing
arrived; `not recorded` the step was skipped or is newer than the recording.

<!-- recordings:begin (generated by go test ./internal/ui -update) -->

| Key | Required | ghostty 1.4.0 | rex iOS 1.0.4 | rex macOS 1.0.2 | Apple_Terminal 489.11 |
|---|---|---|---|---|---|
| `enter` | yes | ✓ | ✓ | ✓ | ✓ |
| `tab` | yes | ✓ | ✓ | ✓ | ✓ |
| `esc` | yes | ✓ | ✓ | ✓ | ✓ |
| `up` | yes | ✓ | ✓ | ✓ | ✓ |
| `down` | yes | ✓ | ✓ | ✓ | ✓ |
| `left` | yes | ✓ | ✓ | ✓ | ✓ |
| `right` | yes | ✓ | ✓ | ✓ | ✓ |
| `backspace` | yes | ✓ | ✓ | ✓ | ✓ |
| `space` | yes | ✓ | ✓ | ✓ | ✓ |
| `text` | yes | ✓ | ✓ | ✓ | ✓ |
| `text2` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+j` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+k` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+n` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+p` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+u` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+t` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+y` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+r` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+l` | yes | ✓ | ✓ | ✓ | ✓ |
| `ctrl+c` | yes | ✓ | ✓ | ✓ | ✓ |
| `text3` |  | not recorded | ✓ | ✓ | ✓ |
| `text4` |  | not recorded | ✓ | ✓ | ✓ |
| `text5` |  | not recorded | ✓ | ✓ | ✓ |
| `text6` |  | not recorded | ✓ | ✓ | ✓ |
| `text7` |  | not recorded | ✓ | ✓ | ✓ |
| `text8` |  | not recorded | ✓ | ✓ | ✓ |
| `text9` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+o` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+a` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+e` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+w` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+x` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+z` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+g` |  | not recorded | ✓ | ✓ | ✓ |
| `text10` |  | not recorded | ✓ | ✓ | ✓ |
| `shift+enter` |  | ✓ | ✓ | ✓ | → alt+enter |
| `alt+enter` |  | ✓ | ✓ | ✓ | ✓ |
| `alt+x` |  | ✓ | ✓ | ✓ | ✓ |
| `alt+1` |  | ✓ | ✓ | ✓ | ✓ |
| `alt+up` |  | ✓ | ✓ | ✓ | ✓ |
| `alt+down` |  | ✓ | ✓ | ✓ | ✓ |
| `shift+tab` |  | ✓ | ✓ | ✓ | ✓ |
| `shift+up` |  | ✓ | ✓ | ✓ | → up |
| `shift+down` |  | ✓ | ✓ | ✓ | → down |
| `f1` |  | ✓ | ✓ | ✓ | ✓ |
| `pgup` |  | ✓ | ✓ | ✓ | ✓ |
| `pgdown` |  | ✓ | ✓ | ✓ | ✓ |
| `home` |  | ✓ | ✓ | ✓ | ✓ |
| `end` |  | ✓ | ✓ | ✓ | ✓ |
| `f2` |  | not recorded | ✓ | ✓ | ✓ |
| `f3` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+/` |  | not recorded | ✓ | ✓ | missing |
| `alt+a` |  | not recorded | ✓ | ✓ | ✓ |
| `alt+b` |  | not recorded | ✓ | ✓ | ✓ |
| `alt+f` |  | not recorded | ✓ | ✓ | ✓ |
| `alt+left` |  | not recorded | ✓ | ✓ | ✓ |
| `alt+right` |  | not recorded | ✓ | ✓ | ✓ |
| `ctrl+left` |  | not recorded | ✓ | missing | missing |
| `ctrl+right` |  | not recorded | ✓ | missing | missing |
| `alt+backspace` |  | not recorded | ✓ | ✓ | ✓ |
| `delete` |  | not recorded | ✓ | ✓ | ✓ |
| `paste` |  | ✓ | ✓ | ✓ | ✓ |
| `focus` |  | ✓ | ✓ | ✓ | ✓ |
| `wheel` |  | ✓ | ✓ | ✓ | ✓ |
| `click` |  | ✓ | ✓ | ✓ | ✓ |

| Recording | `TERM` | Keyboard enhancements | Recorded | apron-tui |
|---|---|---|---|---|
| ghostty 1.4.0 | xterm-ghostty | disambiguate | 2026-12-02 | dev |
| rex iOS 1.0.4 | xterm-256color | disambiguate | 2026-12-28 | dev |
| rex macOS 1.0.2 | xterm-256color | disambiguate | 2026-12-28 | dev |
| Apple_Terminal 489.11 | xterm-256color | none (legacy keys) | 2026-12-28 | dev |

<!-- recordings:end -->

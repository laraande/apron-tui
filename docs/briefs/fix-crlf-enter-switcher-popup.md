# fix-crlf-enter-switcher-popup: Return as \r\n in a popup adds a line break

Agreed: 2026-12-16
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Return sent as `\r\n` in the
switcher or history popup adds a line break".

When the terminal sends Return as `\r\n` (some do, and a phone keyboard
sends a word and its Return in one write), the `\r` chooses the room in
the `Ctrl+K` switcher (`switchKey`, `internal/ui/switcher.go`) or
recalls the text in the `Ctrl+R` history popup (`historyKey`,
`internal/ui/history_popup.go`). Neither marks the press
(`m.lastEnter`, `m.justCR`), so the `\n` that follows reaches the input
as `Ctrl+J` and `keyNewline` (`internal/ui/input.go`) inserts a line
break: the new room's draft, or the recalled text, gets a trailing
line break, and the next message sent from it starts or ends with an
empty line. In legacy mode (no keyboard enhancements) the lone `\n` also
turns on the status bar's `Return made a new line? /set return lf`
hint. Only the input (`keyEnter`), the confirm question (`confirmKey`,
`internal/ui/paste.go`) and selection mode (`key`,
`internal/ui/keymap.go`) mark their Enter today. The other modes'
Enter (the sidebar cursor, the menus, help, the Preferences, the server
panel, the view overlay) are not marked either.

DESIGN §8.3 ("Line endings") already says a `\n` right after a `\r`,
within 30 ms (`crlfWindow`), is the same key press, with keyboard
enhancements or without; the code applies it only on those three paths.

Found by the M2 code review (2026-12-15, `ui`), by reading the code
against `TestBurstCRLFOnceEnhanced`. Severity medium: likely on the
phone; a stray empty line in sent messages.

## Reproducing test

`TestCRLFEnterInPopups` (`internal/ui/input_test.go`) fails at the brief
commit:

```
input_test.go:633: switcher, enhanced false: Enter then its \n: stack INSERT, draft "\n", lf hint true; want INSERT, "", no hint
input_test.go:639: switcher, enhanced false: Ctrl+J later: draft "\n\n"; want "\n"
input_test.go:633: history popup, enhanced false: Enter then its \n: stack INSERT, draft "lunch?\n", lf hint true; want INSERT, "lunch?", no hint
input_test.go:633: switcher, enhanced true: Enter then its \n: stack INSERT, draft "\n", lf hint false; want INSERT, "", no hint
input_test.go:633: history popup, enhanced true: Enter then its \n: stack INSERT, draft "lunch?\n", lf hint false; want INSERT, "lunch?", no hint
```

For the switcher (opened from the input, query `rand`) and the history
popup (opened from the input with five sent texts), in legacy mode and
with keyboard enhancements, it sends `enter` then `ctrl+j` at the same
fake-clock moment. It expects the input on top, the switcher in another
room, the draft empty (switcher) or exactly the newest text (popup),
and no `/set return lf` hint. Then, one second later, a `ctrl+j` is a
new line again. The builder may tighten it, never weaken it.

## Intended behavior

- **F1** Every Return that reaches `(*Shell).key` (an `enter` key, in
  any mode, popup or menu) marks the press before the dispatch, so that
  a `ctrl+j` right after it (the key right before, within
  `crlfWindow`) is the same press and does nothing, wherever it lands:
  the input, selection mode, a question, or a popup still open. The
  `ctrl+j` that selection mode turns into `enter` where Return sends
  `\n` (`returnLF`) is a `\n`, not a `\r`: it is not marked.
- **F2** In legacy mode a `\r` in any mode counts as the `\r` that ends
  the `/set return lf` hint (DESIGN §8.3, "The hint": "until a `\r`
  arrives"), as one in the input does today (`sawCR`).
- **F3** A `ctrl+j` that is not the `\n` of a `\r\n` (later than
  `crlfWindow`, or not right after the Return) does what it does today
  in every mode.
- **F4** The welcome screen (`welcomeKey`, before the mark) is
  unchanged.

## Code

- `internal/ui/keymap.go`: `key` marks an `enter` before the dispatch
  (F1, F2); the per-path marks in `keyEnter`, `confirmKey` and selection
  mode go if they become redundant, the drop of the paired `ctrl+j`
  stays where it is needed (or moves before the dispatch too: the
  builder's choice).
- docs/DESIGN.md §8.3 ("Line endings"): the same-press rule says it
  holds in every screen and popup.
- `handcheck/crlf-enter-popups.hc`: a scenario that opens `Ctrl+K`,
  types a room's name and `type "\r\n"`, then types a word and checks
  `› <word>` with no empty line above it; the same through `Ctrl+R`
  (`type "\r\n"` sends both in one write, as in `m2.3c.hc`).
- docs/BACKLOG.md loses the entry.
- Tests: the reproducing test; a table test over the modes (C2).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestCRLFEnterInPopups` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestCRLFEnterInPopups |
| C2 | For each mode with an Enter (input, selection, sidebar cursor, switcher, history popup, a menu, help, Preferences, server panel, view overlay, confirm question), `enter` then `ctrl+j` at once leaves no line break in any draft and the `ctrl+j` has no effect of its own, legacy and enhanced | F1 | test |
| C3 | In selection mode with `return_key = "lf"`, a lone `ctrl+j` still loads the gap row (it is not marked as a `\r`), and a `ctrl+j` right after it is not dropped as its pair | F1 | test |
| C4 | Legacy mode: a `\r` in the switcher (or another popup) before any `\r` in the input ends the `/set return lf` hint; the remapped `\n` of C3 does not | F2 | test |
| C5 | A `ctrl+j` one second after an Enter in the switcher, the popup and selection mode does what it does today; `TestBurstCRLFOnceEnhanced` passes unchanged | F3 | test |
| C6 | The welcome screen's Enter and `ctrl+j` behave as at the brief commit (its existing tests pass unchanged) | F4 | test |
| C7 | `handcheck/crlf-enter-popups.hc` passes with `make handcheck`: after `Ctrl+K`, a room's name and `\r\n`, a typed word shows as `› <word>` with no empty input line above it; the same after `Ctrl+R` and `\r\n` | F1 | hc handcheck/crlf-enter-popups.hc |
| C8 | DESIGN §8.3 says the same-press rule holds in every screen and popup | F1 | by-hand read the diff |
| C9 | The BACKLOG Bugs entry removed | F1 | by-hand read the diff |

## Out of scope

- A command draft that holds a line break (BACKLOG "A command draft
  with a line break runs as its words joined"): its own entry.
- The login prompts' line endings (`cmd/apron-tui`), and the CLI prompt
  bugs in BACKLOG "The CLI's terminal prompts mishandle Ctrl+C and
  pasted line breaks".
- If the builder finds the welcome screen's Enter has the same bug, it
  names it in the PR as a new BACKLOG Bugs entry, and does not fix it
  here.

## Stop and ask

- If marking an Enter in some mode would change what an existing test
  pins (a `ctrl+j` right after an Enter that is meant to act), leave
  that mode unmarked and return the question.

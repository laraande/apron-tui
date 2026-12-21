# fix-edit-load-keeps-tabs: an edit's loaded text rewrites what it saves

Agreed: 2026-12-21
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "An edit's loaded text rewrites tabs and
escape sequences it saves" (medium). Found by the spec review of
M3.5a2 (2026-12-20, finding 5), by reading the code.

`e` on your message loads its `body.text` through `cleanLoad`
(`internal/ui/edit.go`): `sanitize.Block`, then the input's
`cleanTyped` (`internal/ui/input.go`). Enter saves the input's text
whole (§4.4). So a changed edit rewrites characters the user never
touched, for every reader:

- `cleanTyped` turns each tab into a space: fixing one word of a
  message with a tab-indented code block, posted from another client,
  saves it without its tabs.
- `Block` leaves one `␛` where it removed an escape sequence: the save
  holds a literal `␛` that every client then shows.
- `Block` puts a `◌` (U+25CC) before a combining mark with no base
  (found while writing this brief): the save holds the `◌`.

Enter with the text unchanged sends nothing, so only a changed edit
does this. M3.5a2's B3 said "nothing says that characters were
removed"; it covered removed bidi controls, not replaced tabs or an
added marker.

The user decided the route on 2026-12-21: keep tabs in what is loaded,
drawn as the message pane draws them; remove escape sequences and the
other hidden characters without a marker; say so once in the status
bar, `hidden characters removed`. A tab typed or pasted into the input
stays a space, as now (S-M11): only a loaded tab is kept.

## Reproducing test

Three tests in `internal/ui/edit_load_test.go` fail at the brief commit:

`TestN177_EditLoadKeepsTabsDropsEscapes`:

```
edit_load_test.go:22: editing true, draft "if x {\n return\n}", want "if x {\n\treturn\n}"
```

It loads a message with tabs only (the draft equals the text, no note,
and a save after typing `!` sends the text with its tab), then one with
a tab, an escape sequence, U+202E and U+2028 (the draft is
`a\tbcd\ne`, the note `hidden characters removed`, and the save keeps
the tab and the removals).

`TestEditLoadAddsNoBaseMark`:

```
edit_load_test.go:59: draft "◌́x", want "́x"
```

A message starting with a combining mark loads with nothing added and
no note.

`TestInputDrawsTab`:

```
edit_load_test.go:71: rows 1, cursor 0,1; want 1 row, cursor 0,4
edit_load_test.go:78: input row "› a b ...", want it to start "› a   b"
```

`inputLayout` measures a tab to the next stop of 4 columns, with the
cursor after it; the drawn input shows the spaces, and `checkGrid`
holds.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** The text `e` loads is the message's `body.text` with only
  removals: each escape sequence whole, the C0 and C1 controls other
  than `\n` and `\t`, the bidirectional controls (N1), and what the
  draw's cleaning drops (such as marks past `Block`'s limit). `\r\n`,
  `\r`, U+2028 and U+2029 each become `\n`. A tab stays a tab. Nothing
  is added: no `␛`, no `◌`, no U+FFFD for valid text. No space or line
  is trimmed.
- **F2** When the loaded text differs from `body.text` in any way, the
  status bar says, in the warning style, as `too long to edit here` is
  said:

  ```text
  hidden characters removed
  ```

  It shows once, when the EDIT mode opens, and goes as other status
  messages go. A text that differs only in being refused as too long
  says `too long to edit here` instead, as now. 25 cells: it fits the
  phone's 44 columns with the badge.
- **F3** The input draws a tab as spaces to the next stop of 4 columns
  (the message pane's `tabStop`), counted from the start of the row it
  is drawn on. Layout, cursor column, wrapping and the drawn row agree,
  so the grid holds. The draft keeps the tab as one rune: the cursor
  steps over it in one key, and Backspace removes it whole. The tab is
  never written to the terminal as `\t`.
- **F4** A tab typed or pasted into the input is a space, as now
  (S-M11, `cleanTyped` unchanged for typed and pasted text). Only the
  EDIT mode's load keeps tabs.
- **F5** "Unchanged" (Enter sends nothing, M3.5a2 B7) still compares
  with the message's text loaded by the same rule, so a message with
  tabs or removed characters, saved without a change, sends nothing.

## Code

- `internal/ui/edit.go`: `cleanLoad` by F1; `startEdit` says F2's
  words when the loaded text differs from the source.
- `internal/sanitize`: a function for F1's removals, if `Block` and
  `cleanTyped` can't give it (the builder's choice), with a `FuzzXxx`
  test and its seed corpus: it takes server bytes.
- `internal/ui/input.go`: `inputLayout` and `dimRange` (or what draws
  the row) by F3.
- `NOTES.md`: a new entry N177, "An edit loads a message's text with
  its tabs and without what it can't hold", kind `ours`, pinned by
  `TestN177_EditLoadKeepsTabsDropsEscapes`, with its Tracker row.
- `docs/DESIGN.md`: the input's tab rule (§5, "a tab is a space"),
  says a tab an edit loads stays a tab, drawn to the next stop of 4;
  the EDIT mode's load (M3.5a2 B3's place) names F1 and F2.
- Tests: the three reproducing tests. `TestEditLoadsSource` expects no
  note for a text with removed characters: F2 changes that, so its
  note check becomes `hidden characters removed` (a change F2 makes,
  not a weakening).
- `handcheck/edit-load-tabs.hc`: a new scenario (Checklist C8).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN177_EditLoadKeepsTabsDropsEscapes`, `TestEditLoadAddsNoBaseMark` and `TestInputDrawsTab` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The load keeps tabs, removes escape sequences whole, C0/C1 controls but `\n` and `\t`, and bidi controls, turns `\r\n`, `\r`, U+2028, U+2029 into `\n`, and adds nothing; no space or line trimmed | F1 | test |
| C3 | `hidden characters removed` in the warning style when the load differs, once; none for a text it keeps whole (tabs, a mark with no base); `too long to edit here` wins for a long text | F2 | test |
| C4 | A tab in the input: drawn to the next stop of 4 from its row's start, the cursor after it, one step over it, Backspace removes it; at a row's end it wraps as a cluster does; the grid holds at 44 and 100 columns | F3 | test; golden |
| C5 | A typed tab and a pasted tab are still a space | F4 | test |
| C6 | Enter on an unchanged edit of a message with tabs, and of one with removed characters, sends nothing | F5 | test |
| C7 | N177 in NOTES.md with its Tracker row naming `TestN177_EditLoadKeepsTabsDropsEscapes` | F1; F2 | notes N177 |
| C8 | A hand check: a message with a tab-indented line, sent by `apron-tui pipe` to a local aprond, opened with `e`; the input shows the indent as spaces to the stop; a changed save keeps the tab (read with `tail`) | F1; F3 | hc edit-load-tabs.hc |
| C9 | Hostile text: `hostile` cases through the load and the input draw put no control byte, escape or bidi control on the screen; many tabs (a 256 KiB text of tabs) load and draw within the input's bounds | F1; F3 | test |
| C10 | The sanitize function for F1, if one is added, has a `FuzzXxx` test with a committed seed corpus: no added character, idempotent | F1 | test |
| C11 | DESIGN's input tab rule and the EDIT load say F1–F4 | F1; F4 | design |

## Out of scope

- The outbox's `e` (edit and resend) of an unsent post, which also
  loads through `sanitize.Block` (DESIGN §5.4): its text was typed in
  the input, so it holds no tab or escape. A `◌` it may add before a
  typed leading mark is not this fix: note it in the PR, don't file it.
- Keeping tabs that are typed or pasted (F4; the user, 2026-12-21).
- The message pane's tab drawing: unchanged.

## Stop and ask

- Different words or style for F2, or a second place that says it
  (a bar, a row): leave F2 as written.
- A load rule that keeps a character F1 removes, or removes one it
  keeps (for example a C1 control the input could draw): ask.
- If F3 can't hold the grid with tab stops counted from the row's
  start (a wrapped row whose tab moves the cursor oddly), stop and ask
  rather than counting from the line's start.

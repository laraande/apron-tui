# fix-completion-past-limit: a completion with no room for it says nothing

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A completion past the draft's limit
closes the popup with no word".

When a choice in the completion popup would make the draft longer than its
limit (`maxDraft`, 256 Ki runes), `Enter` inserts nothing, closes the popup
and says nothing, so the key seems to do nothing. `compChoose`
(`internal/ui/completion.go`) returns without a word, and `compKey` then
holds the popup closed. It is the same for `/`, `#`, `@` and `:`.

Found by the second code review of slice M3.1c3 (2026-12-17), by reading
the code; the test below shows it. Severity low: the draft is unchanged,
and only one near the limit meets it. The user chose on 2026-12-23 to work
it before M3 ends.

## Reproducing test

`TestCompletionPastLimitSaysSo` and `TestCompletionPastLimitNarrow`
(`internal/ui/completion_limit_test.go`) fail at the brief commit:

```
completion_limit_test.go:48: "/key": popup shown false on row 0,
  want it open on row 0
completion_limit_test.go:51: "/key": notice <nil>,
  want "! the input is full; not inserted"
completion_limit_test.go:75: ascii false: status bar
  " INSERT  live · Example Chat                "
```

The first puts a word of each kind (`/key`, `#op`, `@al`, `:m`) before a
tail that leaves one rune too few for the choice, opens the popup with Tab
and presses Enter. That reaches the limit check in `compChoose`: the same
draft with one rune more room takes the choice, which the test also
checks. The second reads the status bar at 44 columns, with and without
ASCII mode.

## Intended behavior

- **F1** Enter on a choice that would pass the limit inserts nothing and
  the status bar says `! the input is full; not inserted`, as an error
  notice. It is 33 cells and shows whole at 44 columns in the INSERT mode.
- **F2** The popup stays open on the same row, as it does for a `[≈]` row.
  The draft and the cursor stay, and nothing is sent.
- **F3** A choice that fits, up to exactly the limit, goes in and closes
  the popup, as today.

The keys after a refused choice, all as they are today with the popup open:

| Key | What it does |
|---|---|
| Enter on the same row | the same refusal and notice |
| Up, Down, Tab | moves to another row, which may fit |
| Esc | closes the popup; the draft stays, and Enter then sends it |
| Backspace, typing | edits the draft; the popup follows it |

Nothing is in flight and no event order matters.

## Code

- `internal/ui/completion.go`: `compChoose` reports whether it inserted;
  `compKey` says F1 and returns before it closes the popup when it did not.
- `internal/ui/completion_limit_test.go`: the reproducing tests.
- `internal/ui/completion_emoji_test.go`: `TestEmojiChoose` pins the silent
  refusal; its last case also wants the notice and the popup open.
- docs/DESIGN.md: "The draft" row of the limits table (section 4.6) and the
  row on a server command's name (section 9.10) say what Enter now does;
  the second no longer names the BACKLOG entry.
- docs/BACKLOG.md: the entry is removed.

Built by hand in the planner's session, not by the workflow (the user,
2026-12-23): the code change is one branch.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestCompletionPastLimitSaysSo` and `TestCompletionPastLimitNarrow` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | For `/`, `#`, `@` and `:`, a choice past the limit shows F1's words | F1 | test |
| C3 | The popup stays open on its row; the draft and cursor stay, nothing is sent; Esc then closes it | F2 | test |
| C4 | A choice that brings the draft to exactly the limit goes in, closes the popup and shows no notice | F3 | test |
| C5 | At 44 columns the status bar shows F1's words whole, in ASCII mode too | F1 | test |
| C6 | An ordinary choice still goes in and sends nothing: `handcheck/m3.1c3.hc` passes unchanged (no scenario can hold a draft of 256 Ki runes) | F3 | hc m3.1c3.hc |

## Out of scope

- A length cap on a server command's name (docs/DESIGN.md section 9.10).
- The words for typed or pasted text past the limit.

## Stop and ask

- Any other wording, or closing the popup.

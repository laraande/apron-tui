# fix-check-sign-in-wrap: `check` cuts long sign-in rows

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "`check` cuts a long sign-in
row and measures runes, not cells".

`apron-tui check` prints a server's frame (`printServer`,
`cmd/apron-tui/check.go`). The `sign-in` and `sign-up` rows are one
line each (`list`, which calls `wrapList` with width 0), and
`sanitize.Line` cuts a line at 512 cells with `…`. A scheme may be 64
cells (`sanitize.Ident`), so a server listing eight or more long
schemes loses the later ones behind an ellipsis. The capabilities'
wrap (`wrapList` at `capsWidth`, 64) was added to prevent exactly this.

`wrapList` also measures runes, not cells: a line of wide runes (漢,
🙂) is up to twice the width it was given; and a line it ends with a
comma may be one cell past the width. It has no property test, which
docs/review/STANDARDS.md (Go) asks of a function that wraps text to a
width.

Found by the M2 code review (2026-12-15, `cmd`), by reading the code.
Severity low: `check`'s layout only.

## Reproducing test

`TestCheckWrapsLongSignInRows` and `TestWrapListProperty`
(`cmd/apron-tui/check_test.go`) fail at the brief commit:

```
check_test.go:483: scheme ext:ssss…-8 is missing:
check_test.go:514: width 40: "x漢aext:字字🙂漢字字, longerwordthanmostarooms漢" is 48 cells
```

`TestCheckWrapsLongSignInRows` gives `printServer` ten sign-in and
ten different sign-up schemes of 55 cells each (`Signup` set, so the
sign-up row is printed). It wants every scheme shown, no `…`, and no
line wider than 2 + 13 + 1 + `capsWidth` cells.

`TestWrapListProperty` runs `wrapList` over random items, wide runes
and items longer than the width among them, at widths 1 to 40. It
wants each line at most the width in cells, its trailing comma
counted, unless the line holds one item alone; and the lines, joined
with a space, equal the items as `item` shows them joined with `, `
(nothing lost, reordered or doubled).

The builder may tighten either test, never weaken it.

## Intended behavior

- **F1** `wrapList` measures cells (`sanitize.StringWidth`), not
  runes: a line is at most `width` cells, its trailing comma counted;
  an item wider than that is alone on its line. Width 0 is still one
  line, if anything still calls it so.
- **F2** The `sign-in` and `sign-up` rows wrap as `capabilities` does,
  at the same width: the label on the first line, later lines under
  the value with a blank label, each line but the last ending in `,`.
  Schemes stay in the server's order (a preference order, spec 3.1);
  `sign-up` still prints `(none)` for an empty list and is still left
  out when it equals `sign-in`. For example, at 80 columns:

  ```text
    sign-in       ext:ssss…-0,
                  ext:ssss…-1,
  ```

- **F3** Short rows print exactly as today: the existing tests of
  `check`'s output (`TestCheckPrintsServerFrame`,
  `TestCheckSortsCapabilitiesOnly`, `TestCheckItemsKeepApart`) pass
  unchanged.

## Code

- `cmd/apron-tui/check.go`: `wrapList` in cells (F1); `printServer`
  wraps the sign-in and sign-up rows with it, one helper for the three
  wrapped rows (F2); `list` goes if nothing else calls it.
  `capsWidth`'s comment and name may follow its new use.
- Tests: the two reproducing tests; no other test changes.
- `wrapList`'s doc comment says cells and the comma rule.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestCheckWrapsLongSignInRows` and `TestWrapListProperty` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `wrapList` counts cells, its trailing comma included; an over-wide item alone on its line | F1 | test |
| C3 | sign-in and sign-up wrap as capabilities, in the server's order; `(none)` and the left-out sign-up row kept | F2 | test |
| C4 | Short rows unchanged: the existing `check` output tests pass with no edit | F3 | test |
| C5 | Hostile data: a scheme with an escape sequence or a bidi control on a wrapped sign-in line (not the first) prints sanitized, as `TestCheckSanitizesServerStrings` checks the one-line row | F2 | test |
| C6 | By hand in rex against a local aprond: in a shell pane, `go run ./cmd/apron-tui check <the aprond address>` prints the same rows as the same command run from the main checkout | F3 | by-hand |

## Out of scope

- The panel's server view in the UI (`internal/ui`), which has its own
  wrap (`wrapSafe`).
- Wrapping to the terminal's width: `check` keeps its fixed width.
- Any change to what `check` prints besides the wrap.

## Stop and ask

- A row layout other than the capabilities' (F2), or a width other
  than `capsWidth`.
- Any change to an existing test's expected output.

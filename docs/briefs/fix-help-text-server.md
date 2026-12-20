# fix-help-text-server: `/help` reads "This help" where the server answers

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`/help` says "This help" where
the server answers it".

The `/` completion popup (`compCommands`, `internal/ui/completion.go`)
and the help overlay's Commands group (`helpGroups`,
`internal/ui/help.go`) describe `/help` as "This help". Both take the
text from the binding table's Help row (`internal/ui/bindings.go`),
which `?`, `F1`, `/keys` and `/help` share. But on a server whose
`server` frame lists `command` and that has a session, a bare `/help`
goes to the server (`localRow` and `helpToServer`,
`internal/ui/input.go`; slice M3.1b2, B10; docs/DESIGN.md §8.7's
`/help` row), which answers with its command list as notices: the
overlay does not open. `?`, `F1` and `/keys` always open the overlay.

Found by the code review of slice M3.1c1 (m3/completion), 2026-12-17.
Severity low: the text is wrong, not the action.

The user chose, 2026-12-20, one static text for `/help` that holds on
either kind of server, over a text that follows the server's frame.
The first wording, "This help, or the server's commands where it has
them" (53 cells), was cut at every width, its last words always lost
(the run's reviews); the user chose the shorter F1 text the same day.

## Reproducing test

`TestHelpRowSaysServerMayAnswer` (`internal/ui/help_test.go`) fails at
the brief commit:

```
help_test.go:486: popup row /help: "This help" (listed true); want "This help, or server's"
help_test.go:499: help overlay /help: ["Commands: This help"]; want "Commands: This help, or server's" among them
help_test.go:503: help overlay /help still listed as "This help"
```

It reads the rows `compCommands` gives and the entries `helpGroups`
gives, by key. It wants `/help` with the new text in the popup and in
the overlay's Commands group, and no longer with "This help" there;
and `/keys` (popup and Commands), `?` (Selection mode) and `F1`
(Anywhere) still with "This help". Those last cases pass today and
must keep passing: the fix splits a shared row's text, and they are
what the split must leave alone. The builder may tighten it, never
weaken it.

## Intended behavior

- **F1** `/help`'s text in the `/` popup and in the help overlay's
  Commands group is:

  ```text
  This help, or server's
  ```

  It is 22 cells, so it shows whole at every width: both boxes are
  capped at 60 columns, and the popup's text column on a 44-column
  phone holds 22 cells. It says the server may answer, not when (signed
  in, and the frame lists `command`: docs/DESIGN.md §8.7).

- **F2** `?`, `F1` and `/keys` keep "This help", in every group they
  are listed in and in the popup. Where `/keys` and `/help` were one
  Commands entry, they are now two, `/keys` first.
- **F3** What `/help` does is unchanged (`localRow`, `helpToServer`);
  the help filter finds `/help` by its key and by words of its new
  text.

## Code

- `internal/ui/bindings.go`: a way for one command of a row to carry
  its own text (the builder's choice: a per-command text, or `/help`
  in a row of its own that runs the same step), read by
  `compCommands` and `helpGroups`.
- `internal/ui/completion.go`, `internal/ui/help.go`: read it.
- Tests: the reproducing test; `TestHelpFilter`'s lists (the `""`
  filter's list gains the new entry; the `/help` filter wants the new
  text); any golden of the help overlay or the popup that shows the
  Commands group or a `/h` popup.
- A `handcheck/*.hc` scenario for F1 and F2 (C4).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestHelpRowSaysServerMayAnswer` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | `/help` shows the F1 text in the popup and in the overlay's Commands group, whole: the popup at 44, 72 and 100 columns, the overlay at 44 and 72 (its box is capped at 60) (goldens) | F1 | test |
| C3 | `?`, `F1`, `/keys` keep "This help" everywhere they are listed; `/keys` before `/help` in Commands | F2 | test |
| C4 | A new `handcheck/fix-help-text-server.hc`, against a local aprond: typing `/he` shows the `/help` row with the F1 text in the popup; `/keys` then the help filter `/help` shows the F1 text, and the filter `/keys` shows "This help"; passes with `make handcheck` | F1, F2 | hc fix-help-text-server.hc |
| C5 | `localRow` and `helpToServer` unchanged; `TestHelpFilter` finds `/help` by its key and by `or server's` | F3 | test |

## Out of scope

- When `/help` goes to the server and when it opens the overlay
  (docs/DESIGN.md §8.7, B10, agreed 2026-12-16): not changed.
- A text that follows the current server's frame: the user chose the
  static text.
- docs/DESIGN.md's binding table (§8.3) does not list `/help`; no
  docs change.

## Stop and ask

- Any wording other than F1's, for `/help` or for the rows that keep
  "This help".
- A change to what `/help`, `/keys`, `?` or `F1` do.

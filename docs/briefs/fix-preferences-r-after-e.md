# fix-preferences-r-after-e: `r` after an edit says nothing has changed

Agreed: 2027-01-01 (planner)
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "`r` after `e` in the Preferences says
nothing has changed".

`e` in the Preferences applies `config.toml` when the editor exits, and
says `Applied at 16:13: auto_pictures.` A user who then presses `r`, as
docs/CONFIGURATION.md suggests ("`e` there edits it and `r` applies it"),
gets `Read again at 16:13: nothing has changed.` in its place, and the ✓
marks go: `prefsReloaded` (`internal/ui/reload.go`) clears `prefsApplied`
on every answer, and its `r.Same` case compares with the file as just
applied. The edit looks lost, though it is in effect.

Met by the user on 2027-01-01, after setting `auto_pictures`. Severity
low: the setting is applied, only the message misleads.

Changed after the build (planner, 2027-01-01): the starter file's header
is corrected too (F5, C7), and F6 with its checklist item, on the note
under the line for a `notify` word the build can't do yet, is dropped:
#826 removed that note (`Options.Note`).

## Reproducing test

`TestPrefsReloadAfterApplied` (`internal/ui/reload_test.go`) fails at the
brief commit:

```
reload_test.go:397: r number 1:
    ... * Read again at 10:05: nothing has changed. ...
reload_test.go:400: r number 1: marked []
```

It applies `notify` and `ascii` at 09:55, by `e` in one case and by `r` in
the other, then presses `r` twice on the same file, read at 10:05 and at
10:15: it wants the line of F1 with the time of the apply, and both marks
kept. The first line it checks (`Applied at 09:55`) proves that the later
reads are the ones under test. The builder may tighten it, never weaken
it.

## Intended behavior

- **F1** `r` that finds the file as it was (`PrefsReload.Same`), while the
  marks of an apply show, keeps those marks and says, in green with the ✓
  (planner, 2027-01-01):

  ```text
  Already applied at 16:13: auto_pictures.
  ```

  The time and the settings are those of the apply, in the overlay's
  order, however often `r` is pressed; the row above (`Read at ...`, or
  `No config.toml at ...` after the file was deleted) has the new read's
  time. The entry's example said "Already in effect"; "Already applied"
  mirrors the line it replaces.
- **F2** It is the same after `Created at ... and applied: ...`.
- **F3** With no marks showing, a file as it was says `Read again at ...:
  nothing has changed.`, as today: nothing applied since the Preferences
  opened (opening clears the marks, as today), or the last answer was an
  error, `no setting changed`, or an editor's exit that applied nothing.
- **F4** An editor that exits clears the marks first, as today: an `e`
  that leaves the file as it was says `nothing has changed`, with the
  `returned at once` notice where it applies (planner, 2027-01-01).
- **F5** The guides say that `e` applies the edit, and that `r` is for one
  made somewhere else. So does the header of the starter `config.toml`
  (planner, 2027-01-01): "In apron-tui, F2 shows each setting in effect; e
  there edits this file and applies it when the editor exits, and r applies
  an edit made somewhere else."

The line wraps at the overlay's width as every notice does
(`wrapWords`), on the phone's 44 columns too.

What an answer does, by what shows when it comes (marks: an apply's line
and ✓ marks show; none: any other state of the open overlay):

| Answer | Marks | None |
|---|---|---|
| `r`, file as it was | F1: marks and time kept | F3, as today |
| `r`, settings changed | new marks, new time | new marks, new time |
| `r`, only comments changed | `no setting changed`, marks cleared, as today | as today |
| `r`, does not load | `Not applied`, marks cleared, as today | as today |
| `e`, status 0, file as it was | F4, as today | F4, as today |
| `e`, status 0, settings changed | new marks, new time | new marks, new time |
| `e`, status 0, only comments changed, or does not load | as `r`'s, marks cleared, as today | as today |
| `e` created the file, nothing set | `Created at ...: no setting changed.`, as today | as today |
| `e` created the file, something set | `Created at ... and applied`, new marks (F2 for the next `r`) | the same |
| `e`, any other exit, or it did not start | its notice, marks cleared, as today | as today |

Orders of events, all as today:

| Order | Result |
|---|---|
| `r` `r` before the first answers | only the last answer is taken; it was compared with the file in effect at its key press, so a change says `Applied` |
| `r` before the reload after `e` answers | `r`'s answer replaces that of `e`: a change says `Applied`; the same file F3, without the `returned at once` notice |
| the editor exits, its reload has not answered | the marks are gone, the old line stays until the answer |
| `r`, `Esc`, `F2`, then the answer | the overlay opened with no marks: F3, or an apply's line |
| `r` or `e`'s reload, `Esc`, the answer, `F2`, `r` | applied unseen; opening clears the marks, so F3 |
| `r`, then `e` before it answers | each answer is taken when it comes, the last one's words show; an editor's exit clears the marks |
| a recheck answers after a reload did | it is dropped (`prefsOpen`), so the line stays |

## Code

- `internal/ui/reload.go`: `prefsReloaded` keeps the applied settings when
  `r.Same` and there are some, and says F1's line. The time of the apply
  is kept beside `prefsApplied` (`internal/ui/shell.go`) as a time, drawn
  with `m.when`.
- `docs/DESIGN.md` §8.14, "Reload, `r`": the sentence on the file as
  before gets F1's line.
- `docs/CONFIGURATION.md`, "Files", the `config.toml` row, and
  `docs/GUIDE.md`, "Preferences: `F2`": F5, and F1 in the guide.
- `internal/config/settings.go`, `Template`: F5's header, with its golden
  `internal/config/testdata/TestTemplateGolden.golden`.
- `handcheck/fix-preferences-r-after-e.hc`: new; `e` in vi as
  `handcheck/m3.9a.hc` does it.
- The entry's file under `docs/backlog/bugs/` is removed.
- Tests: the reproducing test, and those of C2 to C5. Of the existing tests
  and goldens only `TestTemplateGolden.golden` changes (C7).
- No NOTES rule is reached.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestPrefsReloadAfterApplied` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | After `Created at ... and applied`, `r` on the same file says F1's line and keeps the marks | F2 | test |
| C3 | `r` on the same file says `nothing has changed`, with no marks: in an overlay opened again after an apply; after an apply and then a file that did not load; after an apply and then only comments changed | F3 | test |
| C4 | After an apply, an `e` that leaves the file as it was says `nothing has changed` with no marks, and one back within a second adds the `returned at once` notice | F4 | test |
| C5 | A golden at 44 columns of F1's line with three settings, wrapped, with the marks | F1 | golden |
| C6 | `handcheck/fix-preferences-r-after-e.hc` passes: `e` sets `auto_pictures` in vi, `applied: auto_pictures.` shows; `r` then shows `Already applied at` and not `nothing has changed`, and the ✓ is on the `auto_pictures` row; after `Esc` and `F2`, `r` says `nothing has changed.` | F1 | hc handcheck/fix-preferences-r-after-e.hc |
| C7 | The starter file's header says F5's sentence: `TestTemplateGolden` passes with its golden changed in those lines only | F5 | golden |
| C8 | `docs/DESIGN.md`, `docs/CONFIGURATION.md` and `docs/GUIDE.md` say F1 and F5, and the backlog entry is gone | F5 | by-hand read the diff |

## Out of scope

- Keeping the marks when the Preferences open again: the marks last until
  then by an agreed decision.
- Changing settings from the Preferences screen: its own backlog entry.

## Stop and ask

- An existing test or golden that would have to change, other than
  `TestTemplateGolden.golden` (C7).

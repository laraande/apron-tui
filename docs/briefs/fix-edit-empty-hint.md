# fix-edit-empty-hint: the EDIT mode's empty hint names a wrong key

Agreed: 2026-12-22
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The EDIT mode's empty-text hint
names a key it can't take".

Enter in the EDIT mode with no text says `empty — press d to delete`
(`saveEdit`, `internal/ui/edit.go`), but `d` there types a `d`. The
delete is `d` in selection mode, whose badge is `SELECT`. Found by the
second code review of M3.5a3 (2026-12-20, finding 5). Severity low: the
hint misleads, nothing is lost. The user chose on 2026-12-22 to work it
before M3 ends.

The entry's own wording, `empty — Esc, then d deletes it`, misleads too,
as a run of the keys showed on 2026-12-22: one `Esc` goes back to
`INSERT`, where `d` types a `d`, and a second one selects the newest
message, not the one that was edited. The user chose the words of F1
instead, the same day.

## Reproducing test

`TestEditUnchangedAndEmpty` (`internal/ui/edit_test.go`) fails at the
brief commit:

```
edit_test.go:353: empty: editing true, calls [], note "empty — press d to delete"
```

It opens your message with `e`, clears the input and presses Enter. It
wants the mode kept, nothing sent and the new hint, then the whole hint
in the status bar at 44 columns.

## Intended behavior

- **F1** Enter in the EDIT mode with no text says
  `empty — d in SELECT mode deletes it`, and keeps the mode and sends
  nothing, as today. In ASCII mode the dash is `-`. The hint is 35
  cells. At 44 columns the badge leaves 37, so it shows whole there when
  the bar holds nothing else (an unsent count cuts it); the bar's key
  list gives way, as it does for any notice that needs the room.

Only the words change: no key, state or order of events does, so there
is no table of states and inputs.

## Code

- `internal/ui/edit.go`: the string in `saveEdit` (F1).
- `internal/ui/edit_test.go`: the reproducing test.
- `handcheck/fix-edit-empty-hint.hc`: the hint, then the delete it
  names.
- docs/DESIGN.md (section 8.2, the Edit row), docs/GUIDE.md ("Editing")
  and docs/PLAN.md (M3.5's agreed words, as a dated change) say the new
  words. docs/BACKLOG.md: the entry is removed.
- `docs/briefs/M3.5a2.md` keeps the old words: a merged brief is not
  edited.

Built by hand in the planner's session, not by the workflow (the user,
2026-12-22): the code change is one string.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestEditUnchangedAndEmpty` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | At 44 columns the status bar shows the whole hint after the badge | F1 | test |
| C3 | In ASCII mode the hint is `empty - d in SELECT mode deletes it` | F1 | test |
| C4 | `handcheck/fix-edit-empty-hint.hc`: the hint shows on an empty Enter, and `d` in selection mode then asks and deletes | F1 | hc fix-edit-empty-hint.hc |

## Out of scope

- What `Esc` does in the EDIT mode, and which message selection mode
  starts on.

## Stop and ask

- Any other wording.

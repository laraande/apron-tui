# fix-pastetap-race-flake: the paste tap's test empties its own cases

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "`TestPasteTap` fails now and then under
a loaded `go test -race`".

The entry blames load; the cause is the test's own helper. `tapRun`
(`internal/ui/paste_tap_test.go`) hands its `writes` slice to
`scripted`, and `scripted.Read` trims each write's bytes in place
(`w := &s.writes[0]; w.b = w.b[n:]`). For TestPasteTap that slice is
the backing array of the package-level `pasteTapCases` table, so the
first run empties every case's writes. A second run in the same
process (`go test -count=2` or more) reads nothing and gets `""`:
`go test -race -count=3 -run '^TestPasteTap$' ./internal/ui` fails in
runs 2 and 3, every time, with no load; one run passes. That matches
the entry's "2 of 3 runs", which were likely one `-count=3` command.

A second effect: FuzzPasteTap builds its seed corpus from the same
table, after TestPasteTap has run, so the seeds taken from the cases
have been empty inputs. The fix gives them their bytes back.

Found 2026-12-16 (PR #363's branch); cause found 2026-12-20 in this
session. Severity low: a test fault only; the paste tap itself
(`internal/ui/paste_tap.go`) is not touched.

## Reproducing test

`TestPasteTapCasesRunTwice` (`internal/ui/paste_tap_test.go`) fails at
the brief commit:

```
paste_tap_test.go:155: hello cr sends, run 2: got ""
    want "hello\r"
```

It runs each case of `pasteTapCases` through `tapRun` twice in one
test and wants the case's `want` both times. Today run 1 passes and
run 2 fails for all 33 cases. The builder may tighten it, never weaken
it.

## Intended behavior

- **F1** `tapRun` leaves the writes it is given unchanged: running a
  case any number of times in one process gives the same output.
- **F2** FuzzPasteTap's seeds from `pasteTapCases` hold the cases'
  bytes, whatever ran before it.
- **F3** The paste tap and every case's `want` stay as they are.

## Code

- `paste_tap_test.go` (the UI package's test file, named above):
  `tapRun` gives `scripted` its own copy of the writes (F1); nothing
  in `paste_tap.go` changes, so nothing on screen does and no hand
  check applies.
- Tests: the reproducing test; no other test changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestPasteTapCasesRunTwice` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | `go test -race -count=3 -run '^TestPasteTap' ./internal/ui` passes | F1 | test |
| C3 | A test asserts each case's writes hold the same bytes after `tapRun` ran them, so FuzzPasteTap's seeds built from them do | F2 | test |
| C4 | `git diff` of the fix touches no non-test file | F3 | test |

## Out of scope

- Any change to the paste tap's rules or to `pasteTapCases`' wants.
- Other tests that share a package-level table: not part of this fix;
  a sighting goes to the BACKLOG as pr-ready step 3 says.

## Stop and ask

- A run of C2 that still fails after the copy: the cause is then
  something else; leave the fix undone and return what failed.

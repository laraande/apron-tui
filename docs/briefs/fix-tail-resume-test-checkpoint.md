# fix-tail-resume-test-checkpoint: tail --resume tests stop too early

Agreed: 2026-12-18
Kind: fix

## Symptom

The docs/BACKLOG.md Bugs entry **`tail --resume` tests can stop before
the last checkpoint is reported**. Some `tail --resume` tests in
`cmd/apron-tui` stop `tail` (`r.cancel()`) as soon as a message prints,
or as soon as it says `tail: live`, and then read the saved position.
The client reports a room's checkpoint (`client.CheckpointMoved`) just
after it delivers the message, and drops the report once the run is
stopping: `moved` in `internal/client/recover.go` skips it, and `emit`
in `internal/client/loop.go` may drop one already on its way. A stop
that lands between the two leaves the older position in the file, and
the test fails. `tail: live` comes before a room's first checkpoint is
reported, so a stop there can miss it the same way.

Seen in CI on #214 (2026-12-12, Linux amd64, `-race`):
TestN68_RoomSavesOnlyThatRoom found `general` at 100, not 300; a re-run
passed. The same pattern is in TestN68_TokenResumesAcrossRestart (both
runs), TestN68_GuestWithTokenSaves (`cmd/apron-tui/resume_test.go`)
and TestN70_TailCopiesPositionsToNewUserID
(`cmd/apron-tui/identity_test.go`). TestTailResumeEmptyHugeUserSavesNoWarning
(`resume_test.go`) needs only some checkpoint of `general` saved, so it
can miss in the same way, but less often.
Not reproduced locally: 800 runs of the four tests under `-race` with
`-cpu 1,2` passed (2026-12-17).

Severity low: a flaky test in CI, no lost data. Users see only the lag
README describes (a message printed just before Ctrl+C may print again
on the next `--resume`); the product code stays as it is.

How saving works, for the fix: `tail` saves a room's position at once
when `saveEvery` (2 s, `cmd/apron-tui/resume.go`) has passed since the
last save by the tests' fixed clock, which holds only for the first
save of a run; later positions wait for the real-time save ticker
(`time.NewTicker(saveEvery)` in `tailWith`), so up to about 2 s.

## Reproducing test

`TestWaitCheckpointSeesTheTickSave` (`cmd/apron-tui/resume_test.go`)
fails at the brief commit: it calls `waitCheckpoint`, a test helper the
fix adds, so the package's tests do not build.

```
cmd/apron-tui/resume_test.go:112:2: undefined: waitCheckpoint
```

It runs `tail --resume`, delivers messages at 200 and 300 in
`general`, waits for the second to print, then calls
`waitCheckpoint(t, state, srv.URL, "default", "ada", "general", "300")`
and checks that the file holds 300 **before** `tail` is stopped: so 300
was written by the save ticker, not the save on exit, and the helper
returned only once it was there. With a helper like the one in F1 it
passes in about 2 s (tried on 2026-12-17 with a throwaway helper, not
committed). The builder may tighten it, never weaken it.

## Intended behavior

- **F1** A test helper `waitCheckpoint(t, stateDir, url, name, user,
  room, want string)` in `cmd/apron-tui/resume_test.go` reads the
  positions file of the named tail (`persist.TailFile`,
  `persist.LoadPositions`) until `user`'s `room` has checkpoint `want`,
  and fails the test with the file's contents (or the read error) if it
  does not within a limit well above `saveEvery` (5 s or more). It
  waits for the value, not for the file: some tests write the file
  first.
- **F2** Each test named in the Symptom calls `waitCheckpoint` for the
  checkpoint it then checks, before it stops `tail`:
  TestN68_TokenResumesAcrossRestart (`general` at 1724803200042 in run 1,
  at 1724803500000 in run 2, user `ada`); TestN68_RoomSavesOnlyThatRoom
  (`general` at 300, name `phone`); TestN68_GuestWithTokenSaves
  (`guest_3`, `general` at 100); TestN70_TailCopiesPositionsToNewUserID
  (`ada2`, `general` at 1724803300000). The checks after the stop stay
  as they are.
- **F3** TestTailResumeEmptyHugeUserSavesNoWarning waits, before the
  stop, for `general` to hold a checkpoint (the value it gets, which
  the builder reads from a run), by `waitCheckpoint` or a variant of it
  that takes any non-empty checkpoint.
- **F4** Tests only: no change outside `*_test.go` files. `saveEvery`
  and the save ticker stay as they are (no test setting for the tick).

## Code

- `cmd/apron-tui/resume_test.go`: `waitCheckpoint` (F1); its uses in
  the N68 tests and TestTailResumeEmptyHugeUserSavesNoWarning (F2, F3).
- `cmd/apron-tui/identity_test.go`: its use in
  TestN70_TailCopiesPositionsToNewUserID (F2).
- No product code. The N68 and N70 test names stay, so the NOTES.md
  Tracker needs no change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestWaitCheckpointSeesTheTickSave` fails at the brief commit and passes at HEAD, not weakened: it still checks the file before the stop | Reproducing test | test |
| C2 | `waitCheckpoint` waits for the value, not the file, and fails with the file's contents after a limit of 5 s or more | F1 | test |
| C3 | The four tests of F2 each call it for the checkpoint they check, before `r.cancel()`, with the user, room, name and value given there | F2 | test |
| C4 | TestTailResumeEmptyHugeUserSavesNoWarning waits for a checkpoint of `general` before the stop | F3 | test |
| C5 | `git diff --stat origin/main...HEAD` in the worktree lists only `*_test.go` files and the brief; `saveEvery` and the ticker in `tailWith` unchanged | F4 | by-hand |
| C6 | `go test -race -count=20 -run 'TestN68_\|TestN70_Tail\|TestTailResume\|TestWaitCheckpoint' ./cmd/apron-tui/` passes | F2 | test |

## Out of scope

- Reporting a checkpoint that the stop drops (`moved`, `emit` in
  `internal/client`): users see only the lag README describes, and a
  change there is product work for its own BACKLOG entry.
- Making the save tick a test setting, to cut the waits of about 2 s.
- Other flaky tests (TestPasteTap has its own BACKLOG entry).

## Stop and ask

- A test of F2 still reads an older position after `waitCheckpoint`
  returned, or a value given in F2 never shows up in the file: the
  value is wrong, or the race is elsewhere. Leave that test as it is
  and return what the file held.
- Any change outside `*_test.go` seems needed.

# fix-tail-resume-busy: a busy tail --resume promises positions it drops

Agreed: 2026-12-18
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A busy tail --resume promises
saved positions it then drops". Found by the code review of
`refactor/command-setup` (2026-12-15), by reading the code; the old
code did the same. Severity: low. Only the wording is wrong: what tail
does is right.

When another `tail --resume` with the same name holds the lock,
`persist.OpenPositions` returns `Busy` and still reads the file.
`openResume` (`cmd/apron-tui/resume.go`) prints the busy line, "this one
starts from the saved positions but saves none", before it looks at the
read's result. The line is wrong in three cases:

- a file written by a newer apron-tui: the next line says "printing from
  now, and saving no positions", and tail goes on from now;
- a file that cannot be read: the next line is the read error, and tail
  exits 1;
- a file that is ignored (not a positions file of this server, or over
  4 MiB): the next line says the file "is ignored", so there are no
  saved positions to start from.

The busy line is right only when the file loads (or is missing: the
listing then says which rooms have no saved position).

## Reproducing test

`TestTailResumeBusyFileNotUsed` (`cmd/apron-tui/resume_test.go`) fails
at the brief commit:

```
--- FAIL: TestTailResumeBusyFileNotUsed/newer
    resume_test.go:744: the busy line promises saved positions that are not used:
--- FAIL: TestTailResumeBusyFileNotUsed/invalid
    resume_test.go:748: want the busy line once, as "tail: another tail --resume=default runs for this server; this one saves no positions\n":
--- FAIL: TestTailResumeBusyFileNotUsed/unreadable
    resume_test.go:744: the busy line promises saved positions that are not used:
```

The test holds the tail's lock itself, so `openResume` meets `Busy` with
each file, then runs `tail --resume` against a fakeserver:

- **newer**: a `{"version":2,...}` file. Tail signs in and goes live;
  stderr has the newer-file line and no busy line; exit 0.
- **invalid**: a file that is not a positions file. Stderr has the
  "is ignored" line and the new busy line (F2) exactly once, and not
  "starts from the saved positions"; exit 0.
- **unreadable**: a directory in the file's place, so the read fails
  (a mode change would not fail as root). Stderr has the read error and
  no busy line; exit 1, before any connection.

The builder may tighten it, never weaken it.

## Intended behavior

- **F1** A busy tail whose file loads, or is missing, prints today's line,
  unchanged:

  ```text
  tail: another tail --resume=<name> runs for this server; this one starts from the saved positions but saves none
  ```

- **F2** A busy tail whose file is ignored (not a positions file of this
  server, or over 4 MiB) prints this line, then today's "is ignored"
  line:

  ```text
  tail: another tail --resume=<name> runs for this server; this one saves no positions
  ```

- **F3** A busy tail whose file was written by a newer apron-tui prints no
  busy line: only today's newer-file line, and it goes on from now.
- **F4** A busy tail whose file cannot be read prints no busy line: only
  today's read error, and it exits 1.
- **F5** A tail that is not busy prints what it prints today in every
  case.

## Code

- `cmd/apron-tui/resume.go`: `openResume` prints the busy line after the
  read's result is known, in the wording F1 or F2 gives.
- Tests: the reproducing test. `TestTailResumeOversizedFileBusy` checks
  the F2 line before the "is ignored" line. `TestTailResumeLockBusy`
  (missing file, F1) and `TestTailResumeFileVersions` (not busy, F5)
  keep passing unchanged.
- No README change: README's `--resume` text names no busy line.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestTailResumeBusyFileNotUsed` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A busy tail with a file that loads prints the F1 line; with a missing file too (`TestTailResumeLockBusy`) | F1 | test |
| C3 | A busy tail with an ignored file prints the F2 line once, before the "is ignored" line, for a file that is not a positions file and for one over 4 MiB | F2 | test |
| C4 | A busy tail with a newer file prints no busy line and exits 0 | F3 | test |
| C5 | A busy tail with an unreadable file prints no busy line and exits 1 | F4 | test |
| C6 | A tail that is not busy prints the same lines as before for a newer, an invalid and an oversized file | F5 | test |

## Out of scope

- What tail does in each case (prints from now, saves nothing, exits 1):
  it is right and stays.
- Other wording of `tail --resume`.
- A by-hand check: the running tail that holds the lock may write over the
  newer or ignored file a by-hand run would set up, so the tests carry
  these cases.

## Stop and ask

- A case where the read's result does not tell which of F1–F4 applies.
- Any change to `persist.OpenPositions` or its result type.

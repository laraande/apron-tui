# fix-limits-table: one checked table of the size and count limits

Agreed: 2026-12-20
Kind: fix

## Symptom

Builds the docs/BACKLOG.md "Any time" chore "One table of the size and
count limits", the third step-back chore agreed on 2026-12-20 (#514),
after #522 and #530. This fix removes the entry from BACKLOG. It
closes no Bugs entry.

Each size and count limit is chosen and enforced in its own package,
and nothing checks them as a set. The fixes #444, #453, #461 and #468
were each a limit that was missing or wrong, found by chance in a
review. docs/DESIGN.md §4.6 "Memory limits" has a byte table and a
count table, but they name no constant and no test, so a renamed or
changed constant goes unnoticed. Several limits are in no table: the
draft's 256 KiB, the `#` popup's 200 matches, `MaxNotJoined`, the file
caps of §9.6, and others. And §4.6 says "All limits are configurable",
which is not true: the store's limits are the `store.Limits` struct,
set in code, and `input_history_mib` is the one config key among them.

Severity: none a user meets today. It is a refactor with tests, so
that the next limit that is missing or not held is found by a test.

## Reproducing test

`TestDesignLimitsNameConstants` (`internal/archtest/limits_test.go`)
fails at the brief commit:

```
limits_test.go:309: docs/DESIGN.md: line 831: the table has no "Constant" column
limits_test.go:309: docs/DESIGN.md: line 831: the table has no "Test" column
limits_test.go:309: docs/DESIGN.md: line 861: the table has no "Constant" column
limits_test.go:309: docs/DESIGN.md: found 2 tables in the block; want the byte, count and file tables
limits_test.go:309: docs/DESIGN.md: no row names `store.Limits.RecordBytes`
limits_test.go:309: docs/DESIGN.md: no row names `ui.compRooms`
limits_test.go:309: docs/DESIGN.md: no row names `config.maxFile`
```

(and the other columns and names of `knownLimits`). It reads DESIGN
from the line starting `**Memory limits**` to the next heading or
`---` line. Every table there must have a `Constant` and a `Test`
column. A Constant cell holds backticked `pkg.Name` (a top-level const
or var) or `pkg.Type.Field` (a struct field), pkg being the base name
of a directory under `internal/` or `cmd/`; a Test cell holds
backticked test names, each declared in a `_test.go` file. `(planned)` in
both cells marks a limit of code that is not built yet. It wants at
least three tables, and a row naming each reference in `knownLimits`.
TestLimitsProblems, in the same file, pins the parser on seeded tables
and passes now.

The builder may tighten the test (more `knownLimits`, a check of the
Limit cell's value), never weaken it: no reference may leave
`knownLimits`, and the minimum of three tables stays.

## Intended behavior

- **F1** Every table of DESIGN §4.6's "Memory limits" has a `Constant`
  and a `Test` column, and every row of today's byte and count tables
  fills them: the `store.Limits` fields, `client.MaxUsers`,
  `client.MaxPeople` and `client.MaxPeopleVisits`, `client.BufferMax`,
  `client.maxMuteIDBytes`, the notice ring and the server log, the
  16 MiB read limit (`client.ReadLimit`).
- **F2** The count table gains a row for each limit that bounds what a
  server, a spammer or the user can grow, and that no row has today:
  at least the rooms learned without a listing and the joined rooms
  (their rows say which constant, the store's room limit), the `#`
  popup's matches (`ui.compRooms`), the draft (`ui.maxDraft`),
  `client.MaxNotJoined`, `client.MaxLate`, the relist queue, waiter and
  held caps, the outbox's sent list, the key log, the terminal
  recording, the OSC 52 copy (`notify.MaxCopy`), the sign-in paste
  (`auth.MaxPaste`) and `input_history_mib`
  (`config.MaxInputHistoryMiB`). Each row's "Past it" says what
  happens, in the words of the code and DESIGN today.
- **F3** A third table, "File limits", holds the caps of the files the
  commands read and write: config files 1 MiB (`config.maxFile`), an
  account file 64 KiB (`auth.accountLimit`), the positions file 4 MiB
  (`persist.positionsLimit`), `debug.log` 10 MiB (`debuglog.MaxSize`)
  and `reads.log` 1 MiB (`debuglog.ReadsMaxSize`), each with what
  happens past it (refused as `<path> is larger than <size>`, or
  rotated). §9.6 keeps its rules and points to the table for the
  numbers; no number of the table is written again in §9.6.
- **F4** Each row's Test is a test that goes one past the limit and
  checks the row's "Past it": the limit's count or size plus one, through
  the code that enforces it. An existing test that does this is named
  as it is. A limit that is a `store.Limits` field may be tested with a
  small value of that field, through the same code. A limit written as
  a bare number in the code becomes a named constant in its package
  (DESIGN §2's import rules hold), with its value unchanged.
- **F5** §4.6's "All limits are configurable." is corrected: the
  store's limits are the `store.Limits` struct, set in code, and
  `input_history_mib` is the one limit with a config key.
- **F6** No behavior changes: no limit's value, no message's words, no
  exit code. Rows whose code is not built (likely the terminal embeds,
  the `append` text, the typing entries, and the user byte budgets,
  which V-S-6 places in M4) are `(planned)`, after a grep shows no
  code holds them.

## Code

- `docs/DESIGN.md` §4.6: the two tables' new columns and rows, the
  File limits table, the corrected sentence (F1, F2, F3, F5); §9.6
  points to the File limits table (F3).
- Named constants for bare limits, in their own packages (F4).
- Tests: the reproducing test; a one-past test for each row that has
  none (F4), in the package that enforces the limit.
- `docs/BACKLOG.md`: the chore's entry removed.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestDesignLimitsNameConstants` fails at the brief commit and passes at HEAD, not weakened (`knownLimits` and the three tables kept) | Reproducing test | test |
| C2 | Today's byte and count rows each name their constant and a test | F1 | design |
| C3 | The count table has a row for each limit F2 lists, with its "Past it" | F2 | design |
| C4 | The File limits table holds the five file caps with what happens past each; §9.6 names none of their numbers | F3 | design |
| C5 | Each named test sets up one past the limit, through the enforcing code, and checks the row's "Past it"; a new test fails with the limit check removed | F4 | test |
| C6 | Each bare limit made a named constant keeps its value; the package imports follow DESIGN §2 (`go test ./internal/archtest`) | F4 | test |
| C7 | §4.6 no longer says all limits are configurable, and says what is | F5 | design |
| C8 | No limit value, message or exit code changes; no existing test's expectation changes | F6 | test |
| C9 | Each `(planned)` row's limit is held by no code in main | F6 | design |
| C10 | The BACKLOG "Any time" entry "One table of the size and count limits" is removed (`check_brief.py --closed`) | Symptom | test |

## Out of scope

- Per-message work caps (markdown's 8 KiB, table cells, mention counts,
  sanitize's widths), UI box widths and row counts, and timers. They
  bound the work of one message or the layout, not how large the
  process grows.
- The Bugs entry "A `#room_id` typed in full past the first 200
  matches is not sent": the `#` popup's row only records the cap.
- Making more limits configurable.
- Checking that the Limit cell's number equals the constant's value
  (the builder may add it to the test, not required).

## Stop and ask

- A one-past test that shows a limit is not held (past it, something
  other than the row's "Past it" happens): leave the code, leave that
  row's test unwritten, and return the case with what the test saw. It
  becomes a Bugs entry and its own fix.
- A DESIGN row whose feature is built but whose limit no code holds
  (not `(planned)`): return it; don't write the limit.
- A limit whose "Past it" DESIGN does not say and the code does not
  make plain.

# fix-state-close-write: a lost final state write says nothing

Agreed: 2026-12-10
Kind: fix

First trial of BACKLOG "Fixes and BACKLOG items through slice-build"
(step 1, by hand), with a Sonnet builder and fixer.

## Symptom

On exit the UI writes each server's `state.json` one last time
(`uiState.Close`, `cmd/apron-tui/state.go`). If that write fails (a full
disk, a read-only or removed state directory), the error is dropped
(`_ = s.write(path, b)`): the room current and the read positions of
this run are lost, and nothing tells the user. Found by the #153 code
review. Severity: low (DESIGN §7.7: losing the file costs a divider,
never a message), but silent.

A failed write during the run is tried again at the next change
(`flush` sets `dirty` again), so Close's write is the last try for
everything not yet saved: reporting its failure reports every loss.

## Reproducing test

`TestUIReportsLostStateOnExit` (`cmd/apron-tui/ui_test.go`) fails on
main. It was committed red with this brief, and moved into the fix's
commit at the fold, so that every commit passes `go test`:

```
ui_test.go:298: code 0, stderr "": want one line that the state was not saved
```

It opens the UI with one signed-in server, makes the server's state
directory read-only inside the UI run, changes a read cursor, and
expects one stderr line saying the state was not saved, and exit code
0. Skipped as root. The builder may tighten it (for example, check the
address is in the line) but not weaken it.

## Intended behavior

- **F1** `uiState.Close` returns the final write's error. It returns
  nil when nothing changed, when the state was never saved by this
  process (no lock), and when the lock went (a logout: `take` releases
  it), none of which is a failure.
- **F2** `uiWith`'s deferred loop over the opened states prints one line
  per server whose Close failed, on stderr (the `e` printer), after the
  UI has given back the terminal:
  `apron-tui: <address>: the latest room and read positions were not saved: <error>`.
  The address and the error go through `sanitize.Line`.
- **F3** The exit code does not change: 0 after a normal exit. The line
  is a warning.
- **F4** No debug log: the UI opens none (only `tail` and `login` do).
- **F5** DESIGN §6.2's "What the UI writes" says a failed write on exit
  is reported on stderr after the UI exits.

## Code

- `cmd/apron-tui/state.go`: `Close` returns `error` (F1).
- `cmd/apron-tui/ui.go`: the deferred `st.Close()` loop in `uiWith`
  prints F2's line.
- `cmd/apron-tui/state_test.go`: existing `Close()` calls check nil;
  a case with an injected `write` error checks Close returns it.
- `cmd/apron-tui/ui_test.go`: the reproducing test; a sanitize case.
- `docs/DESIGN.md` §6.2 (F5).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestUIReportsLostStateOnExit` fails on main and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A failed final write prints exactly one stderr line per failed server, with its address, after the UI exits; exit code 0 | F2, F3 | test |
| C3 | Close returns the write's error; nil when nothing changed, with no lock, and after a lost lock (logout) | F1 | test |
| C4 | The address and error in the line are sanitized: control bytes in the error do not reach stderr | F2; Security rules | test |
| C5 | DESIGN §6.2 says a failed write on exit is reported on stderr | F5 | design |
| C6 | By hand in rex against a local aprond: `chmod 500` the server's state directory while the UI runs, move to another room, quit: the line appears below a clean shell prompt, exit code 0 | F2, F3 | by-hand |

## Out of scope

- Reporting failed background writes while the UI runs (they are
  retried; Close reports what is finally lost).
- `tail`'s own position file.
- Any change to `persist`.

## Stop and ask

- If F2's line cannot be printed after the terminal is restored from
  `uiWith`'s defer.
- If Close needs to report anything but the final write's error (for
  example, a lost lock as a failure).
- Any change outside the Code list above.

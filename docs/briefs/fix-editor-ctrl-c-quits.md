# fix-editor-ctrl-c-quits: Ctrl+C during the Preferences' editor quits

Agreed: 2026-12-17
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Ctrl+C while the Preferences'
editor runs can quit apron-tui" (medium), found by the code review of
fix-editor-gets-terminal (2026-12-17) by reading the code.

`e` on the Preferences (`Shell.editPrefs`, `internal/ui/reload.go`)
gives the terminal to the editor through `tea.ExecProcess`. The
process's only SIGINT handler is `interruptRouter`
(`cmd/apron-tui/signals.go`): `ui.RunShell` runs Bubble Tea without
its own. The router sends a SIGINT elsewhere only while the UI's
sign-in runs (`divert`, `signin_ui.go`); otherwise it ends the
program's context. A Ctrl+C reaches apron-tui as a signal whenever the
terminal is not in raw mode: with an editor that keeps ISIG on
(`code -w` waiting for its window, `emacsclient`), or in the moment
between Bubble Tea letting the terminal go and vi or nano going raw.
The context ends, and once the editor exits the UI quits instead of
coming back to the Preferences (Bubble Tea's loop is held by the exec
until then). With a window editor the user is left with the window
open and apron-tui gone.

The editor is in the terminal's foreground process group, so the same
Ctrl+C also reaches it: `code -w` stops waiting, and the existing
notices report it (`exited with status 130` or `was stopped (signal:
interrupt)`, `prefsEdited`). That is the right outcome; only
apron-tui's own exit is the bug.

## Reproducing test

`TestUIEditorSurvivesSIGINT` (`cmd/apron-tui/signals_child_test.go`)
fails at the brief commit:

```
signals_child_test.go:201: the UI ended (exit 0) after a SIGINT during the editor
```

It runs in a child process (`inChild`, as the other real-signal
tests), with `notifyContext` on the process's router, the real
`uiWith`, `ui.RunShell` and `tea.ExecProcess` on an `os.Pipe` as the
terminal, and one server with no session. `$VISUAL` is a script that
sends SIGINT to the test process, sleeps 1 s, appends a setting to
config.toml and touches a marker file. The test writes F2, then `e`,
waits for the marker, gives the UI 300 ms to take the terminal back,
and expects the UI still running and the program's context not ended.
Then it sends SIGINT itself and expects the UI to end with exit 0
within 10 s: once the editor has exited, SIGINT ends the program as
before. The SIGINT is sent from inside the editor, so the case reaches
the code under test: the exec is running when it arrives. The builder
may tighten it, never weaken it.

## Intended behavior

- **F1** From just before Bubble Tea gives the terminal to the editor
  until the editor's exit is reported (`prefsEditedMsg`), a SIGINT
  does nothing in apron-tui: the program's context does not end, and
  the UI comes back to the Preferences when the editor exits, with
  the notices of today for the editor's status. The span starts in
  `editPrefs` itself, before the command is returned to Bubble Tea, so
  the moment before vi or nano goes raw is covered.
- **F2** After the editor's exit is reported, SIGINT ends the program
  as before. It does so on every path out of `e`: the editor exits 0,
  exits with another status, is ended by a signal, or does not start
  (the exec's error). An `Edit` that fails before any command
  (`The editor did not run: ...`) leaves the router as it was.
- **F3** SIGTERM still ends the program while the editor runs (as
  during a sign-in, `TestInterruptRouter`).
- **F4** The sign-in's divert is unchanged: a SIGINT during a sign-in
  still cancels the sign-in only. The editor and the sign-in never run
  at once (each holds the terminal), but the editor's end must not
  undo a divert it did not set.
- **F5** The UI's `internal/ui` stays free of `cmd` and of signals: it
  gets the hook through `ui.Prefs` (or `ui.Options`), set by
  `uiPrefs` in `cmd/apron-tui/ui.go`, and a reload's Preferences
  (`Reload` → `uiOptions` → `uiPrefs`) carry it too. A `Shell` with no
  hook (tests, `NewShell` alone) runs `e` as today.

No words change: the user sees the UI still there after the editor,
with the editor's own exit reported as today.

## Code

- `internal/ui/prefs.go`: a field on `Prefs` that, called, makes
  SIGINT do nothing in apron-tui and returns its undo (F5). Its name
  and shape are the builder's.
- `internal/ui/reload.go`: `editPrefs` calls it just before
  returning the exec command, keeps the undo, and the exec's callback
  calls it before its message goes out (F1, F2).
- `cmd/apron-tui/ui.go`: `uiPrefs` sets it from `interrupts`.
- `cmd/apron-tui/signals.go`: what the hook does on the router (a
  divert to a no-op, or its own state), with the router's comment
  updated to name the editor beside the sign-in (F4).
- Tests: the reproducing test; an `internal/ui` test with a fake hook
  and `fakeExec` for each path of F2; a router test for F3 and F4.
- docs/DESIGN.md, the Preferences' editor paragraph ("The terminal
  goes to the editor"): one sentence that a Ctrl+C there goes to the
  editor, not apron-tui.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestUIEditorSurvivesSIGINT` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | The hook is in force before the exec command is returned, and undone before the editor's message reaches Update | F1 | test |
| C3 | Undone on each path: exit 0, status 1, a signal, an exec error; not set when `Edit` fails | F2 | test |
| C4 | SIGTERM ends the program while the hook is in force | F3 | test |
| C5 | A sign-in's divert set after the editor's undo still cancels the sign-in; the editor's undo does not clear a divert it did not set | F4 | test |
| C6 | `internal/ui` imports nothing new from `cmd` or `os/signal`; a reloaded Preferences keeps the hook (`TestUIPrefsReload` or a new case) | F5 | test |
| C7 | DESIGN's editor paragraph says what Ctrl+C does there | Code | design |
| C8 | By hand in rex against a local aprond, signed in, with `export VISUAL='sleep 5 #'` in the pane before apron-tui starts: F2, `e`, then Ctrl+C at once. The sleep ends at the Ctrl+C, and apron-tui stays up, on the Preferences with the editor's notice (`exited with status 130` or `was stopped (signal: interrupt)`: nothing applied) | F1 | by-hand |
| C9 | F2, `e`, vi opens; `ctrl+c` inside vi (a key there, vi is raw), then `:q!`: back on the Preferences, apron-tui still up. It cannot reach the signal (the runner can't set `$VISUAL`, and vi is raw): C1 and C8 cover that; this pins that the change leaves vi's path as it was | F1 | hc editor-ctrl-c.hc |

## Out of scope

- What a Ctrl+C does to the editor itself (the terminal sends it to
  the editor's process group; apron-tui neither forwards nor kills).
- The UI's sign-in's SIGINT handling, beyond F4.
- Any other `tea.Exec` or `ExecProcess` user (none today but the
  sign-in).

## Stop and ask

- If F1 cannot start before Bubble Tea releases the terminal (the
  hook can only be set inside the exec), say so and stop: the gap
  before vi goes raw is part of the bug.
- A SIGINT from outside (`kill -INT`) is dropped while the editor
  runs, as a Ctrl+C is. If that needs anything more than the F3 note
  (SIGTERM still works), ask.

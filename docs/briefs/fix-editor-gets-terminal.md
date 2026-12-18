# fix-editor-gets-terminal: the Preferences' editor gets a pipe

Agreed: 2026-12-17
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The editor from the Preferences
gets a pipe, not the terminal" (high), seen in Rex on the Mac with vi on
2026-12-17 and reproduced the same day with a local aprond and a guest
(F2, `e`).

`e` on the Preferences (`Shell.editPrefs`, `internal/ui/reload.go`)
runs the editor with `tea.ExecProcess`. Bubble Tea sets the command's
Stdin to the program's input when it is unset, and the program's input
is the `*pasteTap` wrapper that `RunShell` (`internal/ui/run.go`) puts
around the terminal (M2.3c). os/exec passes only an `*os.File` straight
through; for any other reader it makes a pipe and copies into it. So:

- The editor reads a pipe: vim warns "Input is not from a terminal",
  the terminal stays in line mode and echoes the terminal's OSC 10/11
  colour replies and keys in vim's modifyOtherKeys form
  (`^[[27;5;99~` for Ctrl+C), and Ctrl+C goes to apron-tui as a
  signal. The editor can't be used or left, and the file is not
  changed.
- Found while writing the test: once the editor has exited, `cmd.Run`
  still waits for os/exec's copy goroutine, which is blocked reading
  the terminal. Even an editor that does exit leaves the UI waiting
  for one more key, and that key goes to a dead pipe.

The `keys` command's taps (`tapFile` in `keys_tap.go`, used by
`keys.go` and `keys_record.go`) wrap the terminal the same way, but
those programs run no command (no `tea.Exec` or `ExecProcess`), so they
need no change. The UI's sign-in (`tea.Exec`, `signin.go`) runs Go code
in the process, not a child, and reads through the wrapper on purpose.
It isn't affected.

## Reproducing test

`TestEditorGetsTerminal` (`internal/ui/run_test.go`) fails at the
brief commit:

```
run_test.go:270: after the editor exited, the UI waited for more input
run_test.go:279: the editor's Stdin = *ui.pasteTap, want the terminal's *os.File (|0)
```

It runs the real `RunShell` and `tea.ExecProcess` on an `os.Pipe` as
the terminal, with one server that has no session (the shell past the
welcome screen, with nothing running). It writes F2 (`ESC O Q`), then
`e`. `Prefs.Edit` returns `touch <file>`. The test waits for the file,
ends the context, and expects `RunShell` to return within 2 s with no
more input. It then expects the command's Stdin to be the very
`*os.File` RunShell was given. The command is read only after RunShell
returned, so there is no race. The builder may tighten it, never weaken
it.

## Intended behavior

- **F1** The editor that `e` runs gets the terminal `RunShell` was
  given (its `*os.File`) as Stdin, set before `tea.ExecProcess`
  (Bubble Tea keeps a Stdin already set). It never gets the program's
  input wrapper. A command whose Stdin `Prefs.Edit` already set keeps
  it. Stdout and Stderr stay as Bubble Tea sets them.
- **F2** When the editor exits, the UI takes the terminal back at
  once, without waiting for another key. What it then shows (reload,
  notices, N107's input time) is unchanged.
- **F3** A `Shell` built without `RunShell` (tests, `NewShell` alone)
  runs `e` as today: with no terminal file known, the Stdin is left
  for Bubble Tea.

No words change: the user sees the editor work, and nothing new.

## Code

- `internal/ui/run.go`: `RunShell` gives the Shell its terminal file.
- `internal/ui/reload.go`: `editPrefs` sets the command's Stdin to it
  when one is known and the command has none (F1, F3).
- `internal/ui/shell.go`: the field that holds it, with a comment
  saying why (os/exec and an `*os.File`).
- Tests: the reproducing test. A unit test for F3, through `m.exec`
  (as `fakeExec` in `reload_test.go`): a Shell with no terminal file,
  and a command with a Stdin already set, each keep their Stdin.
- `handcheck/editor-gets-terminal.hc`: the scenario below (C5).
- docs/BACKLOG.md: remove the entry.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestEditorGetsTerminal` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | The editor's Stdin is the terminal's `*os.File`, set before `ExecProcess`; a Stdin `Prefs.Edit` set is kept | F1 | test |
| C3 | RunShell returns after the editor exits with no more input (the reproducing test's 2 s check) | F2 | test |
| C4 | With no terminal file (a bare `NewShell`) the command's Stdin stays nil for Bubble Tea; TestN107_EditorReturnIsInputButReadsNothing and the reload tests pass unchanged | F3 | test |
| C5 | `handcheck/editor-gets-terminal.hc` passes with `make handcheck`: as a guest, F2, `e`; the pane shows vi (apron-tui's default when the pane sets no `$VISUAL` or `$EDITOR`) with no "Input is not from a terminal"; `:q!` and Enter bring the Preferences back with no other key | F1, F2 | hc editor-gets-terminal.hc |
| C6 | By hand in rex against a local aprond, with your own `$VISUAL`/`$EDITOR` (vi or nano): F2, `e`, change a setting, save and quit; the Preferences mark the change at once. Then `e`, and Ctrl+C inside the editor: the editor handles it, apron-tui keeps running | F1, F2 | by-hand |

## Out of scope

- The `keys` command's taps (`tapFile`): they run no command.
- The sign-in's `tea.Exec`: in-process, reads through the wrapper on
  purpose.
- Teaching the hand-check language to choose the editor (tooling: a
  docs/TOOLING.md entry if the scenario needs it, not here).
- Any other change to how the editor is chosen (`editorOf`) or what
  its exit applies.

## Stop and ask

- If the terminal can't be handed to the editor without changing
  `pasteTap`'s reads (for example, a read of the wrapper still blocked
  while the editor runs takes the editor's first key), stop and ask:
  don't change pasteTap's paste rules to get there.
- If the hand-check scenario can't count on vi in the runner's pane,
  leave C5 undone and ask; don't change `tools/handcheck`.

# fix-forced-kitty-graphics: in rex, draw pictures as the terminal can

Agreed: 2026-12-28 (planner)
Kind: fix

## Symptom

Closes "Pictures in rex are forced to kitty graphics where they can't be
drawn" (docs/BACKLOG.md, Bugs). Severity low, found by a code review and
not met in use; the user chose on 2026-12-28 to fix it before M3 ends.

Where `TERM_PROGRAM` is `rex`, outside tmux and screen, `uiOptions`
(`cmd/apron-tui/ui.go`) sets `Options.Kitty`, and `RunShell`
(`internal/ui/run.go`) then gives Bubble Tea `WithImageProtocol` with kitty
graphics. Bubble Tea takes that as it is: it doesn't ask the terminal
whether it draws them, nor look at the number of colors. So:

- with 16 colors the picture's number, sent as a 256-color code, is lost;
- in a program between rex and apron-tui that passes the variable on but
  not the graphics (zellij), they are sent all the same.

The picture is then likely blank or garbled, where half-blocks would show
it coarse.

The setting is from when Bubble Tea didn't know rex. Since 2.4.1, which is
on main, it finds rex by itself: by the terminal's name or
`TERM_PROGRAM`, once the terminal has answered the graphics query, with
256 colors or more (`chooseImageProtocol`, its `image_detect.go`).

The entry's Fix asks to try `p` in rex, over ssh and in zellij first. The
user agreed on 2026-12-28: rex at its own colors and at 16 is tried by hand
(C6); not ssh, over which the variable is not normally passed, so the
setting does nothing there; not zellij, which is not installed: the PR says
that it was not tried.

## Reproducing test

`TestRexPicturesFollowTheTerminal`
(`cmd/apron-tui/rex_pictures_test.go`) fails at the brief commit:

```
rex_with_16_colors: drawn with kitty graphics: true, want false
no_answer_about_graphics: drawn with kitty graphics: true, want false
rex_answers_late: kitty graphics before the terminal said that it draws them
```

It runs the whole UI, with the options `uiOptions` makes, on a fake
terminal that answers its queries, against a fake server with one picture,
and opens that with `p`. `TERM_PROGRAM` is `rex` in every case. Its other
two cases, rex with true color and with 256 colors, pass at the brief
commit and must go on passing: kitty graphics are drawn. The environment
is the process's (`t.Setenv`), since `RunShell` reads it from there. The
builder may tighten the test, never weaken it.

## Intended behavior

- **F1** apron-tui no longer chooses how pictures are drawn: Bubble Tea
  does in every terminal, rex too. In rex with 256 colors or more they are
  sharp, as today.
- **F2** Where `TERM_PROGRAM` is `rex` but there are fewer than 256 colors,
  or no answer to the graphics query, a picture is drawn as Bubble Tea
  picks for any other terminal: Sixel if the terminal reports it, else
  half-blocks. In the `v` view the line then says `coarse: no graphics in
  this terminal` with half-blocks, as it does elsewhere today (planner,
  2026-12-28).
- **F3** The guide and DESIGN 8.10 say so.

When the answers come, in rex (the same as kitty and Ghostty today; the
loading line and the waits are Bubble Tea's and the client's as they are):

| The terminal | What is drawn |
|---|---|
| answers the graphics query, then the device attributes | the loading line, then the sharp picture |
| answers the device attributes only | the loading line, then a coarse picture |
| answers nothing for a second | the loading line, then a coarse picture |
| answers all of it later than that | the coarse picture becomes sharp |

## Code

- `cmd/apron-tui/ui.go`: the `opts.Kitty` line and its comment go, and an
  import only they used (F1).
- `internal/ui/shell.go`: `Options.Kitty` goes. `internal/ui/run.go`: the
  `WithImageProtocol` option goes (F1).
- `cmd/apron-tui/configcmd_test.go`: TestUIOptionsKitty goes with the
  option it tests; the reproducing test takes its place. tmux and screen
  are Bubble Tea's to tell apart, as they were with the option unset.
- `docs/DESIGN.md` 8.10, "How it is drawn": kitty graphics where Bubble Tea
  finds them, rex among them, with 256 colors or more; no rule of
  apron-tui's own (F3).
- `docs/GUIDE.md`, "Which terminals show what": the 256 colors hold for
  rex, kitty and Ghostty alike (F3).
- `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRexPicturesFollowTheTerminal` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestRexPicturesFollowTheTerminal |
| C2 | With `Options.Kitty` gone, and no other code but tests that sets an image protocol, rex with true color and with 256 colors still draws kitty graphics | F1 | test TestRexPicturesFollowTheTerminal |
| C3 | 16 colors, and no answer to the graphics query, give half-blocks; a late answer makes the picture sharp | F2 | test TestRexPicturesFollowTheTerminal |
| C4 | The room's preview and the `v` view with half-blocks are as before | F2 | hc m3.12c2.hc; hc m3.12e1.hc |
| C5 | The guide and DESIGN 8.10 no longer say that rex is treated apart | F3 | readme |
| C6 | By hand in rex, against a local aprond with a shared picture, outside tmux: `p` draws it sharp; quit, start again with `TERM=xterm COLORTERM=` before the command, and `p` draws it coarse, not blank or garbled | F1; F2 | by-hand |

## Out of scope

- `docs/PLAN.md`: M3.12c3's row still plans kitty graphics in rex over
  ssh. Whether that half is dropped is the user's decision, with that slice.
- `start half-blocks` of the hand-check runner (`tools/handcheck`): it
  hides the terminal from Bubble Tea and stays as it is.
- The environment check of `apron-tui keys`, which only prints
  `TERM_PROGRAM`.

## Stop and ask

- If Bubble Tea does not draw sharp pictures in rex without the option:
  don't add another rule for rex, return the question.

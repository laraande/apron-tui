# fix-cli-prompts-ctrl-c: tail's token prompt and logout's question

Agreed: 2026-12-16
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The CLI's terminal prompts
mishandle Ctrl+C and pasted line breaks".

In `cmd/apron-tui`:

- `tail --token-stdin` on a terminal (`givenAccount` and
  `readTerminalToken`, tail.go) reads the token with
  `term.ReadPassword`. It ends the token at the first line break, unlike
  `login`'s token prompt (`pageSignIn.readToken`, schemes.go; DESIGN
  §7.2). A paste that wraps on the phone sends half the token, and the
  shell reads the rest as a command, so part of the secret can reach
  shell history. The read ignores the cancelled context, so `Ctrl+C`
  does nothing, and a second `Ctrl+C` kills the process with the
  terminal's echo still off.
- `logout`'s "Log out anyway? [y/N]" (`logoutWith` and `confirmed`,
  logout.go) ignores `Ctrl+C` (the read does not watch the context),
  takes a `y` typed ahead of the question, and asks on stderr without
  checking that stderr is a terminal. `askYes` (insecure.go) already
  does all three right.

Found by the M2 code review (2026-12-15, `cmd` and the security pass),
by reading the code. Severity medium: a token in shell history, or a
terminal left without echo.

`login`'s prompt reads keys in raw mode through `startKeys` (one
stoppable reader, keyreader.go) and joins a wrapped paste with
`auth.PasteReader`. `Ctrl+C`, `Ctrl+D` and `Esc` cancel it. The BACKLOG
fix asks for one prompt helper that both commands share.

## Reproducing test

Each of these, in `cmd/apron-tui/prompt_test.go`, fails at the brief
commit: `TestTailTokenPromptJoinsWrappedPaste`,
`TestTailTokenPromptAsksAgain`, `TestTailTokenPromptCancels`,
`TestLogoutQuestionCancelled`, `TestLogoutAsksOnlyOnTerminalStderr`,
`TestLogoutQuestionDropsTypedAhead`. At the brief commit the package
does not build, because `logoutEnv` has no `term` or `errTTY` fields:

```
prompt_test.go:99:3: unknown field term in struct literal of type logoutEnv
```

With those two fields stubbed in (the build fails without them), the
tail tests and two of the logout tests fail for the reason given above:

```
prompt_test.go:25: output lacks "Token (not shown) > ":
prompt_test.go:115: output lacks "Log out anyway? [y/N] ":
```

`tailOpts` (tail_test.go) gains `term`: stdin is then a `fakeTerm`
that is a terminal, and stderr counts as one (`errTTY`).

- `TestTailTokenPromptJoinsWrappedPaste`: login's prompt text, raw mode
  while it reads, a bracketed paste with a `\r\n` inside is sent as one
  token (`st_SECRET`), the token is never echoed, and raw mode is off
  after.
- `TestTailTokenPromptAsksAgain`: Enter alone asks again, and so does a
  paste with non-ASCII, with login's line for it; then `X` is sent.
- `TestTailTokenPromptCancels`: `abc` then `Ctrl+C`, `Ctrl+D` alone,
  and `Esc` alone each end tail with `tail: cancelled`, exit 1, no
  `--token-stdin:` error line, and raw mode off.
- `TestLogoutQuestionCancelled`: another process holds the token lock;
  the context ends while the question waits (what `Ctrl+C`, a signal in
  cooked mode, does). Logout prints `logout: cancelled; nothing
  removed`, exits 1, and removes nothing. A `y` written afterwards is
  left for the next reader: the read was stopped. It uses a real pipe
  (`pipeTerm`), so the read can be stopped.
- `TestLogoutAsksOnlyOnTerminalStderr`: stdin is a terminal and stderr
  is not. There is no `[y/N]`, the `--yes` line is printed, exit 1, and
  nothing is removed. To be a real test, the fix's logout must decide
  from `env.term` and `env.errTTY`, not from a field the test leaves
  nil. The builder checks that the case reaches the new check: removing
  `errTTY` from the condition fails it.
- `TestLogoutQuestionDropsTypedAhead`: a `y\n` sits in the terminal
  before the question, and `FlushInput` drops it. Enter after the prompt
  is a no, and `FlushInput` was called.

The builder may tighten these, never weaken them. `logoutEnv`'s `stdin`
and `interactive` fields may go, with the `logoutRun` helper
(token_test.go) changed to match, keeping what `TestLogoutAsksWhenBusy`
checks.

## Intended behavior

- **F1** On a terminal (`env.term.IsTerminal()`), `tail --token-stdin`
  is login's token prompt: the same helper, `Token (not shown) > ` on
  stderr, raw mode, no echo, a wrapped paste joined by the paste reader.
  Enter alone asks again. A token the prompt refuses prints login's line
  and asks again:

  ```text
  the token is too long for this prompt; give it with --token-stdin < file
  this prompt takes only printable ASCII; give the token with --token-stdin < file
  the token holds control characters
  ```

  Raw mode is off and the key reader stopped before tail goes on: the
  ws:// question (N79) and the run after it read the terminal as before.
- **F2** `Ctrl+C`, `Ctrl+D` or `Esc` at tail's token prompt, or stdin
  ending with nothing typed, cancels it. Tail ends the line, prints the
  following, and exits 1 with the terminal restored and nothing sent:

  ```text
  tail: cancelled
  ```

  A signal while the prompt waits (the context ends) does the same.
- **F3** Without a terminal, `tail --token-stdin` reads the first line
  of stdin as today (`readToken`): its errors, exit 2, and
  `TestTailEphemeralTokenLeavesStore`'s `--token-stdin` case are
  unchanged.
- **F4** `logout`, when another process holds the token lock, asks only
  when stdin and stderr are both terminals. Otherwise it prints today's
  line and exits 1:

  ```text
  logout: another apron-tui process is signing in to <address>; run again with --yes to log out anyway
  ```

- **F5** The question goes through `askYes`. The line is printed first,
  then the short prompt that `askYes` shows:

  ```text
  logout: another apron-tui process is signing in to <address>.
  Log out anyway? [y/N]
  ```

  Input typed before the prompt is dropped. `y` or `yes` (any case) then
  Enter is yes; anything else is no, as today: `logout: nothing
  removed`, exit 1.
- **F6** `Ctrl+C` at logout's question (the signal ends the context)
  stops the read, prints the line below after a new line, removes
  nothing, and exits 1:

  ```text
  logout: cancelled; nothing removed
  ```

## Code

- `cmd/apron-tui/schemes.go`: `pageSignIn.readToken`'s loop becomes a
  helper that takes the keys channel and the printer, used by
  `readToken` and by tail (F1, F2). `login`'s behavior and its tests
  (`TestLoginTokenPrompt`, `TestLoginTokenPromptCancel`,
  `TestLoginTokenPromptRefuses`) stay as they are.
- `cmd/apron-tui/tail.go`: `givenAccount` takes the terminal; on a
  terminal it starts raw mode and `startKeys`, runs the helper, and
  stops both before it returns (F1, F2). `readTerminalToken` goes.
  Where `login` calls `givenAccount`, its behavior does not change.
- `cmd/apron-tui/logout.go`: `logoutEnv` gains `term terminal` and
  `errTTY bool`, set from stdin and stderr in `runLogout`; the question
  uses `askYes` (F4–F6); `confirmed` goes.
- `README.md`: the tail section quotes the old prompt
  (`token (not shown):`); it gets F1's prompt and says `Ctrl+C` cancels.
- Tests: the reproducing tests; `logoutRun` and `TestLogoutAsksWhenBusy`
  as above.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The six reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | tail's prompt is login's helper; refusals ask again, with login's lines (tested: non-ASCII, Enter alone) | F1 | test |
| C3 | tail with `--token-stdin` to a ws:// address on another machine on a terminal: the token prompt, then the N79 question answered with `y` and Enter connects (the prompt's reader stopped first) | F1 | test |
| C4 | `Ctrl+C`, `Ctrl+D`, `Esc`, stdin's end with nothing typed, and the context ending each print `tail: cancelled`, exit 1, raw mode off | F2 | test |
| C5 | Without a terminal, `--token-stdin` reads stdin's first line as before; the existing tests pass unchanged | F3 | test |
| C6 | Logout asks only with stdin and stderr both terminals; each of the two missing gives the `--yes` line, exit 1 | F4 | test |
| C7 | Logout's question: typed-ahead input dropped; `y` is yes, Enter alone no | F5 | test |
| C8 | `Ctrl+C` at logout's question: `logout: cancelled; nothing removed`, exit 1, the read stopped | F6 | test |
| C9 | By hand in rex: a shell pane, a local aprond running, a token in the clipboard. Run `apron-tui tail --token-stdin <addr>`, paste the token so it wraps (a narrow pane), and see tail go live. Run it again and press `Ctrl+C` at the prompt: `tail: cancelled`, then `echo $?` prints 1, and typing in the shell echoes again | F1, F2 | by-hand |
| C10 | By hand in rex: hold a sign-in open in one pane (`apron-tui login <addr>`, waiting for the redirect). In a second pane run `apron-tui logout <addr>`, press `Ctrl+C` at `Log out anyway? [y/N]`, see `logout: cancelled; nothing removed`, then `echo $?` prints 1 | F6 | by-hand |
| C11 | README's tail section (today: "It prompts `token (not shown):`") names the new prompt, that a wrapped paste is one token, and that `Ctrl+C` cancels | F1, F2 | readme |

## Out of scope

- `login`'s replace question (`askReplace`, Ctrl+C reads as a no): its
  own Bugs entry, "Ctrl+C at `login`'s replace question is a no, not a
  cancel".
- `tail --token-stdin` when stdin is a terminal but stderr is not: it
  prompts on stderr as `login` does; no change here.
- The address's secret query in these lines: its own Bugs entry.

## Stop and ask

- Any change to what `login` prints or how its token prompt behaves.
- A prompt or line text other than the ones quoted in Intended behavior.

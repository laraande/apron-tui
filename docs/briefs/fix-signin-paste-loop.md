# fix-signin-paste-loop: one paste loop for the sign-in's prompts

Agreed: 2026-12-25
Kind: fix

## Symptom

A product chore with one small bug in the code it rewrites. It closes no
`docs/BACKLOG.md` Bugs entry. It is PR 1 of 2 of the BACKLOG chore "One
key reader and a step table for the sign-in" (in part), and the "First"
of "Browser settings for the sign-in from inside the UI" (in part): the
repo health review of 2026-12-10 (docs/health/2026-12-10-m2.4.md, #3).

`(*pageSignIn).wait` (`internal/signin/signin.go`) and `PromptToken`
(`internal/signin/schemes.go`) each build the same loop by hand: an
`auth.PasteReader`, its quiet timer, the keys channel, the end of input
and the cancel. `wait` holds the attempt's loop inside the loop over
attempts, in 139 lines. PR 2 puts the sign-in's keys behind one reader,
and needs one place where a prompt takes them.

The bug: without a terminal, when the time is up first and stdin then
ends with nothing read, `login` waits for ever. The timer has fired
already, so nothing but the browser's redirect or a signal ends the wait.
docs/DESIGN.md §7.3 step 7 says that such a stdin leaves the listener
"until the time is up". Severity: low (piped stdin only).

## Reproducing test

`TestLoginStdinEndsAfterTimeUp` (`cmd/apron-tui/login_test.go`) fails at
the brief commit:

```
login_test.go:1271: login did not exit:
```

It runs `login` without a terminal and with a 300 ms limit, waits for
`The time is up`, and only then closes stdin, so the timer has fired when
the end of input is read. It wants exit 1, not cancelled, the line of F1,
and no finish sent. The builder may tighten it, never weaken it.

## Intended behavior

- **F1** Without a terminal, stdin that ends with nothing read after the
  time is up ends the sign-in at once with exit 1 and today's line for
  the other order:

  ```text
  login: the time is up, and stdin has ended
  ```

  A browser's redirect that has already arrived is taken first (planner,
  2026-12-25): the listener keeps one, and `select` picks at random when
  both are ready, so the end of input looks for it before it fails.

- **F2** One type, `pasteInput`, in a file of its own in
  `internal/signin`, holds the `PasteReader`, the quiet timer, the keys
  channel, and what the end of input and a cancel mean to a prompt.
  `wait` and `PromptToken` both use it, and neither has a quiet timer or
  calls `PasteReader` itself.
- **F3** One attempt at the redirect is a function of its own, and `wait`
  is the loop over attempts.
- **F4** Nothing else changes: no text, order of lines, exit code,
  timing or signature, in the cases below too. `PromptToken` keeps its
  signature, since `tail` calls it (`promptTerminalToken`,
  `cmd/apron-tui/tail.go`).

The redirect prompt (`wait`), states against inputs. A redirect, pasted
or from the browser, is "checked": a good one goes on to the finish; one
that ends the sign-in (`ends`: declined, failed, wrong issuer) fails; any
other fault is shown and the prompt stays as it was, "Enter: new attempt"
included.

| State | Cancel key, or the context ends | End of input, nothing read | End of input, text read | Enter alone | A paste | The browser's redirect | The time is up |
|---|---|---|---|---|---|---|---|
| waiting, a terminal | as today: cancelled | as today: cancelled | as today: the text is the paste; a fault fails | as today: the prompt again | as today: checked | as today: checked | as today: says so, Enter starts a new attempt |
| waiting, no terminal | as today: cancelled | as today: goes on for the browser | as today: the text is the paste; a fault fails | as today: the prompt again | as with a terminal | as with a terminal | as with a terminal |
| time is up, a terminal | as today: cancelled | as today: cancelled | as today: the text is the paste; a fault fails | as today: a new attempt | as today: checked, the old attempt is still taken | as today: checked, still taken | can't happen: the timer fires once an attempt |
| time is up, no terminal | as today: cancelled | fails (F1) | as today: the text is the paste; a fault fails | as today: a new attempt | as today: checked, still taken | as today: checked, still taken | can't happen: the timer fires once an attempt |
| an old address was pasted, time left | as today: cancelled | as today: a terminal cancels; without one, goes on for the browser | as today: the text is the paste; a fault fails | as today: a new attempt | as today: checked | as today: checked, still taken | as while waiting |
| stdin ended, no terminal | as today: the context's end cancels | can't happen: the channel is not read again | can't happen: the same | can't happen: the same | can't happen: the same | as today: checked | as today: fails with F1's line |

The token prompt (`PromptToken`) has one state: a cancel key, or the
context's end, cancels; the end of input cancels with nothing read, else
the text is the token; Enter alone and a refused token ask again; a paste
is the token. All as today.

Cases inside those cells, for both prompts unless one is named. Each stays
as today, traced in the code (planner, 2026-12-25):

- **How a prompt ends.** The context's end returns `ctx.Err()` and prints
  no new line (`tail` prints it). A cancel key prints one and returns
  `ErrCancelled`. The end of input with nothing read returns
  `ErrCancelled`; the token prompt prints a new line, the redirect prompt
  none. Without a terminal, prompts and new lines print nothing.
- **Token prompt, the input ends with a text that is refused:** the fault
  is printed, the prompt shown, and the sign-in then cancelled, as the
  closed channel is read again. `pasteInput` must report the end of input
  each time it is asked, never wait on a nil channel here.
- **Text typed without its Enter** stays when the time is up, and when a
  redirect's fault is shown; the next Enter submits it. The countdown is
  redrawn only while no text is there.
- **Enter held** (its 100 ms not over) when the time is up counts as
  Enter after it: a new attempt. When the input ends, the Enter is lost:
  it is the end of input with nothing read (without a terminal, F1 once
  the time is up).
- **A lone Esc held when the input ends** cancels if text came before it;
  with none, it is the end of input with nothing read.
- **A paste of which nothing is kept** (blanks, non-ASCII, empty) is Enter
  alone.
- **A paste whose end marker never comes:** Enter and Esc do nothing;
  Ctrl+C, Ctrl+D, the end of input, the context's end and the browser's
  redirect still work.
- **`--register` waits twice in one sign-in:** each `wait` has a
  `pasteInput` of its own, so text left from the first is dropped. When
  stdin ended in the first, the second sees the end of input at once and
  goes on for the browser until its own time is up.

A lone `Esc` or a line break at the end of a read waits `auth.QuietTime`
(100 ms), and a paste over several reads is still one.

## Code

- `internal/signin/paste.go` (new): `pasteInput` (F2). It must not need a
  `pageSignIn`: `tail` has none.
- `internal/signin/signin.go`: `wait` and the attempt's function (F1,
  F3). F1 needs to know that the time is up, which is not `renew`: an old
  address sets that too, with time left.
- `internal/signin/schemes.go`: `PromptToken` (F2).
- The echo stays with the redirect prompt, only with a terminal; the
  token prompt never echoes, and still refuses a non-ASCII byte.
- Commits: F1's fix first, on the code as it is; then the move (F2, F3)
  as one `refactor(signin)` commit; then the docs.
- `docs/BACKLOG.md`: in "One key reader and a step table for the
  sign-in", say that the paste loop is done; in "Browser settings for the
  sign-in from inside the UI", remove the "First" item. Add at the end of
  Bugs:

  ```markdown
  ### `login --token` doesn't say that a rotated token was lost

  - **Kind:** bug
  - **What goes wrong:** when the token given is the stored one, the
    server returns a new one, and the save fails, `directAuth`
    (`internal/signin/schemes.go`) returns the save's error alone. The
    stored token may no longer work, and nothing says so; `login
    --register` does (`tokenLost`).
  - **Where seen:** 2026-12-25, mapping the sign-in's code for its key
    reader; read in the code, not reproduced.
  - **Severity:** low: it needs a save that fails right after a rotation.
  - **Fix:** fix lane: set `tokenLost` there too, with a test beside
    those of `--register`.
  ```

- Tests: the reproducing test; none of the others changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLoginStdinEndsAfterTimeUp` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Without a terminal, stdin that ends first and the time after it: exit 1 with F1's line, not before the time is up | F1 | test |
| C3 | Without a terminal, an old address pasted with time left, then stdin ends with nothing more read: the browser's redirect is still taken | F1 | test |
| C4 | With the time up, stdin's end and a browser's redirect both ready: the redirect is taken, in every one of many runs | F1 | test |
| C5 | The token prompt, input that ends with a refused text (too long; non-ASCII): the fault, then cancelled, no hang | F4 | test |
| C6 | `--register` without a terminal over an account with a passkey, stdin ended in the first wait: the second still takes the browser's redirect | F4 | test |
| C7 | A source test: in `internal/signin`, only the file of `pasteInput` names `auth.PasteReader` or `auth.QuietTime` in code | F2 | test |
| C8 | A unit test of `pasteInput`: a paste over two reads, Enter, a lone Esc after the quiet time, Ctrl+C, the end of input with and without text | F2 | test |
| C9 | With one attempt as a function, the existing tests of `internal/signin`, `internal/auth` and `cmd/apron-tui` pass with no change to them | F3, F4 | test |
| C10 | By hand in rex, `apron-tui login` against a local aprond with an isolated `XDG_STATE_HOME`: paste a wrong address (the fault shows, the prompt stays), then the right one (signed in); once more, `Esc` at the prompt says `sign-in cancelled` | F4 | by-hand |

## Out of scope

- The cancel rules, the flags and the signals of the sign-in: PR 2.
- A Ctrl+C right after a paste's end marker in the same read, which is
  lost, and `sign-in cancelled` on the prompt's own line after a signal:
  as today here.
- `tail`'s `readToken` (piped, one line), and the browser settings.

## Stop and ask

- An existing test that can't pass without a change to it.
- Any change to `internal/auth/paste.go`.

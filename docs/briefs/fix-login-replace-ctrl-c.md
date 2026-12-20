# fix-login-replace-ctrl-c: Ctrl+C at the replace question is a no

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "Ctrl+C at `login`'s replace
question is a no, not a cancel".

At "Replace it with @ada? [y/N]" (the question over another user's
account, and the one over an account file that cannot be read), a typed
`Ctrl+C`, `Ctrl+D` or lone `Esc` is read as a no: `askReplace`
(`cmd/apron-tui/signin.go`) returns false for any key but y. `login`
then ends with exit 1 and "not stored: the stored account of @bob was
kept" (or "the account file was kept"), and the UI's sign-in shows it as
a failure (the outcome's Reason), not as cancelled. docs/DESIGN.md §7.1
("Cancelling never quits the app") says the raw-mode prompts read these
three keys as cancel, and a `SIGINT` at the question does cancel
(`finishLogin`, `cmd/apron-tui/login.go`, the `errNotReplaced &&
ctx.Err() != nil` case). Nothing is stored either way.

Found by the fix-login-replace-unreadable run (2026-12-15). Severity:
low, the wording and the UI's outcome only.

## Reproducing test

`TestLoginReplaceQuestionCancelKeys` (`cmd/apron-tui/login_test.go`) and
`TestUISignInReplaceCtrlCCancels` (`cmd/apron-tui/signin_ui_test.go`)
fail at the brief commit:

```
login_test.go:2240: exit 1, outcome {code:1 cancelled:false ...
  reason:{s:not stored: the stored account of @bob was kept} ...}
signin_ui_test.go:445: outcome {User:<nil> Cancelled:false
  Reason:not stored: the stored account of @bob was kept ...}
```

The login test runs both questions (another user's account; a file of
mode 0644, which does not read) with each of `\x03`, `\x04` and `\x1b`
typed at the question, and `\x03` once more with `--token inv_X`, whose
new token is the only copy (B7, N55). Each wants exit 1, the outcome
cancelled, "sign-in cancelled" on stderr, no "was kept", the account
file byte for byte as before, the terminal out of raw mode, and
warnLost's "the token of @ada was not stored" note exactly in the
`--token` cases. Each case waits for the prompt before typing, so the
key reaches `askReplace` and not the drain before it.

The UI test signs in as a guest from the UI over bob's stored account
and types `\x03` at "Replace it with a new guest? [y/N]": the outcome is
Cancelled with no Reason and no user, and bob's account is kept.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** At either replace question, a key read that holds `Ctrl+C`
  (`\x03`) or `Ctrl+D` (`\x04`), or is a lone `Esc` (`\x1b`), cancels
  the sign-in: the same test the other raw-mode prompts use
  (`bytes.ContainsAny(b, "\x03\x04") || string(b) == "\x1b"`,
  `schemes.go`, `signin.go`). Nothing is stored and the file is kept.
- **F2** `login` prints, as for a signal at the question:

  ```text
  login: sign-in cancelled
  ```

  and ends with exit 1; the outcome is cancelled with no reason, so the
  UI's sign-in shows it as cancelled, not as a failure. No "not stored:
  ... was kept" line.
- **F3** When the new token was this run's only copy (a guest's, or a
  token sign-in's new one: `lost` in `finishLogin`), warnLost's note
  follows the cancel line, as after a signal at the question (N55).
- **F4** Unchanged: `y` or `Y` (alone, or with Enter in the same read)
  replaces; any other key is a no with today's lines; a signal at the
  question cancels as today; keys that end (stdin closed) stay a no.

## Code

- `cmd/apron-tui/signin.go`: `askReplace` tells a cancel key apart from
  a no (its return type or a field is the builder's choice); its doc
  comment says so.
- `cmd/apron-tui/login.go`: `finishLogin` returns `s.cancelled()` for
  it, with `s.warnLost` as in the signal case (F2, F3).
- `docs/DESIGN.md` needs no change: §7.1 already says these keys cancel.
- Tests: the two reproducing tests; the existing replace-question tests
  stay as they are and pass.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLoginReplaceQuestionCancelKeys` and `TestUISignInReplaceCtrlCCancels` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Ctrl+C, Ctrl+D and a lone Esc cancel at both questions; file kept | F1 | test |
| C3 | "sign-in cancelled", exit 1, outcome cancelled with no reason, no "was kept" line | F2 | test |
| C4 | warnLost's note after a cancel key when the token was the only copy (N55), and not otherwise | F3 | test |
| C5 | y, n, Enter and a signal at the question behave as before (the existing tests pass unchanged) | F4 | test |
| C6 | A key read that ends (stdin closed) at the question stays a no: a test that closes the keys at the prompt and wants the "was kept" line | F4 | test |
| C7 | By hand in a rex pane, with a local aprond and an isolated `XDG_STATE_HOME` holding another user's account for it: `apron-tui login <addr>`, sign in as a second user, press Ctrl+C at "Replace it with @…? [y/N]"; the pane shows `login: sign-in cancelled`, and `echo $?` in the same pane prints 1 | F2 | by-hand |

## Out of scope

- Keys ending at the question (stdin closed): they stay a no (F4); the
  other prompts' "stdin ended is a cancel" rule is not applied here.
- The wording of the replace question and of the "was kept" lines.

## Stop and ask

- If a cancel key at the question would need `ctx` cancelled (or the
  interrupt hold changed) to reach `s.cancelled()`, stop: the saving
  line and B7's hold read `ctx`, and changing them is not this fix.

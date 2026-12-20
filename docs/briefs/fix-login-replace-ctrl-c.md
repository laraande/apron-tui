# fix-login-replace-ctrl-c: Ctrl+C at the replace question is a no

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "Ctrl+C at `login`'s replace
question is a no, not a cancel". Added on 2026-12-20, after the PR
opened, at the user's request (F5 to F8 below): the four older Bugs
entries the reviews of this fix filed, in the same sign-in code:
"`login` asks the replace question a second time with no keys", "A
cancel key during `login`'s wait for the token lock waits for the
lock", "A passkey sign-in kept after a cancel key says nothing" and "A
cancel key during `login`'s redial is not acted on". Each entry says
what goes wrong; this PR removes them.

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

- **F5** A second replace question in one sign-in (after a yes,
  another run stored yet another user's account, or broke the file) is
  not printed: the key reader stopped after the first answer (B6: keys
  typed while the account is stored go to the UI), so nobody can answer
  it. It ends as when nobody can be asked: the other user's case with

  ```text
  login: not stored: the stored account of this server is @carol's. --replace replaces it.
  ```

  and the unreadable file's case with its `not stored: <error>` line
  and the `--replace writes over it, or apron-tui logout <address>
  removes it.` line; then warnLost's note when the token was the only
  copy. Exit 1, not cancelled; nothing stored. B6 is unchanged
  (TestSignInStopsKeysAfterReplace passes as it is).
- **F6** While `saveAccount` waits for the token lock and the key reader
  still runs (a replace question may follow), a cancel key
  (`isCancelKey`) is read at once, not after the wait:
  - when the new token is not the only copy: the wait ends, nothing is
    stored, and `login: sign-in cancelled`, exit 1;
  - when it is the only copy (B7: a guest's token, or a token sign-in's
    new one): the line a `SIGINT` prints there (`The guest's token is
    being saved: ...` or `The new token is being saved: ... Wait...`),
    and the wait goes on. If a replace question follows the wait, it
    is still asked (decided 2026-12-20, after the spec review): `y`
    stores the token over the other account; `n` or a cancel key at the
    question drops it with warnLost's note. Otherwise the store
    finishes.

  Where the reader has stopped (no question can follow), raw mode is
  off and the terminal's own Ctrl+C is a `SIGINT`, as today.
- **F7** A page (passkey) sign-in whose finish guard took a cancel key
  after the server had signed in prints, as `direct` does:

  ```text
  login: The server had already signed in when the key was pressed: the sign-in is kept.
  ```

  and clears `keyCancel`, so the key cancels nothing later. When
  adding a passkey to the stored account (`login --register`, `add`),
  the run goes on to the new passkey's link (decided 2026-12-20); a
  cancel key there still cancels.
- **F8** A cancel key read while `run` redials a connection that died
  during the method question or the token prompt cancels the sign-in,
  as one during the first dial does: the new connection is closed,
  nothing is sent, `login: sign-in cancelled`, exit 1.

- **F9** (added 2026-12-20 from the code review of F5 to F8, decided
  by the user; point 1 corrected after the spec review) With `login
  --register` (adding a passkey to the stored account), a cancel key
  while `notePasskey` or `finishAdd` waits for the token lock, with the
  key reader still running, is read at once:
  - in `add`'s sign-in with an existing passkey, before the new
    passkey's link: the server has already returned a new token, and
    apron-go stops accepting the stored one (N59), so the token is
    saved first:

    ```text
    login: The new token is being saved: it is the only way back into this account. Wait...
    ```

    then, once it is stored, the sign-in is cancelled before the new
    passkey's link (`login: sign-in cancelled`, exit 1); no passkey is
    added;
  - after the server added the new passkey (`finishAdd`), the line

    ```text
    login: The passkey was added; its token is being saved. Wait...
    ```

    or, when no token is stored (the result has none, or the server
    offers no token sign-in), `login: The passkey was added; the stored
    account is being updated. Wait...`; and the save finishes, as
    without the key.

  F6's shared lock-wait reader, with every cancel key read (no replace
  question follows these waits, so a repeat key after a kept sign-in is
  not dropped there).

## Code

- `cmd/apron-tui/signin.go`: `askReplace` tells a cancel key apart from
  a no (its return type or a field is the builder's choice); its doc
  comment says so.
- `cmd/apron-tui/login.go`: `finishLogin` returns `s.cancelled()` for
  it, with `s.warnLost` as in the signal case (F2, F3).
- `docs/DESIGN.md` needs no change: §7.1 already says these keys cancel.
- F5: `saveAccount` or the `ask` wrapper in `finishLogin`
  (`cmd/apron-tui/login.go`): a question after the reader stopped is
  not asked; the builder picks how.
- F6: a guard (or the guard's key test) around the lock wait only,
  never while `askReplace` reads the keys (two readers of `s.keys`
  would race); the B7 hold and its line stay as they are.
- F7: `round`'s finish (`cmd/apron-tui/signin.go`), for both `run`'s
  and `add`'s use.
- F8: `run`'s redial, as its first dial does.
- F9: `notePasskey` and `finishAdd` (`cmd/apron-tui/login.go`,
  `cmd/apron-tui/signin.go`) wait for the lock through F6's guarded
  wait, not a copy of it.
- `docs/BACKLOG.md`: the four entries removed, in the commits that fix
  them.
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
| C8 | A second question after a yes is not printed; the no-terminal message (both cases), exit 1, not cancelled, nothing stored, warnLost's note only with the only copy; TestSignInStopsKeysAfterReplace unchanged | F5 | test |
| C9 | A cancel key during the lock wait with a question to follow: cancelled at once without the only copy (no wait for the lock); with it, the B7 line, the wait, then the question asked (y stores, n drops with the note); a test of each, with the lock held | F6 | test |
| C10 | The lock wait with the reader stopped (no question) is unchanged: TestLoginInterruptKeepsNewToken passes as it is | F6 | test |
| C11 | A passkey sign-in whose finish guard took a late cancel key prints the kept line and is stored; with `--register` it goes on to the new passkey's round; a later cancel key at a prompt still cancels | F7 | test |
| C12 | A cancel key during the redial cancels: nothing sent on the new connection, exit 1 | F8 | test |
| C13 | With `--register` and the lock held: a cancel key before the new passkey's link prints the saving line, stores the new token, then cancels with no second link; one after the passkey was added prints the F9 line and the account is stored with its passkey flag; a test of each | F9 | test |

## Out of scope

- Keys ending at the question (stdin closed): they stay a no (F4); the
  other prompts' "stdin ended is a cancel" rule is not applied here.
- The wording of the replace question and of the "was kept" lines.
- Restarting the key reader for a second question (F5 decided against
  it), and any change to B6 or to the B7 hold.

## Stop and ask

- If a cancel key at the question would need `ctx` cancelled (or the
  interrupt hold changed) to reach `s.cancelled()`, stop: the saving
  line and B7's hold read `ctx`, and changing them is not this fix.
  F6 may cancel the lock wait's own context (not the sign-in's `ctx`)
  when the token is not the only copy.
- If F6 needs a second goroutine reading `s.keys` while `askReplace`
  reads them, stop.

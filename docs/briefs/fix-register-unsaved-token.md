# fix-register-unsaved-token: login --register loses a new token silently

Agreed: 2026-12-23
Kind: fix

## Symptom

Closes the `docs/BACKLOG.md` Bugs entry "`login --register` drops a
rotated token it could not save".

`login --register` with a stored token account first signs in with the
stored token (`signInStored`, `cmd/apron-tui/schemes.go`). The server may
rotate the token in that reply, and may then refuse the one it replaced
(spec 3.2.1). When the save fails (`Grant.Signed`, `internal/auth/store.go`),
the new token exists only in memory and is lost at exit. The printed
error names only why the save failed, so the user is not told that the
stored token may have stopped working.

`Signed` fails after a rotation when a newer `account.json` appeared
during the round trip (`auth.ErrNewerFile`), when the write itself fails
(a full disk, a read-only directory), or when a `logout --yes` removed
the lock (`auth.ErrLockLost`).

`signInStored` has two callers in `cmd/apron-tui/signin.go`: `add` (the
start of the run) and `redial` (a new connection for the finish, whose
error `round` may extend with "(the connection was lost ...)").

Found by the code review of fix/stored-signin-newer-account (2026-12-18),
by reading the code; not seen in use. Severity low. The user chose it on
2026-12-23 although low entries are held until M3 ends.

## Reproducing test

`TestLoginRegisterSaysRotatedTokenLost` (`cmd/apron-tui/schemes_test.go`)
fails at the brief commit, in both cases:

```
first_sign-in: no line after the error that the new token was lost
redial: no line after the error that the new token was lost
```

It stores ada's token account and runs `login --register`. When the
stored token's `auth` arrives (sent under the token lock, after the store
was read), it writes a version 2 `account.json`, then replies with a new
token, so `Signed` reaches its save and meets the newer file. The redial
case first lets the first sign-in pass with no token in the reply, then
closes the connection before the finish. It wants exit 1, today's error,
then F1's line on its own, and no token in the output.

The builder may tighten it, never weaken it.

## Intended behavior

- **F1** When the stored sign-in's reply held a new token and it could
  not be saved, one more line follows the line that ends the run, on
  stderr, with no prefix (the user's words, 2026-12-21; the last sentence
  changed by the user on 2026-12-23, after the code review):

  ```text
  The server issued a new token, which could not be saved; the stored one may no longer work. If it is refused, sign in again with apron-tui login <address>; if the token was the only way back into the account, the account cannot be signed in to again.
  ```

  `<address>` is the server's, printed as in the other commands to copy
  (`cmdAddr`): when its query is hidden, the note that says so
  (`noteQuery`, once per run) comes next, as the run's last line.

  The error line, any "(the connection was lost ...)" part of it, and
  exit code 1 stay as they are.
- **F2** A new token is one that is not empty and differs from the token
  that was sent (N49: apron-go repeats the token it was given), on a
  server that offers `token` when the reply is read (N47: `Signed` keeps
  no other; one reading of the offer serves both). With no new token, a
  failed save prints today's error alone.
- **F3** After a lost lock (`auth.ErrLockLost`) the line is not printed:
  the stored account was removed or replaced, so "the stored one" would
  be nothing, or another sign-in's good token. Today's error stands alone.
- **F4** When the run ends as cancelled although the token was lost (a
  cancel key or a signal as the save failed), F1's line follows
  `sign-in cancelled`.
- **F5** Neither token is ever printed.

How a run ends, once the stored sign-in's reply has been read:

| Save | Reply's token | No cancel | Cancelled |
|---|---|---|---|
| works | any | goes on, as today | as today |
| newer file, or the write fails | new | error, then F1's line | `sign-in cancelled`, then F1's line |
| newer file, or the write fails | none, the one sent, or `token` not offered | error alone | `sign-in cancelled` alone |
| lost lock | any | error alone | `sign-in cancelled` alone |

A cancel before the reply is read is as today: the client cannot know
whether the server rotated the token. The table holds for the first
sign-in and for a redial's. Cases at its edges:

- "As today" after a save that works: `sign-in cancelled`, or, when a
  redial's finish was answered before the key was read, the sign-in is
  kept and the run goes on (`keptAfterKey`).
- The write reports an error after the rename (the directory's sync
  fails), so the new token is in the file: the line is printed. The code
  cannot tell, and "if it is refused" keeps the advice right.
- A `logout --yes` between `Signed`'s lock check and its write: a write
  error, not `ErrLockLost`, so the line is printed; if the write still
  succeeds, as today.
- A second signal while the run ends kills the process, as today: no
  line. The fix takes no hold on signals.

## Code

- `cmd/apron-tui/schemes.go`: `signInStored` records the loss (F1 to F3).
- `cmd/apron-tui/login.go`: `pageSignIn.signIn` prints the line after
  its error or its cancelled line (F1, F4).
- `docs/DESIGN.md` §7.2 ("Adding a passkey to an account") or §7.7 (which
  says `login --register` stops with the newer-file error): one sentence
  for the added line. `docs/COMMANDS.md` needs no change.
- `docs/BACKLOG.md`: the entry is removed.
- Tests: the reproducing test; new ones beside it for F2 to F4.
  TestLoginRegisterStoredNewerFileMeanwhile stays as it is.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLoginRegisterSaysRotatedTokenLost` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A write that fails for another reason than a newer file, with a new token in the reply, prints its error, then the line; set up after the `auth` arrives, so that `Signed` meets it | F1 | test |
| C3 | No line when the reply holds no token, and when it repeats the token sent (N49), and when a `server` frame without `token` came before the reply (N47); each reply names another user than the stored one, so that `Signed` gets past its "nothing changed" return and meets the newer file | F2 | test |
| C4 | No line after a lost lock: the store's directory is removed with force between the `auth` and a reply that holds a new token; the error is today's | F3 | test |
| C5 | A cancelled run whose token was lost prints `sign-in cancelled`, then the line; one whose token was not lost prints no line. The test sets the cancel once the loss is recorded, not before the reply | F4 | test |
| C6 | Neither the sent nor the new token is in stdout or stderr in the tests of C1 to C5 | F5 | test |
| C7 | DESIGN says that the run names a lost new token | Code | design |
| C8 | The line names the server's address; when that address has a query, the line shows `?…` in its place and the hidden-query note follows it | F1 | test |

## Out of scope

- `Grant.Signed` and the sessions' own warning (`internal/client`).
- The other places where `login --register` can lose a new token: the
  passkey sign-in before the registration (`add`), the finish
  (`finishAdd`), and a stored account that became another user's during
  the run (`signInStored`'s "the stored account is now" error). The
  planner handles them as pr-ready, step 3, says for a found bug.
- A reply with a token but no identity (N42), where no save is tried, and
  a new token from a server that stopped offering `token` (N47).
- Trying the save again, or keeping the token anywhere else.

## Stop and ask

- Any other wording than F1's, or a line in a case the table leaves
  without one.
- Any change to an exit code or to today's error texts.

# fix-stored-signin-newer-account: a stored sign-in writes over a newer file

Agreed: 2026-12-18
Kind: fix

## Symptom

Closes the `docs/BACKLOG.md` Bugs entry "A stored sign-in writes over a
newer account file made under the lock".

`Grant.Signed` (`internal/auth/store.go`) saves a stored sign-in's
result (a rotated token, a new identity) without reading `account.json`
again: `Acquire` read it under the same token lock, and the stored path
trusts that read. Two writers can change the file in between:

1. A writer that does not take the token lock (a restore or a sync of
   the state directory) writes a file of a newer apron-tui. `Signed`
   writes over it, which docs/DESIGN.md §7.7 says never happens. The
   given-account path (`tail --save`, `Saving`) already reads the file
   again since `fix/tail-save-unreadable`, and `login`'s `saveAccount`
   reads it again under the lock; only the stored path does not.
2. `logout --yes` while a sign-in waits for its reply removes the
   server's directory and its lock (`Store.Remove` with force). A new
   `login` makes both again and stores another account. The old
   sign-in's `Signed` then writes its token over that account: on the
   stored path always, on the given path with `--replace`. With no new
   login, the save fails on the missing directory and the warning
   shows a temporary file's path. The UI's state writer checks
   `lock.Holds` before it writes for this case
   (`cmd/apron-tui/state.go`); `Signed` does not.

Found by the re-check of `fix/tail-save-unreadable`'s fixes and the M2
code review (2026-12-15), by reading the code; never seen in use.
Severity low: it needs a writer that ignores the token lock within one
sign-in's round trip.

`Signed`'s callers: `internal/client/signin.go` (every session sign-in,
which turns an error into the warning "the new token could not be saved
(<error>); it is kept for this run only") and `cmd/apron-tui/schemes.go`
(`signInStored`, `login --register` with a stored token account, which
returns the error).

## Reproducing test

`TestStoredSignedKeepsNewerAccountUnderLock` (`internal/auth/store_test.go`)
fails at the brief commit:

```
store_test.go:1020: Signed = <nil>; want ErrNewerFile
store_test.go:1023: the newer file was changed: { "version": 1, ... "token": "rotated" ... }
store_test.go:1026: the credentials still save
```

It stores ada's account, takes a stored grant, then writes a version 2
file, and signs in with a rotated token (so the account changed and
`Signed` reaches its save rather than its "nothing changed" return). It
wants `ErrNewerFile`, the newer bytes unchanged, the credentials
ephemeral, and the next `Acquire` giving ada's rotated token.

`TestSignedRefusesLostLock` (`internal/auth/store_test.go`) fails at the
brief commit:

```
stored,_a_new_login_meanwhile: Signed = <nil>; want an error saying "the stored account was removed or replaced during the sign-in"
stored,_a_new_login_meanwhile: the new login's account was written over: { ... "token": "rotated" ... }
stored,_nothing_stored_since: Signed = open .../.account.json.tmp...: no such file or directory; want an error saying ...
saving_with_replace,_a_new_login_meanwhile: Signed = <nil>; want ...
```

Each case takes a grant, then calls `Store.Remove(addr, true)` between
`Acquire` and `Signed`, so the lock the grant holds is no longer the
lock file at the path: the lost lock is made by the test, not assumed.
Two cases then store bob's account under a new lock (a new login). Each
signs in with a rotated token so that `Signed` reaches its save. It
wants the error text of F2, bob's file unchanged (or no file, with no
new login), the credentials ephemeral, and ada's rotated token from the
next `Acquire`.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** On the stored path (credentials read from the store), when the
  account changed, `Signed` reads `account.json` again under its lock
  before the save. A file of a newer apron-tui is not written: `Signed`
  returns that error (`ErrNewerFile`, wrapped as `Load` wraps it), keeps
  the result in memory, and the credentials are ephemeral from then on,
  as on the given path. The session's existing warning shows it:

  ```text
  the new token could not be saved (<path> was written by a newer apron-tui (version 2); update apron-tui to use it); it is kept for this run only
  ```

- **F2** On both paths, before any read or save of the file, `Signed`
  checks that its lock still holds the lock file at the server's path
  (`persist.FileLock.Holds`). When it does not, nothing is written, the
  result is kept in memory, the credentials are ephemeral, and the
  error's text is:

  ```text
  the stored account was removed or replaced during the sign-in
  ```

  so the session's warning reads "the new token could not be saved (the
  stored account was removed or replaced during the sign-in); it is kept
  for this run only".
- **F3** Unchanged: the stored path's "nothing changed" return (the
  result equals the account read at `Acquire`) still writes nothing and
  reads nothing, and returns nil, even with a newer file present.
- **F4** Unchanged: on the stored path, a re-read that finds no file,
  an invalid file, a file of another address, or another user's
  account still saves the result, as today; only a newer file (F1) or
  a lost lock (F2) stops the save. The given path's rules (other-user
  refusal, `replace`, the passkey note of N59) are unchanged.

## Code

- `internal/auth/store.go`: `Grant.Signed` checks the lock (F2) and, on
  the stored path, reads the file again (F1); `Held` may gain a method
  for its lock check. The doc comments of `Signed`, `Credentials` and
  `Store.Remove` say so.
- `docs/DESIGN.md` §7.6 or §7.7: one line that a sign-in reads the
  file again and checks its lock before it saves.
- Tests: the two reproducing tests; new tests for F3 and F4 in
  `internal/auth/store_test.go`. `TestSavingKeepsNewerAccountUnderLock`
  and the other `Signed` tests stay as they are.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestStoredSignedKeepsNewerAccountUnderLock` and `TestSignedRefusesLostLock` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Stored path: a newer file written after `Acquire` is kept, `ErrNewerFile` returned, the result kept in memory, credentials ephemeral | F1 | test |
| C3 | A lost lock on the stored path and on the given path (with and without `replace`) writes nothing, returns the F2 text, keeps the result in memory | F2 | test |
| C4 | The "nothing changed" stored return with a newer file present returns nil, leaves the file and keeps the credentials stored; set up so the account read at `Acquire` equals the result | F3 | test |
| C5 | Stored path, each made after `Acquire` so the re-read meets it: no file, an invalid file, another address's file, another user's account: each is written with the result, as today | F4 | test |
| C6 | The session's warning for a lost lock reads as F2 quotes it: a client test with the fake server that removes the directory before the `auth` reply, or the warning's text built from `Signed`'s error in an existing test | F2 | test |
| C7 | The unknown keys of the file stored now are still written back on a stored save of the same user (DESIGN §7.7), now that the save follows a re-read | F4 | test |
| C8 | DESIGN §7.6 or §7.7 names the re-read and the lock check before a sign-in's save | Code | design |

## Out of scope

- Any other writer of `account.json` (`login`'s `saveAccount`,
  `Held.Save` itself): they read again under the lock already.
- Refusing another user's account found by the stored path's re-read
  (F4): a restore of another account is not this entry; a new Bugs
  entry if it is wanted.
- The UI state writer's own lock check (`cmd/apron-tui/state.go`).

## Stop and ask

- Any change to the warning's words in `internal/client/signin.go`, or
  to what `login --register` prints, beyond the error text F2 quotes.
- Any change to `Store.Remove` or to the token lock itself.

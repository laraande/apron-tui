# fix-save-keeps-passkey: tail --save drops the stored account's passkey note

Agreed: 2026-12-10
Kind: fix

## Symptom

`tail --save` with a given token (`--token-stdin`, `--token`,
`$APRON_TOKEN`) saves the account through `auth.Saving`. After the
sign-in, `(*Grant).Signed` (`internal/auth/store.go`) starts from the
given account, whose `Passkey` is false, and saves it. When the stored
account belongs to the same user and has `Passkey: true`, the note is
lost. With `--replace` the stored account is not even read.

DESIGN §7.6 ("File") says a sign-in as the same user keeps the note,
and `login` does (`saveAccount` in `cmd/apron-tui/login.go`, pinned by
`TestN59_LoginTokenSameUserKeepsNote`), as does a sign-in from the store
(`TestN59_PasskeyKeptForSameUser`).

What the user meets: after storing a new device token with
`tail --token-stdin --save`, the next `login --register` skips the
passkey sign-in it would run first (N59). A server that wants a recent
passkey sign-in refuses the addition with `reauthenticate`, and the
user goes through a passkey sign-in and the registration page once
more. No data is lost. Found by a bug hunt on 2026-12-10. Severity: low
to medium.

## Reproducing test

`TestN59_SavingSameUserKeepsPasskey` (`internal/auth/store_test.go`)
fails at the brief commit:

```
store_test.go:612: replace=false, signed in as ada: stored {Address:wss://chat.example/ Scheme:token Token:t2 UserID:ada Passkey:false}; want token t2, passkey true
store_test.go:612: replace=true, signed in as ada: stored {Address:wss://chat.example/ Scheme:token Token:t2 UserID:ada Passkey:false}; want token t2, passkey true
```

It stores ada's account with `Passkey: true`, then signs in through
`Saving` with a new token, with and without `replace`, and loads the
file: as ada the note must be kept; as bob with `replace` it must be
dropped (that case passes today and guards against a fix that keeps the
note for anyone). Each case goes through `Acquire`, `Signed` and the
store, so `Signed`'s save is the code that decides. The builder may
tighten the test, never weaken it.

## Intended behavior

- **F1** In Saving mode, `Signed` keeps `Passkey: true` when the stored
  account has it and its `UserID` is the user just signed in (not
  empty), with and without `replace`.
- **F2** Unchanged: another user's sign-in drops the note; without
  `replace`, another user's stored account is still refused with
  `OtherUserError`; an unreadable stored account still keeps the given
  account as it is (no note).
- **F3** No change in what `tail` prints or its exit codes.

## Code

- `internal/auth/store.go`: `Signed` reads the stored account in Saving
  mode whether or not `replace` is set; the other-user check stays
  under `!replace`. A comment cites N59.
- Tests: the reproducing test. No other test should need a change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN59_SavingSameUserKeepsPasskey` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Same user keeps the note with and without `replace`; another user with `replace` drops it | F1 | test |
| C3 | Another user without `replace` is still refused, and the existing `TestSaving`, `TestSavingOtherUser` and N59 tests pass unchanged | F2 | test |
| C4 | `tail` output and exit codes unchanged: the tail tests in `cmd/apron-tui` pass unchanged | F3 | test |
| C5 | By hand against a local aprond, in a shell pane with its own `XDG_STATE_HOME`: `apron-tui login --guest <addr>` stores a guest with a token; add `"passkey": true` to `servers/<key>/account.json` by hand; run `apron-tui tail --token-stdin --save <addr>` with that file's token on stdin, wait for it to connect, stop it with Ctrl+C; `cat` the file: `passkey` is still `true` and `user_id` unchanged | F1 | by-hand |

## Out of scope

- The `logout` wording for a folder with no token, a tokenless guest
  under `tail --save` vs `login`, `--resume` names on a case-insensitive
  disk, and the other suspects from the same hunt: each needs its own
  decision.
- `login`'s `saveAccount`: it already keeps the note.

## Stop and ask

- If keeping the note needs a change outside `internal/auth`.
- If an existing test has to change to pass.

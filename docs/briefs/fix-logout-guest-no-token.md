# fix-logout-guest-no-token: `logout` names a token a guest never had

Agreed: 2026-12-22
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`logout` names a token for a guest
account that has none".

`apron-tui login --guest <host>`, on a server that gives a guest no
token, stores an account with scheme `guest` and no token (decision D1,
`auth.Replaceable`). So does one on a server that gives a token but does
not offer the `token` sign-in (N47): the token is dropped, and the file
is the same. `apron-tui logout <host>` then prints:

```text
Removed the local token and state for <host>.
The server was not told: the token stays valid there. To end it, use what the server offers.
```

There was no token. `Store.Remove` (`internal/auth/store.go`) reports
only that an account file was removed, and `logoutWith`
(`cmd/apron-tui/logout.go`) prints the token lines for any account file.
Found by the reviews of fix/logout-token-wording (2026-12-19), by
reading the code; that fix's brief counted every account file as a
stored token. Severity low: the wording only; what is removed is right.
The user chose on 2026-12-22 to fix it before M3 ends.

## Reproducing test

`TestN10_LogoutGuestWithoutToken` (`cmd/apron-tui/token_test.go`) fails
at the brief commit:

```
token_test.go:515: stdout:
    Removed the local token and state for wss://chat.example/ws.
    The server was not told: the token stays valid there. To end it, use what the server offers.

    want:
    Removed the local guest account and state for wss://chat.example/ws; no token was stored for it.
```

It stores a guest account with no token and lists the server in
servers.toml, runs `logout`, and wants exit 0, the one line above, and
the directory and the entry gone. The builder may tighten it, never
weaken it.

## Intended behavior

- **F1** When the account file removed parses, is for this address, and
  is a guest without a token (`auth.Replaceable`), `logout` removes what
  it removes today, exits 0, and prints one line, with nothing about the
  server (the user's words, 2026-12-21):

  ```text
  Removed the local guest account and state for <address>; no token was stored for it.
  ```

- **F2** Any other account file keeps N10's two token lines, unchanged:
  one with a token (a guest's too), and one that can't be read or
  parsed, is of a newer version, or names another address. A file that
  can't be read is still removed: the new read never makes `logout`
  fail or stop.
- **F3** The file is read under the token lock, just before its removal,
  so a sign-in that saved a token just before is counted. Forced past a
  sign-in that still holds the lock, `logout` prints the two token
  lines whatever the file holds, as today: that sign-in may save a
  token before the directory goes.
- **F4** With the lock free, when the account file of a guest without a
  token went but the rest of the state could not be removed, `logout`
  prints the error alone and exits 1, as it does today with no account
  file: F1's line would say the state went, and no token was removed.
  Forced past a held lock, F3 holds here too: the two token lines, then
  the error. (planner, 2026-12-22)
- **F5** When servers.toml can't be changed, F1's line comes first, then
  today's error, exit 1.
- **F6** `logout --help` and docs/COMMANDS.md say, after the sentence on
  local state only: `For a guest account stored without a token, it
  says that no token was stored.` The exception for another process's
  sign-in, in the sentence before it, is worded to cover both.

The account file against what `Remove` meets, with the lock free:

| Account file | All removed | The account file goes, the rest stays | The account file can't be removed |
|---|---|---|---|
| guest, no token | F1's line (F1) | the error alone (F4) | as today: the error alone, nothing removed (`Remove`) |
| guest with a token, or scheme token | as today: the two token lines (`logoutWith`) | as today: the two token lines, then the error (`logoutWith`) | as today: the error alone, nothing removed (`Remove`) |
| can't be read or parsed, newer, another address | the two token lines (F2) | as today: the two token lines, then the error (`logoutWith`) | as today: the error alone, nothing removed (`Remove`) |
| none | as today: the state-only line (`logoutWith`) | as today: the error alone (`logoutWith`) | can't happen: there is no file |

Forced past a held lock, what the file holds changes nothing (F3):

| What `Remove` meets | What is printed |
|---|---|
| all removed | as today: the two token lines (`logoutWith`) |
| the account file goes or was not there, the rest stays | as today: the two token lines, then the error (`logoutWith`) |
| the account file can't be removed | as today: the error alone (`Remove`) |

Other orders of events, all as today (planner, 2026-12-22):

| Order | What is printed |
|---|---|
| a held lock without force; a no or a cancel at the busy question | as today: nothing is read or removed (`logoutWith`) |
| another `logout` removes the directory after `Has`, before `Remove` | as today: the state-only line (`Remove` finds no directory) |
| another `logout` removes it before `Remove` opens the lock file | as today: the error alone (`Remove`) |
| forced past another `logout` that holds the lock | as today: the two token lines (F3: the holder can't be told apart) |
| lock free, and a sign-in makes a new lock file while the directory is being removed | the error alone for a guest without a token (F4): a token saved after that is a new account, not one this `logout` removed |

## Code

- `internal/auth/store.go`: `Remove` tells a guest without a token from
  another account file, with `load` and `Replaceable` (F1 to F3). How it
  reports it is the builder's choice; its comment says what it means.
- `cmd/apron-tui/logout.go`: the line (F1, F4, F5) and the usage text
  (F6).
- `docs/COMMANDS.md`, the `logout` section (F6); docs/DESIGN.md §7.5
  (F1 to F4).
- `NOTES.md`: N10's interim answer and test list, and its Tracker row,
  name the reproducing test.
- `docs/BACKLOG.md`: the entry goes.
- Tests: the reproducing test; `TestRemoveReportsAccount`
  (`internal/auth/store_test.go`) gains the guest cases and follows
  `Remove`'s new result; the other logout tests stay as they are.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN10_LogoutGuestWithoutToken` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A guest account with a token still gives the two token lines | F2 | test |
| C3 | Garbage, a newer version and another address still give the two token lines, with scheme `guest` and no token in the last two files | F2 | test |
| C4 | An account file that can't be read (mode 0644, which the private read refuses), holding a guest without a token, gives the two token lines and is removed, exit 0 | F2 | test |
| C5 | Forced past a held lock with a guest without a token stored: the two token lines | F3 | test |
| C6 | Lock free, a guest without a token whose state directory can't be removed whole: nothing on stdout, the error on stderr, exit 1 | F4 | test |
| C7 | Forced past a held lock, a guest without a token whose state directory can't be removed whole: the two token lines, then the error, exit 1 | F4 | test |
| C8 | A guest without a token and a servers.toml that can't be changed: F1's line, then the error, exit 1 | F5 | test |
| C9 | `TestN10_LogoutIsLocalOnly`, `TestLogoutStateWithoutAccount`, `TestLogoutForcedPastSignInStateOnly` and `TestLogoutAccountGoneStateStays` pass unchanged | F2 | test |
| C10 | `logout --help` and docs/COMMANDS.md have F6's sentence, and the exception covers both cases | F6 | readme |
| C11 | N10's entry and Tracker row name the reproducing test and say what `logout` says for a guest without a token | F1 | notes N10 |
| C12 | docs/DESIGN.md §7.5 gives F1's line, when it is printed, and F4's case | F1 | design |

## Out of scope

- Telling the server (N10: the spec has no sign-out).
- The two token lines when only part of the state went: they say the
  state was removed, as today.
- `login`'s and `tail`'s own words about a guest without a token.

## Stop and ask

- Any change to the words of F1 or F6, to the two token lines, or to an
  exit code.

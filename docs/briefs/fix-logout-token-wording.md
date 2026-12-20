# fix-logout-token-wording: `logout` claims a token it never had

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`logout` says it removed a token
that was never stored".

`tail --token-stdin --resume <host>` stores the server's state
(the tail file) but no account (N68). `apron-tui logout <host>` then
prints:

```text
Removed the local token and state for <host>.
The server was not told: the token stays valid there. To end it, use what the server offers.
```

There was no token. `logoutWith` (`cmd/apron-tui/logout.go`) takes
`store.Has` (the server's state directory exists) as "an account was
stored" and prints the token lines for any directory. Found by the M2
code review (2026-12-15, `cmd`), by reading the code. Severity low:
the wording only; what is removed is right.

The entry also asks for the exit status in README's `logout` section,
which every other command's section has.

## Reproducing test

`TestLogoutStateWithoutAccount` (`cmd/apron-tui/token_test.go`) fails
at the brief commit:

```
token_test.go:429: stdout:
    Removed the local token and state for wss://chat.example/ws.
    The server was not told: the token stays valid there. To end it, use what the server offers.

    want:
    Removed the local state for wss://chat.example/ws; no account or token was stored for it.
```

It makes the server's state directory with `persist.EnsureServerDir`
and a tail file in it, with no account file and no servers.toml, runs
`logout`, and wants exit 0, the one line above and the directory gone.
The builder may tighten it, never weaken it.

## Intended behavior

- **F1** When an account file was stored for the server, `logout`
  prints today's two lines, unchanged (N10):

  ```text
  Removed the local token and state for <address>.
  The server was not told: the token stays valid there. To end it, use what the server offers.
  ```

  An account file that is there counts even when it cannot be read or
  parsed (a newer version, a broken file, another address inside): the
  line about the token still valid on the server is the one that must
  not be lost.
- **F2** When the state directory held no account file, `logout`
  removes the state and the servers.toml entry as today, exit 0, and
  prints one line, whether or not servers.toml listed it:

  ```text
  Removed the local state for <address>; no account or token was stored for it.
  ```

- **F3** Nothing else changes: the "nothing is stored" error, the
  servers.toml-only line, the busy question, the exit codes.
- **F4** README's `logout` section ends with its exit status:

  ```text
  Exit status: 0 when something was removed; 1 when nothing is stored
  for the server, when another process is signing in and logout does
  not go on, when servers.toml could not be changed, or on another
  error; 2 for a usage error (a bad flag or address, or no address
  when servers.toml lists none or several).
  ```

## Code

- `cmd/apron-tui/logout.go`: tell, before removing, whether the
  server's directory holds the account file (F1, F2); the builder
  picks how (a check of the file in `logoutWith`, or a method of
  `auth.Store`), as long as a file that does not parse counts as
  stored.
- `README.md`: the exit status line (F4).
- Tests: the reproducing test; a case for F1's unreadable account
  file; `TestN10_LogoutIsLocalOnly` and `TestLogoutArgs` unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLogoutStateWithoutAccount` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | With an account stored, the two lines of F1 are printed unchanged (`TestN10_LogoutIsLocalOnly` still passes as it is) | F1 | test |
| C3 | An account file that does not parse (garbage bytes, mode 0600) still gives F1's two lines and is removed | F1 | test |
| C4 | State only and listed in servers.toml: F2's one line, the entry gone, exit 0 | F2 | test |
| C5 | Nothing stored, servers.toml only, busy and usage cases keep their words and codes (`TestLogoutArgs`, `TestLogoutAsksWhenBusy` unchanged) | F3 | test |
| C6 | README's `logout` section has F4's exit status, and each code in it matches `logoutWith` and `resolveServer` | F4 | readme |

## Out of scope

- Telling the server (N10: the spec has no sign-out).
- Other commands' wording, and the other `cmd/apron-tui` Bugs entries
  (`--insecure` in the UI's sign-in, `check`'s sign-in row, Ctrl+C at
  `login`'s replace question).

## Stop and ask

- Any change to the words of F1, F2 or F4, or to an exit code.

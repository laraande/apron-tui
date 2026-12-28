# fix-address-query-errors: errors print a secret of an address or a link

Agreed: 2026-12-28
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Commands print an address with its
query in some errors" (medium), found by the reviews of
fix-servers-command on 2026-12-28, then by hand with each command.

An address may hold a secret in its query, or a user name and password,
and a pasted sign-in or invite link holds a token after its `#`. Errors
print them in three cases:

- **A broken `servers.toml`.** The parser's error quotes the file
  (`unknown key "wss://h.example/?key=SECRET"`), and `login`, `logout`,
  `tail`, `check`, the UI's start and the Preferences' notice print it as
  it is (`config.ContentError`, `internal/config/config.go`). Only
  `servers` words it itself (`listError`, `cmd/apron-tui/serverscmd.go`).
- **An argument that is not taken.** `login`, `logout`, `tail`, `keys`,
  `config`, `config init` and `apron-tui` itself name it whole. Only
  `servers` names it through `argShown` (`serverscmd.go`). `check` names
  an address it refuses through `addr.Label`, which takes only the query:
  a user name, a password and a link's token show. The entry does not
  list this one; it is the same leak, found while writing this brief.
- **A link listed in `servers.toml`.** `entryShown` (`cmd/apron-tui/ui.go`)
  keeps what follows the `#`, so `servers`, `check` and the UI show the
  token.

## Reproducing test

In `cmd/apron-tui/secret_errors_test.go`, but for the last two; each
fails at the brief commit because the secret is printed:

- `TestBrokenServerListNotQuoted`: an address as a key, and one twice as
  a key, in `servers.toml`; `login`, `logout`, `tail`, `check` and the
  UI's start print the parser's words. `check` runs without an address,
  since with one it does not read the file.
- `TestPrefsRecheckDoesNotQuoteServerList`: the UI starts on a good
  config, `servers.toml` breaks, and the Preferences' recheck quotes it.
- `TestArgumentErrorsHideSecrets`: a query, a user name and password, a
  sign-in link and an invite link as the refused argument of each command.
- `TestCheckRefusedArgumentHidesSecrets`: the last three as `check`'s
  address.
- `TestListedLinkHidesToken`: a sign-in link as an entry, in `check`,
  `servers` and the UI's row.
- `TestN79_BadEntryShown` (`cmd/apron-tui/ui_test.go`): its fragment rows
  now want `#…`, and there are new rows for links.
- `TestUpdateServersDoesNotQuoteFile`
  (`internal/config/server_list_error_test.go`): a change of the list
  that meets the broken file quotes it.

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** Every error about a `servers.toml` that does not parse, or holds
  an unknown key or a value of the wrong type, has the words `servers`
  prints today, for every caller, and quotes none of the file
  (planner, 2026-12-28):

  ```text
  <path> is not a valid server list (line 2)
  <path> is not a valid server list: it holds an unknown key; each server is a [[server]] table with an address
  <path> is not a valid server list: it holds a value of the wrong type; each server is a [[server]] table with an address
  ```

  The command's name comes before it, as now. In the Preferences' notice
  the path has `~` for the home directory, as now, and the notice wraps
  as its other texts do. `servers` prints what it printed before.
- **F2** An error of `config.toml` keeps its words, the parser's included.
  So do the other errors of `servers.toml`: a newer version, an unsafe
  mode, a file too large.
- **F3** `login`, `logout`, `tail`, `keys`, `config`, `config init` and
  `apron-tui` name an argument they do not take as `servers` does:
  without its query, with `…@` for a user name and password, without the
  `#` and what follows it, or as `(address hidden)`. An argument with no
  `?`, `@` or `#` shows as typed. The exit statuses stay
  (planner, 2026-12-28).
- **F4** `tail` still names an argument that starts with `#` as typed: it
  is a room's name, not a link (planner, 2026-12-28).
- **F5** `check` names an address it refuses in the same way as F3, then
  why, as now (planner, 2026-12-28).
- **F6** An entry of `servers.toml` that is no valid address shows `#…`
  in place of its first `#` and what follows it:
  `https://chat.example/login#…`. A `#` with nothing after it shows as
  `#`. This holds in the UI (the row, the pane, the status bar), `check`
  and `servers` (user, 2026-12-28).
- **F7** The other rules of `entryShown` stay. They are decided on the
  whole entry, before the `#` is cut: an entry with an `@` left after its
  host, in the fragment too, is `(address hidden)`. A shown entry is
  still never an address that `addr.Normalize` returns.
- **F8** Two entries that differ only after the `#` show alike, so the UI
  has one row for them, as N79 says of entries shown alike; `servers` has
  a line for each (planner, 2026-12-28).

## Code

- `internal/config/config.go`: the words of `listError` move here, so
  that `Load`, `LoadServers`, `UpdateServers` and `Recheck` all give them
  and no caller can forget to (F1). A `ContentError` of `config.toml`
  keeps its text (F2). Its comment says which text is safe to show.
- `cmd/apron-tui/serverscmd.go`: `listError` goes. `argShown` stays the
  one place for F3; its comment on what `entryShown` keeps changes.
- `cmd/apron-tui/main.go`, `login.go`, `logout.go`, `tail.go`, `keys.go`,
  `configcmd.go`, `check.go`: `argShown` (F3, F4, F5).
- `cmd/apron-tui/ui.go`: `entryShown` and its comment (F6, F7).
- `internal/ui`: tests only. `TestPrefsReloadGolden/serversbroken` and
  `TestPrefsRestartWouldFail` feed the old words: give them the new ones.
- `handcheck/fix-address-query-errors.hc`: new.
- Docs: `docs/COMMANDS.md` ("Server addresses", `check`, `servers`),
  DESIGN 7.1's paragraph on an entry that is not a valid address, and
  NOTES N79, whose "A query inside the kept fragment goes too" is no
  longer true (its text and its Tracker row).
- `docs/BACKLOG.md`: the entry is removed.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The seven reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A syntax mistake, an unknown key and a value of the wrong type each give F1's words from `Load` and from `UpdateServers`, with no text of the file | F1 | test |
| C3 | `servers` prints the same words as before; its test passes unchanged | F1 | test TestServersListRefused |
| C4 | A `config.toml` that does not parse keeps the parser's words, and a newer `servers.toml` its own | F2 | test |
| C5 | Each command names a plain word as typed, status 2 | F3 | test |
| C6 | `tail` names a second room, `#b`, as typed; its tests pass unchanged | F4 | test |
| C7 | `check` names a refused address without its user name, password, query and fragment, and says why; one with none of them as typed | F5 | test |
| C8 | N79's text and Tracker row say `#…`, that the user decided it on 2026-12-28, and name the tests | F6 | notes N79 |
| C9 | An entry with nothing after its `#` shows the `#` alone; one with an `@` in its fragment is `(address hidden)` | F6; F7 | test TestN79_BadEntryShown |
| C10 | A bad entry with a fragment never shows as what `addr.Normalize` returns for the same server | F7 | test TestN79_BadEntryNeverEqualsNormalized |
| C11 | Two links that differ only after the `#` are one row in the UI and two lines in `servers` | F8 | test |
| C12 | The Preferences' notice with F1's unknown-key words, at 100 columns and wrapped on the phone's 44 | F1 | golden TestPrefsReloadGolden |
| C13 | In rex: a sign-in link listed in `servers.toml` shows in the pane with `login#…`, and its token nowhere | F6 | hc handcheck/fix-address-query-errors.hc |
| C14 | `docs/COMMANDS.md`: "Server addresses" says what an error hides; `check` and `servers` say `#…`, and no longer that a listed link shows its token | F3; F5; F6 | readme |
| C15 | DESIGN 7.1 says that `#…` stands for what follows a `#` | F6 | design |
| C16 | The BACKLOG entry is removed (`check_brief.py --closed`) | Symptom | test |
| C17 | By hand, in a shell pane: `apron-tui login a.example 'https://chat.example/login#token=SECRET'` and `apron-tui 'wss://h.example/?key=SECRET'` print no `SECRET` | F3 | by-hand |

## Out of scope

- What `servers` shows for an argument: agreed with its command, it
  leaves out the `#` as well. F6 is about entries.
- A flag's value that the flag parser refuses and quotes, and the unknown
  keys of `config.toml` that the Preferences name: neither is a place for
  an address.
- The addresses of valid servers, which are already shown without their
  query.

## Stop and ask

- An error that would have to lose more than F1 says to hide a secret,
  such as a path.

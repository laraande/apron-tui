# fix-address-secret-query-labels: the CLI's lines show an address's secret query

Agreed: 2026-12-16
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "An address's secret query shows
in the CLI's lines" (medium), found by the M2 code review and its
security pass (2026-12-15), by reading the code.

An address may carry a secret in its query
(`wss://chat.example/ws?key=…`). The query is part of the server's key
(`auth.Normalize` keeps it), so it must stay in the stored account,
`servers.toml` and the dial; only what is shown changes. `check`,
`debug.log`, the sidebar and the server panel already show an address
without its query, but these print it whole:

- `tail` (`cmd/apron-tui/tail.go`): the header (`tail: <addr>`,
  `tail: <title> (<addr>)`), `no account is stored for <addr>`,
  `stored the account for <addr>`, the `apron-tui logout`, `login` and
  `tail --token-stdin --save` hints, and `tail: <addr>: <error>`.
- `login` (`login.go`, `signin.go`, `signin_ui.go`): `Sign in to
  <addr>`, `Signing in to <addr>`, `Stored the account for <addr>.`,
  `Stored as a guest for <addr>.`, the `--register` and `logout` hints
  and `Next: apron-tui tail <addr>`. The UI's sign-in runs this code,
  so the query lands in the pane's scrollback, mirrored to the phone.
- `logout` (`logout.go`): every line that names the server.
- The ws:// question (`confirmInsecure`, `insecure.go`): all three
  ends.
- The UI's warning on exit that the state was not saved (`ui.go`).

And `check` prints an invalid `servers.toml` entry with its user name
and password (`check.go`, `withoutQuery` keeps them), where the UI
shows `…@` (`entryShown`, `cmd/apron-tui/ui.go`).

"Without the query" is decided in four copies that already differ:
`withoutQuery` in `cmd/apron-tui/check.go` and in
`internal/ui/serverlog.go`, the inline cut in debuglog's
`OpenServerFile`, and the query cut inside `entryShown` (which also
drops a user name and password and a query before a fragment, and
shows some entries as `(address hidden)`). docs/review/STANDARDS.md
asks for one shared helper.

Decided with the user (2026-12-16): plain labels show the address
without its query, as `check` and the sidebar do; a command line
printed for the user to copy shows `?…` in place of the query, with a
note once per run (F3). The entry's other route (DESIGN §8.13 saying
the CLI shows the address whole) is not taken.

## Reproducing test

In `cmd/apron-tui/addrlabel_test.go`; each fails at the brief commit,
for the reason given:

- `TestTailHidesAddressQuery`: tail's header shows the
  fake server's address with `?key=s3cret`, and `no account is stored
  for` shows the query.
- `TestLoginHidesAddressQuery`: `Sign in to`, `Stored as a guest for`
  and `Next: apron-tui tail` show the query; no `?…`, no note. It also
  checks that the account is still stored under the whole address.
- `TestLogoutHidesAddressQuery`: `nothing is stored for` (nothing
  stored: the state directory exists, mode 0700, so the run reaches
  that line, not the unsafe-path refusal) and `Removed the local token
  and state for` (an account stored under the whole address) show the
  query.
- `TestInsecureHidesAddressQuery`: the `--insecure`, no-terminal and
  asked ends of `confirmInsecure` show the query.
- `TestCheckHidesEntryUserinfo`: an invalid entry with a
  user name and password is printed whole.
- `TestUILostStateHidesAddressQuery`: the exit warning shows
  `wss://chat.example/?key=s3cret`; the state's write is made to fail so
  the run reaches the warning.

The note's words are pinned in the file (`queryNote`).
TestLoginWithoutQueryHasNoNote, in the same file, passes now and must
keep passing: without a query the command shows the address whole,
with no `?…` and no note.
The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** One exported helper in `internal/auth`, beside `Normalize`,
  gives an address as a label: without its query (an empty `?` too);
  an address that does not parse loses everything from its first `?`.
  `withoutQuery` in `cmd/apron-tui` and `internal/ui`, and the cut in
  `debuglog.OpenServerFile`, are replaced by it; `entryShown` keeps its
  own rules for an invalid entry (user name and password, `(address
  hidden)`) but cuts no query of its own where the helper can do it, or
  says in its comment why it cannot. No other copy of the decision is
  left in `cmd/` or `internal/`.
- **F2** Every line in the Symptom's list that names the server as a
  label shows the address through the helper, the query gone. The
  rest of each line is unchanged, for example:

  ```text
  tail: Fake Chat (wss://chat.example/ws)
  Stored the account for wss://chat.example/ws.
  apron-tui: wss://chat.example/ws: the latest room and read positions were not saved: <error>
  ```

- **F3** A command line printed for the user to copy (`Next: apron-tui
  tail`, `apron-tui logout <addr> removes it`, `--replace writes over
  it, or apron-tui logout <addr> removes it`, `login --register
  <addr>`, tail's `to remove …`, `to sign in again …` and `to store a
  new token …`) shows the label followed by `?…` when the address had
  a query. The first such line in a run is followed, on the same
  stream, by exactly:

  ```text
  (the address's query is hidden: type it in place of ?…)
  ```

  Once per process, whichever command printed it.
- **F4** `check` prints an invalid `servers.toml` entry as the UI does
  (`entryShown`): no user name or password, `…@` in their place, or
  `(address hidden)`. A valid address and an invalid command-line
  address keep today's form, without the query.
- **F5** An address without a query: every line is as today, no `?…`,
  no note.
- **F6** Only what is shown changes: the stored account, the state
  directory, `servers.toml` and the dial use the whole address, as
  today.

## Code

- `internal/auth/addr.go`: the helper (F1), with a table test
  (a query, an empty `?`, no query, a fragment, an address that does
  not parse, a path with `%3F`).
- `cmd/apron-tui`: `tail.go`, `login.go`, `signin.go`, `signin_ui.go`,
  `logout.go`, `insecure.go`, `ui.go`, `check.go` (F2–F4); the note's
  once-per-run state lives with the printer or the command's setup,
  the builder's choice.
- `internal/ui/serverlog.go`, `view.go`, `states.go`: `withoutQuery`
  replaced by the helper; no visible change.
- `internal/debuglog/log.go`: the helper in `OpenServerFile`.
- Docs: README (the `login`, `logout` and `tail` sections: an address
  is printed without its query, a command to copy shows `?…`);
  DESIGN §8.13 (the CLI's lines too, citing this brief); NOTES N78 (one
  sentence: the CLI's lines show the address without its query, a
  command `?…`; `TestLoginHidesAddressQuery` added to its tests and
  Tracker row); the BACKLOG entry removed.
- Tests: the reproducing tests; the existing tests that name an
  address with a query (TestCheckHidesQuery,
  TestCheckBadConfigEntryGoesOn, TestServerPanelHidesQuery and the
  debuglog tests) keep passing unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The six reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestTailHidesAddressQuery; test TestLoginHidesAddressQuery; test TestLogoutHidesAddressQuery; test TestInsecureHidesAddressQuery; test TestCheckHidesEntryUserinfo; test TestUILostStateHidesAddressQuery |
| C2 | One exported helper in `internal/auth`, table-tested; no other copy of "without the query" in `cmd/` or `internal/` (grep `RawQuery` and `Cut(.*"?"`) | F1 | test |
| C3 | Each line of the Symptom's list, a test per command that shows it without the query: tail's hints and `tail: <addr>: <error>`, `Signing in to`, `Stored the account for`, every `logout` line | F2 | test |
| C4 | Each command to copy shows `?…`, and the note shows once per run, also when two such lines print (`login`'s `--register` and `Next:`; tail's hints) | F3 | test |
| C5 | `check` drops the user name and password of an invalid entry, as the UI; a valid address and a bad command-line address keep today's form | F4 | test TestCheckHidesEntryUserinfo; test TestCheckBadAddress |
| C6 | Without a query nothing changes, no `?…`, no note: TestLoginWithoutQueryHasNoNote and the existing output tests pass unchanged | F5 | test |
| C7 | The account, state directory and `servers.toml` entry are kept under the whole address, and the dial uses it | F6 | test TestLoginHidesAddressQuery |
| C8 | README, DESIGN §8.13 and NOTES N78 (and its Tracker row) updated; the BACKLOG entry removed | F1–F4 | readme; design; notes N78 |
| C9 | The UI's sign-in shows the address without its query in the pane: a `handcheck/address-query.hc` scenario that adds a server whose address has a query and signs in as a guest; its report shows no query in the pane | F2 | hc handcheck/address-query.hc |
| C10 | `make conform` passes: the sign-in paths' lines changed | F2 | by-hand make conform, both modes (docs/CONFORMANCE.md) |
| C11 | By hand in a rex shell pane against a local aprond: `apron-tui login --guest 'ws://localhost:<port>/?key=s3cret'` prints no `s3cret`, `Next:` ends in `?…` with the note under it; then `apron-tui logout 'ws://localhost:<port>/?key=s3cret'` prints no `s3cret` and `echo $?` prints 0 | F2; F3; F6 | by-hand |

## Out of scope

- The `server` value of a copied link (N125): decided at the links
  slice.
- What the sidebar, header, switcher and server panel show: they
  already drop the query; the helper replaces their copy only.
- A dial error's text: `DialError` already holds no part of the
  address.

## Stop and ask

- A line not in the Symptom's list that prints an address with its
  query (in `cmd/` or `internal/`): fix it as F2 or F3 says if it is
  plainly a label or a command, else leave it and return the question.
- Any change to what the sidebar, header, switcher or server panel
  shows: leave it, and return the question.
- If `entryShown`'s query cut cannot use the helper without changing
  what an existing test pins, keep its cut and say why in its comment.

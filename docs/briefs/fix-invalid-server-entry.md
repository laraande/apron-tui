# fix-invalid-server-entry: one bad `servers.toml` entry stops the UI

Agreed: 2026-12-15
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "One invalid `servers.toml` entry
stops the whole UI".

With one entry written as `https://x.example` among others, `apron-tui`
prints `apron-tui: <entry> in servers.toml: <error>` and exits 1 without
opening (`uiWith`, `cmd/apron-tui/ui.go`: `auth.Normalize` refuses the
entry and the loop returns). The printed entry carries its query, which
may hold a secret. Meanwhile `check` reports such an entry and checks the
others (`cmd/apron-tui/check.go`), and the UI already lists a server it
cannot connect with its problem (N79, `TestN79_OneServerDoesNotStopTheUI`).
Found by the M2 code review (2026-12-15, `cmd`), by reading the code.
Severity low: the user fixes the file and starts again.

The user decided the entry's Fix on 2026-12-15: list the bad entry as a
server with its problem and open the UI for the rest. The wording, what
of the entry shows, and the row for an entry with no address were
decided at this brief (F2–F4).

A bad entry's row is inert in the UI as it is: a server with a
`Problem` and no `Session` shows "not connected", its problem in the
status bar and once as a pane note (`<name> is not connected:
<problem>`, `internal/ui/states.go`); Enter, `/add-server` and the
sign-in do not act on it (`/add-server` matches listed servers by the
normalized address, which a bad entry never equals). The sidebar's name
of an address is its host and path (`label`, `internal/ui/view.go`), so
`https://x.example/ws` is named `x.example/ws`: the problem text names
the entry with its scheme.

## Reproducing test

`TestN79_InvalidEntryListed` (`cmd/apron-tui/ui_test.go`) fails at the
brief commit:

```
ui_test.go:216: code 1, stderr "apron-tui: https://x.example/ws?key=SECRET in servers.toml: an address starts with wss:// (or ws:// for a local server)\n", UI run false: want 0, nothing, the UI open
```

It writes a `servers.toml` with, in order: `https://x.example/ws?key=…`
(wrong scheme, with a query), `a.example` (valid, with a stored account),
the first entry again with another query, a `wss://` address of
`y.example` with a user name and password before its `@`,
`address = ""`, a `[[server]]` with no `address` key, `"  "`, and a
`wss://` address of `z.example/ws` with a query and a user name
holding a space (so `url.Parse` fails and the parts must be cut
without it). It expects exit 0, nothing on stderr, the UI run with
five servers in file order (F1–F4), each bad one with no session, no
question, no state, no read log and no files; no secret, query or user
name in any address or problem; one session, a.example's; and one
server directory under the state directory, a.example's (a bad entry
makes none, F5). The builder may tighten it, never weaken it.

## Intended behavior

- **F1** An entry of `servers.toml` that `auth.Normalize` refuses no
  longer stops the UI: it is a `ui.Server` in file order, with no
  session, `Ask` false, no state, no read log and empty `Files`, and a
  `Problem`; the other entries open as today. Nothing is printed for it
  and the exit code is the UI's. With only bad entries the UI opens
  with their rows (no welcome screen: the file lists servers).
- **F2** Its `Problem` is, as `check` says it:

  ```text
  servers.toml: <entry as shown>: <auth.Normalize's error>
  ```

  so the pane note reads, for example, `x.example/ws is not connected:
  servers.toml: https://x.example/ws: an address starts with wss://
  (or ws:// for a local server)`.
- **F3** `<entry as shown>`, which is also the server's `Address`, is
  the entry as written (trimmed of spaces) without its query, and with
  `…@` in place of a user name or password: an entry of
  `y.example/ws` with both before its `@` and a query after `?` shows
  as the scheme `wss` and `…@y.example/ws` after its `://`. So a
  shown entry is never an address `auth.Normalize` returns: a valid
  entry of the same server is its own row, and `/add-server` never
  matches a bad row (decided by the user 2026-12-15, after the
  reviews found the collision). An entry that does not parse as a
  URL is cut the same way without the parser. A fragment is kept: it
  is the problem.
- **F4** An entry whose address is empty, blank or missing is listed
  as `(no address)` with the Problem `servers.toml: an entry has no
  address`.
- **F5** Entries shown alike are one row, the first in file order, as
  two spellings of one valid address are today. A bad entry opens no
  file and makes no directory: no `reads.log`, no state directory.
- **F6** `ui.Server.Address`'s comment says it is the normalized
  address, or for an entry that is not valid, the entry as shown (F3,
  F4).

## Code

- `cmd/apron-tui/ui.go`: `uiWith`'s loop lists a refused entry (F1, F5)
  in place of the exit; a helper for the entry as shown (F3, F4),
  shared with `check`'s line for a bad entry if it fits there (its
  output may then drop a user name and password too, never more).
- The `ui.Server` type: the doc comment of its `Address` field only, no
  UI code (F6).
- Docs: docs/DESIGN.md §7.1, UX-1: one sentence that an entry that is
  not a valid address is listed, not connected, with why, and the
  others open. NOTES.md N79: the same in its interim answer, and
  `TestN79_InvalidEntryListed` added to its Tests and its Tracker row,
  in the PR's `docs(notes)` commit. docs/BACKLOG.md loses the entry.
- No hand-check scenario: the scenario language has no step that
  writes `servers.toml` (as m2.2h1.hc says for `config.toml`); C12 is
  checked by hand.
- Tests: the reproducing test; a UI golden or teatest for a bad entry's
  row, status bar and pane note (C6).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN79_InvalidEntryListed` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestN79_InvalidEntryListed |
| C2 | A bad entry is a row in file order, no session, no question, no state, read log or files; the UI opens, exit 0, nothing printed; only bad entries still open the UI | F1 | test TestN79_InvalidEntryListed; test |
| C3 | The Problem's words exactly as F2, for each of `auth.Normalize`'s errors met | F2 | test TestN79_InvalidEntryListed |
| C4 | The shown entry drops the query and user name and password, parsed or not; a fragment kept | F3 | test TestN79_InvalidEntryListed; test |
| C5 | Empty, blank and missing addresses are one `(no address)` row with F4's problem; entries shown alike one row; no file or directory made for a bad entry | F4; F5 | test TestN79_InvalidEntryListed |
| C6 | A bad entry holding an ESC sequence, a C1 control and U+202E is drawn in the sidebar, status bar and pane note with none of them | F2; F3 | test |
| C7 | `TestN79_OneServerDoesNotStopTheUI` and the other N79 tests pass unchanged; N78's rule for the name shown (host and path) is unchanged for a bad entry that parses | F1; N78; N79 | test |
| C8 | NOTES N79 states the rule, and its Tests and Tracker row name `TestN79_InvalidEntryListed` | F1 | notes N79 |
| C9 | DESIGN §7.1 UX-1 states the rule | F1 | design |
| C10 | `Server.Address`'s comment says what F6 says | F6 | by-hand read the comment in the diff |
| C11 | The BACKLOG Bugs entry removed | F1 | test |
| C12 | By hand in rex, after the PR is up: run aprond locally (a shell pane), and in another pane set `XDG_CONFIG_HOME` and `XDG_STATE_HOME` to empty folders (echo both), sign in with `apron-tui login` to the local aprond, then put an entry `https://x.example/ws?key=s` first in that `servers.toml`; start `apron-tui`: it opens, the first row reads not connected, the status bar shows F2's problem for it without `key=s`, the local aprond's server connects; quit and `echo $?` prints 0 | F1; F2 | by-hand |

## Out of scope

- The other lines that print an address with its query (`tail`,
  `login`, `logout`, the ws:// question): BACKLOG "An address's secret
  query shows in the CLI's lines", its own fix; this fix uses
  `withoutQuery` as it is and does not merge its copies.
- `login`, `logout` and `tail --save` meeting a bad entry when they
  rewrite `servers.toml`: unchanged.
- The Preferences' "a restart would fail" check: unchanged (it never
  looked at addresses).
- Removing or editing a bad entry from inside the UI.

## Stop and ask

- If a bad entry's row needs a change in `internal/ui` beyond the
  comment (F6) to show as F2 says, or a key on it acts on its address
  (sign-in, connect, `/add-server`): leave `internal/ui` as it is and
  return the question.
- If an existing test pins the exit on a bad entry, beyond the
  reproducing test: leave it and return the question.
- If sharing the shown-entry helper with `check` would change `check`'s
  output beyond dropping a user name and password: keep `check` as it
  is.

# fix-servers-command: `apron-tui servers` lists what is set up here

Agreed: 2026-12-28
Kind: fix

## Symptom

A small feature built from a fix brief like a product chore, not a bug: it
closes no docs/BACKLOG.md Bugs entry. It is the BACKLOG "Any time" feature
"`apron-tui servers`: the server list on the command line", which the
change removes.

What is missing: only the UI's server panel (`F3`, DESIGN §8.13) shows
which account is stored for a server and where its files are, one server at
a time. From a shell, over SSH, or when the UI does not start (a mistake in
`config.toml` stops it), you must read `servers.toml` and then look through
folders named by a hash. `apron-tui check` is another thing: it connects,
and prints what the server says of itself.

No path here is stateful: the command reads files and prints. It takes no
lock, waits for nothing and asks nothing, so it has no tables.

## Reproducing test

All in `cmd/apron-tui/serverscmd_test.go`, through `run`, with a home
directory of their own. Each fails at the brief commit, as there is no such
command:

```
serverscmd_test.go:106: code 2, stdout "", stderr "apron-tui: unknown command servers
```

- `TestServersPrintsList`: four entries, two of them one server in two
  spellings; a token account with a passkey, none, and a guest without a
  token; an address with a query. The whole of stdout is compared.
- `TestServersPrintsOne`: one block, no blank line around it.
- `TestServersNone`: no `servers.toml`.
- `TestServersProblemsGoOn`: an account file cut short, an address with a
  user name, password and query, an entry with no address, then a good
  server, which must still print.
- `TestServersIgnoresBrokenSettings`: a `config.toml` that does not parse
  beside a good `servers.toml`. It is real only while `config.Load` fails on
  that file: the builder checks that in the test.
- `TestServersUnreadableList`: a `servers.toml` that does not parse.
- `TestServersHelp`, `TestServersArgument`.

The builder may tighten them, never weaken them.

## Intended behavior

The output, for a server with an account, one without, one whose account
does not read, and an entry that is no address:

```text
wss://chat.example/ws
  account  token, @alice
  files    ~/.local/state/apron-tui/servers/<key>
  logs     ~/.local/state/apron-tui/logs/<key>

wss://other.example/
  account  none stored

wss://third.example/ws
  account  can't be read: <reason>
  files    ~/.local/state/apron-tui/servers/<key>

servers.toml: an entry has no address
```

- **F1** `apron-tui servers` prints on stdout one block per entry of
  `servers.toml`, in file order, a blank line between two blocks. An address
  listed twice, in any spelling (`addr.Normalize`), prints once, at its
  first place. The first line is the normalized address without its query
  (`addrLabel`) (user, 2026-12-28).
- **F2** `account` is the stored scheme and `user_id`, never the token:
  `token, @alice` (a passkey sign-in stores a token, so it shows so too);
  `guest, new each connection, last @guest_1` for a guest without a token;
  `none stored` when nothing is stored (user, 2026-12-28). A file that names
  another address counts as none stored, as sign-in takes it. With no
  `user_id` stored yet, the part that names it is left out: `token`, or
  `guest, new each connection`. One with nothing visible shows as `@?`, as
  in the panel (planner, 2026-12-28).
- **F3** `files` is the server's state directory and `logs` its log
  directory (`persist.ServerDir`, `persist.LogDir`), with `~` for the home
  directory, each row only when that directory exists (user, 2026-12-28).
  A row is left out only for a path that is not there: one that can't be
  looked at, or has an unsafe mode, still shows (planner, 2026-12-28).
- **F4** An account that can't be read (invalid, newer, unsafe, too large,
  not a regular file, or in an unsafe directory) shows as `can't be read:
  <reason>`, the reason being `readAccount`'s error, and the other servers
  still print (user, 2026-12-28).
- **F5** An entry that is no valid address is one line in its place, a
  block of its own: `badEntry`'s problem text, which hides a user name,
  password and query, or `servers.toml: an entry has no address` (user,
  2026-12-28). Each bad entry has its line, two alike too (planner,
  2026-12-28).
- **F6** `config.toml` is not read: one that is broken or unsafe changes
  nothing here (user, 2026-12-28).
- **F7** A `servers.toml` that can't be read (invalid, unsafe, newer), or a
  config directory another user may write, prints nothing on stdout and one
  line on stderr, `servers: <error>`, with status 1 (user, 2026-12-28). So
  does a config or state directory that can't be named (no home directory)
  (planner, 2026-12-28). For a file that does not parse, or holds a key or
  a value that does not belong there, the parser's words are left out, as
  they can quote an address with its query: the line is `servers: <path>
  is not a valid server list`, with the kind of mistake and the line number
  when they are known (planner, 2026-12-28).
- **F8** No server listed (no file, no directory, or no entry) prints
  `no servers yet: apron-tui login <address> adds one` on stderr, nothing on
  stdout, status 0 (user, 2026-12-28). A `servers.toml`, or a directory
  above it, that is a link to a missing target is F7 and not this: one
  line that names the link and its target, status 1, since `login` could
  not add a server there (planner, 2026-12-28).
- **F9** Status 0 when all was read; 1 after an F4 or F5 line, with the
  whole list printed, and for F7; 2 for wrong usage: an unknown flag, or
  an argument, `servers: unexpected argument <arg>` (user, 2026-12-28).
  An argument that holds a query, a user name or a password prints without
  them, as an entry of the file does (`entryShown`); it also prints without
  what follows a `#`, where a pasted sign-in or invite link has its token.
  A list that could not
  be written (a full disk) is status 1, with `servers: output failed:
  <error>` on stderr (planner, 2026-12-28).
- **F10** The only flag is `--help`: status 0, on stderr, first line
  `usage: apron-tui servers`. It says what is printed, that nothing is
  connected to or changed, and that a stored token may no longer work,
  which only connecting tells. `apron-tui --help` lists the command (user,
  2026-12-28).
- **F11** The command makes no connection, creates and changes no file or
  directory, and takes no lock.
- **F12** Every string from a file (address, `user_id`, error) goes through
  `sanitize` and `internal/out`; no token is ever printed.

## Code

- `cmd/apron-tui/serverscmd.go` (new): the command, with an env for what it
  needs from outside, as `configcmd.go`; `main.go`: the case and the usage
  line. Reuse `readAccount`, `addrLabel`, `badEntry`, `tilde`.
- `internal/config/config.go`: a function that reads `servers.toml` alone,
  with the directory check that `Load` makes; `Load` uses the same code.
- Docs: `docs/COMMANDS.md` (the table, a section, and the list of commands
  that hide an address's query); `docs/CONFIGURATION.md` "Files" says that
  this command prints each server's folders; `docs/DESIGN.md` §8.13 and its
  layout where commands are listed.
- `docs/BACKLOG.md`: the entry removed.
- Tests: the reproducing tests, and those the checklist names.
- No NOTES.md change: the command speaks no protocol.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The eight reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Blocks in file order, one per server in two spellings, blank line between two, the query never shown | F1 | test TestServersPrintsList; test TestServersPrintsOne |
| C3 | The account texts: token, passkey as token, guest without a token, none; also a file that names another address, no `user_id`, and an invisible one | F2 | test |
| C4 | `files` and `logs` each left out when the directory is missing, shown when it is there, also with an unsafe mode; `~` for home, the whole path outside it (`$XDG_STATE_HOME`) | F3 | test |
| C5 | An invalid, a newer and an unsafe (0644) account file, and an unsafe server directory, each say why in `account`; a server after them still prints; status 1 | F4; F9 | test |
| C6 | Bad entries in their places, no user name, password or query shown; two alike give two lines; status 1 | F5; F9 | test |
| C7 | A `config.toml` that `config.Load` refuses (asserted in the test) changes nothing | F6 | test TestServersIgnoresBrokenSettings |
| C8 | An invalid, an unsafe and a newer `servers.toml`, and an unsafe config directory: one `servers:` line, no stdout, status 1; no home directory too; no text of the file in the line, which names an unknown key or a wrong type as such | F7 | test |
| C9 | No file, no directory and an empty file each print the F8 line, status 0; a link to a missing target at `servers.toml`, its directory, and the parent of that (`~/.config`) each print the F7 line, status 1 | F8 | test |
| C10 | An argument and an unknown flag are status 2, and an argument's query, user name, password and what follows a `#` are not printed; a list that can't be written is status 1; `--help` is 0 and says that a stored token may no longer work; the top usage lists the command | F9; F10 | test |
| C11 | A run changes nothing under the home directory: the tree (names, modes, contents) is the same before and after, and no missing directory is made | F11 | test |
| C12 | Hostile data: a `user_id` and an address with ESC, C1 and bidi controls print none of them; no output of any test holds the token | F12 | test |
| C13 | `config.Load` behaves as before; its tests pass unchanged | F6 | test |
| C14 | docs/COMMANDS.md has the table row and the section, with the output, the statuses, and what the command can't tell; docs/CONFIGURATION.md points to it | F10 | readme |
| C15 | DESIGN §8.13 says the command is built, citing this brief, in place of the pointer to BACKLOG | F1 | design |
| C16 | The BACKLOG entry is removed (`check_brief.py --closed`) | Symptom | test |
| C17 | By hand, in a rex shell pane, with the user's own servers: `apron-tui servers; echo $?` lists them and prints 0, and `ls` on a printed `files` path works as printed | F1; F3 | by-hand |

## Out of scope

- `--json`, an address argument, and connecting (`apron-tui check` does).
- Accounts and folders left by a server no longer in `servers.toml`.
- The UI's panel, which does not change: nothing in `internal/ui` or
  `internal/preview` does.
- `check`, `tail` and `logout` still read `config.toml` and stop on a
  broken one.

## Stop and ask

- The project instructions' list of commands: the user changes it, not you.
- If an existing `config` test would have to change to split `Load`: leave
  the split, and return the question.
- If a file error's text could show a token or an address's query: leave
  that error out of the output and return the case.

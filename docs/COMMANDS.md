# Commands

Every command except the chat UI itself, which is in [GUIDE.md](GUIDE.md).
Each also answers `--help`. `apron-tui --version` prints the version, with the
commit when you built it with `go build` in a git checkout;
[the help](GUIDE.md#help) shows it too.

| Command | What it does |
|---|---|
| [`apron-tui`](GUIDE.md) | Opens the chat UI. |
| [`apron-tui login`](#apron-tui-login) | Signs in to a server and stores the account. |
| [`apron-tui tail`](#apron-tui-tail) | Prints a server's live messages, one line each, or as JSON. |
| [`apron-tui logout`](#apron-tui-logout) | Removes the stored account and local state of a server. |
| [`apron-tui check`](#apron-tui-check) | Shows a server's protocol version and capabilities, without signing in. |
| [`apron-tui servers`](#apron-tui-servers) | Lists the servers set up on this machine, with their accounts and folders, without connecting. |
| [`apron-tui keys`](#apron-tui-keys) | Shows what your terminal sends for keys, pastes and the mouse. |
| [`apron-tui config init`](#apron-tui-config) | Creates a `config.toml` that lists every setting, commented out. |

The commands you type inside the chat UI, such as `/join`, are in
[GUIDE.md](GUIDE.md#commands). With a draft in the input, press `Esc`, then
`/`, to run one and keep the draft; while you reply, `Shift+↑`, then `/`, since
`Esc` would cancel the reply. In the list of commands one `Enter` runs
`/keys`, `/help`, `/prefs`, `/log`, `/mouse`, `/reconnect`, `/refresh`,
`/unmute`, `/read`, `/read all`, `/members` and `/notify test`; on another
command it only puts the name in.

## Server addresses

An address is a WebSocket URL such as `wss://chat.example/ws`. A bare host name
means `wss://<host>/`, so a server whose chat endpoint has a path needs it:
`chat.example/ws`. `ws://` (no encryption) works only for a server on this
machine (`localhost`, `127.0.0.1`, `::1`). Anything else, a server on your LAN
included, should use `wss://`. A `ws://` address of another machine is an
insecure connection: the token and every message cross the network in
clear text. `login`, `tail`, and `check` ask first, every time (the UI
asks in its status bar:
[Insecure servers](GUIDE.md#insecure-servers)):

```text
ws:// to another machine is not encrypted: your token and every message cross the network in clear text.
Insecure connection to ws://192.168.1.10:8080/. Do you wish to continue? [y/N]
```

Type `y` (or `yes`) and Enter to connect; Enter alone, or anything else, is
no. What you typed before the question is not taken as the answer. The
answer is never saved. Without a terminal to ask on (stdin and stderr), the
answer is no. `--insecure` answers yes ahead of time, for development.

An address may carry a secret in its query (`wss://chat.example/ws?key=…`).
`login`, `tail`, `logout`, `check` and `servers` print an address without
its query, and so do the UI's own lines. A command printed for you to copy
shows `?…` in its place, and the first one in a run is followed by `(the
address's query is hidden: type it in place of ?…)`. In the UI the note shows in
each sign-in's pane, and in the status bar beside the command. What is
stored and what is dialed keep the whole address.

These errors leave out the secrets of an address or a link too:

- **An argument that a command does not take**, an address that `check`
  refuses, and a command that `apron-tui` does not know. Each is named
  without its query, with `…@` in place of a user name or password, and
  without a `#` and what follows it, where a sign-in or invite link has its
  token. It is `(address hidden)` when it can't be told where a user name or
  password ends, or when nothing is left to show. It may be so too when its
  query holds an `@` or a character that no address may hold. A user name or
  password that itself holds a `/` and then a `?` can't be told from a path
  and a query, so its start may show. An argument with no `?`, `@` or `#` is
  named as typed, and so is one of `tail` that starts with `#`, a room's
  name. An empty one, or one of only blanks, is named `""`.
- **An entry of `servers.toml` that is not a valid address**, in `check`,
  `servers` and the UI's reason why it is not connected. It shows the same
  way, but for these. The `#` stays, with `…` for what follows it
  (`https://chat.example/login#…`), or alone when nothing does. An entry
  without `wss://` or another scheme shows with `wss://`. One with nothing
  left but a scheme shows as `(no address)`: only a query, `ann:pw@` or
  `wss://`. The UI's name for the server, in the sidebar, the pane and the
  status bar, is only the host and path when the shown entry reads as a URL
  (`chat.example/login`).
- **A `servers.toml` that does not parse**, or holds an unknown key or a
  value of the wrong type. The error never holds the file's text. It gives
  the path, and which of the last two it is or, for a syntax mistake, the
  line where reading stopped, which may be after the mistake.

Other errors may still quote what they refuse, such as the value of a flag
(`--callback-port wss://…`) or a mistake in `config.toml`, neither of which
is a place for an address.

## `apron-tui login`

```text
apron-tui login [flags] [<address>]
```

Signs in, stores the account, and adds the server to `servers.toml` (the
lines it prints show the address without its query, see
[Server addresses](#server-addresses)). After
that, `apron-tui tail <address>` signs in on its own. `login` signs in with a
passkey (or with the server's own sign-in page, for a server that offers
`external` sign-in), as a guest, or with a token:

- With `--guest`, `--token-stdin`, or `--token`, it signs in that way.
- Otherwise, when the server offers more than one of them and stdin is a
  terminal, it asks:

  ```text
  Sign in with: [p] passkey  [e] sign-in page  [g] guest  [t] token
  Enter = passkey >
  ```

  Only what the server offers is listed. Without a terminal `login` takes
  the passkey, or else the server's sign-in page, or a guest, in that
  order; a token then needs `--token-stdin`, `--token`, or `$APRON_TOKEN`.
- A token is asked for without showing it (`Token (not shown) >`), and may
  be pasted. Without a terminal, `--token-stdin` reads it from the first
  line of stdin. `$APRON_TOKEN` is used when no flag is given (and not with
  `--register`).
- A guest without a token is stored as a guest: each later run signs in as
  a **new** guest, because a guest has no way back into its account. When
  the server gives a guest a token, `login` says that the token is the only
  way back, and how to add a passkey (after a token sign-in, it says that it
  may be).

### With a passkey

The passkey ceremony runs in a browser, which is usually not on the machine
that runs apron-tui. So `login` prints a link, and you finish in three steps:

1. Open the link in a browser on any device: the phone, or the Mac. If your
   terminal passes OSC 52, the link is already on your clipboard.
2. Sign in there. The browser then goes to `http://127.0.0.1:<port>/callback`
   and shows an error like "This site can't be reached". **That is
   expected**: the browser is not on the machine that waits for it.
3. Copy the whole address from the browser's address bar and paste it into
   `login`. On an iPhone the bar shows only `127.0.0.1`: tap the bar once to
   see the whole address, then Select All and Copy (or use Share, then Copy).

`login` accepts the whole address, the address without `http://`, or only the
part from `?code=` on. Line breaks and spaces that the terminal or the phone
put into the paste do not matter. If you paste the wrong thing, it says what
is wrong and waits for another paste. After 10 minutes, or after a paste from
an older attempt, Enter starts a new attempt with a new link. Ctrl+C, Ctrl+D,
or Esc cancels.

When the browser is on the same machine (a desktop with a display, or a Mac
outside SSH), `login` starts it, and the redirect reaches `login` by itself.
Over SSH you can make that happen too, with a port forward:

```sh
ssh -L 41234:127.0.0.1:41234 pi        # on the machine with the browser
./apron-tui login --callback-port 41234 chat.example/ws   # on the Pi
```

`login` does not use `$BROWSER`, which may open pages on another device that
the redirect would not come back from: it starts the system's opener (`open`,
`xdg-open`) or nothing. `xdg-open` has rules of its own, and may read
`$BROWSER` itself where it finds no desktop environment.

Logging in as another user than the one stored for the server asks before it
replaces that account (`--replace` replaces without asking, and is needed
without a terminal; `login` says so before it prints the link). An account
file that cannot be read (invalid, too large, or unsafe: mode, owner, a
symlink, or not a regular file, such as a named pipe) is treated the
same way: `--replace`, or a yes to the question, writes over it (a
directory in its place is refused either way). Without either,
`apron-tui logout <server>` removes it. A file written by a newer
apron-tui is never written over, and `login --register`, which adds a passkey
to the stored account, refuses a file that cannot be read even with
`--replace`: `apron-tui logout <server>` removes it.

`--register` makes a new account with a passkey, on a server that offers
passkeys. With an account stored, it adds a passkey to that account instead:
`login` signs in with the stored token first, then registers the passkey on
that connection, so a guest or token account gets a way back. Some servers
(apron-go) add a passkey to an account that has one only after a sign-in
with one of its passkeys: `login` then prints two links, first to sign in
with a passkey you have, then to make the new one. It knows to do this
when it signed in to the account with a passkey before; otherwise the
server says so after the first link, and your browser may keep an unused
passkey from that attempt, which you can delete.

| Flag | Effect |
|---|---|
| `--callback-port <port>` | Listen for the redirect on this port of 127.0.0.1 (default: any free port). If the port is taken, `login` stops. |
| `--no-browser` | Never start a browser. |
| `--guest` | Sign in as a new guest. |
| `--token-stdin` | Sign in with a token: asked for without showing it, or read from stdin without a terminal. |
| `--token <token>` | Sign in with this token. Other processes can see it (`ps`): prefer `--token-stdin`. |
| `--register` | Make a new account with a passkey, or add a passkey to the stored account. |
| `--replace` | Replace a stored account of another user without asking. |
| `--name <name>` | The display name to ask for when a new account is made (passkey or guest). |
| `--debug` | Log every frame to the server's `debug.log` (login prints where), with tokens, codes, and the sign-in state redacted. A token, code or other secret can remain when the server sends it in an unusual form or under another name: read the log before you share it. |
| `--insecure` | As for `tail`. |

Exit status: 0 when the account is stored; 1 when the sign-in is cancelled or
fails, nothing could be stored, or you answer no to an insecure connection;
2 for a usage error, or an insecure connection without a terminal to ask on.

## `apron-tui tail`

```text
apron-tui tail [flags] [<address>] ['#room']
```

Prints each new, edited, moved, or deleted message as one line, until Ctrl-C:

```text
14:02 #general <ada> text of the message [upload: report.pdf]
14:03 #general <ada> new text (edited)
14:04 #general <bob> (deleted)
14:05 #general * a notice from the server
14:06 #general <bot> build log [append: make] (updated)
```

A notice has `*` instead of a name. `(updated)` marks a later version of a
message that has an upload, append, or terminal embed. Status lines (the
server, who you are signed in as, `live`, errors) go to stderr, so stdout holds
only these lines; for scripts, `--json` is easier to parse. They show the
address without its query ([Server addresses](#server-addresses)).

### Signing in

By default `tail` signs in with the account stored for the server. To store
one, run `apron-tui login` (above). Or sign in once with a token and `--save`:

```sh
./apron-tui tail --token-stdin --save chat.example/ws
```

It prompts `Token (not shown) >` (as `login` does); paste the token and press
Return. A paste that wraps is one token, and `Ctrl+C` cancels (`tail:
cancelled`, exit 1). Where the token comes from depends on the server. On the
public demo (`server.apron.chat`) and on apron-go, sign in with your passkey
in the web client and send `/invite-device <name>` in a room, with any name
for this device, such as `/invite-device pi`. Keep the token secret: it signs
in as you.

After that, `./apron-tui tail chat.example/ws` signs in on its own.

For one run, without storing anything:

| Flag | Signs in with |
|---|---|
| `--token-stdin` | a token read from stdin: a prompt on a terminal, or `< token.txt` (the file holds a secret: keep it mode 0600, and delete it after `--save`) |
| `--token <t>` | a token on the command line: other processes can see it, and it lands in your shell history. Prefer `--token-stdin`. |
| `$APRON_TOKEN` | a token from the environment, when none of `--token`, `--token-stdin`, and `--guest` is given. It is then used instead of the stored account, and `tail` says so. An `export APRON_TOKEN=…` typed at the prompt lands in your shell history too. |
| `--guest` | a new guest identity, on a server that allows guests |

Add `--save` to any of them to store the account for later runs and add the
server to `servers.toml`. `--save` does not replace an account of another
user stored for that server unless you add `--replace`; a stored guest without
a token (one that can never sign in again) is replaced without it. `--save`
also stops, before it connects, at an account file that cannot be read (not a
valid account file, not mode 0600, another owner's, a link, not a regular
file such as a named pipe, or too large);
`--replace` writes over it. A directory in its place is refused either way,
and a file written by a newer apron-tui is never written over.

### Other flags

| Flag | Effect |
|---|---|
| `'#room'` or `--room <room>` | Print only one room, by id or title. Quote `'#room'`: an unquoted `#` starts a shell comment. A title no joined room has prints once you join it, on a server with a room list; if you later leave the room matched by its title (or a reconnect signs you in as a new guest), tail matches the title again. On a server without a room list, or one that refuses to send it, name the room by its id. An empty name is refused. |
| `--name <name>` | The display name to ask for. |
| `--json` | One JSON object per change, for scripts. |
| `--resume[=name]` | Start each room where the last `--resume` run stopped, and save where this one is as it goes. See below. |
| `--debug` | Log every frame to the server's `debug.log` (tail prints where), with tokens redacted, and how each connection ended (close code, error, time since the last frame). Message text is included. A token, code or other secret can remain when the server sends it in an unusual form or under another name: read the log before you share it. |
| `--insecure` | For development: connect `ws://` to a server not on this machine without asking (see [Server addresses](#server-addresses)). Nothing is encrypted: the token and every message cross the network in clear text. It never turns off certificate checks for `wss://`. |

When the connection drops, `tail` reconnects by itself and says so on stderr
(`tail: reconnecting in 4s at 14:31:35: connection lost (reset)`), waiting
longer after each failure, up to a minute. After a server restart it
reconnects within two seconds. Once live again, it prints what was sent while
it was disconnected (in threads too), oldest first, then the new messages; a
message edited several times meanwhile prints once, as it is now. If the
server cannot send what was missed, `tail` says so on stderr and tries again
at the next reconnect. On a server that refuses to send its room list, what was
missed is not loaded, and `tail` says so after each reconnect. If the server
asks it to wait, the new messages keep printing and the missed ones follow when
the wait is over. A server without history cannot send it: `tail` says that
those messages are lost.
Before the first sign-in, an address that can never work (a bad certificate,
not an Apron server) ends it instead.

`tail` starts at the present: it prints messages sent after it started, not
the room's history.

With `--resume`, `tail` saves where it is in each room, and the next run with
`--resume` starts there: what was sent in between prints first, oldest first,
then the new messages. No message is skipped across a stop, a crash, or a
power cut; the last few that printed before it (up to two seconds' worth) may
print again. A room it has no position for yet prints from now, and says so.
Three exceptions. On a server that refuses to send its room list, no room starts
from a saved position: every room prints from now, and `tail` says so. No new
position is saved there either, so a later run that gets the list starts from
the older ones, and what this run printed in those rooms prints again. On an
account with more joined rooms than the room limit (5,000), the rooms that have
a saved position keep their rows ahead of the others, run after run, so they
resume as any room does. A room past the limit with no position prints new
messages live only, not what was sent in between, and saves nothing; name it
with `'#room'` to resume it from then on. A room that has a position and still
gets no row (a thread whose parent you left, a position saved by a `'#room'` run
past the limit, a lowered limit) waits: it prints nothing and keeps its
position, `tail` says how many wait, and `'#room'` prints all it missed, once.
Only a message moved into a waiting room from another room can print twice. And
the positions file stays within 4 MiB. When very long room or user ids would
take it past that, what is saved for user ids other than the one signed in goes
first, without a warning; if that is another account you use with the same
`--resume` name, the rooms it loses (longest ids first) print from now on its
next run (give each account its own name to avoid that). Then, if that is not
enough, your rooms with the longest ids lose their positions, and `tail` warns
once with their count; on the next run they print from now, so what was sent to
them in between is skipped. A file already over 4 MiB is replaced, and every
room prints from now; `tail` leaves it as it is when a newer apron-tui wrote it,
or while another `tail` with the same `--resume` name runs. A save that cannot
fit at all is not written, and `tail` warns that it could not save the
positions.

- `--resume=name` keeps a separate set of positions, for example one per
  machine or per script (letters, digits, `_` and `-`, up to 32). Write it
  with `=`: in `--resume name`, `name` is read as the server address.
- With `'#room'`, only that room's position is saved; the other rooms keep
  theirs for a run that prints them (unless the 4 MiB limit above drops
  them).
- It works with the stored account and with `--token`, `--token-stdin`, or
  `$APRON_TOKEN` (the file holds positions, never the token). With
  `--guest` it needs `--save`: an unsaved guest is someone new each run.
  A server that gives guests no token makes every run a new guest even
  with `--save`; `tail` says so and saves nothing.
- Two `tail --resume` with the same name on the same server: the second
  one saves nothing, and says so. It starts from the saved positions,
  unless the file was written by a newer apron-tui or is ignored (it is
  not a positions file of this server, or is over 4 MiB): then it prints
  from now. A file that cannot be read ends it.

Exit status: 0 after Ctrl-C; 1 when the server signs you out, sign-in fails,
the address can never work, a config or state file is refused, or you answer
no to an insecure connection; 2 when the command cannot start: a usage error,
an address that is refused (an insecure connection without a terminal to ask
on included), no account stored for the server, or a `'#room'` title that
several joined rooms have. tail also exits 2 later, when a title it has not
matched yet (at the start, or after the matched room left the room list) first
comes in a room list that has several rooms with it (after a join, a rename, a
reconnect or a new listing); while one room has the title, another room with
it changes nothing.

### Examples

```sh
# The public demo, as a guest
./apron-tui tail --guest server.apron.chat

# One room of your server, with the stored account
./apron-tui tail chat.example/ws '#general'

# Without an address: the one server in servers.toml
./apron-tui tail

# Pick up where the last --resume run stopped
./apron-tui tail --resume chat.example/ws
```

## `apron-tui logout`

```text
apron-tui logout [--yes] [<address>]
```

Removes the stored account (and its token), the local state of the server,
and its entry in `servers.toml`. It is local only: the server is not told, and
the token stays valid there. To end it, use what the server offers. On apron-go
a device token does not expire; sending `/invite-device <name>` again, with
the same name, replaces it. That does not remove a passkey or session that
someone added while signed in with the old token. When only local state was
stored (as `tail --token-stdin --resume` leaves it), it says that no account
or token was stored; it says neither this nor the following when it went past
another process's sign-in (below), which may have saved a token: then it
names the token. For a guest account stored without a token, it says that no
token was stored. When it removes the token but cannot remove the rest of the
state, it prints the token lines, then the error, and keeps the server in
`servers.toml`; run it again once the error is fixed. When the rest cannot
be removed and there was no token (only local state, or a guest account
without a token), it prints the error alone; the guest account may be gone
already. Its lines show the address without its query
([Server addresses](#server-addresses)).

While another apron-tui process is signing in to that server, `logout` asks
first (`y` or `yes`, then Return; `Ctrl+C` cancels). Unless stdin and stderr are
both terminals it does not ask: it exits 1 and removes nothing. `--yes` goes on
without asking.

Exit status: 0 when something was removed, or for `--help`; 1 when
nothing is stored for the server, when another process is signing in
and logout does not go on, when servers.toml could not be changed, or
on another error; 2 for a usage error (a bad flag or address, an extra
argument, or no address when servers.toml lists none or several).

## `apron-tui check`

```text
apron-tui check [--insecure] [<address> ...]
```

Connects to each server without signing in, prints what the server says
about itself when you connect, and disconnects. It sends no token and
stores nothing, so it works for a server you have no account on:

```text
$ apron-tui check chat.example/ws
wss://chat.example/ws
  title         Example Chat
  protocol      Apron v11
  software      apron-go/11
  sign-in       webauthn, token
  sign-up       guest
  capabilities  edit, history, reactions, rooms
```

- `protocol` is the version of the Apron protocol that the server speaks.
  apron-tui speaks v10 and v11; for another version the line says so, and
  the other commands still try.
- `software` is what the server says it runs, when it says.
- `sign-in` and `sign-up` are the ways to sign in and to make an account,
  in the server's order of preference.
  `sign-up` is left out when it would show the same as `sign-in`;
  when `sign-in` shows nothing, a sign-up list the server sent that
  shows nothing too says `(none)`.
- `capabilities` are the features the server offers (spec section 4), in
  alphabetical order so that two servers are easy to compare.

A long `sign-in`, `sign-up` or `capabilities` list goes on over several
lines, the label on the first only. An item with a comma, a `"` or a
backslash in it, or one named `(none)`, is shown in quotes, its `"`
and backslashes escaped, so it cannot pass for two, nor two items for
one, nor a list of one for an empty list. Look-alike characters (such
as curly quotes) are not caught.

Without an address, every server in `servers.toml` is checked, with a blank
line between them; two spellings of one address are checked once, and an entry
that is not a valid address is reported and skipped. An address is printed
without its query (`?...`), which may carry a secret. An entry that is not a
valid address is printed as the UI shows it, with `#…` for a `#` and what
follows it; [Server addresses](#server-addresses) has the whole rule, and
how an address given that is refused is named. A server that cannot be
reached, or that is not an Apron server, is reported on stderr, and the next
one is checked. The exit code is 0 when every server answered; 1 when one
could not be reached, or you said no to an insecure address; and 2 for a usage
error, or an insecure address with no terminal to ask on (see [Server
addresses](#server-addresses)).

## `apron-tui servers`

```text
apron-tui servers
```

Lists the servers in `servers.toml` from the files on this machine. It
connects to nothing and creates or changes nothing, so it works over SSH,
and also when `config.toml` is broken and the UI does not start: this
command does not read it.

```text
$ apron-tui servers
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

Each entry is one block, in the order of the file; two spellings of one
address are listed once. The address is printed without its query
([Server addresses](#server-addresses)), so two servers whose addresses
differ only in the query have the same first line.

- `account` is the sign-in scheme and the `user_id` of the stored account,
  never its token: `token, @alice` (a passkey sign-in stores a token, so
  it shows so too), `guest, new each connection, last @guest_1` for a
  guest without a token, or `none stored`. Before a `user_id` is stored,
  that part is left out. An account file that can't be read says why.
- `files` is the directory of the server's state and `logs` that of its
  logs, each only when it is there.
- An entry that is not a valid address is one line, `servers.toml:`, the
  entry and what is wrong with it. The entry is shown without its secrets,
  with `#…` for a `#` and what follows it
  ([Server addresses](#server-addresses)). An empty entry is
  `servers.toml: an entry has no address`.

The command can't tell whether a stored token still works: only
connecting tells. What a server says about itself is
[`apron-tui check`](#apron-tui-check).

With no server listed, it says so on stderr and prints nothing on stdout.
When `servers.toml` can't be read, it prints one `servers:` line on stderr
and no list; so it does when the file, or any directory above it, is a link
whose target is missing. For a file that is not a valid server list, that
line gives the path and either the line where reading stopped, for a syntax
mistake (it may be after the mistake), or that the file holds an unknown key
or a value of the wrong type. It quotes none of the file's text, which may
hold a secret.

The command takes no argument. One that you give is named in the error
without its secrets ([Server addresses](#server-addresses)).

Exit status: 0 when all was read, no server listed included, and for
`--help`; 1 when an account or an entry could not be read (the whole list is
still printed), when `servers.toml` or the directories could not, or when
the list could not be written (a full disk); 2 for a usage error.

## `apron-tui keys`

```text
apron-tui keys [--record <file> [--name <terminal>] [--skip <ids>]]
```

Shows what your terminal sends, so you can check a terminal, rex on the
phone, or a multiplexer before you rely on a key binding. It takes the whole
screen and lists each event as it arrives:

- keys, with their modifiers (`key alt+x`, `key shift+enter`, `key f1`);
  letters typed together show as one `text "..."` line;
- pastes, with their length, line breaks, and the start of the first line
  (bracketed paste only: without it a paste arrives as typed text);
- mouse clicks, drags, and wheel events (a swipe on the phone may arrive as
  wheel events), with repeats counted on one line;
- focus in and out, when you switch to another app or window and back;
- the keyboard enhancements the terminal granted.

Each line starts with the time since the previous event (`+21ms`). The summary
counts how often text and its Return came in one write, as a phone keyboard
sends a composed word. The header
shows which bytes Return sent: `CR (\r)`, `LF (\n)`, or `CR LF`.
Without bracketed paste, each line break of a paste counts there too. When
only `LF` arrived, the summary says so: if that was Return, this terminal
needs `return_key = "lf"` ([Settings](CONFIGURATION.md#settings)).

In this screen `Ctrl+Y` turns mouse capture off and on (with it off, you can
select text in the terminal); in apron-tui itself that is `/mouse`. `Ctrl+C`
ends it and prints a summary of what arrived and what did not. It needs a
terminal on stdin and stdout and touches no server or file.

### Recording a terminal

`--record <file>` asks for about 65 keys, one at a time, and saves what the
terminal sent for each to `<file>`, which must not exist yet. The recordings
in `internal/ui/testdata/terminals/` are tested in CI and listed in
[TERMINALS.md](TERMINALS.md), which also says how to add one.

- The terminal's name comes from `$TERM_PROGRAM` and `$TERM_PROGRAM_VERSION`,
  and the screen shows it; `--name` sets it when those are not set
  (LXTerminal) or name the outer terminal of a multiplexer.
- `--skip paste,wheel,click` leaves out steps that cannot be done.
- A key that does nothing for 15 seconds is saved as missing. Ctrl+C quits
  without saving, except at the step that asks for it.
- Ctrl+B undoes the latest input (the current step, or else the one
  before). At the end, a review lists the steps that did not arrive as
  expected: Enter records the marked ones again, `s` saves as it is.
- A paste is saved as x's, never its text.

## `apron-tui config`

```text
apron-tui config init
```

Creates `config.toml` in the config directory (`~/.config/apron-tui`, or
`$XDG_CONFIG_HOME/apron-tui`) with every setting commented out, each with
its default and what it does, so that it sets nothing until you change one:
remove the `# ` before it and edit the value. Its header names the
apron-tui that wrote it; a later version may know more
settings, and `F2` in it lists them all. The file is created with mode
0600, the directory with 0700 when it is missing.

A `config.toml` that is there is never changed. `config init` exits with
status 0 when it created the file, 1 when it wrote nothing (it says why: a
file is there, a link to a missing file, or a directory other users can
write), and 2 for a usage error. In the UI, `e` in the Preferences creates the
same file when there is none.

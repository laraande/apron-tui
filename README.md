# apron-tui

A terminal client for the [Apron](https://github.com/shazow/apron) chat
protocol, written in Go. It is built to run inside a terminal multiplexer
(such as rex) on a headless machine, viewed from a phone or another computer.

**Status: early.** The full-screen chat UI is not there yet. What works today:

| Command | What it does |
|---|---|
| `apron-tui tail` | Signs in and prints the live messages of a server, one line each. |
| `apron-tui logout` | Removes the stored account and local state of a server. |

Coming next: `apron-tui login` (sign in with a passkey), then the UI. The plan
is in [docs/DESIGN.md](docs/DESIGN.md) §12.

## Build

Go (the version in `go.mod`) and the spec submodule:

```sh
git submodule update --init
go build -o apron-tui ./cmd/apron-tui
./apron-tui --help
```

For a Raspberry Pi (64-bit): `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/apron-tui`.

## Server addresses

An address is a WebSocket URL such as `wss://chat.example/ws`. A bare host name
means `wss://<host>/`, so a server whose chat endpoint has a path needs it:
`chat.example/ws`. `ws://` (no encryption) works only for a server on this
machine (`localhost`, `127.0.0.1`, `::1`). Anything else, a server on your LAN
included, needs `wss://`, or `--insecure`, which sends the token and every
message in clear text.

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
only these lines; for scripts, `--json` is easier to parse.

### Signing in

By default `tail` signs in with the account stored for the server. To store
one, sign in once with a token and `--save`:

```sh
./apron-tui tail --token-stdin --save chat.example/ws
```

It prompts `token (not shown):`; paste the token and press Return. Where the
token comes from depends on the server. On the public demo
(`server.apron.chat`) and on apron-go, sign in with your passkey in the web
client and send `/invite-device <name>` in a room, with any name for this
device, such as `/invite-device pi`. Keep the token secret: it signs in as you.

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
user stored for that server unless you add `--replace`.

### Other flags

| Flag | Effect |
|---|---|
| `'#room'` or `--room <room>` | Print only one room, by id or title. Quote `'#room'`: an unquoted `#` starts a shell comment. |
| `--name <name>` | The display name to ask for. |
| `--json` | One JSON object per change, for scripts. |
| `--debug` | Log every frame to `debug.log`, with tokens redacted. Message text is included. |
| `--insecure` | Allow `ws://` to a server not on this machine. Nothing is encrypted: the token and every message cross the network in clear text. It never turns off certificate checks for `wss://`. |

Exit status: 0 after Ctrl-C; 1 when the connection ends, sign-in fails, or a
config or state file is refused; 2 when the command cannot start: a usage
error, an address that is refused, no account stored for the server, or a
`'#room'` title that several rooms have.

### Examples

```sh
# The public demo, as a guest
./apron-tui tail --guest server.apron.chat

# One room of your server, with the stored account
./apron-tui tail chat.example/ws '#general'

# Without an address: the one server in servers.toml
./apron-tui tail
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
someone added while signed in with the old token.

While another apron-tui process is signing in to that server, `logout` asks
first. Without a terminal it does not ask: it exits 1 and removes nothing.
`--yes` goes on without asking.

## Files

| Path | What |
|---|---|
| `~/.config/apron-tui/servers.toml` | The server list. `tail --save` adds to it and `logout` removes from it; you may edit it (comments are not kept when the program rewrites it). |
| `~/.config/apron-tui/config.toml` | Settings (none yet). The program never writes it. |
| `~/.local/state/apron-tui/servers/<key>/account.json` | The stored account and token, mode 0600. |
| `~/.local/state/apron-tui/debug.log` | Only with `--debug`. |

`$XDG_CONFIG_HOME` and `$XDG_STATE_HOME` move these. The program refuses
config files that other users can write, and state files with any mode but
0600.

## Development

Contributor and agent instructions are in [CLAUDE.md](CLAUDE.md), the design
in [docs/DESIGN.md](docs/DESIGN.md), open spec questions in
[NOTES.md](NOTES.md), and what comes after the milestones in
[docs/BACKLOG.md](docs/BACKLOG.md). The protocol spec is the `protocol/`
submodule.

```sh
go test -race ./...
```

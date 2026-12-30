# apron-tui

**Group chat in your terminal.** Leave it running on a Raspberry Pi or a home
server, and pick up the conversation from your laptop or your phone.

![Rooms on the left, messages, a reply being typed](docs/images/chat.png)

apron-tui is a full-screen client for [Apron](https://github.com/shazow/apron),
a small, open chat protocol for self-hosted group chat. It is a single Go
binary for Linux and macOS.

## Why apron-tui

- **All the chat basics.** Rooms and threads, replies, edits, reactions,
  mentions, Markdown, unread marks, and completion for commands, rooms, people
  and emoji.
- **Made for a machine you reach remotely.** Run it in tmux, zellij or rex. You
  can sign in with a passkey even when the browser is on another device.
- **Fits a phone.** The layout adapts down to 30 columns, and taps and swipes
  work.
- **Survives bad connections.** It reconnects by itself, keeps your unsent
  messages while it runs, and fetches what you missed from servers that keep
  history.
- **Careful with what servers send.** Escape sequences and hidden control
  characters never reach your terminal, and links in messages never open by
  themselves.
- **Scriptable.** `apron-tui tail --json` prints a server's messages as they
  arrive.

<img src="docs/images/phone.png" width="300"
  alt="The same conversation at phone width, without the room list">

## Try it

There are no packaged releases yet, so build it with
[Go](https://go.dev/dl/) (the version in `go.mod`):

```sh
git clone --recurse-submodules https://github.com/laraande/apron-tui
cd apron-tui
go build -o apron-tui ./cmd/apron-tui   # or: make
```

Then look around the public demo as a guest:

```sh
./apron-tui login --guest server.apron.chat
./apron-tui
```

Guests can only read there. To post, make an account with a passkey:

```sh
./apron-tui login --register server.apron.chat
```

`login` prints a link to open in any browser, and
[says what to do next](docs/COMMANDS.md#with-a-passkey).

**Your own server:** run `./apron-tui login chat.example/ws` with its address,
or type `/add-server chat.example/ws` in the app. To host one, see
[apron-server-go](https://github.com/apron-chat/apron-server-go).

**Raspberry Pi (64-bit):** `make pi` builds `./apron-tui-linux-arm64`.
**Windows:** use the Linux build in WSL.

## The keys to know

Type and press `Enter` to send. `Esc` switches to selecting messages, where
single letters act on the selected one.

| Key | What it does |
|---|---|
| `Ctrl+O` | Find a room, or read one you haven't joined |
| `Ctrl+N` / `Ctrl+P` | Next or previous room |
| `Alt+A` | Next unread room (`n` while selecting) |
| `Ctrl+J` | New line in your message |
| `/` `#` `@` `:` | Complete a command, room, person or emoji |
| `Esc` | Select messages (`i` goes back to typing) |
| `j` / `k` | Move down or up through messages |
| `Enter` | On a message: everything you can do with it |
| `r` / `+` | Reply, react |
| `e` / `d` | Edit or delete your own message |
| `Ctrl+/` or `F1` | All the keys (`?` while selecting) |
| `F2` / `F3` | Preferences, server details |
| `Ctrl+C` | Quit |

## Status

Early, and moving fast: everyday chat works, but expect rough edges and
changes. `/upload` sends a file, with no progress or cancel yet; live terminal
embeds and custom key bindings are not there yet. [HISTORY.md](HISTORY.md)
has what's new each week, and [docs/PLAN.md](docs/PLAN.md) what comes next.

## Documentation

- [Using apron-tui](docs/GUIDE.md): every part of the chat UI, in detail
- [Keys](docs/KEYS.md): the keys, why each was chosen, and what changes next
- [Commands](docs/COMMANDS.md): `login`, `tail`, `logout`, `check`, `keys`,
  `config`, `servers`, and how server addresses work
- [Configuration](docs/CONFIGURATION.md): settings, and where files are kept

## Settings

Press `F2` in the app to see every setting. They are explained in
[docs/CONFIGURATION.md](docs/CONFIGURATION.md#settings).

## Development

Contributions are welcome: start with [CONTRIBUTING.md](CONTRIBUTING.md),
which covers finding work, [building and testing](CONTRIBUTING.md#development),
and pull requests. The design is in [docs/DESIGN.md](docs/DESIGN.md).

## License

MIT: see [LICENSE](LICENSE). The Apron protocol in `protocol/` has its own
license files. The emoji names of the `:` completion are gemoji's table,
v4.1.0 (MIT), kept in `internal/ui/gemoji/` with its notice in
`internal/ui/gemoji/LICENSE`.

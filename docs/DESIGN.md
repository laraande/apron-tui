# apron-tui design

Status: revision 3. Revision 2 followed the independent protocol, security,
and UX reviews (`docs/reviews/`) and the owner's decisions
(`docs/reviews/decisions.md`). Revision 3 follows the three verification
reports on revision 2 (`docs/reviews/verify-*.md`) and the owner's decisions
D1–D3. No code exists yet.

`apron-tui` is a terminal chat client for the Apron chat protocol, written in
Go. Its main deployment is a headless Linux box on a home network, inside the
rex multiplexer, viewed from a phone or the macOS rex app. **The browser is
never on the machine that runs apron-tui.** The keyboard may be a phone
keyboard, and keys pass through rex and often SSH.

- The spec is `protocol/PROTOCOL.md` (submodule, commit `07a5fc5`, text version
  11). It is normative. A bare "§4.3.5" refers to the spec. "D§6.4" refers to
  this document.
- Spec ambiguities and their interim choices are in `NOTES.md` ("N1", "N2", ...).
- What each review finding led to is in
  [Appendix A](#appendix-a-review-disposition). Finding IDs look like `P-B1`
  (protocol review), `S-H1` (security review), `UX-3` (UX review), and
  `V-P-1`, `V-S-1`, `V-UX-1` (the verification reports).

Contents: [1 Protocol target](#1-protocol-target) ·
[2 Packages](#2-package-layout) · [3 Runtime](#3-runtime-architecture) ·
[4 State model](#4-state-model) · [5 Connection](#5-connection-lifecycle) ·
[6 Recovery](#6-reconnect-and-recovery) · [7 Sign-in](#7-servers-and-sign-in) ·
[8 UX](#8-ux) · [9 Security](#9-security) · [10 Libraries](#10-libraries) ·
[11 Testing](#11-testing) · [12 Milestones](#12-milestones) ·
[13 Decisions](#13-decisions) · [A Review disposition](#appendix-a-review-disposition)

---

## 1. Protocol target

Target is protocol v11 (`apron-go/11` and the public demo), compatible with
v10 (aprond up to `3312b89`, and servers not yet updated). Until 2026-12-05
the target was v10; it moved when every server we use spoke v11 (NOTES.md).

| v10 → v11 change (HISTORY.md) | Effect on apron-tui |
|---|---|
| Push interface restructured (`badge` → trigger `unread`); `relay` retires; webhooks (§4.9) | None. We do not use push. |
| Byte-stream transports skip empty lines (§1) | None. We use WebSocket only. |
| Push: trigger `unread`, `read` in a payload, unregistering a whole kind (§4.9) | None. We do not use push. |
| Push: trigger `reactions`, and more records in a `"full"` webhook call (§4.9.2, §4.9.4) | None. We do not use push. |
| A request `id` can be derived from the operation; a new operation has a new `id`, also after a restart (§1.2, §2.4) | None. Ours are random (D§5.3). |
| An extension can define rules that refer to roles (§3.3.4, §5.3) | None yet. We use no such extension, so roles stay display only (D§9.9). |

`git diff protocol-v10 HEAD -- PROTOCOL.md` in the submodule confirms it:
outside §4.9, and the push text in §4's method table (`webhook`, which reaches
an account only as an HTTPS POST, §4.9.4) and §5.5, the differences are
editorial, but for the byte-stream row and the last two rows above.
`server.push` is kept undecoded (`TestServerFramePushShapesDecode` reads the
spec's push fixture and the v10 shape). Section numbers are the same in both
versions; only the titles of §4.9.2–4.9.4 changed, and we use none of them.

So one code path serves both versions. Rules that follow from this:

- `server.apron` outside {10, 11} shows a warning that a user can read, such as
  `server speaks Apron v12; some features may not work`, and the client
  continues (§3.1). v10 gets no warning, although §3.1 says a client SHOULD
  warn when `apron` differs from its own: nothing that apron-tui uses
  differs.
- A feature is used only when its capability is in the **latest** `server`
  frame (§4). Every use has a fallback, listed in D§8. A new `server` frame
  replaces the old one, and the session acts on what changed (D§5.6). The UI
  never removes content that it already shows (§3.1).
- An extension's data is read only when the extension's capability is listed
  (§4.13). For example `server.ext.settings` only with `ext:settings`.
- The client never sends `ext` (§4.13). A save leaves `ext` out, so the server
  keeps it (§4.4 "except `ext`").
- Unknown keys, unknown notifications, and unknown capabilities are ignored
  (§1). A top-level `"jsonrpc"` key is ignored too (the wire fixtures test this).

Not in scope: push (§4.9), `email` sign-in (§4.11), local WebAuthn ceremonies
(§4.10; we always use the passkey page), `iframe`/`html` embeds beyond a
fallback card, avatars (§4.8.7), WebRTC (C.1), an on-disk message cache
(D§4.6), expanding `@&role` into mentions when sending (N21).

### 1.1 Extensions

What we do with each extension of the spec (`extensions/` upstream, read at
`ce27370`, 2026-12-28). A new one gets a row here when the submodule moves.

| Extension | Where we are |
|---|---|
| `ext:command_list` | Used: the `/` popup (D§8.8). |
| `ext:settings` | `read_cursors` used (D§4.5). `read_receipts` not read: nothing here shows others' cursors. `private_rooms` not read: past the limit the server refuses. |
| `ext:media` | `origins` used for picture previews (D§8.10). `upload`'s limits are read (slice M4.2a1); `/upload` applies them (slice M4.2a4). `avatar` and `emoji` not read. |
| `ext:markdown` | Tables, strikethrough and bare links drawn (D§10.1). Spoilers and task lists: BACKLOG, "Spoilers and task lists in messages". |
| `ext:editors` | Not yet: BACKLOG, "Say who edited a shared message". |
| `ext:permissions` | Not yet: BACKLOG, "Offer only what the server lets you do" (N175). |
| `ext:limits` | Not yet: BACKLOG, "Hold back what a rate limit covers". |
| `ext:suggest_reactions` | Not yet: BACKLOG, "Suggested reactions". |
| `ext:auth_external` | Not yet: BACKLOG, "Choose between a server's ways to sign in". |
| `ext:emoji` | Not yet, a key shows as its text (D§8.5): BACKLOG, "Custom emoji". |
| `ext:bio` | Not yet: BACKLOG, "A user's bio". |
| `ext:text_reactions` (draft) | Waits for the final text: BACKLOG, "Text reactions, once the extension is final". |
| `ext:access` (draft) | Waits for the final text: BACKLOG, "Who may write in a room, once the extension is final". |
| `ext:oauth` | Not needed: it is for clients with an OAuth library and for servers. Our sign-in redeems the code on the connection (D§7.3). |
| `ext:push_filters` | Not needed: we do not use push. |

---

## 2. Package layout

Package names are unchanged from revision 1.

```text
cmd/apron-tui/               main: login, logout, tail, keys, check, config, servers, default UI; pipe is planned (M5)
cmd/apron-conform-adapter/   adapter for protocol/tests/conformance/conform_client.py (not shipped)
internal/proto/      frame types, envelope codec, request/response matching, dispatch
internal/store/      in-memory record store: replay rule, coverage segments, page validation, unread (pure, no I/O)
internal/client/     session: dial, server frame, auth, ping, reconnect, recovery, outbox; a server's image previews fetched in turn, and the pictures kept; the message with a file and its write (M4.2a2)
internal/addr/       server address helpers: normalization, loopback test, label without the query; a leaf
internal/auth/       account store (token, scheme), OAuth/PKCE sign-in helpers: URL, listener, redirect and paste parsers
internal/signin/     the sign-in flow of login and the UI: prompts, keys, the page, storing the account; cmd keeps the flags
internal/persist/    checkpoints and read cursors on disk (XDG state dir)
internal/safeopen/   opens the config and state files, a file to send and the draft's file back from the editor, and reads the first two: refuses a file that is not regular without waiting on it, caps the size; a leaf, imported by config, persist, sendfile and ui only
internal/config/     config file, server list, flags (XDG config dir); the settings table and the starter config.toml
internal/sanitize/   the only producer of screen-safe text; confusable skeleton; safe URL form
internal/out/        the only writer of server data to stdout/stderr for the CLI commands; takes sanitize.Safe and render.Line
internal/debuglog/   the --debug frame log and the UI's read-state log (reads.log): redacts secrets, escapes through sanitize, opens its private files through persist and rotates them itself; imported by cmd only (and client's tests)
internal/render/     markdown and message rendering to styled lines
internal/sendfile/   the file that `/upload` sends: opened once and checked (regular, none of apron-tui's own), its path as the system gives it, its media type (slice M4.2a1, `docs/briefs/M4.2a1.md`), whether it is a symlink and a picture by its bytes (slice M4.2b1, `docs/briefs/M4.2b1.md`), and the JPEG made of a HEIC photo by a tool of the machine (slice M4.2b4, `docs/briefs/M4.2b4.md`); and the listing of a folder, within bounds, for `Tab` in the path (slice M4.2a5, `docs/briefs/M4.2a5.md`)
internal/preview/exif/  the orientation a JPEG's Exif gives (slice M4.2b4, `docs/briefs/M4.2b4.md`): a leaf, imported by preview and sendfile
internal/safeget/    the one HTTPS PUT of a file to a server's write_url (slice M4.2a1, `docs/briefs/M4.2a1.md`), and the one HTTPS GET of a server's media URL: origin (the server's and those it lists, M3.12d), redirect and credential rules, size and time caps, URL-free errors (D§9.5, D§9.6); built for preview (M3.12b, docs/briefs/M3.12b.md)
internal/preview/    an og.image through safeget: header check, decode (PNG, JPEG, WebP, a GIF's first frame), limits, one decode at a time (M3.12b), then made small (M3.12c1), or for the `v` view copied at its own size (M3.12e1); `client` calls it when the UI asks: on `p` (M3.12c2), and for the view's picture (M3.12e1)
internal/livetext/   HTTPS GET of live text, append edits, PUT writer (for pipe), URL-free errors
internal/vtembed/    VT emulator wrapper: pre-filter, bytes in, compact cell grid out
internal/notify/     everything the client itself writes out of band: bell, OSC 9, OSC 777, OSC 99, OSC 52 copy, passthrough wrapping
internal/ui/         Bubble Tea models only; to read it, start with the map in its package comment (doc.go)
internal/testutil/fakeserver/   scripted in-process Apron server (tests only)
internal/testutil/hostile/      hostile server text (escapes, controls, bidi) and Check, for tests that draw server text
tools/pages-index/   repo tooling, not part of apron-tui: the GitHub Pages front pages (the journal, the plan from docs/PLAN.md); the other tools: tools/README.md
lint/                a module of its own that pins golangci-lint (`make lint`, config in .golangci.yml); outside tools/, which is standard library only
```

Dependency direction: what each package's non-test files import of this
module. A package imports only packages below its own line.

```text
cmd/apron-tui              ──> ui, signin, client, out, debuglog, config,
                               notify, addr, auth, persist, sendfile, store,
                               proto, sanitize
cmd/apron-conform-adapter  ──> client, out, addr, auth, sanitize
ui                         ──> client, config, notify, render, addr, store, proto,
                               safeget, safeopen, sendfile, sanitize
signin                     ──> client, out, notify, render, addr, auth, proto, sanitize
client                     ──> addr, auth, preview, safeget, store, proto, sanitize
out                        ──> render, sanitize
debuglog                   ──> addr, persist, sanitize
config                     ──> safeopen
preview                    ──> preview/exif, safeget
safeget                    ──> addr, sanitize
render                     ──> sanitize
auth                       ──> addr, persist
persist                    ──> safeopen
sendfile                   ──> preview/exif, safeopen
store                      ──> proto
notify                     ──> sanitize
addr, archtest, preview/exif, proto, sanitize,
safeopen, testutil/fakeserver, testutil/hostile
                           import nothing of this module

Planned, no code yet:
client                     ──> livetext
ui                         ──> vtembed
livetext                   ──> safeget
vtembed                    ──> sanitize
```

`client` imports no `persist`: `cmd` hands it what it saves through. `ui` uses
`proto` for its types, constants and parsing helpers, never a connection
(below), and never `auth`, which holds the token store.

Rules that tests enforce (`internal/archtest`):

- Each package under `cmd/` and `internal/` imports exactly what the lists
  above say (`allowedImports` in `imports_test.go` holds the same lists). A
  new import is a decision: it changes both. So only `cmd` and
  `signin` import `out`, and only `cmd` imports `debuglog`.
- `proto`, `store`, `addr`, `auth`, `persist`, `client`, `livetext`,
  `safeget`, `preview` import no Charm package and nothing from `ui`,
  `render`, or `vtembed`; `sendfile` imports no Charm package either.
- `safeopen` imports nothing of this module, and only `config`, `persist`,
  `sendfile` and `ui` import it: the one place that opens and reads the config
  and state files (§9.6), that opens a file to send (D§8.7), and that opens
  the draft's file back from the editor (D§8.3). No non-test
  file of `config`, `persist` or `auth` calls `os.ReadFile`, `io.ReadAll`,
  `ioutil.ReadFile`, `ioutil.ReadAll` or `fs.ReadFile`, or dot-imports their
  packages; the one uncapped call left is safeopen's own `io.ReadAll` on a
  reader it caps (`ReadCapped`).
- `proto` imports only the standard library. It defines a `Transport` interface
  (`ReadFrame`, `WriteFrame`, `Close`). The WebSocket implementation lives in
  `client`, so `proto` tests need no network.
- A package under `tools/` (repo tooling, not part of apron-tui) imports only
  the standard library, in its code and its tests, and nothing outside
  `tools/` imports one: a tool may move to a module of its own and serve
  other projects. Project specifics (repo name, file paths) are meant to
  be flags; `tools/README.md` says how far they are, and lists the tools.
- A package under `internal/testutil/` is imported only from `_test.go`
  files (or another testutil package). `hostile` imports only the
  standard library, so any package's tests can use it, `sanitize`'s too.
- No source, script, workflow, doc, template or mockup file git tracks
  (`.go`, `.py`, `.md`, `.sh`, `.js`, `.mjs`, `.yml`, `.yaml`, `Makefile`,
  `.tmpl`, `.hc`, `.html`, `.json`; outside `protocol/`) holds a raw control or bidi
  character: C0 but tab and newline, DEL, C1, the bidi controls of
  §9.1 step 4, a BOM, U+2028 or U+2029, or invalid UTF-8, in code,
  comments and identifiers alike (staticcheck ST1018 checks Go string
  literals only, golangci-lint's bidichk only the bidi controls). Such a character is written as an escape. Golden
  files hold real escape sequences on purpose and are not checked;
  zero-width characters are allowed (emoji need ZWJ).
- `ui` never touches a `proto.Conn` (no non-test file of it names the type or
  its constructor, or dot-imports `proto`). It talks to `client` through
  commands and events (D§3).
- Only `sanitize` can construct `sanitize.Safe`, the type that `render` and the
  `ui` drawing helpers accept (D§9.1). **This covers drawing only.** The Bubbles
  input widgets take plain strings, so every path that puts text into an input
  calls `sanitize` explicitly; D§9.1 lists those paths, and a test covers them.
- The CLI commands (`login`, also when the UI runs it; `logout`; `tail`;
  `pipe`; `keys`; `servers`) print server data (`title`, `labels`,
  `welcome`, room titles, error messages, message text) only through `out`,
  whose functions take `sanitize.Safe` (and `render.Line`, below). A test
  fails when a file under `cmd/` or of `signin` writes to `os.Stdout` or
  `os.Stderr` in any other way (V-S-5). The one exception is `notify`'s
  out-of-band sequences, such as the OSC 52 copy of the sign-in link: they
  carry text only base64-encoded, so nothing in it can end the sequence or
  reach the screen.
  `out` also writes `render.Line`s (`Lines`, for the sign-in's welcome, D§7.2):
  on a terminal the line's text goes through `out`'s own final
  `sanitize.Block` pass as a whole (a second guard: `render` already keeps
  a mark in its base's span), is cut by span with `sanitize.Split` (each
  span alone if `Block` would change the line), and each piece is wrapped in
  its span's SGR from `render`'s fixed style table (never `Line.Styled`'s
  finished string); off a terminal it
  writes the line's plain text. `out` imports `sanitize` and `render` only.
  The screen of `keys` (and later the UI) is drawn by Bubble Tea from
  `internal/ui`, whose views are built from `sanitize.Safe` only; `cmd`
  hands it the terminal and prints the summary through `out`.

Why the extra packages:

- `signin` is separate from `cmd` so that the sign-in, which `login` and the
  UI both run, has one entry (`signin.Run`) and imports only what is listed.
  `cmd` hands it the signal hold and the `servers.toml` update, and keeps the
  flags; most of its tests start from `login`'s flags, so they are in
  `cmd/apron-tui`.
- `store` is separate from `client` because the replay rule and coverage
  arithmetic are the part most likely to lose or duplicate messages. As a pure
  package it runs the shared replay fixtures and `history.json` directly.
- `persist` is separate from `auth` because tokens are credentials, with
  stricter handling, and checkpoints are not. `auth` uses only the file rules
  of `persist` (private files, atomic writes, lock files, D§9.6) for the
  account store; `persist` knows nothing of tokens.
- `safeget` holds the GET rules once: `preview` uses it
  first, `livetext` from M4. Neither it nor `preview` imports Charm, `ui`,
  `render` or `vtembed`; `preview` is apart so that its decoder is fuzzed
  without HTTP. The PUT of a file is in `safeget` too: it stands on the GET's
  rule for the address and on its transport. `safeget` imports `sanitize` only
  to tell whether a refusal's reason, once sanitized, holds a part of the
  `write_url` (D§9.7); it still gives the reason unsanitized. `client`
  imports it for that PUT (M4.2a2) and never imports `sendfile`: the file it
  is given is an interface, its type the caller's.
- `livetext` and `vtembed` are separate so that the terminal fixtures run
  without HTTP, and the HTTP rules (https only, no credentials) are in one place.
- `debuglog` is separate from `client` so that the core packages know
  nothing of log files. It imports `persist` (the private-file rules,
  D§9.6), `sanitize` (each line is escaped after it is redacted) and `addr`
  (`addr.Label`: the address in the log's first line without its query,
  which may hold a secret) only, and only `cmd` imports it: `client` takes
  a `*slog.Logger` and a frame callback (`client.Config.Log`, `ReadLog`,
  `Frames`) and does not import it outside its tests.

---

## 3. Runtime architecture

One `client.Session` per configured server (D§7.1). Its goroutines, the
path of a frame from the socket to the screen, the commands the UI sends and
their four shapes, and the events with the `ui` handler that takes each are
in the package comment of `internal/client` (`client/doc.go`). New commands
and events are named there as they land. How the UI handles a key press and
an event, and how it draws a frame, is in the package comment of
`internal/ui` (`ui/doc.go`).

Events carry snapshots, never pointers into live state. `RoomList` is the
joined rooms of a server, the sidebar is drawn from it (each row: the room,
whether it is tracked, and its marks: ready, failed, and a thread's changed
mark). It is sent whole when a row came, went or changed other than in its
marks, or whether a full listing came changed. When only marks changed,
`RoomMarks` is sent instead, with the marks of just the rows whose marks did.
Either comes just before the event that changed the rooms, if any. Among the
changes with no other event are a `room_update`, a thread opened, a joined
room without a row that gets one when it is watched or yours, a thread's
changed mark, a private room's people, and a recovery that fails again, which
is not reported. A new session for the server (a sign-in from the UI) is
seeded with the rooms the sidebar shows (`SeedRooms`), and goes on from them
as one session does across a reconnect. It keeps nothing of the old one's
pause, `dnd` or your chosen status: it starts with nothing silenced and the
status not known, and what it sends is all that counts (N102). `Unread` comes
per room, with its read cursor and counts. The UI names the room its pane
shows with `Watch`: that room's `RoomView` (rows of messages, gaps, pending
posts and local notices, D§4.4) comes at once, also between connections, then
after each change, and its recovery goes first in the queue. The session loop
coalesces `RoomView` events to at most about 30 per second per session.

All strings in events are raw server data. The UI converts each one through
`sanitize` or `render` before it draws it (D§9.1).

Work that can be slow never runs on the Bubble Tea goroutine: terminal
emulation (D§9.4) and markdown rendering of large texts run in workers with a
budget, and deliver finished lines or grids as messages.

A `RoomList` row's or `RoomMarks` entry's `Changed` (M3.1a) says that a
joined thread that is not open has news past its saved position `T` (D§6.4
"Threads"); the sidebar's `◦` follows it.

`NotJoined` (slice M3.1d1, brief docs/briefs/M3.1d1.md) is the rooms the
account has not joined, a snapshot of its own beside `RoomList`, sent whole
each time it changes: the answer to `AskNotJoined`, one
`room_list {filter:"not_joined", members:true}` on a live connection whose
server frame lists `rooms`, with a 30 s wait. It holds the rooms in the
server's order (at most 500, and how many more there were), each with its
`room_id`, title, private flag and member count; whether an ask waits; and
the last error. The answer's `users` are taken into the kept users, under
their cap, as the joined listing's are. A `room_update` `joined` takes a
room out. It is kept across a reconnect as the same `user_id`, and emptied
on another `user_id`, a sign-out and a server frame without `rooms`; any
of these, or a connection that ends, while an ask waits ends the wait, and
the snapshot says it is `Lost` and why: the connection, another
`user_id` (a sign-in as another account, or a user notification on a live
connection), a frame without `rooms`, or a sign-out
(slice M3.1d3). An answer, a server error and a timeout are not `Lost`.
The snapshot comes before the `ServerChanged`, `StateChanged`,
`IdentityChanged` or `SignedIn` that says what changed, so the UI reads
the cause from it. The UI asks for it
when `/join` finds no room of the name in the sidebar, among the known
rooms (by ID, slice M3.10d) or in the last listing (slice M3.1d3, §8.7),
and keeps the last snapshot of each server.

`RoomThreads` (slice M3.7a3, brief docs/briefs/M3.7a3.md) is the threads
not joined of one room, a second listing of the same kind beside
`NotJoined`: the answer to `AskThreads(parent)`, one
`room_list {parent_room_id, filter:"not_joined", members:true}` with its
own request and the same wait, hooks and limit. It says its room and
whether an answer for it is kept. Only records whose `parent_room_id` is
that room count. One room's threads are kept per server: an ask about
another room drops them and the ask that waits. The UI asks when the
switcher opens, for the room `/thread` would use; no `/join` line waits
for it.

`AskRoom(room, n)` (slice M3.10j2, `docs/briefs/M3.10j2.md`) is the ask of
an `Enter` on a link to a room not known (D§9.3 "Apron links"), through the
command queue: `room_list {room_id}`, with no `filter`, `members` or join,
sent once the session is `Live`, without the full room list the asks below
wait for. The outcome is a `RoomAsked` event with `n`, the room, what came
(the room told, joined, not listed, refused, unreadable, no reply in 30 s, or
no connection) and, for `retry_after`, the clamped wait; a room told comes as
`RoomsNamed` just before it, read as the answers below are. One such request
waits at a time: the same room again waits for it under the new `n`, another
room drops it, and its reply then does nothing. It is not counted among the 64
below, and asks past a failed ask, their stop and their 256 bytes, but
nothing over 4 096 bytes. Once sent, the automatic asks leave its ID alone on
the connection, and its refusals stop them as their own do (N164). A change to
another account, a frame without `rooms` and the connection's end drop it.

`RoomsNamed` (slice M3.10e, `docs/briefs/M3.10e.md`; N197, N164) names rooms
not joined, each with its `room_id`, title, private flag and thread's room. It
is an event of what was just heard, not a snapshot. `AskRooms(ids)` takes the
IDs the UI wants a title for, all of them each time they change, without
blocking. While `Live`, with a full room list answered and `rooms`, the session
loop asks `room_list {room_id}` for each in turn, with no `filter`, `members`
or join (spec 4.2.1), beside the other listings and never ahead of a write:
each ID once per connection, 4 waiting at once, 64 in all (D§4.6), 30 s each.
It asks none that is a sidebar room, over 256 bytes or not a valid ID. An
answer is not applied to the store: only the asked room in `not_joined`, and
not in `joined`, is told, with `Teach` set. When the store holds a record of
the room with a greater `log_id`, as from an `updated` that came first, that
one is told in its place (spec 2.3); an answer with an invalid `log_id` tells
nothing, and one without a `log_id` counts as it arrives. A failure says
nothing and is not retried. A `retry_after` (on an ask or without an `id`),
`unsupported`, `denied`, or an answer that names another room stops the asking
until the next connection; asks already sent still take their answers. A frame
over the read limit (N13) that ends the connection while an ask's answer may
still come (the ask waits, or it timed out or was dropped and its reply has not
come) may have been that answer or another frame, such as a page of history.
The next connection asks again; a second such end in a row, with no reply to an
ask in between, stops the asking for the session, as the next ask would end
that connection too. A post that is ready is written before the asks. A lost
connection, a sign-out, a session's end, another `user_id` (which also forgets
which IDs were asked) and a `server` frame without `rooms` drop the waiting
ones. The same event, with `Teach` unset, carries each record of a
`room_update`'s `updated` for a room that is not in the sidebar and was not
left by the same frame, when the store took it (spec 4.2.3); the UI takes its
title only for a room it already knows.

`NameQuotes(refs)` and `Quotes` (slice M3.10m, `docs/briefs/M3.10m.md`) hand the
UI the linked messages it quotes (D§9.3 "Apron links"). The UI names, each time
they change, the room and `message_id` of each linked message of the messages it
has laid out, three for each; the call never blocks. The session asks the server
nothing and loads no history: it reads what the store holds as a row of the
named room (not one held only inside a reply, deleted, moved to another room,
outside the loaded part of a thread, or in a room still loading), with its
author's kept name and newest `user_id`. It tells `Quotes`, the whole of what it
holds of the named messages, only when something a quote shows changed or for
the authors named (the next paragraph), at most once every `ViewEvery`, also
between connections. What is named while a connection is being dialed is
answered once the dial ends; a look that still waited out `ViewEvery` when the
dial began comes after the new connection's first message, or once that
connection has failed. After a change to another account, on a server with
`rooms`, it tells nothing until the rooms are listed, or will not be (N84); on
one without `rooms`, and after a new `user_id` of the same account, it goes on.
A session that ends tells nothing more, and the UI drops the quotes itself on a
sign-out, a session replaced and another account.

The UI also names, with `NameQuoteAuthors(ids)`, the `user_id`s of the authors
of each server that the pane in view remembers as quoted (D§4.6), each time they
change; while nothing is laid out, those last named stay named. `Quotes`
carries, beside the messages, the newest `user_id` of each named account (the ID
itself when no link leads on), so that both are of one state and an older quote
cannot undo a newer ID. It is told at once when they are named, again after each
change of one, between connections too (around a dial as the quotes are), and
held back and left out as the quotes are. A look costs one lookup for each named
ID, and asks the server nothing.

`tail` and `pipe` use the same `client.Session` without `ui`.

---

## 4. State model

### 4.1 Records and keys

Every record is the complete state for its key at its `log_id` (§2.3). The
store keeps four maps:

| Record | Key | Sources | § |
|---|---|---|---|
| room record | `room_id` | `room_list` `joined`/`not_joined`, `room_update` `joined`/`updated`, `history.rooms` | §2.3, §4.2 |
| message snapshot | `message_id` | `message` notifications with `message_id`, `history.messages`, embedded `reply_to` with a `log_id` | §2.3, §3.5.3, §3.5.4 |
| reaction set | `(message_id, user_id)` | `reactions` notifications, `history.reactions` (one per element of `reactions[]`) | §4.7 |
| membership | `(room_id, user_id)` | `room_update.memberships`, `history.memberships` (one per element of `members[]`) | §4.2.2 |

A reaction or membership element takes the `log_id` of the record that carries
it.

### 4.2 The replay rule

One function, `store.Apply(record) (changed bool)`, used for every source:

1. Parse `log_id` as an unsigned integer below 2^53 (§2.1). Compare as numbers.
   A record with an invalid `log_id` is dropped and logged.
2. If no record is stored for the key, install it.
3. If the new `log_id` is greater, **replace the stored record whole**. Omitted
   fields disappear. Objects and arrays are never merged. `null` is a value.
4. If the `log_id` is equal, replace only if the new record is a tombstone
   (`deleted: true`) and the stored one is not (§2.3, redaction in §4.4).
5. Otherwise ignore it.

Consequences, which need no extra code:

- An **edit** is a later snapshot. A **delete** is a later snapshot with
  `deleted: true` and no `body`. A **move** is a later snapshot with another
  `room_id`: a message is shown in the room of its winning snapshot, so it
  leaves the source room and appears in the destination (§4.4).
- Source and arrival order do not matter (§2.3). Live, history, and embedded
  records converge. A stale history page cannot undo a newer live edit.
- Snapshots install for messages that are not loaded (§3.5.3), and reaction
  sets for messages that are not loaded are kept (§4.7).
- Records in a history page are never filtered by the requested room (§4.3.1:
  a move snapshot in room A's log carries `room_id` B).

Side effects (unread counts, bell, notifications) fire only when `Apply`
returns `changed`. This is what makes duplicates harmless. That a new message
ends its author's typing is no such effect: it happens as the message arrives,
before `Apply`, also for one that waits or changes nothing (D§8.9).

Exceptions to the plain rule, each from the spec:

- A room record without `log_id` always replaces (N2). On a server with
  `history` a missing `log_id` breaks a MUST of §4.3.3, so it is also logged as
  a server error.
- Room **delivery fields** (`latest_log_id`, `history_log_id`, `members`,
  `member_count`) are not part of the record. The latest value always applies,
  and an absent one changes nothing (§4.2). Delivery fields in `history.rooms`
  are ignored (§4.3.3).
- A room's `members` list from `room_list` or `room_update.joined` replaces the
  member list as of that frame's `latest_log_id`. Memberships with a greater
  `log_id` apply on top, whether they arrived before or after (§4.2.2).

The store keeps each record's **raw JSON** next to its decoded fields. A save
(§4.4) must send back every client field, and `body` can hold keys that this
client does not know. `ext` is the exception: a save never sends it (D§1).

### 4.3 Users and names

One kept object per `user_id` (§3.3.1), of every user, separate from the
record store. It holds the `user_id` and the name (slice M2.4f1,
`docs/briefs/M2.4f1.md`), and for the member list the status, the roles and
`seen` (slice M4.4a1, `docs/briefs/M4.4a1.md`; below). The avatar and `ext`
are kept with the screen that shows them. A name cleared (`""` or null, by a
merge) shows as the `user_id`, not the recorded name; a complete object with no
`name` field keeps none, and the name of a message's `from` shows in the
pane (N168), for other users: yours stays cleared, as your outbox rows
have no `from`, and the people index and room titles take no name, but for
a sender the index knows only by their messages (below, N86).

- A complete object (`you` in a result, `users` in `room_list`/`room_update`)
  replaces the kept object: its `name`, or none when it has no `name`
  field (absent, not cleared, N168).
- Any other current object (`user` notification `you`/`new`, `room_list`
  `members[]`, and the `members[]` of `room_update`'s `joined` rooms: N136)
  merges: a present field replaces, an empty value (`""`, `[]`, `{}`) clears, an
  absent field stays. `ext`, kept from M4 on, merges one level down (§4.13);
  when a server's kept users pass their 32 MiB, it goes first, largest first
  (D§4.6).
- Recorded objects (`from`, a membership's `user`, a reaction's `from`,
  `activity.from`) never merge. They are the display fallback only. One
  exception, N85's: a live membership that joins gives the joiner's name.
- The user's own `status` comes only from `you` (§4.5.2).
- `user` with `old` and `new`: `old.user_id` now stands for `new.user_id`
  (§3.3.3), until the server names it as an account that exists (N94): as
  `new` or `you` of a later `user` notification, as `you` of a sign-in's
  result, or in a live membership that joins, newer than what the store
  holds for that user in that room, in a record with one entry (a record of
  several lists the current members, §4.3.3). When that notification has an
  `old`, that ID then stands for this one: an account can take back an ID of
  its own. When it is another account's instead and the notification leaves
  the name out, this ID takes the kept name of `old`, or none when `old` is
  not kept, never the first account's. `new: {}` with `old`: forget that
  user and remove their messages, reaction sets, and memberships.
- A change of **my own** `user_id` is an identity change, with its own
  procedure (D§5.7).

The status, roles and `seen` (slice M4.4a1, `docs/briefs/M4.4a1.md`) follow
the name's rules: a complete object replaces all three, and one it leaves
out is unknown; another current object changes what it carries, and `""`,
`[]` and null clear; a recorded object changes nothing, nor does a joiner's.
Each field is read on its own: one of the wrong type is as if left out.

- `""` as a status is a value (no status), told from none known.
- `seen` is taken only from an object that carries `offline`, and goes when
  the status becomes another. A complete object that says `offline` without a
  valid `seen` leaves none (§3.3.1); another current object that does so
  keeps the one held only if the status was `offline` already.
- Your own status comes only from `you`: what is kept of you gives your
  roles alone.
- At each sign-in, and when a live connection becomes another account's
  (D§5.7), every kept status and `seen` goes (§4.5.4); roles stay. While the
  server's frame lists no `status`, statuses are kept and not told.
- They are kept under the newest `user_id` of an account only. A new
  `user_id` takes what its object leaves out from the old one; an ID that
  another account took over keeps none of the first account's; a removed
  account's go with it. An object under an ID that stands for a newer one
  changes none of them.
- Keeping them changes no name shown, and a change of them builds no people
  index and sends no room again.

The member list (slice M4.4a4, `docs/briefs/M4.4a4.md`; drawn by slice
M4.4a3, D§8.9): the screen names one room (`client.Session.ShowMembers`), and
the session's loop tells its people as a finished list (`client.MemberList`), at
once and after each change.

- The people are the members of a joined room whose list is held, as
  `store.Accounts` gives them. In every other room, and on a server without
  `rooms` or that refused the room list, they are those who wrote: the
  senders of the messages held, and the members that memberships held of the
  room name. An account that left, a system identity and a removed account,
  also under an earlier ID, are not among them. A room not joined is the
  exception (below).
- A person is one entry, under the newest ID of their account, with the name
  as the people index has it, the roles, the status, `seen` with `offline`
  only, and whether it is you; those who wrote have no status, `seen` or
  roles. The name needs the ID beside it, and the ID looks like another, as
  judged against the people index and the list, never against the same
  account's other IDs; an ID that holds invisible or removed characters is
  marked as one that looks like another.
- The order is by group (here now; other; offline), then by the name as
  shown, else the ID, in any case, then by ID.
- A change is told at once when a second has passed since the last build,
  else at that second's end; one that shows nothing new is not told. From a
  sign-in until the connection is live, and while a live one lists its rooms
  anew, no list is told. Between connections the list is told from what a
  connection that got live left. A sign-out and the session's end tell none.
- A build visits each person once and cleans a name or an ID only when it is
  new or changed; of those who wrote it reads at most `MaxPeopleVisits`
  senders.

The people of a room not joined (slice M4.4a5, `docs/briefs/M4.4a5.md`):
once the connection is live, naming such a room sends one
`room_list {room_id, members: true}` with no `filter` (§4.2.1). A server
without `rooms` or that refused the room list is not asked, nor is an ID
that the ask of an `Enter` on a link would refuse.

- Until the answer the list says that it is asking and names nobody, also
  between connections.
- Of the answer only the first record of that room counts. Its `members`
  merge into the kept users, then `users` replace, as in a listing; the
  store gets nothing. Each account is one entry, under its newest ID, without
  removed ones; at most `MaxAskedPeople` are kept, and the total is the
  larger of `member_count` and the IDs sent, less the second IDs of an
  account and the removed ones.
- The list stays as it came, over later changes and reconnects; a name in it
  is the one that the kept users gave when the answer came, not the people
  index's. A new `user_id` of an account changes its entry's ID (your own new
  one, where only that is in the list, makes its entry you), a removal takes
  the entry away, and the two marks are judged at each build.
- A failed ask gives its reason with those who wrote: the server's error, a
  `retry_after` with when it ends, no answer in `NotJoinedTimeout`, an answer
  that can't be read or does not name the room or has no `members` array, or
  two connections that ended before an answer. Nothing is asked again by
  itself. Naming the room again asks again, but not before a `retry_after`
  ends; each room keeps its own, at most `maxAskWaits`, with the error's
  code and the start of its message.
- A try counts once for a connection: a request dropped while its connection
  lives, for another account or because the room was joined and left, is sent
  again on it, also on the second try. An answer, a failure other than no
  answer in time, or naming the room starts the count anew, but naming it while
  its ask waits does not. No answer in time leaves the try counted, as the late
  answer may still end the connection. Another account does not start the count
  anew either, and keeps the failure of two tries, so that a guest is not
  disconnected without end by an answer too large to receive.
- Another account drops the answer, the reason and the waits, and the room is
  asked for anew. A room that becomes joined gets the list of a joined one;
  where `rooms` goes, what was asked goes. Where the room list is refused, an
  answer or a reason held stays until the room is named again, also when a
  message there gives the room a row in the sidebar, which is no join. Before
  its sign-in a connection changes none of it.
- That it asks, an answer and a failure are told at once, or once the
  connection is live; other changes keep the second's pace.

How a name is shown (§3.3.1, §5.3; decision 8; S-M1, S-M2):

- Each kept user has a **collision key**: the display name after NFKC, case
  folding, removal of default-ignorable code points, whitespace trim and
  collapse, and the confusable skeleton of UTS #39 (a table in `sanitize`,
  D§9.2).
- An author is shown as `Name`. It is shown as `Name (@user_id)` when another
  known user has the same collision key, or the same key as that user's
  `user_id`, and always when the name starts with `~`, `@`, or `#`, or as a
  quote does (below; slice M3.10m). A user whose shown name is exactly their own
  `user_id` gets it added only for such a start (or a name that looks like
  `apron-tui`, D§9.2), but in the name of a room named after its people also
  when another of the users compared is shown by a name, or by an ID in place of
  one, with the same key: two such rooms with `alice` and `aIice` are
  `alice (@alice)` and `aIice (@aIice)`.
- In the pane (author lines, quotes, mentions, the typing part and the view
  overlay), the users so compared are accounts: a `user_id` the client knows as
  an earlier one of an account (N70, N87) counts as its newest one, so one
  person under two IDs, as a guest who registered, gets no ID added for
  themselves. The room view carries those links for the users its rows show
  (`RoomView.Newest`), and a link that arrives redraws what is drawn. The
  authors remembered from link quotes (slice M3.10m) get theirs with the
  quotes (`Quotes.Newest`), also once a quote has scrolled away. An earlier ID
  stays taken (another user named it gets their ID added), the ID a line shows
  is the one its message has, and IDs the client does not link are two people.
- The name never pushes the ID after it out: the name is cut, ending in `…`. In
  an author line, a reply quote, the view overlay (its reactors too) and the
  name of a room named after its people, `Name (@user_id)` takes 64 cells at
  most: the ID up to 40 of them, cut only past that, and the name the rest, as
  in `3f2a9c10-7b1e-4c55-9d02… (@77777777-7b1e-4c55-9d02-aa10ffee9999)`. Where a
  header (an author line, or your own waiting or sent row) is too wide for the
  pane, the end of the name goes first, down to 6 cells, then the time, then the
  end of the ID (`authorIn`; slice M3.10m); your own row has no time, and its
  state words move to the next row before the name is cut. The view overlay's
  header wraps. The whole name of such a room keeps its 64 cells too, so with
  several members its end is cut; the sidebar's narrow column can cut a long
  name with its ID, which the room switcher and the header show. A cut is also
  one to 32 bytes a cell (`sanitize.IdentCells`), so a name of few cells and
  very many bytes hides no ID, and padding with the blank U+2800 is white space
  to `sanitize.Ident` (D§9.1, step 5), so it hides none either. The texts of
  `/invite` and `/remove`: D§8.15 (NOTES N86).
- **`user_id`s get a collision key too** (V-S-3). Servers may let users choose
  their IDs (A.3, §5.3), so `аlice` (Cyrillic `а`) and `alice` can both exist.
  When two known `user_id`s have the same key, each is a **look-alike ID**:
  wherever it is shown (author, mention, member list, completion) it carries
  the marker `[≈]` (ASCII `[~=]`), and the completion popup adds
  `looks like @alice` (the member list has no room for it). A `user_id` that
  changes under `sanitize.Ident` (it holds invisible or removed characters) is
  marked the same way, and is never inserted by completion (D§8.8). The
  `/invite` and `/remove` texts also compare the ID of a person found by name
  with the argument typed (D§8.15, Arguments).
- A name with nothing visible after sanitizing is shown as the `user_id`.
- The **people index** (slice M3.2a5): the members of the rooms the client holds
  on a server, joined or not, as `store.Members` lists them (the listed members,
  then the memberships above the list), each with the name the client keeps for
  them (the kept name, else the member's recorded one), built by the session's
  loop from the kept users and the member lists and published as an immutable
  value that the UI reads at once (`client.Session.People`). Each member is
  listed under the newest `user_id` of their account (the kept users' link,
  N70, N87; one map lookup per member), before the people are de-duplicated: a
  member list that still holds a guest's old ID gives the person under the new
  one, as one person where a list holds both, and your own old ID is listed
  under your new one (slice M3.2a5, B11). `/invite` and
  `/remove` look a person up in it (D§8.15), and M3.3's `@` completion reuses
  it. Limits: D§4.6.
  It also holds each room's set of mentionable members (slice M3.3a1, brief
  `docs/briefs/M3.3a1.md`, B1, B2), each under the newest `user_id`, for
  `IsMember`: the room's members as held; a public thread adds its direct
  parent's; a room with no complete member list holds the members its
  memberships name plus the users seen as `from` in its held messages, never
  a system identity (`~...`) and never a user whose newest membership seen is
  a leave.
  A sender in a room with no member list who has no kept name counts by the
  recorded one (N86, §3.3.1): the `from.name` of their newest message, by
  `message_id` (an edit may repeat the name of the time of posting, §4.4),
  over those rooms and all the `user_id`s of their account; none where that
  message records no name. Where two rooms give a name for that message, which
  was moved, the snapshot with the greater `log_id` gives it. A kept name, a
  cleared one too, comes first; a user kept with no name field (N168) gets the
  recorded one, you do not, nor does an ID that another account took over
  (N94: it stood for a newer one until the server named it as an account that
  exists, or as the `old` of another account, but for one that a `user`
  notification shows its own account taking back): with no kept name it counts
  by the ID alone, also as a member whom only an earlier membership names.
  These IDs are marked, up to a limit (D§4.6). A sender who is also a person
  of the index, a member of another room, keeps that name, an empty one too.
  The store keeps one name per sender and room as messages apply
  (`Store.SenderName`), so no build reads the messages.
- In message text, `@user_id` is shown **as written**. The display name is
  added, as `@user_id (Name)`, only when the name is unique under the collision
  key. A `#room_id` of a room with a title is drawn as `#` and the
  title, in place of the ID, where the title can name one room; else as
  written (slice M3.10g, `docs/briefs/M3.10g.md`). `@&role` is shown as
  written in a role style, never as a user (A.3).
  Built for `@` (slice M3.3a3, `docs/briefs/M3.3a3.md`; `#room_id` below):
  a user in the message's latest `body.mentions` is styled where the text
  writes `@<user_id>` with exactly the ID's code points (the `@` not after an
  ASCII letter or digit; an ID A.3 can write must be the whole A.3 token, so
  `@bob` in `@bobby` is no mention), cyan and bold, and one of you yellow
  reverse video (bold and reverse without color; the same in ASCII mode);
  nothing else is styled as a mention, whatever the text says. A look-alike ID
  (another user's collision key in the people index, or an ID that
  `sanitize.IdentUnchanged` refuses) carries `[≈] ` (`[~=] ` in ASCII mode)
  before its `@`, also when the text writes an unlisted `@id` whose ID is a
  look-alike (then without the mention style). The name follows a mention as
  ` (Name)`, dim, cut at 24 cells, from the people index (NOTES N86: a
  person's name; for a sender or a member past the cap, the kept name, else
  the member list's, else for a sender the `from.name` of their newest
  message), and only when the name is unique among the users the index
  counts, its people and those it knows only as a sender or as a member past
  its cap (D§4.6), each once, as a name or as a `user_id` (`NameShared`), and
  among the pane's authors likewise, is not the ID ignoring case, shows
  something, and does not start with `~`, `@` or `#`: where the author line
  says `Alice (@mallory)`, the text says `@mallory`.
  `@&role` (an `@&` token: `@&` and an A.3 ID, which ends where the input's
  token scan would start a token, so `@&ops+@bob` is the role `@&ops` and the
  token `@bob`; a bare `@&` is plain) is dim magenta italic, dim italic without
  color, whatever `body.mentions` holds. Nothing inside an escape sequence is
  styled (what sanitize removes with one stays removed, drawn as one `␛`). Not
  styled: a code span or block, a URL, the one-line reply quote, the view
  overlay, `tail` and `pipe`. In markdown the rule reads the drawn text before
  sanitize: what CommonMark's emphasis takes apart (`@_bob_`, N77) is not an ID,
  and text that emphasis or a link puts beside a mention counts (`@bob*by*` is
  drawn `@bobby`: no mention of `bob`; a link is drawn as its label and `<url>`,
  the URL alone when the label is the URL, `<url>` for an empty label); a
  character reference that writes the `@` (`&#64;`) counts as one. As in plain
  text, a character sanitize removes (a bidi override) still parts a mention
  from the letter after it. Of the IDs A.3 cannot write, the first 64 a message
  lists, each up to 128 bytes, are looked for (the scan stays linear in the
  text), and of all the IDs a message lists, the first 1 024 are read; a listed
  user past them is not styled. The mark and the name are our own spans, shown
  and not kept. They follow the people index at the next index published (up to
  1 s behind, §4.6): only a message whose text holds an `@`, or in markdown an
  `&` (a character reference can write the `@`), is rendered again. Before the
  first index a mention is styled with no name and no look-alike mark of the
  index's (an ID `IdentUnchanged` refuses is marked still). An author's own
  look-alike mark is not built (docs/BACKLOG.md); the member list's is M4.
- Built for `#room_id` (slice M3.10b, `docs/briefs/M3.10b.md`): in a message's
  or notice's text, `#<room_id>` of a room or thread in the sidebar, on the
  pane's own server, is cyan, not bold; with a title it is drawn as `#` and
  the title, underlined without color (also in ASCII mode), and with none as
  written (slice M3.10g, `docs/briefs/M3.10g.md`). An unsent
  post is such a text; a command's row, waiting or ended, has no room style and
  no title. A room or thread not joined that is known is drawn the same way
  (slice M3.10d, `docs/briefs/M3.10d.md`; N197): one of the last list of rooms
  not joined or of a room's threads not joined, or of earlier such lists, of
  which each server keeps the latest 500 (D§4.6). Where several lists named it,
  the latest title counts; a list that no longer names it does not take the
  title away (spec 4.2.1: servers may list only the most recently active
  rooms). A room that an ask's answer names is known too (slice M3.10e,
  `docs/briefs/M3.10e.md`; N197; D§3). `updated` (spec 4.2.3) gives a known
  room outside the sidebar its new title, and makes no room known. The latest
  to arrive counts, but an ask's answer does not undo a newer record (D§3); a
  list's event sent again takes nothing back. Joining a known room forgets it.
  All known rooms are forgotten at sign-out, session close, another account, a
  replaced session and a `server` frame without `rooms`, and kept while the
  connection is down and over an N70 rename. The title of a known room follows
  the rule below, and is also left out where it reads as the title or ID of any
  sidebar room or of another known one, by that same rule; against a sidebar
  room, also when only that one's title ends in punctuation. It changes how a
  sidebar room is drawn in one case: one whose title, whole, cut or without the
  punctuation at its end, has the collision key of the ID of a known room not
  joined is drawn by its own ID, until that room is forgotten (slice M3.10g).
  Any other `#word`, and a room not known, are drawn as written. The token is
  the `@` one's (A.3; N147): the `#` not after an ASCII letter or digit, the
  longest run of A.3's characters ending with a letter, a digit or `_`, not in a
  URL or an escape sequence, and the whole run the room's exact ID; where a
  mention, a role or a look-alike `@id` lies inside the run, that is drawn and
  the room is not. The title takes the ID's place (slice M3.10g), as `#Title`,
  cut at 24 cells, the `#` not counted, and wraps between words. The ID is drawn
  instead, as written, when the room has no title or one that shows nothing,
  when it is the ID ignoring case, when it starts with `~` or holds a `#` or `@`
  anywhere, also one its collision key makes of a look-alike (`＃`, `♯`):
  `#General #Ops` would read as two rooms; when another room of that server's
  sidebar has its collision key as title or as ID, or looks the same once cut at
  24 cells; or when it ends in punctuation and, as drawn and without that, is
  another's ID or title, the other's end punctuation dropped too: beside
  `General` the room `General.` is drawn by its ID, and `Help!` and `Help?` both
  are (a cut title's `…` is such punctuation, and so is a letter drawn like one,
  D§9.2; a `_` is not, as an ID may end in one; only titles and IDs: not the
  name the sidebar gives an untitled private room from its people, N85); locks
  and muted marks at its start are dropped first, and a private room gets no
  lock; a thread shows its own title alone. A title drawn
  in place of the ID is an exception to "what is shown is what is copied"
  (D§9.3): `y` copies the ID as the message has it, and the `v` view, code, a
  reply's quote, the reply bar, what you type, an edit's text, `tail`, `pipe`
  and the title `t` takes from a message keep it. The title is drawn where
  mentions are (not in code, a URL, the reply quote, the view, `tail` or
  `pipe`). The titles are worked out once for each change of a server's rooms'
  IDs or titles, or of the ASCII mode (the cut's ellipsis), cleaning only those
  of the rooms that changed; such a change draws again the messages whose text
  holds a `#` (in markdown also an `&`), an unread count none, and each distinct
  ID is looked up once per render. The IDs asked about are those the pane draws
  in the text of the messages and notices on screen that are in neither the
  sidebar nor the known rooms, the first 8 different ones of each text
  (`ui.handRooms`, D§4.6).
- A name that would read as the first row of a quote, one that starts with `↗`
  or `↪`, or with `^` or `>` and a blank, or that is only `^` or `>`, gets the
  ID too, in either glyph mode and wherever the rule above adds one (slice
  M3.10m, `docs/briefs/M3.10m.md`, B2; D§9.2; NOTES N86).
- A name that could pass for a name with its ID gets the ID too (slice M4.4a3,
  `docs/briefs/M4.4a3.md`, B8; NOTES N86): one with an `@`, also a wide or small
  one, that follows no letter or digit, or with the look-alike mark (`≈` or
  `~=`), as in `alice (@alice)` and `alice [≈]`; `a@lice` is none, and a name
  that is the user's own ID gets no second one, unless the ID holds a character
  that shows as a space or as nothing: `alice⟨U+2800⟩(@alice)` is a valid ID
  that would be drawn as alice with hers. It holds wherever a person is named as
  an author is, such as in a reaction's list in the view overlay, the texts of
  `/invite` and `/remove` and the answer to `/nick`, and in the member list
  (`passesForOther`), not in the name of a room named after its people, the
  typing part or the name after a mention. Not covered: other characters that
  only look like `@`, a parenthesis or `≈`.
- In the first row of a link quote alone (slice M3.10m, B18; D§8.5), so that no
  part of it reads as another, the ID also follows an author's name, and the
  room's ID a room's title, a thread's or its room's, that holds the row's
  separator, ` · ` (ASCII ` - `), the blanks around the name counted: `Lars ·`
  and `· Lars` hold it. An author's name of more than 24 cells, which the row
  cuts, gets its ID too. A name that is the ID already, a system identity and a
  room named by its ID get no second one. Not covered: another dot, such as `•`,
  and a shorter name that a narrow row cuts. A quoted author too large to be
  remembered (D§4.6) is still compared with those who are.
- Built for the short labels of Apron links (slice M3.10f,
  `docs/briefs/M3.10f.md`; D§9.3 "Apron links"): a label names a room as the
  sidebar does, unlike a `#room_id`, so a private room has its lock and an
  untitled one its people; where rooms look alike the ID follows, by the rule
  above for a title or ID and by the label's own collision key.

### 4.4 Rooms, coverage, and the message pane

A room's **coverage** is a short ordered list of **segments**. A segment is an
interval `[lo, hi]` of `log_id`s for which the client holds every record of
the room's log (invariant I1, D§6.1). The newest segment is the **tip**; its
`hi` is the checkpoint `C`. Older segments are what the user had loaded before
a gap. At most four segments are kept; a fifth drops the oldest. Segments
exist only for tracked rooms (D§6.3), and a tracked room has none until its
first recovery made a tip.

A message is **homed** in a room when its winning snapshot has that `room_id`.
It is **delivered** when the client received it as a record of its own (a
`message` notification or a `history` record), not only as a snapshot embedded
in another message's `reply_to` (§3.5.4). An embedded snapshot installs
(§3.5.3) but is a quote, not a row (N25).

Which homed messages are **shown** depends on the room's display mode. There
are three, and a room is always in exactly one:

| Mode | The room is in it when | Shown | Rows added |
|---|---|---|---|
| **Covered** | It has at least one segment, and its last recovery did not fail. | A message whose `message_id` **or** whose winning snapshot's `log_id` lies in a segment. For this test the tip has no upper end, so live records and recovery pages show as they arrive. | Gap, older, start, discarded; "No history" once not tracked (slice M2.4c) |
| **Direct** | It has no segment and is not tracked: every room on a server without `history`, a room learned from messages (no `rooms`), a room or thread that is not joined, unless history was read of it (D§6.4 "Reading without joining", slice M3.10h: then covered or failed). | **Every delivered message homed in the room.** The pane is whatever arrived in this process: session-only scrollback (§4). | "No history", at each reconnect |
| **Failed** | Its last recovery failed (phase `failed`, D§6.5), until a later recovery completes, and it is tracked or has a segment: a failed room untracked with its segments kept (`history` gone, no longer listed, past the Rooms limit) stays failed (slice M2.4c, `docs/briefs/M2.4c.md`, B1). | What the covered rule shows, **plus every delivered message whose winning `log_id` is above `C`**. When there is no tip (the first recovery failed), every delivered message. | A **failure row** at the position of `C` (at the top when there is no tip), and the rows of covered mode below `C` |

- A tracked room that has not finished a first recovery, and has not failed
  one, shows `loading…` in place of the pane.
- The second half of the covered rule shows an old message that was edited
  recently, and a message that was moved into the room (§4.4 "Clients move the
  message, and do not treat it as deleted"). `history.json`
  `floor-advances-with-old-message-id-retained` is the test.
- **Direct mode is why a server without `history` shows messages at all**
  (V-P-1): no room there ever gets a segment, so the covered rule alone would
  show nothing.
- **Failed mode** exists because, after a failure, live records still apply
  but `C` does not move (D§6.5). The records above `C` are real, and there may
  be a hole between `C` and the first of them. The failure row marks that
  hole. When a later recovery completes, the room is covered again; if that
  recovery hit the page cap, the hole is an ordinary gap row.
- When `history` disappears from a later `server` frame (D§5.6), a room keeps
  its segments for display, with the tip open, so what is shown stays. Its
  gap and older rows then say `not available`, and cannot be loaded. A room
  whose last recovery failed stays in failed mode while it has a segment:
  its failure row is the only mark of the hole above `C`. It loses
  ` · Enter to retry`, as nothing can retry it, and still holds `R` (N120)
  (slice M2.4c, `docs/briefs/M2.4c.md`).
- The no-history row shows in every room that is not tracked, in any mode,
  so a room that kept its segments after `history` went says what a
  reconnect missed. A room that becomes tracked again drops its no-history
  marks: its recovery loads what they stood for, or marks what is missing
  with its own rows (slice M2.4c, `docs/briefs/M2.4c.md`).
- Rows are ordered by numeric `message_id`. A local row that marks a position
  in the log (gap, failure, discarded, no-history) sits at that `log_id`
  compared with the `message_id`s around it (§2.1: both are times on one
  clock). A message that is shown only by its snapshot's `log_id` is marked
  `↑ earlier message`, because its neighbours in time are not loaded.

Local rows that the pane adds. They are never in the store, and cannot be
confused with a message (D§9.2). A row that marks a position is drawn
centered between dots, `··· text ···` (ASCII `... text ...`), dim, from
column 0: every line a message draws starts in the gutter, so no message can
draw one. The failure and removed-account rows are in the warning color. A
row too long for the pane breaks at its `·` first, the dots before the first
line and after the last. A local notice has a header of its own, `apron-tui`,
in the notice color, and its text in italics behind the gutter, like the
server's notices (M2.2e mockup):

| Row | Where | Action |
|---|---|---|
| **Gap** `··· not loaded: 14:02 – 16:40 · messages above may be out of date · Enter to load ···`; loading: `··· loading 14:02 – 16:40… · messages above may be out of date ···`; failed, in the warning color: `··· could not load 14:02 – 16:40: <why> · Enter to retry ···` (`· try again in 12s` while the server's wait runs, counting down); an ask held through the server's wait: `··· loading 14:02 – 16:40 in 12s (the server asked to wait) ···`; in a room whose last recovery failed, until a retry brings it back: `··· not loaded: 14:02 – 16:40 · messages above may be out of date ···`, and nothing loads (slice M2.4a2); in a room that is not tracked (`history` gone): `··· 14:02 – 16:40 · not available · messages above may be out of date ···`, and nothing loads (slice M2.4c) | Between two segments. The times come from the segment bounds (§2.1: a `log_id` is a time). The middle part is there because an edit, delete, or move of a message above the row may itself lie in the gap (D§6.6). `<why>` is the load's reason, and the server's message, sanitized and each cut at 200 characters, as a failed post's message is. | Selectable. Scrolling into it runs `LoadGap` (D§6.4), from below after a move up, else from above, as `Load them` in its menu does, which `Enter` opens and which tries again after a failure (D§8.6 "The menu on the other rows"; slice M4.1e4, `docs/briefs/M4.1e4.md`). `Mark read past them` in the menu marks the room read (D§4.5). |
| **Older** `··· earlier messages · scroll up to load ···`; loading: `··· loading earlier messages… ···`; failed, in the warning color: `··· could not load earlier messages: <why> · Enter to retry ···` (or `· try again in 12s`); held through the server's wait: `··· loading earlier messages in 12s (the server asked to wait) ···`; without `history`, or in a room whose last recovery failed until a retry brings it back: `··· earlier messages · not available ···` (an ask held from before the failure is sent once a retry brings the room back) (slice M2.4a2); at the memory limit (the store refuses older pages, D§4.6), dim: `··· earlier messages · memory limit reached ···`, also over a failed load, until the room comes into view anew or a trim brings it under the limit; a load in flight keeps its loading words (slice M2.4c) | Above the oldest segment, unless the start is reached; and at the top of a room on a server with `history` trimmed for memory (D§4.6). | Selectable. Scrolling to the top runs `LoadOlder`; so does `Load them` in its menu (`Enter`; M4.1e4), which tries again after a failure; at the memory limit neither asks. `Mark read past them` in the menu marks the room read (D§4.5). |
| **Start** `··· start of the history the server keeps ···` | When the oldest segment reached the floor `F`. | - |
| **Discarded** `··· earlier messages are no longer kept by the server ···` | Where a room was cleared for a moved floor (D§6.5), above the start row. | - |
| **Failure** `··· history unavailable: messages after 14:02 may be missing · Enter to retry ···` (without a tip: `··· history unavailable: earlier messages are not loaded · Enter to retry ···`); in a room that is not tracked (`history` gone), without ` · Enter to retry` (slice M2.4c) | Failed mode, at the position of `C`, or at the top. | Selectable. `Enter` runs `Recover` (D§6.5; M4.1e4), in a tracked room only (when the session is too busy to take the ask, or after it ended (`Closed`), nothing runs: D§8.5); `/read` marks the room read, as does `Mark read past them` in the menu that `Enter` opens where it does not retry (D§4.5; slice M4.1e3, `docs/briefs/M4.1e3.md`). |
| **No history** `··· reconnected; messages sent meanwhile are not available ···` | A room that is not tracked, in any mode, on a server without `history`, or at a reconnect without `rooms`: after the newest message that the room showed at each reconnect, and in a room with segments no lower than the top of its tip (slice M2.4c). | - |
| **No history, top** `··· this server keeps no history; earlier messages are not shown ···` | Direct mode on a server without `history`: at the top of the room (M2.2e mockup). | - |
| **Memory limit** `··· memory limit reached; older messages are not kept ···` | At the top of a room on a server without `history` that was trimmed for memory (D§4.6, N92), in place of the row above. | - |
| **Removed account** `··· 3 messages from a removed account ···` | One row for each run of messages of another account the server removed, where they were, without the name (N74). | - |
| **Loading** `loading…` | In the middle of the pane, in place of it, until the first page of a room arrives (D§8.5). | - |
| **Pending** (outbox) | At the bottom of the pane (D§5.4). | `Enter` (D§8.6), `d`, `e` |
| **Local notice** | At the end of the room, above the input: errors, timeouts, history failure, messages about a server (D§8.5). | `Enter` where a retry exists |

Derived per message, at render time:

| Shown as | Rule |
|---|---|
| tombstone | `deleted: true`. Reactions hidden (§4.4). |
| "(edited)" | `log_id != message_id`, with the heuristic in N7. |
| reply quote | `reply_to.message_id` looked up in the store. Missing or tombstone: "message unavailable" (§3.5.4). Drawn with `↪` and its own style, which a markdown block quote never gets (D§9.2). |
| notice style | `from.user_id` starts with `~` (A.1). |
| reactions row | Totals over the stored sets of the message. Order: for each emoji, the least `log_id` among the kept sets that hold it, shown in that set's form (§4.7 "the order in which they first appeared"; arrival order would differ between clients; N31, N33). Compared without U+FE0F (§4.7). |
| mention of me | `body.mentions` contains my `user_id`. Never the text (§3.5.5). |

`store.Trim(room, x)` is the one operation that forgets: it drops the room's
messages whose winning snapshot has `log_id < x`, and the reaction sets below
`x` that lie in the room's log, and cuts the segments below `x`. A message with
an old `message_id` and a winning snapshot at or above `x` stays, as the
fixture requires. Reaction sets at or above `x`, and sets in another room's
log, stay even when their message goes (§4.7 keeps sets of messages that are
not loaded), because they may lie in a segment that remains. After a trim, I1
still holds for what is left, so a page loaded again later brings back exactly
what was dropped. `Trim` serves the floor (D§6.5), a room the user left, and
the memory limit (D§4.6).

A message that moved away is trimmed by its new room only, and its earlier
records may lie in a segment of the room it left. So that a later page of
that room cannot bring it back there as a ghost, `Trim` remembers the
dropped snapshot's `log_id` and room (for a message seen to move), and an older
snapshot that would home the message in another room is ignored. An older
snapshot in the same room installs and shows the old state until the newer
record is loaded again, the same limit as above a gap row (D§6.4). A move
snapshot below the floor of the room it moved into is discarded history
there, but still takes part in the replay rule: it supersedes, and removes,
the older snapshot in the room it left (N5).

### 4.5 Read cursors and unread counts

Per room, `R` is my read cursor, a `message_id`:

- `R` only moves forward (§4.6). `R = max(local value, own read_message_id
  from the server)`. The server value arrives as an `activity` frame whose
  `from.user_id` is mine, after the room is listed, if the server keeps
  cursors (§4.6; N14 is closed). With capability `ext:settings` and
  `server.ext.settings.read_cursors: false`, it does not (ext_settings).
  `read_message_id` of **other** users is ignored: the client shows no read
  receipts.
- **The server's cursor** (slice M3.8a1, `docs/briefs/M3.8a1.md`; yours
  is sent as below). It is your
  `read_message_id` in an `activity` notification whose `from.user_id`
  is the current user_id; one under an earlier user_id of the account is
  not yours (N70).
  - *Where `R` starts.* Counting starts at the later of the saved cursor
    and the server's, raised by a newer message of yours that the room
    holds (N128), also above every message known here (N184: a later
    message at or below it is then read; a missed one rings nothing, a
    live one rings as always, D§8.11, heard with `bell` in `notify`,
    while the default status record counts only unread messages and
    shows nothing for it); with neither, as below. A direct
    room starts at the later of its watermark and the server's. A room
    joined while apron-tui runs starts at the server's when one came
    after the join, else at 0; it rings once only for what is above its
    start.
  - *After the start.* A cursor above `R` moves it, also past gap, older
    and failure rows (you read those messages elsewhere), and is saved;
    one at or below `R` is saved when above the saved cursor, and counts
    again when a direct room becomes tracked. `R` never moves back for
    it. In the room in view the counts clear and the divider stays. A
    mention that an edit added at or below `R` (N99) stays until drawn.
  - *Threads.* The `◦` of a joined thread not opened clears when the
    cursor is at or above the thread's newest known change, and its `T`
    moves there and is saved; with an edit or a reaction above the
    cursor it stays.
  - *Kept and forgotten.* The last cursor of each room the store holds is
    kept in memory, across a reconnect. It is forgotten when the room is
    left or not listed, evicted, dropped or of another account, and when its
    log starts over (a thread not opened: when a listing shows it). Only a
    log that starts over forgets the saved cursor too. A tracked room whose
    log started over drops cursors until `R` has started again. A direct
    top-level room's restart is not noticed.
  - *Ignored.* `activity` from a server that does not list it (N181); one
    for a room not held, or not joined on a server with `rooms` (N182);
    one with no `room_id`, no `from` (N183), or a `read_message_id` that
    is no valid ID; other users' cursors. The `typing` of the same
    notification is taken apart from the cursor (D§8.9, "Show typing"),
    so that a value of the wrong shape in one drops nothing of the other.
    Paging back for the count (D§6.4 step 7) is not shortened by a cursor.
  - *Log.* `reads.log` has a `cursor-received` line for each cursor
    that differs from the last one of its room, and for a dropped one
    that comes again and is applied.
- **What moves `R`.** While the room is in view and the terminal is
  **attended**, `R` advances to the room's newest message once a row of it
  other than its author line and a reply's quoted line (`↪`) is drawn in the
  viewport, above the row that counts newer messages (N97; the M2.2f mockup's
  decision 5, and the user, 2026-12-30): reading through the middle of a room
  moves nothing. The same holds for an edited message that mentions you (N99);
  in a pane of one row those two count. The mode does not matter: a room
  opened in selection mode (a switch keeps the mode, D§8.4) is read exactly as
  one opened in the input (slice M2.4h, B6). It never moves **across content
  that is not loaded** (N120; slice M2.4b, `docs/briefs/M2.4b.md`). `R` is
  held back while the room's view has one of these rows after the message at
  `R`, on screen or not, and the room's newest message is above `R`: a gap row
  whose range ends after `R`; the "older" row, when `R` is below the oldest
  message loaded; a failure row at C, when C is at or after `R` (a row at C
  sits after the message at C). Only a row before the room's newest message
  holds `R` (N121): one after it, a failure row at C with no message after C,
  or a gap with no message after it, stands for nothing `R` would cross. Not
  held: a "discarded" row (nothing can be loaded), a failure row at the top
  (no tip: it lies above `R`), and a direct room's "no history" and memory
  rows (a direct room that lost messages has no row to mark read from). It
  follows the view's rows, not the client's lower-bound flag. While held, `R`
  does not move at all, not even to the end of the part that holds it: reading
  through the room moves nothing. Once the gap is loaded and the parts join,
  `R` moves to the newest message as usual, when it is drawn (V-UX-5). A room
  whose `R` is 0 (one joined while apron-tui runs, below) is never held: there
  is no message at `R`, and drawing its newest message reads it, as the web
  client does.
- **The cursor sent** (slice M3.8a2, `docs/briefs/M3.8a2.md`). The
  session sends `activity {room_id, read_message_id}`.
  - *What.* Only what was read here: a read by viewing, `/read`,
    `/read all` and the menu's `Mark read past them`, never a position the
    client assumed. `/read` and
    `/read all` send and save the newest message held, also with nothing
    unread, never an `R` that names no message. Nothing is sent for a
    room not held, or not joined on a server with `rooms` (N182). The id
    is a message of the room: for one moved away since, the newest held
    below it, and with none nothing; for one not held and above all that
    are, the newest held (in a room that holds none, as it is).
  - *A thread not opened* (any room that is not tracked, on a server with
    `rooms` and `history`) may hold no message, or only older ones: what
    is held says nothing of what was read. A mark sends it only up to a
    message held, and with none sends nothing, but saves the newest
    position known of it, which the mark covers, so that it opens as
    read, also after a restart. While its `R` is kept, that position is
    not sent in the same run, also where the server reports an older
    cursor: what was read here, or saved before the mark, goes then.
    After a restart it goes as any saved cursor. An id not held in such a
    thread goes as it is. It may name no message (a reaction's or a
    join's position), and the server need not say that it refused it: once
    the thread has loaded and its newest message lies below that id, the
    id counts as not sent, so that a read of that message goes, unless
    the server's own cursor is at or past it. Until then a read at or
    below that id waits.
  - *When.* The first of a room at once, then at most one per room per
    second, the newest; in all rooms at most 20 a second, the room in
    view first, then by room id. Only on a live connection, to a server
    that lists `activity`, and not with `ext:settings` and
    `server.ext.settings.read_cursors: false`. Nothing is sent while your
    status is `invisible` or `invisible` is asked for and not answered
    (N185), nor within an id-less `retry_after`. In a room whose history
    failed to load, a read by viewing waits for the recovery (N122);
    `/read` and `Mark read past them` go at once.
  - *The saved cursor.* Where the server reports an older one than what
    was read here or saved, that goes, once the room has loaded: after a
    reconnect and at the next start. A room it reports none for is sent
    at the next read of a newer message, or `/read`.
  - *Not twice.* Nothing at or below the server's cursor, and one id at
    most once per room on a connection (a new user_id of the account
    counts as a new connection, N70). While the room's `R` is kept, a
    read here never sends an id below one sent before, also on an earlier
    connection (§4.6), only the saved cursor where the server reports an
    older one. What was sent is not known after a restart, a sign-in
    again, or a leave and a rejoin: `/read` may then send an id below one
    sent before. A quit does not wait.
  - *Kept and forgotten.* What is unsent and sent goes with the room's
    `R`, and stays across a reconnect (limits table, D§4.6).
  - *Log.* `reads.log` has `cursor-sent` (`why`: view, mark, behind) and
    `cursor-not-sent` with the reason, one line per held read. One that
    only waits for its second, for the 20 a second or for its room to
    load, and one forgotten with its room, have none. Nothing on screen
    says it.
- **The log epoch (N3).** A Read, a `ReadEdited` or a mark is made from
  message ids the UI has drawn, and the session applies it at its next
  turn, so it must be told apart from one made from a log or an account
  that has gone. Each room has an epoch, the larger of the account's and
  the room's own, from one counter of the process that only grows. It
  changes when the room's log starts over, when the connection changes to
  another account, and with a new session (a sign-in again, or a connection
  made again after one ended for good: the counter is the process's, so a
  new session's epochs never meet the ones the UI holds from the one
  before), and at nothing else (a settle, a join, an eviction, a reconnect
  as the same user_id and a same-account change of user_id keep the ids'
  meaning). It travels on `Unread` and on `RoomView`, the view the ids come
  from; the UI reads a room only when its pane's view has the epoch of the
  room's last `Unread`. An edited mention drawn (N99) is gated the same
  way: until the two agree it stays, and `ReadEdited` carries the view's
  epoch, which the session drops without a word when the room's is another.
  A Read, `/read` of one room and `Mark read past them` send the epoch of the
  view the pane shows (`markRead`; the last `Unread`'s before the pane has a
  view). The session drops, without a word, a Read at another epoch or as
  another account. It drops a mark made as another account, and a one-room mark
  at another epoch of a room that has a read state (one with none, just
  restarted, marks nothing: `nothing unread`); `/read all` names no epoch.
  For a dropped mark the status bar says `not marked: the room changed;
  mark it again` (`/read all`: `not marked: the rooms changed; mark them
  again`). When the session drops the ask because `maxMarks` asks wait
  already (internal/client/unread.go), the status bar says `not marked: too
  busy; mark it again` (`/read all`: `not marked: too busy; mark them
  again`) at once; an earlier ask that waits keeps its answer, which
  replaces it.
- **Marking read on purpose.** While the room in view is held back and
  its newest message is drawn, the status bar says `unread messages above
  are not loaded · /read marks this room read` (under 60 columns, or
  where the long form does not fit, `not loaded above · /read`), in the
  warning color in the place of the
  state and the server's name; a status message (an error, `marked
  read`, a warning) and `away` or `idle` take its place while they show,
  and so does the server's state while it is not live (interim, BACKLOG
  "The held hint while not connected") or reads `reconnected` (D§5.1,
  slice M2.4d).
  It names `/read`, not the menu's row, since that needs the row selected.
  `/read`, or `Mark read past them` in the menu of a selected gap, failure, or
  older row (in any state: loadable, loading, failed, waiting, not available; a
  load keeps going; but a failure row that `Enter` tries again opens no menu, so
  there only `/read`, slice M4.1e3), sets `R` to the newest message the client
  holds for the room, and clears its unread, mention and reply counts and the
  edited mentions of N99, so the room shows no mark; the divider stays where
  it is while the room is current, and what arrives later is unread as
  usual. `/read all` does it for every room of the current room's server
  that the client holds: threads, muted and direct rooms too; a room
  still recovering is marked up to what it holds, one holding no message
  is left (a room joined while apron-tui runs, until its first load
  ends: its first recovery starts it at `R` 0, N96), but for a thread
  not opened ("The cursor sent", above). The status bar
  says `marked read`, `marked read: 3 rooms on <server>` (the server
  named as its sidebar heading names it; `1 room`; only the rooms that
  showed a mark, an unread count or an edited mention, are counted: a
  room whose `R` moved only past posts of yours is saved but not
  counted), or `nothing unread` when no room showed a mark; with no
  room open, `no room open`; on a server with no session or a
  signed-out or closed one, `not connected` (the draft stays, out of
  the input history); when the session is too busy to take the ask,
  `not marked: too busy; mark it again` (above, at the epoch). Marking
  read was asked for, so it works whether or not the terminal is
  attended. What it saves (state.json) is the newest message held, or
  what it covers of a thread not opened, not always the new `R` ("The
  cursor sent", above); a moved `R` is logged (`reads.log`, why `mark`)
  as any read (slice M2.4b, `docs/briefs/M2.4b.md`).
  Without this, a room that was skipped past its cap would stay unread
  until every page was loaded.
- When no `R` is known for a room (a new account, and a server that keeps no
  cursors), there is nothing to hold back: the first attended view of the
  room's newest message sets `R`. Without the server's cursor (above),
  a tracked room's `R` starts at the cursor the last run saved when that
  is below its newest message (below, N96), and otherwise what it holds
  after its first recovery of the process counts as read, so `R` starts
  at its newest message; a
  direct room starts at its watermark (fix-thread-edit-unread): the
  newest position known when the session first sees it (its
  `latest_log_id`, or the newest message held when that is greater), fixed
  then, so what it held then, and an edit or a move of such a message
  after, is read, and only messages created after it count. A room no
  record has named yet (moved snapshots in its parent's history) takes
  its mark at its first counted change, the newest message held; its
  record, when it comes, takes the mark again from `latest_log_id`. On a
  server without `rooms` no record names a room: there it starts at 0.
  A top-level room you join while apron-tui runs (a
  membership change, or a later listing that names a room the account's
  listings and joins have not named, as after a reconnect) starts at `R`
  0: all it holds counts as unread. The session saves `R` (state.json's
  `read`, D§6.2), and the saved `R` also starts the count (the user's
  decision, 2026-12-12): a tracked room's `R`
  starts at the lower of the `R` above and the saved one, raised to your
  newest message after it that the room holds and that is at or below the
  `R` above (N128: you posted it from another client, so you read up to
  it); messages that came while apron-tui was closed count as unread, as
  a lower bound when the room does not hold all of them. The session
  reads the saved cursors from the store the UI's command gives it
  (`Config.Saved`); `tail` gives none.
  A room whose log started over in this process (N3) never takes a saved
  cursor again, and an account change takes the new user_id's. Settling
  from a saved cursor rings nothing, as a first recovery rings nothing.
  The divider keeps its rule: a room opens with it after the saved `R`
  when that is below the `R` the session has, or after your newest
  message past it that the pane holds (N128); with `R` at the saved
  start, it sits at `R`. Once its newest message is drawn in view, the
  saved `R` moves there, though `R` itself does not move.
- **A room made current without a key** (the first row at start, the last
  run's room, or the first row after the current room went) is not in view
  until a key, a click, or a FocusIn (the M2.2f mockup's decision 4B):
  nobody chose it. Nor is the current room after a sign-in inside the UI
  returns, signed in or not (slice M3.9a, docs/briefs/M3.9a.md, B12).
- **Attended** (UX-6, V-UX-6). The client cannot see the user. It uses the two
  signals that a terminal can give, and both must hold:
  1. **Focus.** No FocusOut event since the last input or FocusIn. Focus
     reporting often does not arrive through tmux, rex, or nested SSH, so a
     terminal that never sent a focus event counts as focused.
  2. **Recent input.** A key, mouse, or paste event, or a FocusIn, within the
     last 5 minutes (`idle_after = "5m"` in config.toml). This is the idle
     timer of D§8.9, with the same setting. The server is told only when that
     time passes: losing focus alone is not reported, except on a connection
     that signs in while focus is out, which is told at once (D§8.9; slice
     M3.9a, docs/briefs/M3.9a.md, B1 and B3).

  The status bar says so (D§8.1): `away · not marking read · any key` once
  focus has been out for `away_after` (`"10s"`), `idle · ...` after
  `idle_after`. Marking read stops at once on a FocusOut all the same
  (the M2.2f mockup's decision 3A). Focus reporting is turned on
  (`CSI ? 1004 h`).

  A phone app that goes to the background without a FocusOut therefore stops
  marking messages read after at most 5 minutes. The cost is on the safe side:
  someone who reads for more than 5 minutes without touching a key sees the
  newest messages counted as unread until the next key press.
- While the terminal is **not attended**, `R` does not move, and for
  notifications (D§8.11) no room is "in view". When it becomes attended
  again, the "new messages" divider is placed at `R`, so that what arrived
  meanwhile is marked, and `R` then advances as above.
- **Unread** = shown messages (D§4.4) of the room with `message_id > R`, not
  from me, not tombstones. **Mention count** = those whose `body.mentions`
  holds my `user_id`.
- Counts are **exact** when the tip reaches the cursor: `tip.lo <= R + 1`, or
  the tip reached the floor. Otherwise the sidebar shows the count with a `+`
  (a lower bound). Recovery tries to make it exact (D§6.4 step 7). A room in
  failed mode always shows `+`. A room in direct mode shows the plain count of
  what was delivered: there is nothing more to learn, unless messages may be
  missing. The store keeps for each room the newest position it reached (the
  greatest `log_id` of a record delivered to it, a move out included; not a
  `latest_log_id`) and an optional position `P`, "messages may be missing
  after `P`". A reconnect without history (or without rooms) sets `P` to
  that position, or to the top of the room's tip if higher (N154), and so
  does eviction trimming a direct room; `P` is never lowered while set.
  Only a completed recovery of the room clears it (when a frame during it
  reported a newer head, the recovery it queues), or the room starting
  over (`ResetRoom`: another log, a room left or no longer listed, another
  account) or being forgotten; tracking the room again or covering it does
  not. A count at `R <= P` is a lower bound in any mode (the M2.2f mockup's
  #lobby); past `P`, a direct room's count is exact and a covered room's
  falls to the tip and floor rule above. The "no history" row
  and the memory row are display only (D§4.4). Only a
  mention count draws the `+`; a lower bound with nothing unread held draws no
  mark (N98). Until a tracked room has recovered once since the account
  signed in and since it became tracked, or its recovery failed, the sidebar
  shows `…` in place of a count.
- **Where a room opens.** With unread messages, the pane opens with the "new
  messages" divider in its upper third, not at the bottom, so that the unread
  part is read in order and a gap below it is met from above (D§6.4
  `LoadGap`). Without unread messages it opens at the bottom. A room whose
  pane does not hold its first unread message yet (it was left earlier and
  holds its last view) opens when the view that brings it comes, in either
  mode: the count decides how long it waits (an exact count, until a view
  brings it, unless the count is only edited mentions below `R`, N99; a
  lower bound, the room's first view only), and a pane the user moved
  (the selection or the view; entering selection mode alone is not a
  move) is not placed again, nor after it returns to the input. Sending
  a post from the input during the wait ends it like a move: the pane
  stays at the bottom with the post in view, and the new messages count
  as read. A room gone to by an Apron link that names a message is the
  exception: once the pane holds that message, it is selected and in view
  in place of the first unread one, and the pane is not placed again
  (D§9.3 "Apron links"; slice M3.10a3, `docs/briefs/M3.10a3.md`).
- **A room read without joining** (slice M3.10h, `docs/briefs/M3.10h.md`;
  D§6.4 "Reading without joining") has no `R`, count, mark or bell while it
  is not joined, and nothing about it is saved or sent (but on a server
  without `rooms`, or that refused the list: D§6.4). When it is joined,
  `R` starts at the position the read had reached at the join, or at the
  server's cursor when that is later: only what came after counts, no
  older page is loaded to count, and it rings once. With nothing loaded,
  or another log at the join, a room counts everything, as any room joined
  while running. A thread with something loaded starts at its position and
  rings nothing; with nothing loaded it counts nothing (N96).
- The "new messages" divider sits after message `R`, at the value `R` had when
  the room was opened or the terminal became attended again; on coming
  back, only if something arrived meanwhile, so a short switch to another
  window keeps it. It shows only with a message not from me after it, and
  stays while the room is current. Opened from the input, the input keeps
  the keys and `Esc` selects the first unread message; opened from
  selection mode, that message is selected (or the one an Apron link
  names, above).

### 4.6 What is stored, what is transient, and how much

| State | In memory | On disk | Notes |
|---|---|---|---|
| Records (rooms, messages, reaction sets, memberships) | yes, across reconnects, within the limits below | **no** | Decision 2. The store sits behind an interface, so a disk cache can be added later. |
| Kept user objects, mutes, own status | yes | no | Statuses and mutes are dropped at each sign-in (§4.5.4). |
| `~private` and other notices without `message_id` | per-room ring, session only | **never** | Shown, never installed as a snapshot (§3.5.3, A.1). Not in the store, not counted as unread, not a recovery position. N17. |
| Typing indicators | yes, with expiry | no | Cleared on disconnect (§4.6), for another account (D§5.7), and once the server no longer lists `activity` (D§5.6); one goes with its user or room. All cases: docs/briefs/M3.9b1.md, B4 and B6. |
| Per-room checkpoint `C`, thread position `T`, read cursor `R` | yes | yes | D§6.2 |
| Account (scheme, token, `user_id`) | token only while signing in | yes, 0600 | D§7.6 |
| Outbox | yes | no | D§5.4. Quitting with unsent entries asks first. |
| Drafts, input history | yes | no, but for the text open in your editor | That text is in a `draft.md` of its own in the system's folder for temporary files; a text that could not come back stays there ("The editor", D§8.3; slice M4.1d2, `docs/briefs/M4.1d2.md`). |

What was loaded of a room read without joining (slice M3.10h,
`docs/briefs/M3.10h.md`; D§6.4 "Reading without joining") is records in
memory like any other, under the same limits, and never on disk. Past the
byte limit, such a room that is not in view goes whole before the room in
view is cut in the middle.

The quotes of linked messages (slice M3.10m, `docs/briefs/M3.10m.md`; D§8.5)
hold three messages for each message laid out, and are dropped when no longer
named. Only the first 1024 bytes of a quoted message's text are rendered. The
authors of quotes that have been laid out, which reaches about a page past the
view, are kept for telling names apart, by `user_id` and the collision keys of
their name and ID, not the name itself: the last 500 for each pane, in at most
256 KiB (`ui.maxQuotedBytes`, `TestLinkQuoteAuthorBytes`), until the pane is
dropped or their server's quotes are. Past the count the earliest go; past the
bytes an author that does not fit is passed over and takes no other with it,
those of the quotes laid out now taken first, the smallest first
(`boundAuthors`). The newest `user_id` of each author that the pane in view
remembers is kept current (`Quotes.Newest`, D§3): an answer sets it in every
pane that remembers them, a link or none, and the name stays the one last
quoted. An author that only another pane remembers is corrected once that pane
is in view again. A newer ID counts in the bytes, so the pane is then bounded
again in the same way.

Notices without a room (slice M2.4e2, brief `docs/briefs/M2.4e2.md`):

- A notice without `room_id` (A.1), with a `room_id` that is not a valid
  id, or with one that is not a room of the sidebar goes to the server's
  log (D§8.13) and to the status bar, so that it shows even before any
  room exists. It is never put in a room, and no pane is made for it
  (N89). Its entry is `<sender>: <text>`: the sender ID through
  `sanitize.Ident`, the text through `sanitize.Line` (markdown shows its
  source), or without text the embeds' labels in brackets.
- An error from the server that replies to no request (no `id`, §1.1) is
  logged as `server error: <message>`, the message through
  `sanitize.Line`. The prefix is ours, so that server text never reads as
  one of the client's own notices (D§9.2). It is logged when it comes, so
  it sits above the lines of a close that follows it (§1.1): the close's
  reason is the close code and the close frame's own text, never the
  error's message. The latest is also the server's reason, after N79's
  problem and the state's reason, in the status bar or on its sidebar
  row, until the next connection starts. The sidebar has no row for a
  wait's or a close's reason, so there the error shows while the server
  waits or is disconnected (the user, 2026-12-13). It is never put in a
  room or the status bar's notice slot (N93). An id-less `denied` ends
  the session (D§5.5); its message is the status bar's reason.
- The notice that a server sends before `auth` on each connection (B.1)
  **replaces** the ones from the server's earlier connections in the log,
  instead of piling up, and goes to the status bar only on the server's
  first connection in the run, the first it answered on (N134).
- A logged `~server` notice whose room is not in the sidebar (A.1: it reaches
  every user "whether or not they joined it") is applied to the store. Its
  first install is logged and goes to the status bar; an edit, move or
  delete of it logs nothing, and it is not shown in the room in view
  (N22).

**No message cache on disk** (decision 2). A durable cache would have to
follow redaction (§4.4) and retention (§4.3.3) for records that the server
rewrote or discarded while the client was not running. Message text on disk is
also a larger exposure than a token. So after a start every pane loads from
the server, and the UI shows that it is loading (D§8.5).

**Memory limits** (§5.6; S-M9, V-S-6). A server or a spammer must not be able
to grow the process without bound. Where the code does not hold to this yet,
the cases that only slow it down are listed in D§9.10; those that can crash
it are BACKLOG bugs. Counts alone do not bound memory (50 000
users with 64 KiB each are 3.2 GiB), so **bytes are the binding limit** and
the counts keep single structures small. The store's limits are the
`store.Limits` struct, set in code; `input_history_mib` is the one limit with a
config key. Each row of built code names the constant that holds its limit
and a test that goes one past it (`TestDesignLimitsNameConstants` checks that
both exist); a limit of code not built yet reads `(planned)` in both.

The store accounts for each record as the length of its raw JSON times two
(the decoded fields roughly double it), and for each sender's name it keeps
per room (§4.3) as its length times two. The session counts a server's kept
users as the bytes of each kept `user_id` and name, and of both IDs of each
link to an earlier `user_id` (D§4.3, N87), a string held twice counted twice,
and the `user_id`, status and roles of each user whose status or roles are
kept (slice M4.4a1), also one with no name kept, who counts among the users.
Each keeps a running total per server.

| Byte budget | Limit | Past it, in this order | Constant | Test |
|---|---|---|---|---|
| Records of one server (messages, reaction sets, memberships, room records, senders' names) | 128 MiB | 1. `Trim` the old end of rooms that are not in view, least recently viewed first, each down to its newest 200 messages. 2. Drop room records that are not joined. 3. `Trim` the old end of the room in view down to what the viewport and one page around it need; loading older then stops, and the room's older row reads `··· earlier messages · memory limit reached ···` in a tracked room (an untracked or failed one's reads `not available`; slice M2.4c). Last, still over after the other steps (below), the room in view scrolled back: on a server with `history`, in covered mode, its middle goes as for the count limit, with its newest 200 kept; otherwise it is trimmed as at the bottom (N92). | `store.Limits.RecordBytes`, `store.Limits.EvictKeep` | `TestEvictOrder` |
| Kept user objects of one server | 32 MiB | Trimmed to nine tenths of it: first the links that wait for a name, and when that brings the total under the limit no user goes; then users who are in no kept room's member list and wrote no kept message, then the least recently changed. Your current `user_id` is never dropped. An earlier one of yours (N87) can be, and your messages under it then no longer count as yours by the link; a renamed member's newest ID counts as one in the member list while the list holds an old one. When more of a user object is kept (M4), its `ext` is dropped first, largest first. | `client.MaxUserBytes`, `client.keepUserBytes` | `TestKeptUsersByteCap` |
| One kept name | 4 096 bytes | Cut at a character's start. The `user_id` is not cut: its bytes count in the row above. | `client.MaxNameBytes` | `TestKeptNameCut` |
| One record | the 16 MiB read limit | A larger frame closes the connection (D§9.9). | `client.ReadLimit` | `TestReadLimit` |
| Recovery buffers of one session, together (raw record bytes) | 64 MiB | The buffer that holds the most overflows, whichever room the record was for (D§6.3). | `client.BufferBytesMax` | `TestRecoveryBufferBytesRestart` |
| Server frames waiting for the session loop (decoded parts; also 256 places) | 32 MiB | The connection's reader waits, and reads nothing more, until the loop takes enough. No frame is dropped. A frame goes in when nothing waits. | `client.QueueBytesMax` | `TestFrameQueueByteBound` |
| Events waiting for their reader, the UI or `tail`, per server (also 4 096 events) | 64 MiB | The session waits until what is held is under both again; no event is dropped, and their order stays. The event that reaches the bound is taken, since its size is known only then. A message counts its raw record twice, or its raw record and its decoded message (as any other event) when that is more, plus the room's title; a `RoomView` nothing (one per room is held, and its messages are the store's); a `Quotes` or a `MemberList` as any other event, but only the latest of each is held; any other event its strings and raw values, the entries of its lists and maps, and what its pointers lead to. Not counted: the part of the last event past the bound, the one being passed on, the one the session waits with, in `tail` the one being written, and a decoded list's unused capacity. | `client.relayBytesMax` | `TestRelayByteBound`, `TestRelayCoalescesQuotes` |

The recovery buffers' bound and the frame queue's count the bytes of the
records and frames alone. Each buffered record costs some 40 bytes more,
which only the count of 10 000 a room bounds. Beside the 32 MiB queued, one
frame that the reader holds while it waits is not counted, so up to about 48
MiB can wait for the loop. A request's timeout does not wait behind that
frame: with the loop stalled past the timeout and the bytes taken (three
frames of 14 MiB are enough), it can reach the loop before a reply that is
still unread, and the request fails with no reply, as it does at 256 waiting
frames.

Beside the 64 MiB of waiting events there are the event that reaches the
bound, the one being passed on, the one the session waits with, and in
`tail` the one being written. A record of 16 MiB of text counts 32 MiB, so
with such records about 160 MiB in all can wait per server, 192 MiB in
`tail`. A list of many small entries takes far more decoded than as JSON, so
a message with one counts its decoded list. The list's unused capacity, up
to about half of what the list counts, is not counted. A record of 16 MiB
full of tiny list entries takes about 310 MiB, raw and decoded, so with such
records about 1 GiB can wait per server, 1.3 GiB in `tail`: that is three or
four records, which a bound on what waits can't prevent.

`Trim` keeps I1 (D§4.4), so eviction never makes the client believe that it
holds something it dropped; the "older" row or a gap row takes its place.
Eviction never moves a room's checkpoint: the tip keeps `C` (empty if need
be), so recovery resumes from the same position. The session
tells the store which room is in view, the oldest message its viewport and
one page need, the last message within two pane heights below the view
(for the middle trim of the count row below), whether the pane is at the
bottom, and whether a page load of it runs. `store.Evict` runs
after each frame, **once its records are applied and its coverage is
recorded**: never between a page and its `Cover`, or the new segment would
claim records that eviction just dropped. In a failed room `C` does not
move, so eviction also drops the oldest messages above `C`: they lie in no
segment, the failure row warns, and a retry pages them again. Not while that
retry runs: the session tells the store (`SetRecovering`), because recovery
pages lie above `C` until the recovery's `Cover`. Past the three steps of
the table, a fourth drops reaction sets of messages that are not loaded and
lie in no segment (outside a running recovery), then the scrollback of rooms
in direct mode that are not in view. Each pass stops at 9/10 of the budget. What is left
past the budget cannot go without breaking I1 (joined room records, records
above a checkpoint that does not move): `Evict` reports it, and the session
decides (N38). The reaction-set, emoji and member caps below drop records
inside a segment (N37).

| Count limit | Limit | Past it | Constant | Test |
|---|---|---|---|---|
| Messages homed in one room | 5 000 | `Trim` from the old end to 4 000, when the pane is at the bottom or the room is not in view. A user who scrolled far back keeps what they loaded, up to 50 000 or the byte budget; then loading older stops, and the older row reads `memory limit reached` (slice M2.4c). Past either, also from messages that kept coming while scrolled back: on a server with `history`, in a covered room (tracked, last recovery not failed), the store keeps what is read, from `keep` up to the last message two pane heights below the view, and the room's newest 4 000, and drops the middle as an ordinary gap row that loads again when scrolled down to (D§6.4 `LoadGap`); the pane stays where it is, `C` does not move, and loading older stays allowed (at the byte budget, its step 3 may already have stopped it). Where loading older has stopped, a gap row asked from below loads from above instead (N152, D§6.4 `LoadGap`). A message of the view part shown only by an edit in the cut (its `message_id` in no segment) hides until the gap loads again (N129, a known limit). While a recovery or a page load of the room runs it waits. A cut that would leave more than four segments first trims those older than `keep` (N92, slice M2.4c, `docs/briefs/M2.4c.md`). Otherwise (direct or failed mode, a server without `history`, a pane that gives no `hi` or one below `keep`, still more than four segments, or nothing between the two parts, N130) the room is trimmed as at the bottom, and the pane moves to the oldest message kept (N92, interim). | `store.Limits.RoomMessages`, `store.Limits.RoomMessagesKeep`, `store.Limits.RoomMessagesMax` | `TestRoomMessageCountLimit`, `TestN92_ScrolledBackCountBound` |
| Rooms of one server (records, or any state) | 5 000 | Rooms that are not joined (and not tracked or in view) go first, least recently used, with their messages and floor (N37). Joined rooms past the limit get no row and are not tracked: a full listing keeps, in this order, the room the UI or `tail` watches and the rooms this session joined or created (kept whatever the limit), with `tail --resume` (saved positions) the rooms that have a saved position for the signed-in user, then the rooms that already have a row, then the listing's order, each room once; a thread only with its parent. A `room_update` joined room gets a row only while the sidebar holds fewer rows than the limit (a room that leaves frees one row, however often a frame repeats it), a thread only while its parent has one, and a room this session joined or created or the room watched always gets one (a room the UI or `tail` watches is given a row and tracked then). A joined room with no row leaves the store as one not joined does, past the room limit, least recently used, not tracked and not in view, with its messages, record and members (the newest few stay a moment, since the result of the user's own join may come after its `room_update`). The session then forgets it as the store does: it reads as a room never heard of (not joined, not private, no read cursor `R`, watermark, tip or thread position in memory); only its saved read cursor and saved checkpoint on disk stay, and its page limit (N13), and a later listing that names it starts it again as a room first listed. The session notes the joined rooms with no row that the store dropped (first in first out, at most the room limit and 64 more, and a flag past that, which can persist on a very large account until a full listing clears it; until the next full listing, a refused listing, the loss of `rooms` and a sign-out), and every rule asks one question, "joined with no row": held by the store as joined, or noted; with the flag, a room this connection's listing could have named counts too. A thread under such a room gets no row, below the limit too (one you own or watch brings its parent, asked for alone if the parent was dropped (up to 8 parent steps), and a forced thread keeps its whole chain of parents, walked with a visited set so a parent cycle ends; a repeated frame or join asks for a room once until a full listing comes); a leave of it is sent; a join of it is sent, and its result gives the row or asks for that room again; the watch of it asks for that room again; it never rings, even when an `updated` record brings it back; and a listing that keeps a dropped room reads it as first listed (N96), not as joined while running: its saved read cursor is used, nothing rings and nothing fills to the start of its log (with the flag, every kept room with no listed mark reads so). A room with no tip and a saved position (`tail --resume`) starts from that position, as a room seeded at start does. A tracked room that a relisting leaves without a row keeps its buffered records, its tip and its checkpoint while the store keeps the room; with a saved position (`tail --resume`) it drops its buffer instead and waits (D§6.4 "A joined room with no row"). A joined room with no row on a server with `rooms` (the overflow case: held by the store as joined, noted as dropped, or, with the flag, one this connection's listing could have named, except a thread whose parent the store holds as not joined) never rings and never counts as missed under `notify_about` joined or private; mentions and replies still ring. A thread past the limit gets a row only when its parent has one (a parent the session does not know has none); a thread you joined or created, or the one you watch, brings its parent. Your own join or create result starts a row and tracking only once the store holds the room's record: the `room_update` that brings it admits the room, and for a room the store dropped the session asks for that room again. The watch of a room the store dropped, and the room `tail '#title'` picks past the limit, ask for that one room once (D§5.3 "A relist of one room"): the record is applied as a `room_update` of that room would be, forced past the limit, and nothing of the listing changes. The first joined room refused is logged once per sign-in (`joined rooms reached the limit; later rooms are not listed`), and its messages are still applied; the room list event names every joined room and says which have no row, and the server log says `rooms listed: <n> joined, <m> without a row`. A server without `rooms` gets no `room_update` applied (N161). Rooms learned without a listing (from messages, or the probe's partial listing) get a row only while the sidebar holds fewer rows than the limit; the first one refused is logged once per sign-in (again after a sign-out; `rooms learned without a listing reached the limit; later rooms are not listed`), and its messages are still applied. The rows are the first rooms learned, while the store keeps the rooms used most recently: a room past the limit gets no row until a sign-out, though the store may keep its messages, and an early room the store dropped keeps its row. | `store.Limits.Rooms` | `TestRoomRecordLimit` |
| Reaction sets on one message | 1 000 | Further users' sets are counted but not kept. | `store.Limits.ReactionSets` | `TestN37_ReactionSetsPastLimitCountedNotKept` |
| Emojis in one user's reaction set | 256 | The first 256 distinct, in the order given, are kept; the rest are dropped with a log line, and nothing shows in the UI (N37). | `store.Limits.ReactionEmojis` | `TestN37_ReactionEmojisPastLimitDropped` |
| Members kept for one room | 10 000 | The list is cut; `member_count` is shown. | `store.Limits.Members` | `TestN37_MemberListCut` |
| People kept of the answer for a room not joined (D§4.3, slice M4.4a5, `docs/briefs/M4.4a5.md`) | 10 000 | The first 10 000 accounts are kept; the total counts all. | `client.MaxAskedPeople` | `TestMemberAnswerCap` |
| Rooms whose `retry_after` for that ask is kept (D§4.3, slice M4.4a5) | 64 | The one that ends first goes; those that ended go. Each keeps the error's code and at most 1 KiB of its message, and no data. | `client.maxAskWaits`, `client.maxWaitMessage` | `TestMemberAskWaits`, `TestMemberAskWaitCut` |
| Kept user objects | 50 000 | Past it, trimmed to 45 000: users who are in no kept room's member list and wrote no kept message go first, then the least recently changed; your current `user_id` is never dropped, an earlier one can be, as in the byte row above (slice M2.4f1). | `client.MaxUsers`, `client.keepUsers` | `TestKeptUsersCap` |
| IDs marked as taken over by another account (D§4.3, N94) | 4 096, and 1 MiB of IDs | The oldest marks go. The name that messages under such an ID record may then count in the people index, though it may be the first account's. A mark stays when the kept users are trimmed and when the account is removed. | `client.maxTakenIDs`, `client.maxTakenBytes` | `TestN94_TakenOverMarksBound` |
| IDs remembered of accounts the server removed on this connection (N74) | 1 024 newest and 1 024 earlier ones, and 1 MiB of IDs in all | Any one is forgotten; for the bytes, the earlier ones first, and an ID longer than that alone is not remembered. A record of a forgotten one that arrives late applies again. | `store.maxRemoved`, `store.maxRemovedBytes` | `TestN74_EarlierIDsBounded`, `TestN74_RemovedIDsBytesBounded` |
| People in the people index (D§4.3) | 50 000 | The index holds the first 50 000 (members visited in room-id order, then user_id order in a room); the others are not found by name (a valid ID is still sent as typed). One rebuild takes at most 200 000 members from the store's member lists (each room's whole list is still built and sorted before the cut, and each name is cleaned whole: D§9.10), and runs at most once a second after a frame that changes a held room's record or a kept name, or the store's eviction drops a room (a trim of messages marks nothing): the first change at once, later ones together at the second's end, so the index may be 1 s behind; a change that waits when the connection ends and the client reconnects is built then, within the second if need be; a stop or a sign-out builds none (slice M3.2a5). A room with no complete member list also counts its senders (slice M3.3a1): the store keeps each room's distinct senders as messages apply and drop, so the senders pass of a rebuild reads at most the members' remaining visits of them, by user_id, and a user it skips (one whose newest membership seen is a leave) is read too; a message from a sender the index does not count yet, in a room whose set the visit bound did not cut, marks a rebuild, and so does one from a sender whose newest membership seen is a leave (bounded by the once-a-second rebuild), and one that is its sender's newest and records another name than the index has for them, for a sender whose recorded name counts (N86, D§4.3; the snapshot in a `reply_to` too, for a sender the index counts); a system identity, any other message of a sender already counted and a sender that a cut room's set lacks mark none. For the `@` popup (slice M3.3a2) a rebuild also keeps the names of the users a room's set counts that the index holds no person for (its senders, by the kept name, else the recorded one, and members past the 50 000), the newest recorded name of each sender with no kept one, and, for each collision key of the `user_id`s of the people and those users, the first two `user_id`s in byte order (the look-alike of D§4.3; one alone is kept for a typist the index does not hold, slice M3.9b1), and counts the people and those users, each once, by that key too (a name that is another's `user_id`) and by the collision key of their shown name (a name two of them have, D§4.3); a member past the 50 000 is listed by the popup with its name and counts for look-alikes and shared names. | `client.MaxPeople`, `client.MaxPeopleVisits` | `TestPeopleIndexBounds` |
| Notice ring per room; server notice log | 200; 500 | Oldest dropped. | `ui.maxNotices`, `ui.logMax` | `TestPaneNotices`, `TestServerLogRing` |
| Typing entries per room; per connection | 50; 1 000 | Further ones ignored until another goes; a refresh of one kept is taken. A name a notification sent is kept as `sanitize.Ident` shows it, and only its first 2 048 bytes are read. One whose `user_id` is over 256 bytes is ignored (slice M3.9b1). | `client.MaxTypingRoom`, `client.MaxTyping`, `client.MaxTypistIDBytes` | `TestTypingLimits`, `TestTypingBytesLimited` |
| Muted rooms (`status` mutes of one connection) | the room limit above; 1 MiB of room ids together | A mute of a room not yet muted is not kept past either, and one line is logged (`muted rooms reached the limit; later rooms' mutes are not kept`) until the mutes are dropped (§4.5.4, N159). The mutes held for a frame that lists `status` (D§8.14) have the same bounds. A change to a muted room and every unmute still apply. A `room_id` that is not a valid room id (§2.4) is ignored. | `client.maxMuteIDBytes`, `store.Limits.Rooms` | `TestStatusMutedRoomIDBytesCapped`, `TestStatusMutedRoomsCapped`, `TestN159_HeldMutesCapped` |
| Read cursors the server sent, kept (D§4.5, slice M3.8a1) | one per room the store holds (the room limit above) | A cursor for a room the store does not hold is ignored; a room's goes when the store drops it. | `store.Limits.Rooms` | `TestServerCursorsBounded` |
| Read cursors unsent and sent, kept (D§4.5, slice M3.8a2) | one per room the store holds (the room limit above), and at most 20 send times | Nothing is kept for a room not held, nor, once the session is live, unsent for one not joined; a room's goes with its `R`. | `store.Limits.Rooms`, `client.cursorBurst` | `TestCursorSendBounded` |
| Moved messages remembered by `Trim` (D§4.4) | 10 000 | Oldest forgotten. | `store.Limits.Moved` | `TestMovedRememberedBounded` |
| Recovery buffer per room | 10 000 records | D§6.3 | `client.BufferMax` | `TestVP4_OverflowRestartsAboveDropped` |
| `append` text shown per embed | 256 KiB, counted after its edits (U+0008, U+000C) | The end is cut and marked `[truncated]`, and the rest is not read: the server keeps the first part (§4.8.5; the user, 2027-01-01). | (planned) | (planned) |
| `append` bytes read per response, edits and removed text included | 16 MiB | Reading stops; what is shown stays until the closing snapshot. | (planned) | (planned) |
| `append` text kept, all messages together | 4 MiB | The text of the message longest out of view is dropped, and asked for again when it is back in view. | (planned) | (planned) |
| Terminal embeds | D§9.4 | | (planned) | (planned) |
| One image preview (D§8.10): bytes fetched, bytes of the answer's headers, pixels its header states, time of the fetch and the decode (the wait for a decode not counted), memory of one decode | 20 MiB; 64 KiB; 25 000 000; 30 s; 320 MiB (slice M3.12b, `docs/briefs/M3.12b.md`). The memory is the most the decode allocates, but for a PNG's garbage (below), worked out from the file before it, for the sender picks the bytes a pixel takes. So these are refused under 25 million pixels: a progressive JPEG over about 22.2 million (4:2:2), 17.6 million (4:4:4), 18.5 million (CMYK with two parts sampled at half) or 13.9 million (other CMYK); a 16-bit PNG over about 20.9 million, or 13.9 million interlaced, less with a large file (18.8 and 12.5 million at 20 MiB); an 8-bit PNG only when very wide: one row over about 13.9 million, two over 20.9 million, interlaced under a dozen rows over 11.9 (one row) to 24 million, and at 25 million pixels with a file of over 16 MiB also three rows, or interlaced and wider than about 26,000 pixels (`TestWidePNGs`); a lossless WebP over about 17.1 million, and a lossy one with alpha over about 12.5 million, less by the file's own size (14.0 and 10.2 million at 20 MiB), for either can hold 218 MB of Huffman tables whatever its size. A WebP counts as long as it says it is, for that much is taken before it is read. The other common kinds reach 25 million (`TestLargestPictures`). A PNG with another chunk before its header counts as 16-bit and interlaced, a WebP whose chunks can't be followed to its picture as one with alpha. For a PNG, twice what it uses is counted: its file can have small tables and buffers made again and again, and Go lets such garbage grow by about as much as is in use before it collects it. In use is what the whole program holds, not only the picture, and the rest of it is not counted: a PNG of 1 by 1 pixel and 19 MiB of empty chunks, counted as 34 MiB, grew the heap by 36 MiB in a program with nothing else, and by 233 MiB in one that held 200 MiB. The pictures kept (the row below) are in use too, so beside them that garbage can grow the heap by about as much again. Go may still hold the last picture's garbage beside it. A preview in the room is then kept at 800 by 480 pixels at most (the `v` view's picture at its own size: its row below), its shape unchanged, each side at least 1, never enlarged, as 4 bytes a pixel, each the mean, by alpha, of the pixels it stands for (`preview.MaxWidth`, `preview.MaxHeight`, `TestShrinkSizes`; slice M3.12c1, `docs/briefs/M3.12c1.md`). It is made small while the decode's turn is still held, so at most one decoder's picture is in memory, beside the `v` view's kept one; that, like the end of a decode, does not count towards the 30 s. | No picture: `preview`'s error says `too large`, or `no answer` when the time ends before the last byte or the answer's headers are over their limit; the UI says it in a line `no preview: …` under the card (M3.12c2). | `preview.MaxBytes`, `preview.MaxPixels`, `preview.Timeout`, `preview.MaxMemory`, `safeget.maxHeaderBytes` | `TestFailureWords`, `TestDecompressionBombs`, `TestReadsAreSmallAndStop`, `TestDecodeMemoryLimit`, `TestDecodeMemoryCounted`, `TestLargestPictures`, `TestWebPPart`, `TestHeaderLimit` |
| The write of a file (D§8.7; slice M4.2a1, `docs/briefs/M4.2a1.md`): bytes of a refusal's reason, bytes of the answer's headers, bytes of the `write_url`, bytes the system holds that the other side has not got | 4 KiB; 64 KiB; 8 KiB; about 512 KiB (a send buffer: Linux may allow less, or up to twice that) | A longer reason is dropped, and the refusal gives its number alone; longer headers are `no answer`; a longer `write_url` is `the server gave no address to write to`, with nothing dialed; past the send buffer the write waits. The file itself has no limit of ours: it is read as it is sent. | `safeget.maxReason`, `safeget.maxHeaderBytes`, `safeget.maxWriteURL`, `safeget.sendBuffer` | `TestN206_PutAnswers`, `TestN23_WriteOnlyToTheServersOwnOrigin`, `TestPutSendBuffer` |
| Failed uploads kept as rows (D§8.7; slice M4.2a7, `docs/briefs/M4.2a7.md`), with a name of at most 64 cells and a reason of at most 200 | no limit on their number: each needs a file the user sent, at most 10 a message, and `d` removes it | Kept until discarded, the server shows the file after all (slice M4.2a8), a sign-in as another user, one whose session cannot take the old outbox over (a failed `Adopt`), or the end of the program. | `ui.maxNameCells`, `ui.maxReasonCells` | `TestFailedUploadNames`, `TestFailedUploadWords` |
| The files of one message (D§8.7, "Several files in one message"; slice M4.2b2, `docs/briefs/M4.2b2.md`): their number; how long one waits for those before it | 10; 1 minute after the result | A post with more is refused, and every file stays the caller's; after the minute all that wait start, in order | `client.MaxFiles`, `client.uploadStartAllAfter` | `TestSeveralFilesRefused`, `TestN109_SeveralFilesStartWithinAMinute` |
| Writes followed after a failure or a cancel (D§8.7, step 7; slice M4.2a8, `docs/briefs/M4.2a8.md`): ids, the last `log_id` read, the room then and what its snapshot showed; no snapshot, no file and no name | no limit on their number: each needs a file the user sent, at most 10 a message | Kept until the file comes, the message is deleted (by the cleanup too), a sign-in as another user or a failed `Adopt` drops the outbox, or the end of the program. | `client.outbox.followed` | `TestUploadOutcomeReadsOnlyNewSnapshots` |
| Entries looked at under the config and state directories, to tell that a file to send is none of apron-tui's own (D§8.7; slice M4.2a1, `docs/briefs/M4.2a1.md`) | 10 000, all the directories together | The listing stops, and the file is refused: `can't send any file: too many files in <folder> (limit 10,000)` (`docs/briefs/fix-upload-large-state-folder.md`). | `sendfile.maxEntries` | `TestOpenOwnFilesCannotBeTold`, `TestOpenSaysWhyItCantTell` |
| Image previews kept, all servers (slice M3.12c1, `docs/briefs/M3.12c1.md`) | 64 MiB, counted by the pictures' pixels, 4 bytes each: 43 of the largest. A PNG's decode can grow the heap by about as much again as they take (the row above) | Those longest out of view are dropped first; one in view never is, also when that leaves the limit passed, which the screen's size bounds. A dropped one is fetched again when back in view while still open (M3.12c2). | `client.MaxPictureBytes` | `TestPicturesKept`, `TestPicturesLimit`, `TestPicturesProperty` |
| The `v` view's picture, one for the whole program (D§8.10; slice M3.12e1, `docs/briefs/M3.12e1.md`), and its pieces while it is enlarged (slice M3.12e2, `docs/briefs/M3.12e2.md`) | At its own size, 4 bytes a pixel, never made small: at most 25 000 000 pixels, the most a preview may have, so at most 96 MiB. It is held beside the 64 MiB above and not counted there. The decode that makes it takes up to 320 MiB (the fetch row above), and while it is copied to 4 bytes a pixel the decoder's own picture and the copy are both held, and nothing more for a very wide one. While it is shown, Bubble Tea also keeps it fitted to its box (`picture.canvas`, `image_render.go` of `charm.land/bubbletea/v2`): 4 bytes a pixel, the box's cells (at most 297 by 297) times the pixels it draws in each (the cell's own; 1 by 2 with half-blocks). The box is wider and higher than the picture by less than a cell at most, so that canvas is at most about 96 MiB more. Enlarged (slice M3.12e2, `docs/briefs/M3.12e2.md`), no other copy of the picture is made: Bubble Tea keeps a canvas for each piece on screen, and for those seen last as many as have no more cells than one screen, about two screens of cells in all beside the pieces that stick out past its edges (on a full Retina screen about 60 MB in apron-tui, and as much in the terminal); with sixel and iTerm2 images one canvas of what is on screen. What is encoded from it for the terminal is held beside it while it is sent, and with Sixel and iTerm2 as long as the canvas | One past the pixel limit is `too large`. It is let go when the view closes, or goes to the text or to another file, before the next one is asked for. | `preview.MaxPixels` | `TestKeptAtItsOwnSize`, `TestViewHoldsOne`, `TestViewPiecesBound` |
| One picture downloaded by itself (D§8.10; slice M4.3a, `docs/briefs/M4.3a.md`): bytes fetched; else the limits of one preview above | 5 MiB; a stated length over it is refused unread, else reading stops one byte past it | The card says `p: preview · large`; `p` fetches it, up to 20 MiB. Also held so: one too large by its pixels, its decode's memory or its time. | `preview.AutoBytes` | `TestFetchByItselfLimit`, `TestAutoPicturesReason` |
| All downloaded by themselves, all servers, until quit (slice M4.3a) | 200 MiB of body bytes, also of those cancelled, failed or too large; the total is looked at before a fetch starts, so those that run then, one a server, may each pass it by 5 MiB | None starts; the status bar says `200 MiB of pictures loaded: p loads the next` once; cards keep `p: preview`. | `ui.autoTotal` | `TestAutoPicturesTotal` |
| Closed pictures remembered with `auto_pictures` (D§8.10; slice M4.3b, `docs/briefs/M4.3b.md`), all servers | 1 000, each as a hash of its key (and of its address where it has no `embed_id` of its own), so of a fixed size | The one closed first is forgotten. With `"show"` it opens again. One closed before its picture came is then fetched again, also under 8 terminal rows, where it stays closed; but where it was forgotten while the setting was `"download"` it stays closed until `p` opens it, also after a change to `"show"`. | `ui.maxClosedPictures` | `TestAutoShowForgets`, `TestAutoShowClosedBytes` |
| Image previews one `p` opens for a message (D§8.10) | 10 | The first ten files that have a preview open; the cards after them keep only `o: link`. | `ui.maxPreviews` | `TestPreviewFirstTen` |
| Rooms learned without a listing (from messages, or the probe's partial listing) | the room limit above | As the Rooms row above says. | `store.Limits.Rooms` | `TestRoomListLearnedRoomsCapped` |
| Joined rooms of one server | the room limit above; the session notes at most 64 more joined rooms with no row (`client.droppedExtra`) | As the Rooms row above says. | `store.Limits.Rooms`, `client.droppedExtra` | `TestRoomListJoinedFloodBoundsStoreAndSession` |
| A HEIC photo made a JPEG (D§8.7; slice M4.2b4, `docs/briefs/M4.2b4.md`): the time from the look for the tool to the cleaned JPEG; the photo; the tool's JPEG; bytes kept of what the tool prints; conversions at once; what the program's end waits for their folders | 30 s; 100 MiB; 256 MiB; 64 KiB; 1; 1 s | Past the time the tool and what it started are killed and the photo counts as not converted, also where a read of it, or of a folder of `PATH`, hangs; a larger photo is not converted, and a larger JPEG is a failure (`it is too large`); the rest of what a tool prints is dropped and none is shown; a further conversion waits, in order, and its 30 s start with it | `sendfile.convertTime`, `sendfile.maxPhoto`, `sendfile.maxJPEG`, `sendfile.maxToolSays`, `sendfile.closeWait` | `TestConvertLimits`, `TestConvertToolPrints`, `TestConvertOneAtATime`, `TestConvertStopped`, `TestConvertCloseWaitsOnce`, `TestConvertToolLookHangs` |
| The path of `/upload` (D§8.8; slice M4.2a5, `docs/briefs/M4.2a5.md`): names of a folder read; rows listed; reads that have not ended at once; symlinks looked at at once, all lists together, and the time a folder's symlinks get | 20 000, in the system's order; 200; 8; 64; 1 s | The edge shows the count with its `+`, also where all rows fit (`1–3 of 3+`), one match is listed, not filled in, and a text that fits none says `nothing among the first 20000 names in <folder> starts with …`; more matches are left out, with the `+`; a ninth read is refused, `can't read <folder>: other folders are still being read`, and the list closes; a symlink not told is listed as a file. A folder being read is not read twice | `sendfile.MaxNames`, `ui.compPaths`, `ui.pathReadsMax`, `sendfile.linkSlots`, `sendfile.linkWait` | `TestListBound`, `TestPathBounds`, `TestPathFillNotPartlyRead`, `TestCompMorePathOnly`, `TestListSymlinkNeverTold` |
| `#` popup matches | 200 | The popup keeps the first 200 rows, and its edge reads `1–8 of 200+`; working out the rows visits each room at most once. | `ui.compRooms` | `TestCompletionRoomsCap` |
| `@` popup matches | 200 | The popup keeps the first 200 rows, and its edge reads `1–8 of 200+`. | `ui.compPeople` | `TestCompletionPeopleCap` |
| Server commands kept for the `/` popup | 200 | The first 200 the server lists are kept, after the local rows; the rest are left out, and the edge reads `of 200+` while one left out matches the word. | `ui.compServerMax` | `TestCompletionServerCapEdge` |
| Roles kept for one user (D§4.3) | 16 | The first 16 that are not `""`, in the server's order (slice M4.4a1). | `client.MaxRoles` | `TestN203_KeptRolesAndStatusCut` |
| Length of a kept role, and of a kept status (D§4.3) | 256 bytes each | Cut at a character's start (slice M4.4a1). | `client.MaxFieldBytes` | `TestN203_KeptRolesAndStatusCut` |
| Earlier `user_id`s linked to one kept user (N87) | 64 | A further one is not linked: it keeps the name it has, without the account's later renames. | `client.maxOldIDs` | `TestKeptUsersOldIDPastBoundLeavesEarlierAccount` |
| A token read by `--token-stdin` | 16 KiB | Refused: `the token is too long`. | `apron-tui.maxToken` | `TestReadTokenAtLimit`, `TestTailTokenFlagErrors` |
| The draft | 256 Ki runes (so up to 1 MiB of UTF-8) | Typed or pasted text past it is cut, and the status bar says `the input holds at most 256 KiB: the rest was left out`. A completion that would pass it inserts nothing, keeps the popup open and says `the input is full; not inserted`. Loading a message to edit is refused (`too long to edit here`), and so is putting a failed post or a saved edit back (`no room in the input for it: d discards it`). A recalled history entry is cut, with no message (D§8.7). | `ui.maxDraft` | `TestPasteCutSaysSo`, `TestCompletionPastLimitSaysSo` |
| The undo steps of one text: a draft, an edit, a title or the command line (D§8.3; slice M4.1d1, `docs/briefs/M4.1d1.md`) | 200 steps, and at most as many deleted runes together as a draft may hold | The oldest steps go; the last one stays, so it can always be taken back. A step keeps what it changed, not a copy of the text. | `ui.undoSteps`, `ui.maxDraft` | `TestUndoBounds` |
| The text read back from the draft's editor (D§8.3; slice M4.1d2, `docs/briefs/M4.1d2.md`) | four bytes for each character of the draft's limit, and at most that many as the input takes it | The input stays as it was, the file is kept and named when apron-tui ends. One byte more than the limit is read, never more. | `ui.draftFileBytes`, `ui.maxDraft` | `TestDraftEditorKeepsFile` |
| Asks for the title of a `#room_id` no list has named (M3.10e, docs/briefs/M3.10e.md) | each ID once per connection, 4 waiting, 64 per connection; the first 8 different IDs of one text; an ID of at most 256 bytes | Stays as written; the rest wait for a free place or the next connection, an ID past 8 or 256 bytes is not asked about. | `client.askSlots`, `client.askMax`, `render.MaxRoomIDs`, `client.MaxAskID` | `TestAskRooms`, `TestAskRoomsLongID`, `TestAskRoomsPerMessage` |
| The ask of an `Enter` on a link to a room not known (M3.10j2, docs/briefs/M3.10j2.md) | one request per session, an ID of at most 4 096 bytes, 30 s from the latest `Enter` for it | An ask about another room drops the older one; a longer ID is not asked about, and the bar says it is too long. An ID of at most 256 bytes stays marked as asked until the connection ends, one for each room asked about, with no cap: each takes a key press (the user, 2026-12-25). The ask for the people of a room not joined (D§4.3; slice M4.4a5) takes an ID of at most the same length. | `client.asks.user`, `client.MaxRoomAskID`, `client.NotJoinedTimeout` | `TestAskRoomOne`, `TestAskRoomPast`, `TestMemberAsked` |
| Rooms not joined learned for `#room_id` (M3.10d, docs/briefs/M3.10d.md): those of earlier lists and answers to asks (M3.10e), beside the two lists in place | 500 rooms per server, each title cut to 4 096 bytes, an ID of at most 4 096, and so the ID of a thread's room that an answer or `updated` names | The oldest is forgotten; a longer title is cut at a rune's start, a room with a longer ID is not learned, and a longer ID of a thread's room is taken as none. | `ui.maxEarlierRooms`, `ui.maxLearnedTitle`, `ui.maxLearnedID` | `TestKnownRoomLimit`, `TestAskedRoomsLimit`, `TestLearnedParentLimit` |
| Rooms not joined, listed for `/join` and the switcher; a room's threads not joined, listed for the switcher (M3.7a3, docs/briefs/M3.7a3.md) | 500 each | `NotJoined.More` counts the rest; only the kept records are read in full. | `client.MaxNotJoined` | `TestNotJoinedCap`, `TestNotJoinedThreadsParse`, `TestSwitchThreadsBound` |
| Timed-out room requests of one connection | 64 | The oldest is forgotten (N13, D§6.5). | `client.MaxLate` | `TestN13_TimedOutRequestsBounded` |
| One-room relists waiting for a free slot | 64 rooms (four in flight) | A further ask is dropped and logged at debug level (`one-room relist dropped: too many wait`); one room asked twice is one request (D§5.3 "A relist of one room"). | `client.relistQueueMax`, `client.relistSlots` | `TestRoomListRelistSlotsAndQueue` |
| Rooms waiting on one pending relist | 64 | The thread is applied alone, forced, as a failed parent step does. | `client.relistWaiterMax` | `TestRoomListRelistWaitersAreBounded` |
| Held replies waiting on all relists | 256 replies, 16 MiB of raw record together | Past either, the thread is applied alone, forced. | `client.relistHeldMax`, `client.relistHeldBytesMax` | `TestRoomListRelistWaitersDedupedAndHeldBounded`, `TestRoomListRelistHeldBytesAreBounded` |
| Sent rows of one room | 50 | The oldest is dropped. | `ui.maxSent` | `TestSentRowsBounded` |
| Key log of `apron-tui keys` | 500 events | The oldest is dropped. | `ui.maxLog` | `TestKeysScreenFits` |
| A terminal recording file, as the terminal-matrix tests read it (`apron-tui keys --record` writes one without this check) | 64 KiB | `ui.ParseRecording` refuses it: `recording too large`. | `ui.maxRecording` | `TestParseRecordingErrors` |
| An OSC 52 copy: of the sign-in link, of what `y` copies, of a link that a menu row or `c` copies, of a person's ID that the member list's `c` or its menu copies, or of an address in the `o` view | 100 KiB | Nothing is sent; `Copy` and `Sequence` return `ErrTooLarge`, and `y` says `too large to copy; press v` (`too large to copy; Enter, then Read as plain text` where `v` would show the picture), or `too large to copy` where `v` does not open; a link and a person's ID say `too large to copy`; the `o` view says `too large to copy; select it here` and starts no browser (D§8.6). | `notify.MaxCopy` | `TestCopyTooLarge`, `TestCopyLimit`, `TestCopyLinkTooLarge`, `TestLinksLimit` |
| The sign-in paste | 8192 bytes | Refused: `this address is too long` (§4.12.2, D§7.3). | `auth.MaxPaste` | `TestPasteReaderLimit` |
| An address drawn as a terminal link (D§9.3; slice M3.10l, `docs/briefs/M3.10l.md`) | 2 048 bytes | No terminal link; it is drawn as ever, and `o` still lists it (on an unsent message `o` does nothing). The links of a frame take at most 2 088 bytes for each of its rows; from the top down, an address that no longer fits has none, and a shorter one below it still may. | `ui.maxTermLink`, `ui.linkOverhead` | `TestTermLinksLongest`, `TestTermLinksBytes` |
| Input history, all rooms together, in memory | `input_history_mib` MiB (default 5) | The oldest entries go, from whichever room holds them; a text larger than the whole limit is not saved. | `ui.defaultHistory` | `TestHistoryLimit` |
| `input_history_mib` | 64 (default 5) | A larger value, or one that is not a whole number, keeps the file from loading, with an error that names the file and the key. It is the one limit with a config key; the store's limits are the `store.Limits` struct, set in code. | `config.MaxInputHistoryMiB` | `TestLoadInputHistoryMiB` |

| File limit | Limit | Past it | Constant | Test |
|---|---|---|---|---|
| A config file (`config.toml`, `servers.toml`) | 1 MiB | Refused as `<path> is larger than 1 MiB`, never read cut. | `config.maxFile` | `TestLoadSettingsSizeLimit` |
| An account file (`account.json`) | 64 KiB | Refused as `<path> is larger than 64 KiB`; a save that would pass it writes only the known keys. | `auth.accountLimit` | `TestAccountFilePastLimit`, `TestSaveDropsUnknownKeysOverLimit` |
| The positions file | 4 MiB | Read as discarded, unless a newer apron-tui wrote it (D§9.6). The UI then starts with no saved positions and says nothing; `tail` says `tail: <path> is larger than 4 MiB; it will be replaced` (or `; it is ignored`, when it saves no positions). A save that would pass it leaves rooms out, other users' first, longest room id first (D§7.7). | `persist.positionsLimit` | `TestLoadOversizedPositionsIsDiscarded`, `TestSaveOverLimitDropsLongestIDRooms` |
| `debug.log` | 10 MiB | Rotated; one old file is kept. | `debuglog.MaxSize` | `TestRotate` |
| `reads.log` | 1 MiB | Rotated; one old file is kept. | `debuglog.ReadsMaxSize` | `TestOpenServerFileReadsLog` |

---

## 5. Connection lifecycle

### 5.1 States

```text
Idle ─> Connecting ─> AwaitServer ─> SigningIn ─> Listing ─> Live
              ^                          │           │         │
              └──── Backoff(n s) <───────┴───────────┴─────────┘  (transport lost, timeout)
SignedOut  <── auth `denied`, or an id-less `denied` error (no automatic retry, §1.1)
```

The status bar always shows the state and, when there is one, the reason
(except while a question asks, D§8.2, a result shows for 10 s, D§8.1,
`/notify test` counts down or its result stands, with no time limit, D§8.11,
or an ask about a room runs, D§9.3; and, while the server is live only, under
the hint for unread messages above, D§4.5, or `converting IMG_1.HEIC…`,
D§8.7):
`connecting`, `signing in`, `syncing`, `live`,
`reconnecting in 12s · <title> · connection refused · Ctrl+T now`,
`signed out · <title> · <reason>`, `disconnected · <title> · <reason>`.
The last error also goes to the per-server notice log. The words of a
connection that is not live (slice M2.4d, brief docs/briefs/M2.4d.md):

- The state slot counts down to the next connection: `in 12s`,
  `in 1m 05s`, past ten minutes `at 14:52` (a long `retry_after`), a
  tick a second while the current server waits. With no wait, or once
  it is over, it reads `reconnecting` alone, without `Ctrl+T now`,
  until the dial starts a moment later: then `connecting`, with no
  reason.
- The reason slot holds the session's short reason (`Brief`): for a lost
  connection what the full reason holds in its parentheses, a close's
  `1012 service restart` or `1012 service restart: "deploy"` (the
  server's close reason, quoted), or `reset`, `timed out`, `closed
  without a close frame`; within the wait of an id-less `retry_after`,
  its message (`Server at capacity`), except a busy account lock (its
  own message) and an id'd `retry_after` reply whose wait is at least
  as long (the reply's message); for any other end the reason itself,
  such as `connection refused`. The full reason goes to the logs.
  Server text, so drawn through `sanitize` and cut at 200 characters.
- `Ctrl+T now` stands after the reason, behind the same faint separator.
  At narrow widths the key hint on the right goes first, then
  `Ctrl+T now`, then the reason is cut (to 12 cells at least, else left
  out); the countdown is never dropped before the title. A reason
  narrower than 12 cells is drawn when it fits whole, whichever reason
  stands in the slot.
- A signed out or disconnected server shows its reason, every sign-out
  reason included (an id-less `denied` among them); one with none reads
  `the server signed you out`. A server signed out from the start (no
  stored account) has been told no reason: `signed out · <title>`
  alone. The sidebar heading keeps
  `signed out · Enter to sign in`.
- The reason slot takes N79's problem first, then the state's reason
  (waiting, signed out, disconnected), then the server's latest error
  without a request, until the next connection starts (N93; slice
  M2.4e2). Connecting, signing in, syncing and live give no
  reason of their own. Only the current server is shown: the sidebar
  has no countdown.

Three additions to the state:

- `no reply` in the warning color as soon as any written request has
  waited more than 5 s, but for the deletion of a message that an upload
  left empty (D§5.4; slice M4.2a8): the outbox's count after the title
  (slice M2.3b2), not a state text, so it shows beside `reconnected` too. A
  half-open connection is not detected until the ping timeout, and
  `live` alone over a dead link would mislead (V-UX-12).
- `guest (new identity)` next to the title while the account is a guest
  account without a token (decision D1; D§5.7; but D§8.1 on a picture).
- `reconnected 14:02 (1012 service restart)` in live's place for a
  minute after a connection that was live goes live again in the same
  session, so a restart is noticed at the time. The time is when it went
  live again; the reason is the short reason of the drop that ended the
  live connection, not of the failed attempts after it, drawn through
  `sanitize` and cut to the room the title leaves; with none,
  `reconnected 14:02` alone. A drop during the minute ends it; a new
  sign-in after `signed out` is a new session and shows `live`. A
  recovery capped by the page cap adds nothing here: each room's gap row
  says it. The held hint (N120, D§4.5) waits for the minute to end. The
  server log (D§8.13) keeps it.

### 5.2 Connect and sign in

1. **Dial** the address with `coder/websocket`.
   - No `Origin` header (§4.12.4: an app sends none).
   - **Redirects are refused**, so a token cannot reach another address
     (§3.2.1). The library follows redirects by default, so the client passes
     its own `HTTPClient` whose `CheckRedirect` returns an error (S-M6).
   - Read limit 16 MiB (§1 asks for at least 256 KiB; the library default is
     32 KiB). A `history` page is one frame, and 200 records of long messages
     pass 1 MiB (N13).
   - `ws://` is allowed only for a loopback host (D§9.5 defines loopback), or
     after a yes (N79): before anything is sent, `login` and `tail` ask
     "Insecure connection to <address>. Do you wish to continue? [y/N]" on
     the terminal, every time, defaulting to no; the yes is never saved.
     Without a terminal the answer is no. `--insecure` is for development:
     it answers yes ahead of time. It allows cleartext and nothing else: it
     never turns off certificate checks. The UI asks from M2.3.
2. **`server` frame.** Wait for it (10 s), then store it. The client does not
   send first, though §3.2.2 would allow it: it needs `server.auth` to pick a
   scheme. Notifications that arrive before `auth` (a `~private` welcome, B.1)
   are shown.
3. **Ping.** If `server.ping` is set, send exactly `{"method":"ping"}` at that
   interval, clamped to 5 s – 10 min (D§9.8), starting now, also before
   authentication (§1). A later `server` frame resets the interval. No frame
   at all for 2 × interval + 10 s means the connection is dead. Without
   `server.ping`, or with `ping` 0 or less (N41), the client sends
   WebSocket-level pings every 30 s for the same check: a frame or a pong
   resets it, and 70 s of silence ends the connection.
4. **`auth`.** Take the per-address token lock, read the account (D§7.6), and
   send what the account's scheme says:
   - `token`: `auth {scheme:"token", token, name?, agent:"apron-tui/<ver>"}`
     (§3.2: `name` works with any scheme; `--name` asks for one, as with an
     invite, B.3);
   - `guest` without a token (P-M5; decision D1): `auth {scheme:"guest",
     name?}`. The identity will be a new one (D§5.7). If the latest `server`
     frame no longer offers `guest`, nothing is sent: the state is
     `SignedOut`, with the reason `this server no longer offers guest
     sign-in`.

   From the moment `auth` is written, rooms in phase `pending` buffer their
   live records (D§6.3). Wait for the result, then release the lock.
   - `you` present: signed in. Save `result.token` at once if present, unless
     the session is ephemeral (D§7.6).
   - `denied`: go to `SignedOut`. The UI offers sign-in in place (D§7.1).
   - `retry_after`: wait `data.retry_after` (clamped), or what is left of
     an id-less wait in force if that is longer, then retry (N157).
   - `unsupported` (the server stopped offering the scheme): `SignedOut`.
   - `invalid_params` or `too_large` (the server rejected a value we sent,
     such as the guest name, §1.1): `SignedOut` with the server's message.
     Sending the same request again would fail again.
   - A result with neither `you` nor an error: `SignedOut` (N42).
5. **After the result** (a sign-in's notifications come after it, §3.2.2):
   - compare `you.user_id` with the identity of the previous connection; a
     different one is an identity change (D§5.7);
   - drop kept statuses and mutes (§4.5.4); apply the `user` frames that
     follow and, with `status`, the `status` frames and your own status;
     without it both are held until a frame first lists `status`, or
     ignored when an earlier frame of the connection did (D§8.14, N159);
   - with `status`, if nobody attends the terminal (focus out, or
     `idle_after` passed), send `status {idle: secs}` now, before the listing
     (§4.5.3; slice M3.9a, docs/briefs/M3.9a.md, B3).
6. **List.** With `rooms`: `room_list {filter:"joined", members:true}`. The
   result is a full listing: rooms kept from an earlier connection that are not
   in `joined` are removed, with their buffers, but for a room only read
   (D§6.4 "Reading without joining"). Then recovery starts (D§6).

The client waits for the `auth` result before it sends `room_list`. Pipelining
is allowed (§3.2.2) and saves one round trip, but waiting keeps the `denied`
path simple. The `latest_log_id` filter of `room_list` (§4.2.1) is not used: a
server may ignore it, and a full listing is always correct. Both are named
deviations from the fixtures' profile (D§6.8).

### 5.3 Requests and replies

- Every request has a string `id`: 16 random bytes from `crypto/rand`, base32
  (§2.4 lets a client choose a random one), new for each operation, also
  after a restart (§1.2).
- `proto.Conn` keeps `pending[id] → waiter`. A frame with `id` and `result` or
  `error` resolves the waiter. A reply with an unknown `id` is logged and
  dropped.
  A request written again under its `id` while it waits (a retry of a stalled
  entry) keeps one waiter and may get two replies: after an error one more
  is awaited, never more than frames written; after a result none (N198).
  The session loop also receives each resolved reply through the Conn's
  handler (`proto.ReplyHandler`), in arrival order with the notifications,
  and applies results from there: a result includes the effect of every
  notification before it (§1), and a sign-in's notifications come after
  its `auth` result (§3.2.2). Waking a waiter alone gives no such order.
- A frame with `method` and no `id` is a notification and goes to dispatch. A
  frame with `error` and no `id` is a connection-level error (§1.1): `denied`
  stops reconnecting, `retry_after` sets the next delay.
- Errors are identified by `code` only. `message` is shown to the user, after
  sanitizing (§1.1).
- The client never assumes order between replies (§1). Where one request must
  apply before another, it waits for the first reply.
- The client uses what the server sends back, not what it sent (§1.1). A sent
  message appears when its broadcast arrives. There is no local echo in the
  store; the pane shows a pending row instead (D§5.4).
- **Size.** A frame that would exceed 256 KiB encoded is not sent (§1). The
  text stays in the input, with a local notice that says how large it is. A
  `too_large` error from the server is shown the same way, and the text is
  kept (P-m8).
- **Timeouts** (30 s without a reply, on a live connection; P-m3):
  - a read (`history`, `room_list`, `ext:command_list`) fails, and a late
    reply is dropped. What the failure leads to:
    - `history`: a recovery failure (D§6.5), so the room does not stay
      `recovering`;
    - `room_list` after sign-in: nothing can proceed without the listing, and
      a server that answers pings but not `room_list` is not usable. The
      client closes the connection and reconnects with backoff, with the
      reason `no room list from the server`;
    - `room_list` for the switcher, and `ext:command_list`: the popup shows
      what the client already knows;
  - a write keeps its waiter. Its row shows `no reply yet` with retry and
    discard. A late result still resolves it, so `pipe` still gets its
    `write_url`. A write that never has a row is dropped at 30 s instead, its
    late result forgotten (§5.4, the `sending` row).

- **A relist of one room** (docs/briefs/fix-joined-rooms-cap.md; spec 4.2.1's
  `room_id` filter). A joined room the store dropped past the room limit
  (D§4.6) is asked for alone: `room_list {room_id, members: true}`, no
  `filter`, on a Live connection that has a listing and `rooms`, by a Watch,
  your own join or create, or the parent of an own or watched thread (up to 8
  parent steps; the parent's row first, then the thread's). The connection
  stays Live and the outbox keeps writing. Only the record whose `room_id` is
  the asked one counts, in `joined` or `not_joined`; a reply that names other
  rooms is never taken as a full listing (a Debug line per connection). A
  room in `joined` is applied as a `room_update` of that one room, forced
  past the limit as a watched or own room is, reading as first listed (D§4.6,
  N96); nothing of a listing changes. A room in `not_joined`, in neither array,
  or answered `invalid_params` is no longer joined and is forgotten as a left
  room is. At most 4 requests are in flight, the rest wait in a first-in queue
  of 64 rooms, and a room is asked once until a full listing comes, unless a
  new Watch asks. At most 64 rooms wait on one request, and the records held
  for threads whose parent has no row yet are bounded in all, at 256 and at
  16 MiB of record bytes; past a bound a thread is applied alone, forced. A
  record asked again for the same room replaces the held one unless that
  would pass the byte bound (then the older stays), and what waits behind
  either waits behind the kept one, a nested record merged the same way.
  `retry_after` (code -32002, `data.retry_after`) or no reply within 30 s gets
  one more try after the clamped wait, with the same id (spec 1.2), and no
  relist of any room goes out during a wait; a second failure
  gives up. `unsupported` or `denied` give up and stop the relists of that
  connection; any other error, or a malformed reply, gives up for that room.
  Giving up sends one Warning event with the server's words. No outcome ends
  the connection or changes the listing (N163, N164). A full listing (a server
  frame, an identity change) forgets every relist and drops a late reply;
  `rooms` going forgets them too.
  A known gap, accepted (the user, 2026-12-26; not seen in use): past the
  noted dropped rooms (the flag of D§4.6), a room the listing never named
  reads as dropped. At the shipped limits the flag needs more than 10 080
  joined rooms: 5 000 rows, 16 rooms with no row that the store keeps, and
  5 064 noted. There, your own join whose result comes before its
  `room_update` asks for that room once; a Watch of a room not joined asks
  each time it is opened, and an answer that it is not joined says
  `<room> is no longer joined on the server`, which is wrong, and makes a
  room open to read load its newest page again.

### 5.4 The outbox: pending, retried, and failed writes

Decision 4, with P-M2 and UX-5. Every write goes through the outbox: `message`
(create and save), `command`, `reactions`, `room_set`, `room_join`,
`room_leave`, `me {name}`. Pressing Enter clears the input at once; the
user can keep typing. A line refused before it is queued (signed out, or
a session that ended, D§8.15's Texts) keeps the draft instead.

An entry is a method and a builder of its params (the M2 design review's
decision 3, D-M3). A post is the first and the default; each other write
joins with the slice that adds it, as a write that says its method, the
queue it waits in (its room), whether it creates or sets state, the
"already holds" and "changed meanwhile" check below, and how its params
are built from the current state (`internal/client/outbox.go`). A write
also says what is particular to it, so that the outbox's step and its
replies never tell the writes apart by their types (the `write` interface
and the interfaces beside it in `internal/client/outbox.go`). Among them:
how its result ends it and, for a write that an error answer ends (a save's
error fails its entry instead), how that error ends it; how an "already
holds" ends it; the event each reports, if any, and what runs once the lock
is released; its capability and the lowest apron version it needs; whether
its check reads history; whether a late error reaches it under an id a retry
replaced (N146); a save's own steps (the missing capability, the rebuild on
a newer snapshot, the writes that ran, what a retry changes for the others in
its queue, the room its message is in now, whose recovery it also waits
for); and what it adds to what the UI sees of an entry. A
creating write is built once, when it is made, and a frame too large is
refused then, as for a post (P-m8). A write that sets state is checked
before each write (but a retry of `no reply yet`, which writes the same frame
again, as the table says), and built from the state as it is then, once
per request `id`: written again with that `id` it goes unchanged, and one
never written is built again. A save is the exception to both: one whose
message has a newer snapshot than it was built from is checked and built
again under a new `id` (the saves paragraph below). Built too large, it fails
with `too large`.

The exceptions are `status` (mute, pause, idle) and `me {status}`,
whichever key or command sends them: the Preferences' pause, the
sidebar's mute and status menus (D§8.14, slices M2.2h3 and h5), M3's
`/mute` and `/status`, and the idle report (D§8.9). Agreed 2026-12-08
when M2.3 was sliced. They go only to a server that is live and lists
`status`, one request at a time per room, per server's pause and per
server's status, and only the answer changes the setting shown (D§8.14
shows `asking…` meanwhile, and says what a server that is not live is
told). They are never queued or retried: mutes and
statuses come back with each sign-in (§4.5.4), a timed mute sent late
would end at another time, and idle belongs to one connection (§4.5.3).
They do not count in `2 unsent`, and quitting does not ask about them.
The idle report differs in two ways (slice M3.9a, docs/briefs/M3.9a.md;
D§8.9). It does not wait for the server to be live: it goes once signed
in, before the listing and while rooms are listed or recover (B3, B9).
And refused with `retry_after`, the state it then has is sent after the
wait (B6), since a lost `idle: false` would leave others seeing you idle
while you type; with the same params it keeps its request `id` (§1.2).

Each entry records the `user_id` it was made under, its request `id`, and when
its frame was **written** to a socket, if ever.

| State | Meaning | What the user sees | What happens next |
|---|---|---|---|
| `queued` | Never written: the connection is down, or the room is not ready (for a save, also the room its message is in now). | `queued (offline)` | Sent after the next sign-in **as the same user**, whatever the wait. A frame that was never written cannot be a duplicate. |
| `sending` | Written, no result yet. | `sending…` | The result resolves it. After 30 s: `no reply yet`, whose menu has `Try again` and `Discard` (M4.1e4, D§8.6). An entry that never has a row (a command with no room, a name write, a leave, a join, a create with no parent, a change of a room, an add or remove) can be neither retried nor discarded: at 30 s, once the server has been heard (a frame or a pong) since it was written, it is discarded, its request forgotten, and the status bar says `<line>: dropped, no reply in 30 s; the server may still do it` (fix-stalled-command-no-row). A new thread is dropped the same way, its row, if it has one ("Where it shows"), with it; until then `d` on the row discards it. Heard says only that the link was alive after the write: one that dies silently just after a frame still drops the entry. With nothing heard since the write the link may have died silently: it is not dropped, but stays `sending` until the server is heard or the dead-link check (§5.2 step 3) ends the connection, when it becomes `unconfirmed` and is sent again with its `id` after the reconnect, as a post is. A retry then writes the same frame again, with the same `id` (§1.2); whichever result comes first resolves the entry. A save whose message has a newer snapshot since is checked and built again under a new `id` instead (saves, below). |
| `unconfirmed` | Written; the connection dropped before the result. | `sending…` | If the next sign-in as the same user is within **60 s of the write**: sent again with the **same `id`, method, and params** (§1.2), after the room's recovery completed; a save whose message has a newer snapshot is built again under a new `id` (saves, below). Otherwise it becomes `failed`. |
| `failed` | An error result (other than `retry_after`), a third `retry_after`, an expired retry, or an identity change. A move, deletion or reaction that did not run does not stay `failed`: it ends (A failure's end, below). | `failed: <reason>`, with `Enter` (try again), `d` discard, `e` edit and resend, `y` copy (D§8.6; M4.1e4) | Nothing, until the user acts. The text is never lost. |

Rules:

- **A failure's end** (fix-refused-actions-end; `internal/client/ends.go`).
  A move, a deletion (not a cleanup, below) and a reaction are *actions*:
  nothing the user typed is in them. A failed action **ends**: it leaves the
  outbox at once, is reported once (`OutboxChanged.Ended`) for the UI to say
  in a box ("Where it shows"), holds nothing and is not counted. It ends
  when the server answered it (`Rejected`, too large, a third
  `retry_after`), and by any other failure when no write of it may have run.
  An action that may have been done stays failed and holds its queue: its
  60 s expired, the answer had no known shape, or any other failure with
  `MayBePosted`. A write of it refused after the user changed ends it;
  `retry_after` then ends it unless it is `MayBePosted`.
  A failed **edit** of the kind that would end an action keeps its row and text
  and holds nothing: what is behind it is written. An edit that may have been
  saved, or whose join was refused, holds. An edit that holds nothing, when
  retried or when it is queued again because its own user is back (never
  written, or each write answered `retry_after`), goes to the end of the outbox,
  so that no two writes of a queue are in flight. A deletion or reaction waiting
  for a join that fails in any way ends with `could not join`, unless it may
  have been done. Posts, commands and every other write are as before. Nothing
  is kept of an ended action: a late answer to it is dropped.
- **Why 60 s.** Servers SHOULD deduplicate by `(user_id, id)`, but how long
  they remember an `id` is implementation-defined (§1.2), and apron-server-go
  forgets it on restart. A late blind retry could post twice, or, for a write
  that sets state, undo a newer change. The limit applies to **every** kind of
  write, also to those that revision 1 called idempotent (N4).
- **Writes that set state are stored as intents**: `room_join {room_id}` and
  `room_leave {room_id}` are the second and third of them built (slice M3.1d1,
  brief docs/briefs/M3.1d1.md): each waits in the queue of its room, so a leave
  waits behind the room's unsent posts; a join is done when the room is a row of
  the session's `RoomList`, a leave when it is not, and then nothing is sent (on
  a connection that went live without a listing, N62, it is sent and the server
  decides); its result or the server's error ends it with one event, a
  `MembershipDone` naming the key, the room and how it ended (no failed entry),
  but the failures of any outbox entry (a third `retry_after`, an invalid reply,
  the 60 s rule, another user, too large to write) leave a failed entry, and one
  the user discards ends with no event; neither is written to a connection whose
  server frame lacks `rooms` (N146, as a command); a room whose recovery failed
  does not hold them, unlike any other write that sets state, as their check
  reads only the sidebar's rows (N143); the room joins or leaves the sidebar
  only through `room_update` `joined` and `left`; `room_set` and `room_join` and
  `room_leave` with a `user_id` follow (slice M3.2a1, brief
  docs/briefs/M3.2a1.md): a create (no `room_id`; top-level in a queue of its
  own, a thread's in its parent's) is a creating write, built once and sent
  again with its `id` by a retry, whose end event carries the result's
  `room_id`; a change (`room_id`, the title and description given, `""` clearing
  one, never `parent_room_id`) is checked against the room's record, compared
  exactly (N142), and done with nothing sent when it holds before any write of
  it ran (none, or each answered `retry_after`, N113; a retry as another user
  starts the count again, a new operation; a written one whose record then holds
  ran, and ends as a result); the record is read only for a joined room on a
  listed connection, else the change is sent; a change keeps no base and, as `me
  {name}`, is never `changed meanwhile`: the newest change wins; an add or
  remove (`user_id`) is never checked against the members held, which may be a
  part of the list (N37). Each ends with one event (`RoomSetDone`,
  `MemberDone`), also for the server's error, `unsupported` among them, which is
  never sent again; none is written to a connection without `rooms` (N146), and
  a change is never written to a server whose frame says `apron` below 10, nor
  an add or remove below 7, since an older one would misread it (a change clears
  the fields left out, an add or remove acts on the asker): one never sent ends
  with the client's own error, one that may have run fails as N146's do
  (`NoRoomsCapability`; `lacks` covers both), and a create is written whatever
  the version (N158); a room's failed recovery does not hold them (N143). The
  writes take room IDs, user IDs and field values, never a command's name; a
  reaction is "add 👍" or "remove 👍" (§4.7: the request carries the complete
  set), built (slice M3.6a1, brief docs/briefs/M3.6a1.md;
  `internal/client/reaction.go`): an intent of adds and removes, `reactions
  {message_id, emojis}` with my set as held when it is written, an add at its
  end in the form given, a remove dropping the entry whatever its stored form,
  emojis compared without U+FE0F. Step 1: every add is in my set and no remove
  is: done, nothing sent, nothing reported. No step 2: it never fails `changed
  meanwhile`, but for a tombstone (N171). My set not known whole fails `SetCut`
  (N37), add or remove: cut, counted and not kept, or past that count's cap, as
  its record was applied. A set a trim, an eviction, `ResetRoom` or `ForgetUser`
  drops later reads as held, empty when none kept (N37, a known gap, accepted
  2026-12-25). Where history can be loaded (the server lists `history`, the room
  is tracked and has a segment), a set that may be behind is not sent either,
  add or remove, nor taken as done (`SetBehind`, N179; `MayBePosted` when a
  write may have run): the greatest of the `message_id`, the `log_id` of my
  set's record in this room and the room's floor lies below the tip segment, or
  my record, not empty, lies in another room (the message moved). The room is
  the message's; for one not held, the room the reaction names, else that of my
  set's record. A set in the list below (N178) is current. `+` and a pick say
  `can't react: later history isn't loaded` (where that does not fit the status
  bar, `can't react: history not loaded`) and send nothing; a reaction that
  fails so at its turn ends, and the box says the long text (A failure's end,
  below). A message the
  session does not hold is reacted to all the same, from my set as held (empty
  when none) where it is not behind. The caller of `Session.React` names the
  queue: the room of the message, or of my set's record; with none, the queue
  of no room, shared with every write that names no room, written at once when
  nothing is ahead of it there (BACKLOG, "The reaction's queue from my set's
  record": the session looking the room up). It is never written to a
  connection whose server frame lacks `reactions` (`NoReactions`,
  `MayBePosted` when a write may have run: one answered `retry_after` did not,
  N113), and the server's error fails it `Rejected`, which ends it (A
  failure's end, below). The session keeps, per
  message, a list of the sets my reactions wrote and got their result for that
  no reactions record has shown yet, oldest first, until the connection ends.
  Each record of my set that comes live, from a recovery's buffer or with the
  start-up page is looked at as it is applied, so the list is empty once those
  echoes are in; those a recovery or history page brings are looked at only at
  the next pick, the newest of them (N178). One equal to a set in the list
  (compared without U+FE0F) is that set's echo, and it and the sets before it
  leave the list. A record equal to none came from another client: the list is
  cleared, and the store's set wins. For step 1 and for the next reaction, my
  set is the newest set in the list, else the store's. Spec 4.7 does not say
  whether the broadcast comes before the result, and a server may log nothing
  for a request that changes nothing (N178). An unconfirmed one inside its 60
  s is sent again with its id, built again under a new id when a newer record
  of my set came since it was built; an edit, a delete and a move hold the
  fields they set and the `log_id` of the snapshot they were based on, and are
  built (slice M3.5a1, brief docs/briefs/M3.5a1.md): each is one `message`
  with the message's `message_id`, in the queue of the room the message is in
  when the save is made (a move: its source room), behind that room's unsent
  posts. It waits for the recovery of that room and of the room its latest
  snapshot is in, looked up at each step: after a move by another connection,
  a later edit is only in the log of the room the message is in now (§4.3.1).
  A move or a delete that the snapshot shows applied has nothing left to send,
  and waits only for its queue's room. A retry of `no reply yet` with a newer
  snapshot leaves the save as it is until both rooms have recovered, so that
  an error reply still ends it; if its message is no longer held by then (its
  room was left), it fails, not sent. It is built from the message's latest
  snapshot as held then, never from its base: the snapshot's `room_id` (a
  move: the destination's), its `body` whole with the members this client does
  not know (an edit replaces `body.text`, and `body.mentions` when given: an
  empty list removes it), embeds as they are with their `embed_id`, and a bare
  `reply_to`; a delete sends no `body`; never `ext` (spec 4.13) and never a
  top-level member this client does not know (N172). Step 1: an edit holds
  when the latest snapshot is not a tombstone and has the text (and the
  mentions, when it sets them), compared exactly (N142), a delete when it is a
  tombstone, a move when its `room_id` is the destination. Step 2, `changed
  meanwhile`, only for an edit: the latest snapshot is newer than the base and
  its text differs from the base's, from the edit's own text (N142: a snapshot
  with it is the edit applied, its mentions as the server rewrote them; it is
  sent again), and from the text of each earlier edit of the message that
  waited, not failed, when it was made, or that a retry sent again since (so the
  snapshot such an edit makes is no change); a delete is never changed
  meanwhile, nor a move. Written and not confirmed (a drop, a `retry_after`:
  N141, or a retry of `no reply yet`), a save is built again under a new id when
  the latest snapshot is newer than the one it was built from, so that its old
  params undo no change. An edit with no text is refused when asked for, as a
  post is (M4's captions of uploads may change this). An edit or a move whose
  latest snapshot is a tombstone fails as `changed meanwhile`, so a save never
  brings a deleted message back (N171). A message the session no longer holds
  fails `Unavailable`, not sent, and so does an edit or a move whose latest
  snapshot's body does not decode whole, or does not encode again (an embed or
  an unknown member with invalid UTF-8 or a lone surrogate escape, which
  decoding keeps, N29). A save's error fails it, not as a command
  (`Rejected`, `TooLarge`; a delete or move then ends and an edit holds
  nothing: A failure's end, below), and is never written to a connection whose
  server frame lacks `edit` (`NoEdit`, `MayBePosted` when a write may have run;
  none when step 1 finds it done, which it does not look for when the recovery
  of a room it waits for failed, N143). A snapshot whose body does not decode
  whole, or does not encode again, is no base for an edit or a move. `me
  {name}` holds the name it sets, and is the first of them (slice M3.1b3, brief
  docs/briefs/M3.1b3.md): it compares the name held for `you` with the name
  exactly (N142), so a name the server normalized is sent again, as is any over
  4 092 bytes, since the one held may be cut (N142, N203), and it is never
  `changed meanwhile`, since the newest `/nick` wins. Before such an entry is
  written, or written again, the client looks at the current state, after the
  room's recovery, in this order:
  1. **The intended state already holds: the entry is done.** Nothing is
     sent, and nothing is reported. The current snapshot has the fields the
     edit sets (text, format, mentions, embeds, `reply_to`, room, or
     `deleted`); my reaction set already has, or no longer has, the emoji
     (my set cut at the emoji cap, or one that may be behind (N179), never
     counts here: its intent goes to step 3, add or remove alike); the room
     record or `you` already has the values. This is the usual outcome
     when the server ran the write and only its result was lost: recovery
     brings back my own edit as a newer snapshot, and that must not be
     reported as a conflict (V-P-6).
  2. **The record has a newer snapshot than the base, and it differs from the
     intent:** the entry is not sent. It fails with `changed meanwhile`
     (the `Changed` cause), and `e` opens the edit again on the current
     text (§4.4 "the later save wins"). One written before may have been
     applied before the change, and says so (N4).
  3. **Otherwise:** an `unconfirmed` entry inside its 60 s is sent again
     unchanged, with the same `id` (a save whose message has a newer
     snapshot than it was built from: built again under a new `id`, as
     above); past them at the sign-in it fails as
     the table says. That rule waits for steps 1 and 2: one that already
     holds is done however late. A `queued` entry is built from the current
     state and sent: a reaction intent is applied to my current set. My set
     cut at the emoji cap (D§4.6) is not my complete set: a request built
     from it would remove the rest on the server, and step 1 cannot tell
     whether an emoji past the cap is there. Such an intent, add or remove,
     fails and is not sent (N37, decided 2026-12-16). Nor is one whose
     set may be behind, where history can be loaded (N179, above).
- **Order** (V-UX-7). The `message` entries of one room form a queue in the
  order the user sent them. Only the head is written; the next one is written
  when the head has its result. (The client assumes no order between replies,
  D§5.3, so it does not pipeline them.) A head that is `failed`, or waits past
  30 s, **holds the queue** (an edit that holds nothing aside, above): the
  rows behind it say what they wait for ("Held rows", below). So two
  messages can never be posted in the wrong order. Another write waits in the
  queue it names, in the code its room's, after the entries made before it; the
  exception is a `/join`, which goes ahead of its room's unsent messages,
  reactions, edits, deletions and new threads ("A write that joins first",
  below). A `command` shares its room's queue with the posts: it waits behind
  that room's posts and commands typed before it, and what is typed after it
  waits behind it (slice M3.1b2, brief docs/briefs/M3.1b2.md, B2). A command
  with no room is in the queue of posts with none. `me {name}` waits in a queue
  of its own, no room's: never behind a room's posts or commands, and a failure
  of it holds no room (slice M3.1b3, B1).
- **Before the first sign-in** of the process an entry has no `user_id`
  yet: it takes the first sign-in's (agreed for M2.3b1). It was never
  written, so it cannot be a duplicate.
- **A room whose recovery failed** does not hold its posts (agreed for
  M2.3b1): queued ones are written, and an unconfirmed one that the 60 s
  rule kept is written again with its `id`. A post waits for a recovery
  that is pending or running; a post without `room_id` waits only for
  `Live`. A write that sets state does wait there, holding its queue,
  until a later recovery completes: its check would read the state from
  before the drop (N143). A save waits so for the room its message is in
  now, too.
- **A retry of a failed entry.** An edit that holds nothing is retried
  alone, at the end of the outbox; another user's failed delete, move or
  reaction does not refuse it, and a retry of another entry leaves it.
  `Enter` on its row, or the retry in the
  menu that `Enter` opens (D§8.6; the key `R` went in slice M4.1e3,
  `docs/briefs/M4.1e3.md`). A creating write (`message` without `message_id`,
  `command`, `room_set` without `room_id`) is sent again with the same `id`:
  the user has seen the recovered room and decides. A write that sets state is
  checked as above and built again from the current state, as a new operation
  with a new `id`. A retry on any failed message row **retries the room's failed
  messages from the head of the queue, oldest first**, each waiting for the
  one before it. A retry on a row that waits behind its queue's head acts on
  that head (V-UX-7: "R on either"). After the session ended (`Closed`),
  a retry sends nothing: the row keeps offering it, and the status bar says
  `<server> is not signed in: nothing sent` (D§8.5). That case is only
  defensive: a session ends so before its first sign-in, with no room in view
  (D§8.7). A signed-out server's rows are out of view until it signs in
  again. `d`
  discards one entry and lets the queue move on. A post discarded with no
  reply yet may still be posted, also after the one behind it: the user chose
  not to wait for it.
- **An answer that fits no shape of §1.1** fails the entry with `invalid
  reply` (found in the M2.3b1 code review): whether it was posted is
  unknown, and a retry sends it again with the same `id`.
- **`retry_after`** (§1.1; agreed in M2.1, N113). An entry answered with
  `retry_after` is taken as not executed. It waits the delay, clamped as
  D§9.8 (an absent or invalid delay is the least wait), counted from the
  reply and kept over a reconnect as the same user, then is written
  again with the same `id`, method, and params (§1.2). While it waits it
  holds its room's queue, and the 60 s rule does not run: it has its
  answer. The third `retry_after` in a row for one entry fails it; a retry
  sends it again with the same `id`, once that answer's delay is over
  (agreed in the M2.3b1 spec review: sending sooner goes against it). An identity change fails it, as
  below, and does not mark it `MayBePosted` when each write of it was
  answered so; the wait still holds when its own user is back, also when
  the `retry_after` came after the change (fix-rename-lost-reply-words).
  One that comes while an earlier write of the entry has no answer (a
  retry of a stalled one) marks it `MayBePosted`, for every kind of entry
  (fix-late-command-answer).
  Its row (agreed for M2.3b1): `rate limited — sending again in
  1m 20s · d discard`, in seconds under a minute and as a clock time
  past ten minutes (`sending again at 14:05`); a retry is not offered while
  it waits, since sending sooner goes against the server's delay. The
  server's message is not shown.
- **`invalid_params` on a save** (for example an `embed_id` that the message
  no longer has, §4.8.2): the entry fails with the server's message, and the
  current snapshot is what `e` opens.
- **A failed upload** sends no save (the user, 2026-12-30): a message left
  with no text and no file is deleted (D§8.7, step 9; slice M4.2a8), and a
  new try is a new message (step 8; slice M4.2a9). That deletion is a save
  like `d`'s, marked as a cleanup. Its entry never fails, and one that can't
  go never holds its queue: an error, an answer of no known shape, a third
  `retry_after`, `edit` gone, another user, the 60 s rule, and, at its turn, a
  failed recovery, a room left or not known to be joined (N62), a message not
  held or not known to be current, or one no longer empty, each remove it,
  with nothing said. In flight, or waiting out a first or second
  `retry_after`, it holds the queue as any save does. No count of the status
  bar, no quit question and no sign-in notice includes it, nor does `no reply`.
- **Identity** (§1.2: deduplication is per `user_id`). When `you.user_id`
  differs from an entry's `user_id`, the entry becomes `failed: signed in as
  another user` and is never sent on its own. `Enter` opens its menu,
  whose `Send as @guest-42` (M4.1e4), as a retry, sends it as a new
  operation under the current identity. A post in flight when a `user`
  notification changes the identity waits for its answer first (found
  in the M2.3b1 code review): a result removes it, an error fails it as
  above; failed at once, a retry could post it twice. The same account
  under a new `user_id` (§3.3.3 `old`) fails the same way, and the row
  says it is the same account (N114). When the entry's own user signs
  in again, it goes back to where it was (agreed in the M2.3b1 spec
  review): queued when it was never written, else unconfirmed, for the
  60 s rule to decide at that sign-in, and written only once a
  `retry_after` wait it has is over. One that had failed for its own
  user before the change (any cause: refused, expired, changed
  meanwhile and the others) is failed again with that failure, its own
  through any number of other users, and is not sent until a retry; a retry as
  another user drops the kept failure. So is a post refused after the
  change (which user the server ran it as is open, N114), and a write
  whose answer after it can't be read. A command, `/nick`, join, leave
  or room write refused after the change ends as its refusal ends it
  for its own user (its done record with the error), so nothing is left
  to send again; a `retry_after` answer fails it as another user's, as
  above. A move, deletion or reaction never written ends at the change,
  and one refused after it ends too (A failure's end, above).
- **Where it shows** (slice M2.3b2, the agreed options of
  `docs/mockups/m2.3b2-outbox.html`). A message entry is a row at the
  bottom of its room's pane, after the last message, in the order sent
  (a post to a room that is gone, or without a room, in its server's
  first room; on a server without rooms before it has one, in the
  server's placeholder pane). The exception is a command sent from a
  room open to read (slice M3.10i) that is closed now and not joined:
  it has no row in another room or the placeholder while it waits,
  until it first fails or, still connected, has no reply 30 s after it
  was sent, from when it shows there until it ends, or its own room is
  open again or joined and shows it. A second one: a message, a
  reaction, an edit, a deletion or a new thread that joins its room first ("A
  write that joins first", below) shows in its own room only, failed or not;
  while that room is closed and not joined only the count has it. Its header
  is your name, as the pane names your messages (N86: your kept name, with
  `(@user_id)` when another author there has it, as name or `user_id`), and,
  where a message has
  its time, the state's words (decision 1A): the table's `queued (offline)`
  (`queued` while the connection is up and it waits for its room or the post
  ahead), `sending…`, `no reply yet`, `rate limited — sending again in 1m 20s`,
  `waiting for …` ("Held rows", below), and `joining #x…` while the join it
  waits for runs; a failed one says why:
  `failed: <the server's message> (<code>)`,
  the message through `sanitize.Line` and cut at 200 characters, `(error 4711)`
  for a code the client does not know; `failed: too large for the server`;
  `failed: rate limited three times in a row`; `may not have been sent: no
  answer before the connection dropped` (N4) or `…: the server's answer was not
  understood`; `failed: signed in as another user` or `…: your account's user
  id changed` (N114), `may not have been sent: …` once written; `could not join
  #x: <why>` when the join it waited for failed. A waiting row is dim, its text
  behind a gutter of `┆` (ASCII `.`); a failed one has its words in red, its
  text at full strength behind `✗` (ASCII `!`), so the marks carry the state
  without color. The rows are not stored and do not count as unread or as newer
  messages.
  - **Held rows** (fix-waiting-rows-say-why; steps 8 to 10 of
    `docs/mockups/refusal-notice.html`). The *holder* of a held entry is the
    first entry of its queue before it that holds something; just after the
    holder is discarded there is none until the session's next event, and the
    rows behind it read as not held. A held row says `waiting for your unsent
    message`, `… an unsent message` (failed as made by another user than you
    now), `… the move to #ops`, `… an edit`, `… a deletion`, `… a reaction`,
    `… your command`, `… a new thread`, or `… your /leave` (`/rename`,
    `/topic`, `/invite`, `/remove`). It says `waiting for the message above`
    only at the room's bottom, when the holder is a message whose unsent row
    is right before it (a failed or running upload's row between them aside).
    A move, an edit, a deletion and a reaction say what they are first
    (`moving to #ops: waiting for …`, `saving: …`, `deleting: …`, `adding 👍:
    …`), and with no reply `moving to #ops: no reply yet`, `saving: no reply
    yet` and `deleting: no reply yet`. Held rows are dim, come before
    `(offline)`, and offer what they offered; where one retries its holder and
    does not say `the message above`, the words name no "above": `Try the one
    it waits for again`, `Send the one it waits for as @you`, `the one it
    waits for is sent again in 5s`, `discard the move or command ahead of it
    first`. A row whose own `retry_after` runs says `rate limited…`, held or
    not.
  - **A new thread that waits** has a row at the bottom of the room it is
    made under, or where that room is neither joined nor open to read, of
    the room it was typed in, or where that one is gone too, of the server's
    first room. It moves as those rooms come and go. It has none, and only the
    count has it, in two cases: it joins its room first (above) and that
    room is closed; or it was typed in a room open to read that is closed now,
    and the room it is made under is not joined. The row is in the order
    made: your name, the state's words, and `↳ new thread: <title>` behind
    `┆` (ASCII `-> new thread: …` behind `.`), the title as plain text, with
    a blank row above as any unsent row has.
    It gets the row when it is held, waits out a `retry_after`, or is queued
    or unconfirmed while the connection is down, and keeps it until it leaves
    the outbox (`creating…` while sending or unconfirmed). It offers `d
    discard` alone, which also ends the wait for its room to open; its menu
    is `Copy text` and `Discard`, titled `your new thread`. It never makes
    the input say `↑ retry or discard`, and where it is the newest row and
    another needs you, `Up` in an empty input selects the newest that does
    ("Keys", below). It counts in `N unsent` as before.
  - **Keys** (decision 2B): in selection mode, on the selected row, a retry
    as above (not offered during a `retry_after` wait; on a post failed
    by its third `retry_after`, `Enter retry in 1m 20s`); `d`
    discards at once, without asking, and the status bar says
    `discarded` (`discarded; it may still be posted` for one written
    with no answer, `discarded; it may have been posted` for one whose
    failure leaves that open, N4, or a `retry_after` to one of two
    writes, N113) until the next key; `e` (edit and resend) takes the
    post out of the outbox and puts its text into the input, through
    `sanitize.Block` (S-M11), before any draft there with a line break
    between, so nothing is lost (a `//x` post comes back as `//x`); `e`
    is not offered on a post written with no answer, which may still
    arrive (`d` first), and on a post that may have been posted it says
    to check the room before sending it again (N4); after a retry such a
    post's queued row says `it may have been posted already`. The
    status bar lists the selected row's keys (`Enter retry · d discard
    · e edit`, or `Enter actions · …` where `Enter` opens the row's
    menu, D§8.6; slice M4.1e4, `docs/briefs/M4.1e4.md`); while a post
    of the room failed or has no reply for 30 s, the input's hint is `↑
    retry or discard`, and `Up` in an empty input selects the bottom
    row, the newest unsent post (V-UX-14), but the newest row that needs
    you where the bottom row is a waiting thread's. That is `Up` alone: a
    tap, the wheel, `Shift+Up`, `PgUp` and `Esc` start at the bottom row.
    `y` (copy) is built in slice M3.10a1 (D§8.6's `y` row).
  - **The count** (decision 3A): `3 unsent · 1 failed` in the status
    bar, after the server's name and before `dnd` and `paused`, counts
    every entry on every server, the failed ones in red after it, and with
    them each failed upload's row (D§8.7; slice M4.2a7); `no
    reply`, yellow, follows while a post has waited 6 s for its result
    (V-UX-12). A failed post in a room not in view is shown by the count
    alone.
  - **A post sent but not shown** (decision 5A, N115): the result of a
    resend the server deduplicated has no broadcast of its own, and a
    room without history, or whose recovery failed, does not bring the
    message back. So the result is reported with its `message_id`, and
    whether the store held that message then (`OutboxChanged.Confirmed`,
    `Held`); when it did not, the row stays, at full strength with the
    ordinary gutter, as `sent · it shows here when the room reloads`,
    where its `message_id` sorts, until the message is in the room's
    view. A post to the default room or to a room gone since gets no
    such row (N117), nor does a late result for a user signed out since;
    a sign-in as another account drops the rows.
  - **Quitting** (decision 4A): `Ctrl+C` (and `/quit`) with any entry
    asks in the status bar (D§8.2 Confirm): `quit and drop 2 unsent, 1
    may still post? y/N` (`may still post`: written with no answer; it
    goes when the bar is too narrow). The count follows the
    outbox while the question is open, and with nothing left the
    question closes. `n`, `Esc` and Enter keep
    them; a second `Ctrl+C` quits; a question open before it (a paste)
    comes back on no.
  - A `command` has a row like a post's (slice M3.1b2, B3): the same
    states (`queued`, `waiting for …`, `no reply`,
    `no reply yet`), with a retry, `d` and `e`; `e` puts the line back as
    typed. Where a post's words say `posted`, a command's say `run`:
    `it may have run already`, `discarded; it may still run`,
    `discarded; it may have run`, `back in the input; it may still
    run: check the room before sending it again`, `it may have run:
    check the room before sending it again`. It counts in the status
    bar and in the quit question as a post does.
  - **The box of a refusal** (fix-refused-actions-end; `internal/ui/
    refusal.go`; docs/mockups/refusal-notice.html). An action that ended,
    and a room write the server refused, are each said once, in a box
    across the pane right above the rule, at most 72 columns wide, until
    Enter, Esc or a tap on it closes it. A room write: a join, leave,
    create or thread (also its parent's refused join), add, remove, name
    change, change of a room's name or topic, refused by the server's
    error or a third `retry_after`, and a thread's join with no reply.
    What the client refuses itself (too large to write, a lost
    capability) and a line dropped with no reply stay in the status bar.
    The title says what did not happen (`not moved to #ops`, `not
    deleted`, `👍 not added`, `👍 not removed`, `not joined: #lab`, `not
    left: #lab`, `not created: #ops`, `not added: @bob`, `not removed:
    @bob`, `name not changed`, `not renamed: #ops`, `topic not changed:
    #ops`), in the warning style, cut with `…`. The second row, dim and
    cut to one, is the message (`Bob in #general: “text”`, `your message
    …`, `… : a file`, `a message in #general`), `to #ops` or `from #ops`
    for an add or remove, or `/nick Lars`. Then the reason, at most four
    rows: `<server>: <its message>` (with none, `(denied)` or `(error
    4711)`), the client's own words without `failed: `, `deleted
    meanwhile`, `could not join #lab: <why>`, or `rate limited three times
    in a row`. All of it is taken when the refusal comes. One box shows at
    a time, the oldest first, in every room; with more than one since the
    box last went, `1 of 2 · Enter ok`. It waits while anything else is
    open (a menu, an overlay, a question, the welcome screen, a terminal
    too small); a completion list covers it and has the keys first, and an
    Enter the list would let through closes the list alone. In a short
    pane the reason's rows go down to one, then the second row; where the
    box still does not fit, and at 4 to 7 rows, the status bar shows the
    title in the warning style and `Enter ok`. With the box open the
    hint is `Enter ok`. Refusals are in memory only, are not counted as
    unsent, outlive a sign-out, and quitting does not ask about them. A
    refused join or create takes its waiting words off the bar.
  - **A command's end** (B5, B6). On its result the row becomes a dim
    echo of the line in the room, `› /kick @bob spamming`, with every
    line of the command, placed after the newest message the room had
    when it was queued, so what came while it waited shows under it.
    It is the client's own line, in memory only. The result's body is
    ignored (M4's uploads read its `embeds`). An `error` answer ends the
    entry (a `retry_after` waits, as for a post, and a third fails it):
    no failed row, and the echo gets the error's `message`, sanitized,
    after its last line: `› /kick @bob spamming — Only moderators can
    kick`. With the input empty the line also goes back into it
    (UX-10); with a draft there, the draft is left. With a thread's title open
    (D§8.2) the draft it set aside takes the input's place in this rule: the
    line never goes into the title. A command written as another user, refused
    after the connection changed user (Identity, above), does not go back:
    Enter would run it as the new user. A command sent from a room open
    to read (slice M3.10i) that is closed at its end, and not joined, has no
    echo: the status bar says its result or error, as for a command with no
    room (B9). The server's answer is a `~private` notice in the room (spec
    A.1), shown as notices are and never stored.
  - **A command with no room** (B9) has no row and no echo: the status
    bar says `› /kick @bob` while it waits, and its result the same way;
    its error says `› /kick @bob — Only moderators can kick` as a
    warning; a failure of B3's kinds says `/kick @bob failed:
    <words>; it is in the input history`, and the entry is discarded
    (it has no row for `d`). With no answer 30 s after it was written it
    is discarded the same way, once the server has been heard since the
    write (with nothing heard since, it waits for the reconnect, as
    §5.4 says): the bar says `/kick @bob: dropped, no reply in 30 s;
    the server may still do it; it is in the input history`, and the
    server's log `(no room) › /kick @bob — dropped, no reply in 30 s`
    (fix-stalled-command-no-row).
  - **Without `command`** (B7, B8). A line that would be a command says
    `this server has no commands (// sends it as a message)` in the
    status bar when the server's frame is known to lack `command`:
    nothing is sent, the draft is kept and not saved. A command typed
    before any server frame is queued; one whose connection, when it is
    written, lacks `command` is not written (never a request without its
    capability) and ends as an error whose message is `this server has
    no commands`, on its echo. One written before, on a connection that
    dropped with no answer, may have run: it becomes a failed row,
    `failed: this server has no commands now; it may have run already`.
  - Other entries (M3, M4) have no row, but a new thread that waits
    (above): they count in the status bar,
    and a failure is a box (above) where the server refused, else a line
    in the status bar. A name write, a leave, a
    join, a create, a change of a room and an add or remove end at 30 s
    with no answer as a command with no room does, with no log entry; a
    dropped join or create ends its follow.
- A command whose error comes while its room is in view puts its text back
  into the input when the input is empty (UX-10), or, with a thread's
  title open, into the draft it set aside when that is empty (slice
  M3.7a2, `docs/briefs/M3.7a2.md`, B17). Otherwise, and for a
  failed row or a command with no room, the line is in the input history
  when the history saved it: it saves none before the user_id is known
  (B12), and a failed command with no room says `it is in the input
  history` only when it is.
- `auth` is never in the outbox. It is executed again on each connection, with
  a new `id` (§1.2). Reads are never in the outbox; recovery sends new ones.
  `activity` and `ping` are dropped on disconnect; current read state is
  sent again. Typing is not: the next change of the draft sends it (D§8.9;
  slice M3.9b2, docs/briefs/M3.9b2.md, B6).
- `pipe` and the duplicate result: D§8.12 and N18.

#### A write that joins first

Slice M3.10k1 (`docs/briefs/M3.10k1.md`; `internal/client/joinwrite.go`). A
message or a reaction made in a room open to read says that it joins (spec
4.2.2, N115). It is one outbox entry, not a `room_join` queued before it: at
its turn, if the room is not joined, the session sends `room_join` and
writes the entry only once that is answered, or the room is listed.

The members see you join, so the UI asks y/N in the status bar first (slice
M3.10k3, `docs/briefs/M3.10k3.md`; D§8.2): nothing is queued before `y`, and
any other key keeps the draft. It asks no join question while a `/join` of the
room, or a joining write you agreed to that is not written yet, waits there,
nor once the join is confirmed. A deletion then asks `Delete this message?
y/N` all the same, and the join question follows its `y` when a join has to
be asked for by then (D§8.6, `d`). A failed joining write that stays makes the
next one ask again. A retry of a row never asks.

- Slice M3.10k2 (`docs/briefs/M3.10k2.md`) makes an edit, a deletion and a new
  thread join the same way, after the same question; a move and a command do
  not. For an edit and a deletion the reason is a message's: who did not join
  gets no broadcast of it (spec 4.2.2, N115). For a thread the join of its
  parent is apron-tui's choice: `room_set` asks only for a visible parent, and
  joins you to the new room alone (spec 4.2.4, N199). An edit or a deletion is
  written once the room has its row and its recovery ran, as a reaction is, so
  that it is built on the message as the server holds it; with no row 30 s
  after the answer it goes as last read, and at once where the server refused
  the room list (N156).
- A thread made under a room open to read is one `room_set` entry that
  joins the parent and goes at the join's answer. From a thread that is
  itself open to read, a new thread goes under its room with no join where
  you are in that room, and is refused otherwise. A join that is refused or
  gets no answer ends the create, with the box of a refusal (D§5.4): `not
  created: #x › title`, `could not join #x: <why>`; nothing is made.
- A join that fails leaves an edit as a failed row, with `Enter retry · d
  discard · e edit again`, and ends a deletion (A failure's end, D§5.4).
  A left edit, or a deletion that may have run, offers a retry, which joins
  with no question.
- A message goes at the answer, also when the room has no row yet. A
  reaction sends your whole set, which may have changed in another client, so
  it waits for the row and its recovery, and is built from the set that
  brought; with no row 30 s after the answer it goes with the set as last
  read, and at once where the server refused the room list (N156). What is
  queued behind it waits too.
- One `room_join` serves every entry that waits; a `/join` in the queue counts,
  and goes ahead of the unsent entries that join first (messages, reactions,
  edits, deletions, new threads), which it would otherwise wait behind. One
  typed while the join runs sends no second `room_join` and ends as that join
  does, or once the room is listed and its recovery ran; with neither it then
  asks itself. It has no row, so the entries behind it show its `retry_after`
  wait as theirs. A join answered on this connection counts until a room list
  or `left` says the room is not joined. A written entry is sent again as it
  is, with no join.
- A join that is refused, or a server without `rooms` at the entry's turn,
  fails the message with `could not join #x: <why>` (a retry sends the join
  again, an edit left there too, and no move or command; a message behind
  one of those offers no retry); the reactions and deletions waiting there
  end, each with its box (D§5.4).
  `retry_after` waits and tries again with the same `id`, as a reconnect does
  (N113), and the third one fails. No answer for 30 s while the server is
  heard fails it too; a late `{}` still joins.
- Another user signing in fails the entry as any other (Identity, above),
  and the old user's join answers nothing.

**A post with a file** (slice M4.2a2, `docs/briefs/M4.2a2.md`; D§8.7,
"Sending a file"). It is a post like any other, with `upload` in
`body.embeds`; its text may be empty. It carries at most 10 files, one
`upload` each in their order (slice M4.2b2, `docs/briefs/M4.2b2.md`; D§8.7,
"Several files in one message"); more, or a list with a file that is not
open, is refused whole. What follows holds for each file. From the moment the
outbox takes it, the session owns the open file, which stays open while the
post waits, is sent again, fails and is retried, also in a new session that
adopts the outbox. It is closed once: when its write ends, when its result
gives no address to write to (that upload then ends as failed, nothing dialed,
N18), when it still waits for its write and is cancelled, its message is
deleted, or the session or the program ends (slice M4.2b2), when the post is
discarded, or when the outbox of a session that ended or never ran is dropped
(`DropOutbox`); never under the outbox's lock or on a caller's goroutine. A
post the outbox refuses leaves the file open, the caller's: one too large, one
for a server reached by `ws://` from another machine, or one for an outbox that
was adopted or dropped. As the write is built now, it could not go from such a
server (D§9.5), and such a server takes no file, also with an `https` origin
listed in `write_origins` (D§9.7, M5's; the user, 2026-12-30). A cancel
(slice M4.2a3) ends the write of one entry's key and the file's place in its
message, and the file is closed as the write ends; a file that waits ends and
is closed at once, and never starts. The session tells the end as cancelled,
and whether the whole file had been taken.

On screen (slice M4.2a4, `docs/briefs/M4.2a4.md`), its row, unsent or posted
and not yet in the room, draws the caption and under it `▤ shot.png (2.1
MB)`, a line for each file in their order (slice M4.2b3,
`docs/briefs/M4.2b3.md`), the lines alone without a caption (under its reply's
quote, where it has one, slice M4.2a9); `e` puts the typed `/upload` line and
the reply back, or, for a message with attached files, its text and reply,
and looks at the files again (slices M4.2b1 and M4.2b5, D§8.7 "Attaching a
file"), and a
copy takes the caption and the files' lines, without the quote. The UI drops
the outbox of a session that no new one adopts, after that session's last
state, so that its files are closed.

- Before each write, and before the join of one that joins first, the
  connection is looked at. Without `embed:upload` it fails with a cause of
  its own and stays, with its text (N146). Over the limits of the newest
  `server` frame it fails too, with the limits' error (N106), except where a
  write under its current `id` got no answer and may have run: it goes with
  that `id`, so that the result it may have comes. With several files each is
  looked at, the failure says the place of the first that does not fit, and
  nothing is sent.
- The first file's write starts with the post's result, whatever state the
  entry was in, also under an `id` a retry replaced, and the others follow in
  turn (D§8.7, "Several files in one message"); the first result takes all the
  files. The entry goes with the result as any post's, so the next message
  goes.
- The write is no part of the connection: a drop, a new sign-in and a change
  of the user's ID leave it running. The end of the session stops it and
  waits, 2 s at most in all, to tell how each ended before the last state;
  the end of the program stops it and waits for nothing.
- `OutboxChanged` lists the writes that run or wait and those that ended
  since the last event; the bytes sent are asked for by key and place and
  send no event. An end names the user whose entry the post was as its result
  came (slice M4.2a9). A waiting file starts also between connections; when
  the session ends none starts any more.

### 5.5 Reconnect

- Backoff with full jitter: base 1 s, factor 2, cap 60 s. It resets after 30 s
  in `Live`.
- `retry_after` (in a reply to `auth` or `room_list`, or an id-less error)
  sets a minimum delay, clamped to 1 s – 1 h (§1.1, D§9.8). An id-less one
  counts from when it came: a drop later waits only what is left, and the
  latest one wins (N61). Every `Closed` end inside an id-less wait keeps
  what is left of it (dial failures aside), and an id'd one inside it
  waits the longer of the two (N157). An id-less `retry_after` of 0 is a
  planned restart (below) and is not clamped up.
- **A planned restart** (N60): a close with 1001 (going away) or 1012
  (service restart), or an id-less `retry_after` of 0, reconnects after a
  random 0–2 s, and does not count as a failure. Only after a connection
  that reached `Live`, and once until a connection stays `Live` for 30 s:
  a server that closes every connection that way gets the normal backoff,
  not a loop. 1013 (try again later) takes the normal backoff.
- **What ends the session.** `SignedOut` always: `denied`, `unsupported`, a
  rejected value, no identity, an account file that cannot be read, or one
  of a newer version (§1.1, §5.6, D§7.7), and `denied` in reply to the
  listing (N62; `unsupported` there goes live without a listing). It stops reconnecting until the
  user acts. Before the first sign-in of the process, a failure that a
  retry cannot fix ends it too: a refused redirect, a certificate or TLS
  mismatch, an HTTP 4xx answer to the upgrade (but 408 and 429), an address
  that is not an Apron server. Network failures (refused, host not found,
  a timeout, a 5xx from a proxy) retry, so a Pi that starts before its
  network keeps trying. After the first sign-in, everything but
  `SignedOut` retries.
- **On disconnect:**
  - fail read waiters; mark written outbox entries `unconfirmed`;
  - clear typing indicators;
  - discard recovery buffers and requests in flight;
  - set **every room that tracks a checkpoint to phase `pending`** (D§6.3).
    This is the fix for P-B1: no room is `live` on a new connection until its
    recovery completed on that connection;
  - keep the store, the segments, `C`, and the persisted state. The UI keeps
    showing what it has.
- `Ctrl+T`, or `/reconnect`, skips the wait (`Session.ReconnectNow`),
  a `retry_after` too: the user acted (N61).
- **Rooms after a reconnect.** The listing is full (D§5.2 step 6): a room
  kept from an earlier connection that is not in `joined` goes with its
  messages (`ResetRoom`); after a change of identity, every room not in
  `joined` goes, listed before or not. A room only read stays, unless the
  account is another one (D§6.4 "Reading without joining"). On a server
  without `history`, each room gets the "no history" row (D§6.7).

### 5.6 A later `server` frame

The server MAY send a new `server` frame at any time, such as after a sign-in,
and each one fully replaces the previous one (§3.1). A sign-in's notifications
come after the `auth` result (§3.2.2), so this frame can arrive after the
client already chose a path. The session therefore compares the capability set
of every `server` frame with the previous one and acts on the difference
(P-M3; N19 asks whether apron-go/11 does this):

| Change | Action |
|---|---|
| `rooms` appears | Send `room_list`; recover the rooms it lists. |
| `history` appears | Every room that is now **tracked** (D§6.3) becomes `pending`; every other room stays `direct`. Send `room_list` again (the records now carry `log_id`, `latest_log_id`, `history_log_id`, §4.3.3), then recover the tracked rooms. A listing already in flight may predate the frame: it is not applied, and `room_list` goes again at once (N73). A room already `live` whose listed head is past `C` recovers. A room that was direct and is tracked again shows `…` until its recovery ends, except one held back after an oversized page (N13), which shows as failed until it is retried. Without `rooms`: the `history` request without `room_id` of D§6.7 (N6). |
| `history` disappears | Every room becomes `direct`, and buffers are applied. No more `history` requests; a reply to one in flight is ignored. What is shown stays (D§4.4). |
| `rooms` disappears | Keep the rooms that are shown. No more `room_list`. |
| `activity` disappears | Who is typing goes at once (D§8.9). |
| `status` appears | The first frame of the connection to list it puts the status and the mutes held since the sign-in in force; after a drop, nothing is known until the server sends it (D§8.14, N159). |
| `status` disappears | Your chosen status and your mutes are dropped, and what comes of them is ignored until a frame lists it again (D§8.14, N159). |
| Any other capability | The UI shows or hides its controls. Content already shown stays (§3.1). |
| `ping`, `status`, `title`, `ext` | Replace. The ping timer restarts. |

A frame that arrives before the `auth` result changes nothing yet: the
result reads the latest frame. The store's `history` flag (N2's logging)
and the drop of your status and mutes follow every frame (a connection's
first leaves the mutes to the sign-in, N159), and any frame that lists
`status`, before that result too, counts as the first to do so.

### 5.7 A change of identity

My identity changes when a `user` notification carries a `you` with another
`user_id`, or when the `auth` result of a new connection names another user
than the previous connection did (a guest without a token, or an account
switch). "The connection acts as the new identity. It receives the deliveries
for the rooms of the new identity" (§3.3.3). One procedure handles all cases
(P-M4):

1. Switch to the saved entry of the new `user_id` (D§6.2). If the change
   came with `old` (the same account under a new `user_id`, §3.3.3) and the
   new user has no entry yet, the UI's session copies the old entry in
   `state.json` first, before it tells the change: the new user's rooms
   start from its cursors, and the UI finds its last room there. A guest
   that is new on each connection copies nothing. `tail` copies the
   positions it holds after it tells the change (`CheckpointMoved`).
2. Fail every outbox entry of the old identity (D§5.4).
3. Derive per-user state again: mutes, statuses, the command list, read
   cursors, unread counts (§3.3.3). Who is typing is dropped, unless it is
   the same account under a new `user_id`.
4. Set every **tracked** room to `pending` and discard buffers. Rooms that
   are not tracked stay `direct`: nothing would ever recover them, so a
   buffer for one would never drain (P-B2, V-P-3). Send a full `room_list`.
   Rooms that the new identity is not in are removed with their messages
   (`Trim`), because the new identity may not be allowed to see them; a
   room only read stays when the account is the same (D§6.4 "Reading
   without joining"). The others recover as after a reconnect. No recovery
   that the old identity queued starts before the list.
5. Tell the user, with a local notice: `now signed in as @ada`.

A `user` notification counts only after this connection's `auth` result
(§3.3.3). It changes the identity when its `you` has another `user_id`, or
when it carries `new` and an `old` that names my `user_id` (N70). In both,
an `old` that names my previous `user_id` is the same account: step 1
copies its positions. A `room_list` or a `history` request without
`room_id` in flight is not applied; step 4 sends its own (N73). `tail` says `now signed in as Ada (@ada)`, then
either `the server changed this account's user id from @guest_1234` (the
same account) or `no longer signed in as @guest_1234`. A `user`
notification with `new` exactly `{}` and `old` naming me means the server removed my
account (N71): the session ends `signed out` with "your account was removed
by the server" and does not reconnect, and `tail --resume` forgets the
account's saved positions.

**A guest without a token** (decision D1) goes through this on every
reconnect, automatically: stopping at "signed out" after each network blip
would strand a phone user. What makes the churn visible:

- the status bar shows `guest (new identity)` (D§5.1; but D§8.1 on a
  picture);
- each room that the new guest is in gets one local notice: `you are now
  @guest-42 · messages sent as @guest-17 can no longer be edited from here`;
- unsent messages are `failed`, with `Send as @guest-42` in their menu
  (D§5.4).

---

## 6. Reconnect and recovery

This section implements §4.3.5. Where the shared session fixtures
(`protocol/tests/fixtures/wire/README.md`) pin a stricter rule, the design
follows it, except for the named deviations in D§6.8.

### 6.1 Terms

All values are `log_id`s, compared as numbers. All are per room.

| Name | Meaning | Source |
|---|---|---|
| `head` | Greatest known `latest_log_id` of the room | room record frames, history results, `log_id` of live records |
| `H` | The head that a recovery works toward. Fixed for that recovery. It is the `latest_log_id` of the newest room record frame of the room **on this connection**; without one, and after a buffer overflow (D§6.3), `head`. Step 1 (N3) applies only when a frame gave `H`. | §4.3.5 step 2 |
| `F` (floor) | Effective lower bound: `history_log_id`, or `latest_log_id + 1` of the same frame when it is `null`. Never decreases. | §4.3.3 |
| segment | An interval `[lo, hi]` in which the client holds every record of the room's log | D§4.4 |
| tip | The newest segment | D§4.4 |
| `C` (checkpoint) | `hi` of the tip | §4.3.5 |
| `T` | The same as `C`, for a thread | D§6.4 |
| `C0` | The checkpoint read from disk at start | D§6.2 |
| `start` | True when the oldest segment's `lo` reached `F`: there is no older history to load. | this design |
| `phase` | `direct`, `pending`, `recovering`, `live`, or `failed` | D§6.3 |

A "room record frame" is a `room_list` result or a `room_update` that carries
the room's record with delivery fields.

The invariants:

- **I1.** For every segment, every record in the room's log with
  `lo <= log_id <= hi` has been passed to `store.Apply`, and has not been
  trimmed since. A trim of another room counts: a moved message trimmed by
  the room it moved to leaves its earlier records in this room's segments
  without effect, and the store remembers it so they cannot bring it back
  (D§4.4 `Trim`), up to `Limits.Moved` such messages (D§4.6, N37). The
  memory caps of D§4.6 on reaction sets, the emojis of one set and members
  are the other named exceptions (N37).
- **I2.** `C` advances only (a) when a recovery completes, to the greatest of
  `H` and the buffered records, (b) in phase `live`, by a live record of
  that room, (c) when the page cap ends a forward fill, to the
  `last_log_id` of the last validated page (D§6.4 step 3), or (d) during a
  forward fill, to the `last_log_id` of each validated page once its records
  are applied (D§6.4 step 3, N67). In each case I1 holds up to the new value.
- **I3.** The persisted checkpoint is never greater than a value that `C` held
  while I1 was true. Lagging behind is always safe. Running ahead loses
  messages.
- **I4.** Phase `live` never outlives its connection. `C` advances from live
  records only on the connection on which the room's recovery completed. (The
  fixture profile: live records move C "until the room's next recovery starts
  or fails, or the connection is lost".)

### 6.2 The persisted state

Locations, honoring `$XDG_CONFIG_HOME` and `$XDG_STATE_HOME`:

```text
~/.config/apron-tui/
  config.toml                         user-edited; the program may create it (0600, D§7.1), never rewrites it. Settings, and per-server
                                      sections such as [server."wss://…"] write_origins (D§9.7)
  servers.toml                        the server list; written by login, logout, tail --save, and the welcome screen (D§7.1)
~/.local/state/apron-tui/             0700
  servers/<key>/account.json   0600   scheme, token, user_id of the account (D§7.6)
  servers/<key>/token.lock            lock held across an auth round trip (D§7.6)
  servers/<key>/state.json     0600   checkpoints and read cursors
  servers/<key>/state.lock            advisory lock: one writer of state.json
  servers/<key>/tail-<name>.json 0600 checkpoints of a named `tail --resume`
  servers/<key>/tail-<name>.lock      advisory lock: one writer of tail-<name>.json
  logs/<key>/debug.log, .1     0600   only with --debug; one per server, rotated (D§9.6)
  logs/<key>/reads.log, .1     0600   always, in the UI: the read-state log; 1 MiB, rotated (D§9.6)
```

`<key>` is the first 16 hex digits of SHA-256 of the normalized server address
(D§7.6). Each file repeats the address in clear, and a mismatch discards the
file. File-system checks are in D§9.6. A file of another version follows
D§7.7.

```jsonc
{
  "version": 1,
  "address": "wss://chat.example/ws",
  "users": {
    "ada": {                                   // per you.user_id: visibility differs per user
      "rooms": {
        "general": {"checkpoint": "1724803500000", "read": "1724803312050"},
        "1724803312001": {"checkpoint": "1724803400000", "read": "1724803400000"}   // a thread: checkpoint is T
      },
      "active_room": "general"
    }
  }
}
```

- **Who owns what:** the session owns each room's `read`, `checkpoint`
  (`C`, `T` for a thread), and the copy of an entry for a new `user_id`
  (D§5.7 step 1), through one store the UI's command gives it
  (`client.Saved`: `Reads`, `Checkpoints`, `SetRead`, `SetCheckpoint`,
  `CopyUser`; the client imports no `persist`). The UI owns only
  `active_room`. The UI learns a room's saved `read`, which places its
  divider, from the room's `Unread` event.
- **When it advances:** the session saves `R` as it moves by a Read, and as
  the UI draws a room's newest message while `R` is there already; at a mark
  the newest message held, also when `R` does not move, never an `R` that
  names no message, but in a thread not opened the newest position known,
  which the mark covers (D§4.5, slice M3.8a2); and the server's read cursor as
  it comes, also one below `R` (D§4.5, slice M3.8a1). It never lowers a saved
  `read`. A room whose log started over (N3) forgets its `read`. The UI saves
  `active_room` once the user moves. Since M3.1a the session also saves a
  tracked room's `checkpoint` each time `C` moves (a thread's `T`: below and
  D§6.4 "Threads"), never once its context is done (I3). After a capped
  recovery `C` is past the gap it left (D§6.4 step 5), so the saved `C` is no
  gap-free position and is never used as one: only as a thread's `T`, and in
  the reset check (below). It forgets the `checkpoint` when the room is left,
  when a full listing no longer names it (a room left while apron-tui was
  closed too), or when its log started over (N3). The `read` stays when the
  room is left or not listed, and goes when the log started over, for a thread
  not opened too. In the UI `C0` is never a resume point (below). A guest that
  is new on every connection saves nothing (as `tail`, N68). What `read` is
  kept for, and its limits: N101.
- **When it is written:** the command's store marks the file dirty at each
  change and writes it at most every 2 s, and on exit, after the sessions
  have stopped (a Read not yet applied is saved then). The writes run on a
  timer's goroutine, never the UI's (an fsync on the Pi's SD card can take
  long). A write is: temp file in the same directory (`os.CreateTemp`),
  mode 0600, `fsync`, `rename`. A failed write is tried again at the next
  change, and one that fails on exit is reported on stderr, a line per
  server, after the UI has given the terminal back (the exit code stays 0).
- **Single writer:** the UI process takes `state.lock`. A second UI process on
  the same server runs with persistence off, and says so; it keeps the
  `read` and `checkpoint` its session saves in memory for that run, and
  writes nothing (so does a process whose `state.json` did not open, and a
  guest new on each connection, which keeps both for that connection,
  N101). `tail`
  writes only its own file, `tail-<name>.json`, which has the shape above
  without `active_room`; it carries `read` through unchanged (G11). It takes
  `tail-<name>.lock` with a non-blocking try; a second `tail --resume` with
  the same name saves none, and says so; it starts from the saved
  positions when the file loads or is missing (a newer file, or one
  ignored as not a positions file of this server or over 4 MiB: from
  now; a file that cannot be read ends tail).
  The client reports each move of `C` (`CheckpointMoved`, after the records
  it covers), and `tail` writes them with the same timing as above. Its
  lines go to stdout unbuffered, so a saved checkpoint never passes a line
  that was not written (I3); once a line fails to write (a full disk), or
  the lock file is gone (a logout), nothing more is saved. Once the
  session ends, the client reports no move: a record dropped at shutdown
  must not be passed by a saved checkpoint. With `Config.Positions` (`tail
  --resume`) the client keeps the latest `C` of each user it saw in the
  process; a sign-in seeds from it, so an identity that comes back
  resumes where it was, and after a change of identity a room the
  previous user tracked starts again from the new user's position. With
  `--room` given by id, only that room is seeded (N68). Reporting `C`
  (`Config.Checkpoints`) seeds nothing by itself, and `New` refuses
  `Positions` together with a `PageCap`, whose gap `C` would jump over
  (the M2 design review's D-m3, M3.1a).
- **What it is used for.** The store is not persisted, so after a restart `C0`
  is a position, not a checkpoint in the sense of I1. It is used as:
  1. the resume point of `apron-tui tail --resume` (everything after `C0`,
     paged forward, no cap), where nothing but the position matters. At
     the `auth` result of the first sign-in of a user in the process, each
     of that user's rooms with a `C0` gets the empty tip `[C0+1, C0]` and is
     `pending` (G7): its live records buffer, so none prints ahead of the
     catch-up, and its recovery runs steps 1 to 3 against `C0` as against
     any `C`. The empty tip claims no record, so I1 holds. A room with a
     `C0` that the listing does not show as joined loses it;
  2. the "changed" mark of a thread that is not open (D§6.4);
  3. the defensive reset check (D§6.4 step 1, N3); for a thread, also a
     room record's `latest_log_id` below its saved `T` (D§6.4 "Threads").
  Step 7 of D§6.4 fills from `R` only: a `C0` may pass a gap (D-m3).
- Within one process, across reconnects, `C` is a true checkpoint and recovery
  resumes from `C + 1`.

### 6.3 Phases and buffering

Each room has one phase. The phase decides what happens to a live record that
carries the room's `room_id`. Live records are: a `message` with `message_id`,
a `reactions` frame, each entry of `room_update.memberships`, and each room
record in `room_update.updated`.

| Phase | A live record is | Moves `C` | A room is in it when |
|---|---|---|---|
| `direct` | applied at once | no | It is not tracked: the server has no `history`; the room is not joined, or not known yet; a thread that was never opened. **This is the default for any `room_id` without another phase.** |
| `pending` | buffered | no | It is tracked and waits for a recovery: from a disconnect, an identity change, or `history` appearing, until `Recover` starts; also while it waits for one of the four recovery slots. |
| `recovering` | buffered | no | `Recover` runs. |
| `live` | applied at once | yes (I2b) | Its recovery completed on this connection. |
| `failed` | applied at once | no | Its last recovery failed (D§6.5). The pane is in failed mode (D§4.4). |

A room is **tracked** when the server has `history`, the room is a joined
top-level room, or a **joined** thread that the user opened in this process,
and the room has a row in the sidebar. A joined room past the room limit has
none (D§4.6), so it stays `direct`: its live records apply at once and no
recovery starts for it, until a listing keeps it, or the user joins, creates
or watches it. A room dropped by the store is asked for alone (D§5.3, "A
relist of one room"), as the room the user opens: it gets its row and tracking
from that one reply, with no full listing. Every rule that sets rooms to
`pending` (D§5.5, D§5.6, D§5.7) applies to tracked rooms only, because only a
tracked room has a `Recover` that will empty its buffer.

A thread that is not joined is never tracked (V-P-8). It delivers nothing
live, but changes of its room record still arrive in `updated`. If it were
tracked, a rename at `log_id` 800 would move `T` past messages 600 and 700
that were never delivered. From the switcher such a thread is opened to read
(slice M3.10i, D§8.4), which joins nothing.

A room or thread **read without joining** (slice M3.10h,
`docs/briefs/M3.10h.md`) is the one exception to "not tracked", and it keeps
the reason above: it holds a track while it is open to read, but it never
buffers, and only a page of history moves its position. A live record
(your join's membership, an `updated` record, a moved message, a post) is
applied and moves nothing, so a later join still fetches all that came
after what was read.

- Buffering starts when `auth` is written on a connection (§4.3.5 step 1).
- Only message and reaction records wait in the buffer. A room record in
  `room_update` and a membership apply at once in every phase: nothing that
  a recovery does can undo them (a reset and `Trim` keep room records and
  member state, and the replay rule orders them), so a buffer would change
  nothing. Their `log_id`s count as buffered ones: `C` reaches them when the
  recovery completes.
- **Only `pending` and `recovering` rooms buffer** (P-B2). A record for any
  other room is applied at once. The replay rule makes that safe, and no
  checkpoint depends on it. So a snapshot that moved into a thread I did not
  join leaves its old room at once, a new thread's record from
  `room_update.updated` installs at once, and a `~server` notice in a room I
  did not join is not lost.
- A room that is not known yet, such as between the `auth` result and the
  `room_list` result of the first connection, is `direct`. That is safe: the
  `room_list` result includes the effect of every notification sent before it
  (§1), so the recovery that follows covers those records again.
- A move snapshot is in the logs of both rooms (§4.3.1). It is buffered by
  the phase of its `room_id`, and **also applied at once** (N66): its
  `log_id` counts for `prev_room_id` too, which moves that room's `C` when
  it is `live`, and `C` must not pass a record the store does not hold.
  The buffered copy applies again later as a no-op (replay rule). As a
  buffered `log_id` it counts when `prev_room_id` is `pending` or
  `recovering`.
- A failed room counts its live records too: the next recovery's `C`
  reaches the greatest one counted on this connection, as a buffer's top
  does.
- Notices without `message_id` are never buffered. They are shown at once.
- A buffer holds at most 10 000 records. On overflow the buffer is dropped
  and the room's recovery **restarts** from the unchanged `C`, with
  `H := head` at that moment (V-P-4). `head` counts the `log_id` of every live
  record, also the dropped ones, so the new `H` is at or above every dropped
  record and the new pages bring them back. A room that starts over from
  the head (step 1, a clear) pages forward from the least dropped record
  (D§6.4). Records that arrive after the restart are buffered anew. The
  room stays `recovering`, so `C` cannot pass the dropped records.
- The raw records in all buffers of one session also take at most 64 MiB
  together (D§4.6). The count of a room's buffer is checked first. When a
  record passes the byte bound, the room whose buffer holds the most bytes
  overflows, whichever room the record is for (of two that hold the same,
  the one with the lower room id). It is the same overflow as at 10 000
  records, in any state of the room, and counts as one of its three
  restarts. A buffer's bytes count until it is applied or dropped. The
  dropped records are asked for with the room's usual `limit`: when they
  are so large that a page of them passes the read limit, the connection
  closes and the limit halves, for every room with a request pending, until
  a page fits or the room fails (N13, D§6.5). This is accepted.
- A recovery restarts at most **three times**. The fourth overflow fails it
  (D§6.5) with `too many changes arrive to catch up — Enter to retry`. A
  `failed` room applies live records at once and buffers nothing, so a room
  that gets more than 10 000 records per recovery cannot loop or buffer
  without bound. Its messages above `C` are bounded by eviction (D§4.6), which
  drops the oldest of them while keeping `C`, except while a retry runs.
- A restart keeps its room's state: during a `retry_after` wait (N65) it
  waits too, then sends a new request with a new `id` (§1.2). Step 1 (N3) is
  skipped after an overflow, since `H` is then the head, and forward pages
  may have moved `C` past the frame's `H` (I2d). A room without a tip that
  starts at its head (N63) pages forward from the least dropped `log_id`:
  those records came after the start, and would have printed.
- A buffered message or reaction record with a `log_id` below `F` is dropped,
  when it arrives and when `F` grows (N5, N15).

### 6.4 The algorithm

`Recover(room)` runs for each tracked room after `room_list`, the active room
first, at most four rooms at a time. It also runs after a join
(`room_update.joined`) of a room that gets a row (D§4.6), when a thread is
opened, when a room record frame reports `latest_log_id > C` for a room in
phase `live` (live delivery missed something), and on the retry key of a
`failed` room. The comparison with `C` is made **after the frame's own records
were applied**: a `room_update.updated` carries the record at that very
`log_id`, and applying it moves `C` there, so a rename does not start a
recovery (V-P-7).

```text
Recover(room):
  phase := recovering                      -- live records for the room are buffered (6.3)
  H := latest_log_id of the frame          -- fixed from here; `head` if there is no frame
  cap := 20 pages for the room in view, 5 for any other room   -- decision 3; configurable
  -- every `limit: 200` below is the room's limit: 200 until halved (6.5, N13)

  1. Reset check (defensive, N3).  If H < C, or there is no C and H < C0:
       this is not the log that the checkpoint came from.
       Forget C, C0, and the segments; clear the room's messages. Keep R.

  2. Floor check.  If there is a tip and F > C + 1:
       history between C and F was discarded (§4.3.5 last paragraph).
       Trim(room, F): every segment goes. Add the "discarded" row.

  3. Forward fill.  If there is a tip and C < H:
       after := max(C + 1, F)
       loop:
         page := history {room_id, after, before: H, limit: 200}
         validate(page, forward: after, before)          -- 6.5
         F := max(F, bound(page))
         if bound(page) > after:                         -- overtaken
           Trim(room, F); add the "discarded" row; goto 4
         apply every record of page.rooms/messages/reactions/memberships
         if !page.more: break
         tip.hi := page.last_log_id                      -- I2d (N67); a tip from F when there was none
         after := page.last_log_id + 1                   -- never from a record (§4.3.2)
         if pages >= cap:
           tip.hi := page.last_log_id                    -- I2c. The old tip becomes an older segment;
           goto 4                                        -- a gap row will sit below it, above the newest page
       -- the tip is now [lo, H]

  4. Newest page.  If there is no tip that reaches H:
       if F > H:  lo := F                                -- nothing retrievable (history_log_id null)
       else:
         page := history {room_id, before: H, limit: 200}
         validate(page, backward: before)                -- more: true with last_log_id == H is the normal case
         F := max(F, bound(page)); apply every record
         if page.more:  lo := page.first_log_id
         else:          lo := F                          -- also for an empty slice
       tip := [lo, H]; merge it with the segment below if they touch or overlap

  5. Drop buffered message and reaction records below F, and those at or below H (§4.3.5 step 2, N15).
     Apply the rest of the buffer, in arrival order.
     C := max(H, greatest buffered log_id)               -- §4.3.5 step 4
     phase := live;  mark the state file dirty

  6. Evict.  If F grew: Trim(room, F).                    -- N5

  7. Fill for unread counts.  target := R + 1 (1 for a room joined while running, N96).
     -- no R known: nothing fills. C0 gave a target only while Positions could go
     -- with a page cap; New refuses both (D-m3, M3.1a)
     While tip.lo > max(target, F) and fewer than `cap` pages: LoadOlder(room, tip).
     -- each page takes one of the four slots, after the rooms that wait to recover
     -- never into a gap: with a segment below the tip (a capped recovery left a gap),
     -- step 7 does not run, and the count stays a lower bound until the user loads the gap

LoadOlder(room, seg):                       -- backward. seg defaults to the oldest segment (scroll to top)
  page := history {room_id, before: seg.lo - 1, limit: 200}
  validate(page, backward: before); F := max(F, bound(page)); apply every record
  if page.more and page.first_log_id > F:  seg.lo := page.first_log_id
  else:                                    seg.lo := F
  merge seg with the next older segment if they touch or overlap    -- the gap row goes

LoadNewer(room, seg):                       -- forward. seg is not the tip; next is the next newer segment
  after := seg.hi + 1;  before := next.lo - 1
  page := history {room_id, after, before, limit: 200}
  validate(page, forward: after, before); F := max(F, bound(page))
  if bound(page) > after:  Trim(room, F); add the "discarded" row; return
  apply every record
  if page.more:  seg.hi := page.last_log_id
  else:          seg.hi := before
  merge seg with next if they touch                                 -- the gap row goes
```

**`LoadGap(room, gap, side)`** fills the gap between an older segment `A` and
a newer segment `B`. On screen `A` is **above** the gap row and `B` is
**below** it. The side the user came from decides the direction, so that new
rows appear where the user is reading (V-UX-5):

| The user | Runs | New rows appear |
|---|---|---|
| reads **down** to the gap row from `A` (scrolling down, or `Load them` in the gap's menu after moving down onto it, its default side; slice M4.1e4, `docs/briefs/M4.1e4.md`) | `LoadNewer(room, A)`: forward from `A.hi + 1`, as step 3 pages | directly above the gap row, continuing `A` |
| scrolls **up** into the gap row from `B` | `LoadOlder(room, B)`: backward from `B.lo - 1` | directly below the gap row, on top of `B` |

At the memory limit (`CanLoadOlder` false, §4.6) an older page is refused, so
a gap asked from below loads from above, as `LoadNewer(room, A)` does: the
row's `Enter to load` stays true, and the new rows appear directly above the
gap row, not where the user is reading (N152). An older page of a gap asked
before the limit arrives goes from above too when it is next sent, held or
after a `retry_after` wait; one in flight is applied if it comes while the room
is `live`.

It repeats while the user stays at the row, one page per step, until `A` and
`B` merge. In selection mode the pane also loads ahead (slice M2.4a3, brief
`docs/briefs/M2.4a3.md`): a move that leaves the older row or a gap row, the
nearest in the move's direction, within one pane height of the view asks for
its page before the row is reached (a row above the view from below, one below
it from above), and the pane asks again, one page each time, after each change
of the room's view while the row stays that close. "Stays at the row" reaches
that far: it ends when the row is more than one pane height away, goes, or its
page failed; after a failure only `Load them` in its menu or a move onto it asks
again, never a timer. The key that lands the selection on a gap row sets its
side: `j`, Down, `G` and the selection placed when selection mode starts
from above; `k`, Up, `b`, `g`, Space and PgDn from below; `Load them` takes
the last move's side, from above with no move yet. At the memory limit
(`OlderLimit`) the load ahead asks a gap row it reached from below, while the
row is not selected, for one page per move: that page lands above the row,
which stays within the distance, so keep-up does not ask again by itself once
the row shows its load or the page lands; an ask the session dropped is asked
again at the next view change (N152). A later move asks once more, and `Load
them` or a move onto the row keeps paging it, as above. Loading forward also
brings the edits, deletes, and moves of messages in `A` that lay in the gap.
`LoadOlder`, `LoadNewer`, and `LoadGap` run only while the room is `live`; in
another phase they wait for the recovery.

In phase `live`, each live record of the room is applied at once, and
`C := max(C, record.log_id)` (I2). Live delivery is in ascending `log_id` per
room, each snapshot once per connection (§3.5.3), so the room is complete up to
that record.

How the steps map to §4.3.5:

- Step 4 is "without a checkpoint, load the newest page with `before: H` and
  older pages on demand". Step 3 is "with a checkpoint, page forward from
  `C + 1` with `before: H` until `more: false`".
- **The cap** (decision 3) keeps a client that was away for days from paging
  through everything before it shows the room. Past the cap, the pages already
  fetched stay as an older segment, the room shows its newest page, and a
  **gap row** between them says what is not loaded and loads it when asked
  (UX-8). What the user was reading before stays on screen, above the gap
  row. `tail --resume` has no cap.
- **What the cap costs** (V-P-5). A message in the older segment may have been
  edited, deleted, or moved by a record that lies in the gap. Until the gap
  is loaded, that message is shown as it was, also when the change was a
  delete or a redaction (§4.4). The gap row says so (`messages above may be
  out of date`), and loading the gap forward applies those changes. The
  client does not load the gap by itself for the room in view: that would be
  the unbounded paging that decision 3 caps. A room that recovered with the
  5-page cap keeps its gap when the user opens it; it is not topped up to 20
  pages.
- After a room is cleared (steps 2 and 3), the client loads the newest page
  and not every page from the bound (N20; D§6.8).
- **Where a room without a tip starts** is a setting of the session
  (`client.Config.Start` for a room that never had a tip in this process,
  `Rebuild` for one that was cleared): the newest page (step 4, the UI); at
  its head, with no request, so that the tip is the empty `[H+1, H]` (`tail`,
  N63); or forward from `F` to `H` (`tail` after a clear, and the fixtures'
  profile). A head below `C` (step 1, N3) starts the room as a new one.
- `H` is built from the `latest_log_id` of the newest room record frame of
  the room **on this connection**; without one, `head`, and step 1 is
  skipped: a `latest_log_id` from an earlier connection may lie below `C`,
  which live records moved since, and is no sign of another log (N3). Step 1
  compares the frame's `H` alone with `C`, and runs unless a floor from this
  connection is at or above `C`. After step 1, `H` is raised by floors:
  `minH` (the greatest record a full buffer dropped, V-P-4), the greatest
  `log_id` a waiting room dropped (`waitTop`, N165), and the greatest live
  record this connection counted for the room, live (untracked, direct or
  live) or in a recovery's buffer (N91); the store's head is no part of `H`
  or of those floors unless it came live on this connection, since a head
  from an earlier connection would hide a log that went back. A start at
  the head with no tip pages forward from the least record dropped (a full
  buffer's or a waiting room's) when it is at or below `H`, so a room that
  restarts under step 1 still prints them.
  A room that waited for a slot takes the newer value: every record above it
  arrived live after buffering started, so it is in the buffer.
- A tracked room stops being tracked, and its buffer applies, when a
  connection goes live without `history` or without a listing; a room
  missing from a full listing is reset, and its buffer goes with it.

**Threads** (`parent_room_id`; §4.3.5 "a thread loads when the user opens
it"):

- A thread that was never opened is `direct`. Live records apply. The sidebar
  marks it "changed" (`◦`), without a count, while its newest known position
  is above its `T` (P-m5; M3.1a B3). That position is the greatest of the
  `latest_log_id` of a room record (a listing, a join, an `updated`) and the
  `log_id` of a live record for it that is not your own message or reaction
  (from this or another client of yours): another user's reactions or
  membership record marks it too, and so does another user's edit or move
  of your message after a listing (spec §4.4 keeps `from`, so live it
  reads as yours; N140). §4.2.3 says messages in a thread do not cause
  `updated`, so these are the only signals. The session sends the mark
  as a `RoomRow`'s `Changed` in `RoomList`, or in a `RoomMarks` (D§3), when
  it appears and when it goes. Only a joined
  thread has it, on a server with `rooms` and `history`.
- A thread with no saved `T` (a first run of this build, or one never
  opened) takes its newest known position when first seen as its `T`, and
  saves it: only what comes after marks it (B4, N140). The mark goes, and
  `T` moves to the thread's newest known position and is saved, when a
  mark read covers it (`Mark read past them`, `/read`, `/read all`; B5,
  N140), or when the
  server's read cursor is at or above that position (D§4.5, slice
  M3.8a1). An opened thread is tracked, so it has no mark, and its `T` is
  its `C`, saved as its records come (never from a head its recovery has
  not reached, I3; a mark read leaves it to them).
  Your own message, when nothing unseen lies before it, moves `T` to it,
  so the listing that later carries it as `latest_log_id` marks nothing;
  after news it marks nothing new, but a mark read moves `T` past it.
  A thread whose log started over (N3) takes its first position again:
  when a listing's or a join's `latest_log_id` (the log's greatest, §4.2.1)
  is below the saved `T`, whatever the process saw before; an `updated`
  record's (§4.2.3: from its last record change) keeps `T`. Its saved
  `read` is forgotten too (D§4.5, slice M3.8a1). An opened thread's
  restart is found by its recovery.
- Opening a thread runs `Recover`: in the UI, the pane watching a joined
  thread opens it. Its checkpoint is `T`, persisted like `C`. Its H is the
  greater of the frame's `latest_log_id` and the newest record that came
  live while it was direct, since §4.2.3 leaves the frame's value stale
  (N91). It stays opened until it is left or reset, or the account
  changes.
  `tail` prints every joined room, so it treats each joined thread as
  opened (`Config.OpenThreads`): a joined thread recovers after a reconnect
  like a top-level room.
  From then on the thread is tracked like a top-level room for the rest of the
  process, including `pending` after a disconnect. (The fixture profile allows
  this: a client "MAY start that load by itself".)
- A thread of a joined room that I did not join arrives through
  `room_update.updated` (§4.2.3). Its record installs at once. It is not in
  the sidebar. The switcher does not list it from there: it asks
  `room_list {parent_room_id, filter:"not_joined"}` for the room in view
  and lists that answer under `not joined` (slice M3.7a3,
  docs/briefs/M3.7a3.md, D§8.4).

**Leaving** (`room_update.left`, §4.2.3; P-m9): stop the room's recovery, drop
its buffer and requests, remove it from the sidebar, and forget its messages,
segments, and `C` (the user may have been removed from a private room), also
for a room with no track: its known position (what `tail --resume` starts
from) goes too. The persisted read cursor stays. A later join starts as a
new room.

**A joined room with no row** (D§4.6): a listing or a `room_update` past the
room limit leaves it joined, `direct`, and out of the sidebar. A tracked room
that a relisting leaves without a row stops being tracked and keeps what it
holds: its buffered records apply, and its tip and checkpoint stay, so it
recovers from `C` when a listing keeps it again. The store drops such a room
as it drops one that is not joined, and the session forgets it as the store
does: it reads as a room never heard of (no read cursor, watermark, head, tip
or thread position, not joined, not private) until a listing names it again,
or the user joins it; only the saved read cursor and the saved checkpoint
stay, since the positions file bounds them. A cut room's recovery from `C`
holds while the store keeps the room; once dropped, it starts again as a room
first listed, from its saved checkpoint if it has one. With `tail --resume`
(`Config.Positions`) a joined room that has a saved position keeps its row
ahead of the others when a listing is past the limit (D§4.6), run after run.
One that still gets no row (a thread whose parent is not joined, a position
saved by a `'#room'` run past the limit, a lowered limit) **waits**: its live
messages are neither applied nor reported (a transient notice still shows at
once), its position stays, and `tail` says once per listing how many wait. The
greatest `log_id` it dropped, live or in a buffer a listing cut, is kept, and
its recovery's `H` is at least that (N165), so `C` never passes a record it
dropped, and the least one is kept too: a recovery that starts the room over
(step 1) pages forward from it. When it gets a row (`'#room'` names it) it
recovers from `C0+1` and prints everything once, in order. A joined room with
no row and no saved position prints live as before and saves nothing; it is
not printed again, since nothing resumes it. A message moved into a waiting
room from a live one applies and prints (the room it left must see it); the
waiting room prints it again if the store dropped it first, a repeat, never a
skip (N66).

#### Reading without joining

A message or reaction that joins first (slice M3.10k1,
`docs/briefs/M3.10k1.md`; D§5.4), or an edit or deletion (slice M3.10k2,
`docs/briefs/M3.10k2.md`), is written after the join's answer and,
when the room's record has come by then, after the room's recovery, as any
write to a joined room is. A reaction, an edit or a deletion waits up to
30 s for that record.

Slice M3.10h (`docs/briefs/M3.10h.md`; `internal/client/readroom.go`).
`history` is asked for a room the user has not joined, with no `room_join`
(N199). Only an ask does it (`ReadRoom`, or `Retry` on the open room), one
room at a time, the watched one. The UI asks when `Enter` in the switcher
opens one, at a retry (slice M3.10i, `docs/briefs/M3.10i.md`; D§8.4), and
when `Enter` on an Apron link opens one (slice M3.10j1,
`docs/briefs/M3.10j1.md`; D§9.3 "Apron links").

`/refresh` reads the room in view again where it is open to read (slice
M4.1e1, `docs/briefs/M4.1e1.md`), and is the only way with no row selected or on
an unsent one, a failed upload's or a running upload's (slices M4.2a7 and
M4.2a3; the key `R` went in slice M4.1e3, `docs/briefs/M4.1e3.md`): on a
failure row `Enter` does it too, and on any other `Read the room again` in its
menu (D§8.6). While a read runs that no key asked for (the open's, or a
reconnect's), it says `reading again…` and that read's end speaks as if it had
asked. With an unsent row selected it still reads the room. Typing it ends a
link's wait for its message (D§9.3), which a retry by `Enter` on the failure
row leaves on. In any other room it says `only in a room not joined` (D§8.7).

- A first read loads the newest page; older pages load on demand. A read
  again pages forward from the position to the page cap, then loads the
  newest page with a gap row. After a reconnect the open room is read
  again.
- The position is the top of what history brought, and only a page moves
  it (D§6.3). The head is the reply's `latest_log_id`, never a room
  record's. A head below the position, in the reply to any request, is
  another log (N3): the room starts over. A floor past the position, from
  a reply or from `updated`, clears it with the discarded row; one that
  comes while a read runs, when that read ends, however it ends.
- A refusal, an invalid page or no answer keeps what is loaded and reports
  the failure. It is asked again only by an ask, after a room list (a
  reconnect's, or a new one on the live connection), or when a
  `room_update` brings a floor past the position or names it in `left`;
  one over the read limit only by an ask (N13), as another account, after
  such a `left`, or once `history` or `rooms` went and came back. A
  `retry_after` (N65) and a reply over the read limit (N13) go as a joined
  room's. The wait is the room's, a page load's too: a watch of another
  room or a join meanwhile waits the rest of it.
- A join ends the read, keeps what is loaded and recovers the room from
  the position; a late reply to the read is dropped. A head below the
  position in the joined record is another log too: the room starts over at
  the join, unless a record this connection brought, the join's own frame
  among them, reaches the position: then the head is stale, and the
  recovery reaches that record (N165).
- A write for the room (its join too) does not wait for the read, as in
  any room not joined (D§5.4).
- Watching another room drops the request and keeps what is loaded.
  Another account forgets it, and so does leaving the room.
- The `RoomReading` event tells whether it reads, is up to date, failed or
  is not available (no `history`, no `rooms`, or the room list refused).
- Without `rooms`, or with the list refused, no room is joined, so a room
  read before counts, rings and is saved as any other there (§3.4), with
  `R` at the position. The next room list ends that. Not in it, the room is
  only read again, and that `R` is forgotten; joined by that same list, its
  `R` does not go back below what was read meanwhile.

### 6.5 Compaction, retention, and errors

**Compaction (§4.3.4).** A page may hold only the last record per key of its
slice, and folded reaction and membership records.

- Continuation and coverage use only `first_log_id` and `last_log_id`, which
  describe the slice before compaction (§4.3.2).
- Each element of a folded `reactions[]` or `members[]` is applied as its own
  record, with the folded record's `log_id`. Empty sets and leaves are kept, so
  they clear state correctly.
- A missing array is empty (§4.3.2).

**Retention (§4.3.3).** `bound(x)` is `history_log_id`, or `latest_log_id + 1`
when it is `null`, read from the same result or frame.

- `F` is updated from every room record frame and every history result.
- A bound above the position that the client needs clears the room and
  restarts from the bound (steps 2 and 3). The pane then shows the "discarded"
  row.
- `history_log_id: null` means that nothing can be read: recovery completes
  without a request, and the room shows live messages only.
- Page records below `F` are ignored, except memberships, which apply to the
  member list whatever the floor (fixture profile).

**Validation** (`store.ValidatePage(page, request)`, pure; P-m2, V-P-2). The
checks depend on the **direction of the request** (§4.3.2: "With `after`, the
slice starts at the oldest change within the bounds and runs forward. Without
`after`, it ends at the newest and runs back"). The spec and the fixture
profile do not say this for invalid pages; N24.

In either direction, a page is invalid when:

- `more` is not a boolean; `latest_log_id` is not a valid ID; `history_log_id`
  is neither `null` nor a valid ID;
- a record array is present but not an array;
- `first_log_id` and `last_log_id` are not both present or both absent, or one
  is not a valid ID (§4.3.2 "The result has both or neither"), or
  `first_log_id > last_log_id`;
- it has `more: true` and no bounds.

A **forward** page (the request had `after`: step 3, `LoadNewer`, `tail
--resume`) is also invalid when it has `more: true` and its `last_log_id` is

- **below the requested `after`** (a page of one record with
  `last_log_id == after` is valid), or
- **not below the requested `before`** (the next request would have
  `after > before`). In step 3 `before` is `H`. This is the fixture profile's
  rule, and the profile only pages forward.

A **backward** page (no `after`: step 4, `LoadOlder`) is also invalid when its
`last_log_id` is **above the requested `before`**. Nothing else compares it
with `H`: the newest page of a room with more than 200 changes has
`last_log_id == H` **and** `more: true`, and that is the normal, valid case.
The forward rule must never be applied to it.

**Outcomes:**

| Outcome | Action |
|---|---|
| `retry_after` | N65. A wait up to 5 s: the room stays `recovering` and buffering, gives its slot to the next room, and when the wait is over repeats the same request, with the same `id` (§1.2), ahead of the rooms that have not started. A longer wait: the buffer applies and the room is `failed` with `RetryIn` (live records show, `tail` says the server delayed the missed ones); frames and Retry do not recover it until the wait is over, then Recover runs again from `C`. A fourth `retry_after` in a row on one connection, without a completion between, fails the room; a failure after a reported delay is reported. |
| Any other error, an invalid page, a timeout (D§5.3), or a fourth buffer overflow (D§6.3) | Apply the buffer. Leave `C` unchanged (but see I2c and I2d). `phase := failed`. Live records still apply, but do not advance `C`. **The pane switches to failed mode** (D§4.4): the records above `C` are shown, and the failure row at `C` says `history unavailable: messages after 14:02 may be missing · Enter to retry`, with the server's `message` in the notice log. A room without a tip shows everything that was delivered, under the failure row. The next room record frame, the retry key (unless the session is too busy to take its ask, or has ended: N95, D§8.5), or a reconnect runs `Recover` again from the unchanged `C`. Not retried on a timer. After a disconnect the room is `pending`, and its pane stays in failed mode until a recovery completes. |
| Disconnect during recovery | Discard the buffer. `C` is where the pages applied so far took it (I2d); the room is `pending`. The next connection starts again from `C + 1`. |
| The connection closes on a frame above the read limit while a `history` request is pending (N13) | As a disconnect. A room has one `limit` for its recoveries and its page loads. Every room with a request pending at the close asks with half that request's `limit`, down to 10; the halved limit stays for the room until the process ends (a completed recovery, a reconnect, or leaving the room does not reset it), so the page cap reaches fewer records for it. A room whose request was already at 10 becomes `failed` with `a history page was too large for this client`, also when other requests were pending (the close does not say whose reply it was): reported at once, it buffers nothing and is not requested again on its own, across reconnects too, until the retry key (P-m8), which asks at 10. A request that timed out on the connection and has no reply yet is pending for this rule until its reply or the close (at most 64 are kept per connection, the oldest forgotten), as the probe's is; a recovery of the room that completes after a reply of its own, or a page of the same row that applies, clears it. |

**Page loads** (`LoadOlder`, `LoadNewer`, `LoadGap`, and the pages of
step 7) are not part of a recovery: the room is `live` and stays so
whatever their outcome. The client loads one page per call and at most
one per room at a time; an ask while one runs does nothing.

| Outcome of a page load | Action |
|---|---|
| Any error but `retry_after`, an invalid page, or no reply in 30 s | The room stays `live`; nothing shown changes, `C` does not change, and the gap or older row stays. The room's view carries the failure on that row, with the server's `message`. Not retried on a timer: the next load of that row tries again. A page of step 7 that fails ends step 7 and is only logged. |
| `retry_after` | N65. A wait up to 5 s sends the same request again, with the same `id` (§1.2); a gap's older page that met the memory limit meanwhile goes from above instead, as a new request with a new `id` (N152). A longer wait, or the fourth `retry_after` in a row for the room's loads, fails the load as above, with the wait, and the room remembers when the wait ends. A load of the room asked before then is held, as below, and sent when the wait ends, not before; a newer ask replaces it, and the drops below apply. Until then the room's view keeps the failure, with when the wait ends. |
| Asked while the room is not `live` (`pending`, `recovering`, `failed`, or no connection) | Held, one per room, and sent once the room is `live` again, if the segment it loads from and its gap or older row are still there; a gap's older page goes from above if the room is at its memory limit then (N152). A newer ask replaces it. Leaving the room, a reset of the room (step 1), `history` going away, and a change of account drop it. A load in flight when the connection ends is held the same way; a page of step 7 is dropped, the next recovery running its own. A load in flight when a recovery of its room starts (a room record frame with `latest_log_id` above `C`) keeps its request, but its reply is not applied: the load is held the same way, or dropped for a page of step 7; so is one whose request gets no reply in 30 s while the room recovers. A recovery that starts again at its completion sends no load between the two. |
| The connection closes on a frame above the read limit while a page load is pending (N13) | The room's limit halves as in the row above (one limit for recoveries and page loads, until the process ends), and the load is held as above. A load already at 10 fails with `a history page was too large for this client`, also when other requests were pending, and is not sent again until it is asked; step 7 does not run for the room until a page load of it applies. |

### 6.6 Why nothing is lost or duplicated

| Case | Why it is safe |
|---|---|
| A record arrives live and again in a page | `Apply` ignores an equal `log_id`. Side effects fire only on `changed`. |
| A record is committed after `H` was read | Pages stop at `before: H`. The record is above `H`, so live delivery brought it, and it is in the buffer (§1: a result includes every notification sent before it). |
| **The connection drops while a room is `live`, and a live record arrives on the next connection before `room_list`** (P-B1) | The room is `pending`, so the record is buffered and `C` does not move. `Recover` pages from the old `C + 1`. |
| **A record arrives for a room that is not tracked** (P-B2) | It is applied at once. No buffer waits for a recovery that will never run. |
| A page returns an older snapshot after a newer live one | Lower `log_id`: ignored. |
| A redaction rewrites a snapshot at its own `log_id` | Tombstone wins a tie (§2.3). |
| Crash before the state file is written | The persisted value lags (I3). More is fetched again; nothing is skipped. |
| Compacted pages | Positions come from slice bounds, never from records. |
| A message moves between rooms | Page records are not filtered by room. The winning snapshot decides the room. The display rule shows it by its snapshot's `log_id` (P-M1). |
| The server discarded history in the gap | The room is cleared and rebuilt from the bound; the user is told. |
| More changes than the cap | The skipped range is a gap between two segments. It is shown, and never counted as covered. **Limit:** a message above the gap row whose edit, delete, or move lies in the gap is shown in its old state until the gap is loaded; the gap row says so (D§6.4). Nothing is lost or duplicated, but a redaction can stay on screen until then. |
| A room without a segment (no `history`, or a failed first recovery) | Direct and failed mode show every delivered message (D§4.4). The display never depends on coverage that the room cannot have. |
| The buffer overflows | The recovery restarts with `H := head`, which is at or above every dropped record; after three restarts the room is `failed`, where nothing is buffered (D§6.3). |
| My own edit was applied, but its result was lost | The outbox sees that the intended state holds and reports nothing (D§5.4). |
| Memory trim | `Trim` cuts the segments with the messages, so I1 holds for what is left. |
| My identity changed | All rooms are listed again and recover under the new user's entry (D§5.7). |

### 6.7 Fallbacks

| Server lacks | Behavior |
|---|---|
| `history` | Session-only scrollback (§4). All rooms are `direct`, and their panes are in direct mode: every delivered message is shown (D§4.4). No `history` requests, no checkpoint, no segments. The store is kept across reconnects, and each room gets the "no history" row at each reconnect. |
| `rooms` | One room, or rooms learned from the `room_id` of messages (§3.4). No `room_list`. Before any `room_id` is known, the pane is a placeholder that posts without `room_id` (§3.5.1). With `history`: after sign-in, one `history {limit}` without `room_id` finds the rooms (§4.3 says servers SHOULD support it; N6); the interactive client applies the page and shows its messages as the newest page; `tail` applies only its room records and prints from now (N63). The page's bound raises no room's floor (N72). An error or no reply leaves the rooms to their messages. A close on a frame above the read limit while it is pending, or after it timed out on that connection with no reply yet, halves its limit for the next one, as a room's (N13), and a close at `MinPageLimit` gives it up until the process ends. The rooms stay `direct`, and each gets the "no history" row at each reconnect, as without `history`. Resuming a known room after a reconnect (`history {room_id, after: max(C + 1, F)}`, with `H` the first page's `latest_log_id`) is in docs/BACKLOG.md: no such server is known. |
| `rooms` but the server omits `log_id` on room records | The record always replaces (N2). |

### 6.8 Named deviations from the fixtures' recovery profile

The profile in `tests/fixtures/wire/README.md` "is a test profile ... not the
only conforming strategy". The design follows it except here. Each session
fixture that depends on one of these is skipped in the test, with this reason
(P-m1):

| Profile | apron-tui | Why | Fixtures affected |
|---|---|---|---|
| `auth`, the listing, and the resumes are sent back to back | Waits for the `auth` result, then lists, then recovers | A simple `denied` path; one identity check before any listing (D§5.7) | `auth-barrier`, `reconnect-history`, `room-list-delta`, `sign-in` |
| The listing uses `latest_log_id` on a token resume | Always a full listing | A server may ignore the filter | `room-list-delta` |
| Overtaken, or a floor past `C`: rebuild by paging forward from `F` | Clear, then load the newest page; older pages on demand | No page cap could hold otherwise; §4.3.5 allows either start without a checkpoint (N20) | `history-boundaries` (case `overtaken-checkpoint` of `history.json` is checked for the clear and the new floor, not for `rebuild_from`) |
| After a failure, the next room record frame rebuilds | Resumes from `C`, which includes the pages applied before the failure (I2d, N67) | `C` is still a true checkpoint (I1), so nothing needs to be fetched twice | `history-recovery-failure` |
| `retry_after`: apply the pages so far and the buffer, not failed, ask again by itself | A short wait keeps buffering; a long one is `failed` with a delay until the wait is over (D§6.5, N65) | Live records stay visible during a long wait; a short one costs no state change | `history-recovery-failure` (`rate-limited`) |
| A rejected operation settles and the next one goes | A failed post holds its room's queue until the user acts (D§5.4, V-UX-7); the runner discards it (`d`) when the fixture expects `rejected` | Two posts are never posted in the wrong order | `request-errors` (its sends and its edit run as `TestRequestErrorsSends`) |
| Threads never recover on their own | A thread opened once is tracked for the rest of the process | The profile's own MAY | none: `thread-recovery` and `live-checkpoint`'s thread variant, which reconnects, both run (slice M3.7a1, docs/briefs/M3.7a1.md) |
| A full forward fill, however long | Capped; a gap segment | Decision 3 | none (fixtures stay under the cap) |

`tail --resume` pages forward from the bound without a cap, so it matches the
profile in the third row.

The runner (`internal/client/fixture_test.go`, M2.1b) bridges our frame order
and nothing else: a request step that our client has not sent yet runs the
later replies to requests already captured first, and a resume behind `auth`
(`history` with `after` and no `before`) is optional, since our client asks
only when the listing shows a head above `C`. A reply is moved only past
request steps; a skipped resume means the client sends no history request for
the room on that connection, and every client request must be taken by a step.
The state it checks is the client's (`you` from the sign-in event, the
capabilities from the `server` event, the rooms from the store once the
connection listed them); at a `disconnect` the runner empties it, as a new
connection's state starts empty. Fixtures that need an operation or a part of
the session state that arrives later are skipped with the increment that
unskips them: `send` (M2.3b1: the runner drives it, with the `operations`
state; `reconnect-history`'s post runs in `TestReconnectHistoryOurOrder`, and
`core-session` waits for the notices state, its typing steps running in
`TestCoreSessionTyping`, slice M3.9b1); the saves, `react`, room operations,
`command`, `loadRoom` and `loadOlder` (slice M3.7a1, docs/briefs/M3.7a1.md),
and the `users` and `members` state (M3); `status` (its idle cases run since
slice M3.9a, docs/briefs/M3.9a.md, and `status.json/mute` since slice M4.5a,
docs/briefs/M4.5a.md). `seen` is compared since slice M4.4a1, which runs
`status-seen`. A fixture that needs nothing missing but is skipped, or one that
is skipped without a reason, fails the test.

Seven of the 21 session fixtures are skipped for a deviation in the table
above (`auth-barrier`, `reconnect-history`, `room-list-delta`,
`history-boundaries`, `history-recovery-failure`, `request-errors`,
`sign-in`). So that a skip drops no coverage, the assertions of each that do
not depend on the deviation are ported to `fakeserver` scripts (V-P-10). In
particular `reconnect-history` is the shared test of a new guest identity
after a reconnect with a full listing (P-M4, P-M5): its identity, listing, and
checkpoint assertions run as a fakeserver scenario in M2, with our frame
order. `request-errors` runs its sends and its edit as
`TestRequestErrorsSends`. `sign-in` runs in our order as `TestSignInOurOrder`,
which checks the `status` and `roles` of a user (slice M4.4a1,
`docs/briefs/M4.4a1.md`: statuses are dropped at each sign-in, §4.5.4, and a
complete `you` replaces the roles, §3.3); `avatar` stays out until something
keeps it.

---

## 7. Servers and sign-in

### 7.1 The server list, first run, and sign-in from inside the UI

UX-1. The UI connects to every server in `~/.config/apron-tui/servers.toml`:

```toml
[[server]]
address = "wss://chat.example/ws"
```

An entry that is not a valid address (or has none) is listed too, as `not
connected` with why. The reason shows the entry without its query, with `…@`
in place of a user name or password and with `#…` in place of a `#` and what
follows it, which may be a link's token (a `#` that nothing follows stays as
it is). It shows as `(no address)` when nothing but a scheme is left, and as
`(address hidden)` when which part is which is not known, or when only its
query is wrong and what is left is an address in its normal form. The
server's name is the host and path of the shown entry, or the whole of it
when it does not read as a URL. The other servers open (N79).

- `apron-tui login <addr>` (and `tail --save`) adds the address after a
  successful sign-in. `apron-tui logout <addr>` removes it. Each change is
  made under a lock file (`.servers.lock`) and rewrites the file whole:
  comments in it are lost. `config.toml` is for the user's
  settings: the program may create it, and never rewrites it. `apron-tui
  config init`, and `e` in the Preferences when there is none (D§8.14),
  write the starter file (slice M2.2h6): every setting commented out,
  with its default and what it does, built from the table the
  Preferences show, so it sets nothing; `O_EXCL`, mode 0600, so anything
  at the path, a symlink included, is left alone; a config directory
  that another user may write is refused first, as every command refuses
  it (V-S-7, D§9.6). `config init` says
  where, with `~`, and exits 0; a file that is there gets status 1 and
  a pointer to `F2`, never `--force` (`--print` is in docs/BACKLOG.md).
  The M2.2h6 mockup's decisions: 2A a comment block per setting, in the
  Preferences' sections; 3A `# ascii = true` with the locale's rule; 6A
  comments wrapped at 64 columns; 7A a header with a link to
  docs/CONFIGURATION.md's Settings; 8A the build named in a comment. A
  `config.toml` that is a symlink to a missing file:
  `config init: ~/.config/apron-tui/config.toml
  is a link to ~/dotfiles/apron.toml, which is missing; nothing written.
  Create the file there, or remove the link.` The template's keys are all
  top-level; when the first table setting comes (`[server."…"]
  write_origins`, D§9.7), its commented example goes after every key, or
  a key uncommented below a table the user added would move into it.
- **No servers:** the UI opens a welcome screen. It explains what an address
  looks like (`wss://chat.example/ws`, or a host name, which becomes
  `wss://host/`), accepts one typed in, and runs the sign-in flow. The text
  is left-aligned, at most 64 columns wide; a line under the field says
  where the address connects, or why it cannot. `Esc` does nothing there:
  there is nothing to select (M2.2b mockup). An address
  that does not work keeps the typed text for editing and shows why:
  `connection refused`, `no Apron server answered within 10 s`, or `this is
  not an Apron server (unexpected first frame)`.
- **Sign-in from inside the UI:** the UI suspends itself with Bubble Tea's
  `tea.Exec`, runs the same `login` code on the plain terminal (it prints a
  URL and reads a paste), and resumes. The store, drafts, and outbox survive,
  because the process never exits. `login` reads the terminal with a reader
  that it stops and joins when the sign-in ends, so no read is left to take
  the UI's keys afterwards (M2.3d1); stdin that is a file or `/dev/null`,
  whose read never waits, is read plainly. M2.3d2 takes the terminal from
  `tea.Exec`, under a one-line header (`Signing in to <addr> · Ctrl+C
  cancels`), and the UI comes back at once with the outcome: `signed in as
  Ada (@ada)` in the status bar, with the count of the notices `login`
  printed beside it (each an `apron-tui` notice in the pane); or why not,
  under the welcome screen's field (the address kept, the notices after
  it) or in the status bar; or `sign-in cancelled`. A sign-in starts a new
  session for the server, which takes over the outbox of the one that
  ended signed out (its failed posts stay failed until a retry); the sign-in's
  `Bare` connection is never adopted (S-L3, N53). While it runs, a
  `SIGINT` cancels the sign-in, not the program. Decided by the user,
  2026-12-09, after the M2.3d2 trial's review:
  - `$APRON_TOKEN` is not used: the sign-in runs as on the welcome screen
    (B9).
  - A sign-in from a `signed out` row as another user than before (a
    guest always is one) drops the old user's queued messages: the new
    session does not take them over, and a notice in the pane says how
    many (`2 queued messages of @bob were dropped: signed in as another
    user`), counted in the status bar's notices (B10).
  - Recorded as built (B11): the N79 wording (below); `signed in as
    <name> (@id) · N notices`; the UI sign-in takes `login`'s browser
    defaults (settings for it are in BACKLOG); Enter in an empty input
    with no room signs in; the N79 start questions wait behind an open
    paste or quit question.
  - A Ctrl+C or `SIGINT` while a guest's token is stored does not drop
    it: the token is the only way back (N55), so a line says it is being
    saved, the store finishes (at most 30 s), and the account is kept;
    other schemes cancel until the store has the token lock (the step
    table below). Also in `apron-tui login` (B7). The
    same holds for a new token a token sign-in's result carries, such as
    an invite redeemed (`The new token is being saved: it is the only way
    back into this account. Wait...`; S2).
  - A guest that cannot get a token (the server offers no token sign-in)
    is not made by the sign-in: the guest scheme is stored, and the
    session's guest is the account, so none is left unused (B12, N118).
    A server that offers token sign-in and still gives its guest no
    token leaves one unused: an open question in N118.
- **Cancelling never quits the app** (V-UX-1). While the sign-in runs, the
  process handles `SIGINT` itself, and the raw-mode prompts read `Ctrl+C`,
  `Ctrl+D`, and `Esc` as bytes. Each of them cancels **the sign-in only**,
  except as the step table below says (a sign-in that the server has already
  answered is kept, and an only copy of a token is still stored): the
  listener and the bare connection close, `sign-in cancelled` is printed, and
  the UI resumes on the welcome screen or on the `signed out` row, with the
  store, drafts, and outbox as they were. The prompt line names the key:
  `Waiting (9:58 left) · Ctrl+C cancels >`. In the stand-alone `apron-tui
  login` the same keys end the command with exit status 1.

  One reader owns the keys from the start of the sign-in until the terminal
  is given back (`internal/signin/input.go`). It holds the step the sign-in
  is at, and it alone decides what a cancel means; the prompt of the current
  step reads its own keys. A step changes in one piece: the keys already read
  are handled by the old step's rule, then the new step starts, and a
  prompt's answer ends its step at once. A `SIGINT` during the sign-in is a
  press, the same event as a cancel key, with or without a terminal. The end
  of the context then means only that the program is ending: a `SIGTERM`, or
  the UI closing. The UI's sign-in has a diversion of its own, from before
  `signin.Run` until its outcome: before `Run`, a `SIGINT` ends the
  sign-in's context, and step 1 then cancels. `login`'s diversion of
  `SIGINT` ends once the sign-in is cancelled, or at step 14, so that more
  signals can still end a process that is stuck; a save that must finish
  comes first, and holds it until it has ended. The kept line is `The server
  had already signed in when the key was pressed: the sign-in is kept.`
  (NOTES N54), and what is kept or saved first is the subject of NOTES N55
  and N59. The steps:

  **The words of the tables.** *Press*: a cancel key (`Ctrl+C`, `Ctrl+D`, a
  lone `Esc`) or a `SIGINT`. *Repeat*: the first press after a kept sign-in, in
  a run that is not an addition; the next one is a Press. *End*: the context
  ended. *An addition*: `--register` with a stored token account
  (`addsPasskey`); `--register` without one makes a new account, and is a run
  like any other here. *Keys end*: stdin closed or its read failed.
  *Cancelled*: `sign-in cancelled`, exit 1, no reason, nothing stored. *Only
  copy*: a token in the result of a guest or token sign-in (`lost` in
  `finishLogin`; N55), a rotated one included. *Lost note*: `warnLost`'s line.
  *Lost line*: the line that says a new token could not be saved and the
  stored one may no longer work (D§7.2).

  A key event without a terminal can't happen outside step 7: stdin is data,
  and what comes early waits for that prompt.

  | Step | Press | Repeat | End | Keys end | Other keys |
  |---|---|---|---|---|---|
  | 1 Connect, redial | Cancelled, also if it had just connected | can't happen: nothing was kept yet | Cancelled, also if it had just connected; no question is printed | goes on | dropped |
  | 2 Choose a scheme | Cancelled | can't happen: as step 1 | Cancelled (`ask`) | Cancelled (`ask`) | the answer, else asked again (`ask`) |
  | 3 Token prompt | Cancelled | can't happen: as step 1 | Cancelled (`PromptToken`) | nothing typed: Cancelled; else it is the token (`PromptToken`) | the token (`PromptToken`) |
  | 4a Token or guest sign-in | no answer yet, a refusal, or a result with no identity: Cancelled. Signed in: kept line, goes on | can't happen in this step: a second press passes to step 10 or 12 | Cancelled; signed in with an only copy: goes on to 10b or 12b | goes on | dropped |
  | 4b the same with the stored token, under the token lock | in the lock wait: Cancelled; then as 4a. Signed in and the save failed: Cancelled, lost line. Signed in, and the store is current: kept line, goes on to 14 | as 4a; the store is current: a second press passes to step 14, which has nothing to cancel | as 4a (with an only copy: on to 14 when the store is current); the save failed: Cancelled, lost line | as 4a | as 4a |
  | 5 An addition: sign in with the stored token | Cancelled, also if it signed in; a new token is saved first, and a failed save adds the lost line | can't happen: an addition has none, every press acts | as Press; no further line of the addition is printed | goes on | dropped |
  | 6 Start the page sign-in | Cancelled, whatever the answer | can't happen but in an addition; there it is a Press | Cancelled (`round`) | goes on | dropped |
  | 7 Wait for the redirect | Cancelled | as step 6 | Cancelled (`attempt`) | a terminal with nothing typed: Cancelled; piped: the listener goes on until the time is up; else what was typed is the paste (`attempt`) | the paste; Enter starts a new attempt once the time is up or after an old address (`attempt`) |
  | 8 Finish | no answer, a refusal, or no identity: Cancelled. Signed in: kept line, goes on | as 4a | Cancelled; an addition, signed in: goes on to step 9 or 13 | goes on | dropped |
  | 8b the same on a new connection, in an addition: the stored token signs in first | as step 5 until the finish is sent, then as 8 | as 4a | as step 5, then as 8 | goes on | dropped |
  | 9a An addition, before the new link, no new token | Cancelled at once; as the lock is taken too | can't happen: every press acts | Cancelled (`add`) | goes on | dropped |
  | 9b the same, with a new token | saving line, saved, then Cancelled; a failed save shows its error | can't happen: as 9a | as Press | as 9a | as 9a |
  | 10a Save, a question may follow | Cancelled at once, no question; no question needed after all, once the lock is taken: stored | dropped | as Press | goes on; the question is then a no (`askReplace`) | dropped |
  | 10b the same, with an only copy | saving line, goes on, the question is asked; the save fails: its error, lost note | dropped, no line | saving line, goes on; a question would be needed: not opened, Cancelled, lost note; else stored | as 10a | as 10a |
  | 11 Replace question | Cancelled; only copy: and the lost note (`finishLogin`) | a Press: it was seen with the question open | as Press (`askReplace`) | a no (`askReplace`) | `y` or `Y`, alone or with Enter: yes; else a no (`isYes`) |
  | 12a Save, no question left | Cancelled until the lock is taken; after that stored, or the save's error | dropped | as Press | not read (`stopKeys`) | left for the UI or the shell (`stopKeys`) |
  | 12b the same, with an only copy | saving line, stored; a question would be needed on a terminal: Cancelled, lost note; the save fails: its error, lost note | dropped, no line | as Press | as 12a | as 12a |
  | 13 An addition, passkey added | "The passkey was added; ..." line, the save finishes; if it fails, its error (`finishAdd`) | can't happen: as 9a | as Press (`finishAdd`) | goes on | dropped |
  | 14 Done: the last lines, `servers.toml` | nothing; a `SIGINT` goes where it went before the sign-in | as Press | nothing (`finishLogin`) | as 12a | as 12a |

  - **Without a terminal nobody can be asked.** Where a question would be
    needed (another user's account, or a file that does not read), the save
    ends with its `--replace` lines, and the lost note for an only
    copy, also after a press or the end that did not cancel (`finishLogin`).
  - **Signed in, but nothing to store** (`accountFor`'s reason): it
    fails with the reason, exit 1, after the kept line if a press came. More
    presses and the end change nothing: there is no step 10 or 12.
  - **The store is current** at step 4b when the sign-in used the stored
    account, the server signed in that same user, and its new token was saved
    there, or it sent none (or the one it got). Steps 10 to 12 are then left
    out: the terminal is given back, and step 14 follows (D§7.6). In every
    other case the account is saved at step 10 or 12.
  - **An addition whose sign-in was another user's:** at step 8 a press prints
    the kept line, then the error, as after a key; the end cancels. After
    the registration `finishAdd` fails with its line, whatever came (N57).
  - **A lone `Esc` that a prompt still holds** (its 100 ms not over) is no press
    yet: when the browser's redirect or the time limit comes first, it is
    dropped.
  - **An addition gives the terminal back only at the end**: at its
    step 14 keys are read and dropped, and a press does nothing.
  - A press that comes with an answer in one read at step 11 wins.
  - After a cancel, a press changes nothing more: one outcome, printed once.
  - A key read while a prompt's line is being printed counts as typed at the
    prompt. No program can tell it from a fast answer (2026-12-25).
  - In every other run the terminal is given back at the start of step 12,
    after the keys already read are handled by step 12's rule.

  A prompt line is
  redrawn in place, on one row, so it stays under 40 columns (a phone in
  rex): longer text, such as the question before replacing another user's
  account (`The stored account of this server is @bob's.`), goes on a line
  of its own above a short prompt (`Replace it with @ada? [y/N]`).
- **A signed-out server** (after `denied`) is a sidebar row
  `signed out`. Enter on its heading signs in, and so does Enter in an
  empty input while there is no room at all, where the pane says
  `<server> is signed out · Enter to sign in` (M2.3d2). Where Enter does
  it, the row says so: `signed out · Enter to sign in` (`signed out ·
  Enter` where the sidebar is narrow), with the sidebar cursor on the
  heading or when Enter in the empty input signs in to it; in the input,
  Enter runs the draft as a send, which says `<server> is not signed
  in: nothing sent` and keeps it, and the row says only `signed out`
  (decided at the M2.3d2 code review, 2026-12-09).
- **N79 in the UI:** a `ws://` address of another machine asks first, as
  a confirm question in the status bar (D§8.2): before a sign-in to it
  (`insecure connection to <addr>: sign in? y/N`), and at the start for
  each such server listed with an account (`…: connect? y/N`), one at a
  time, every run. A no leaves it `not connected` (`insecure connection
  (ws:// to another machine)`) and is not remembered: a later sign-in to
  it asks again (S4; the user, 2026-12-09). The
  question ignores keys for its first 500 ms, also when it opens right
  after the answer to the one before, so a key typed before it showed
  does not answer it (B8; the user, 2026-12-09).
- **Adding a server from the UI** (slice M2.3f, brief
  `docs/briefs/M2.3f.md`; no mockup): the welcome screen shows only
  while no server is listed, so the input takes `/add-server
  <address>`, a command the client runs
  itself (D§8.7, N116) and never sends. The address is read as the
  welcome screen reads it (`addr.Normalize`); no address, or more than
  one word, says `/add-server needs an address, for example /add-server
  chat.example`, and one that does not normalize `not an address:
  <reason>`, both warnings. A new address runs the sign-in above, after
  the N79 question (`…: sign in? y/N`) for a `ws://` address of another
  machine (a no is not remembered: a later `/add-server` asks again),
  with an origin of its own: the outcome, a failure, a cancel and a no
  go in the status bar, never under the welcome screen's field,
  and `login`'s notices are `apron-tui` notices in the room in view (or
  held for one), also when it did not sign in. On success the server
  goes last in the sidebar, its session starts, and the view moves to
  its first room when its first room list after the sign-in arrives,
  once, unless the user moved first (to another room, or into the
  sidebar cursor or the switcher), changed the draft of the room in view
  (a key that types, deletes or recalls, a paste, or a send: from then
  on the view never moves by itself, so a line being typed can't go to
  the new server; B13), or the session ended. A list with no
  room, or a connection that goes live without a list (N62; so a server
  without `rooms`) ends the wait: later rooms never move the view. A
  `server` frame without `rooms` does not: one may come before the
  sign-in, with `rooms` only in the frame after it (§3.1).
  Under an overlay, a popup or a question the move waits until the
  input or selection mode is on top again (slice M2.3f, B11). An address
  already listed is that server's, never a second row: signed out, or
  with a stored account that cannot start (`not connected: <reason>`)
  → its sign-in runs (as Enter on its row: as another user, the old
  user's queued messages are dropped, with a notice); not connected by
  an N79 no, or with its start-up question still queued → that question
  (`…: connect? y/N`) now, a yes connecting it with its stored account
  (with none left, its sign-in runs); connecting, live, waiting to
  retry, or closed for good → `<server> is already listed` (a titled
  server as `<title> (<host>)`, N78; where that does not fit the bar, the
  title is cut, then left out, as is an untitled server's path, so the
  host shows, and a host too long alone keeps its end; in less room than
  8 cells of the host and the words take, the words are cut, and beside
  an open question the notice shows whole or not at all), and the view
  moves to its first room. The line stays in the input after a
  failure, a no, a cancel and a warning; on success (signed in, a yes,
  or `already listed`) it leaves the input and is saved in the room's
  input history as typed. Signed in, but the server cannot start
  (`not connected: <reason>`, such as a state that cannot be read) is a
  failure: the reason goes in the status bar, the line stays, and the
  server is listed, so the line run again signs in to it.
- `apron-tui login` also still works on its own, outside the UI.

### 7.2 Choosing a scheme

Offered schemes are `server.auth` plus `server.signup` (§3.2). `server.labels`
and `server.welcome` are shown, sanitized. The address is always shown next to
the `title` (§3.1). The scheme question (below) shows each label next to its
choice, and a page sign-in shows the label of its scheme (`Sign in with:
<label>`). The welcome is CommonMark (§3.2): `render.Markdown` renders it
under the header, after one empty line (nothing, and no empty line, when it
renders to nothing), at the width of the terminal `login` writes to (stderr;
the UI's terminal when the UI runs the sign-in) but at most 80 columns, and at
least `render`'s 8 (80 when that stream is no terminal or its size is unknown,
read once when the header is printed). On a terminal it is drawn with
`render`'s own SGR through `out.Lines`; otherwise as plain text. Glyphs and
color follow the UI: ASCII from config.toml's `ascii`, else the locale;
`NO_COLOR` drops the color and keeps the attributes (bold, faint, italic,
underline, strikethrough). A long welcome is not cut (text over
`render.MaxMarkdownBytes` is shown as written).

| Order | Condition | Action |
|---|---|---|
| 1 | `--token`, `--token-stdin`, or `$APRON_TOKEN` | `auth {scheme:"token", token}`. Also covers invite tokens (B.3): the result's own `token` replaces the invite. |
| 2 | `--guest`, or `guest` is the only usable scheme | `auth {scheme:"guest", name?}` |
| 3 | `webauthn` in `server.auth` | Passkey page with `action: "login"` (D§7.3). If the begin result has no `external`, its `url` cannot be used (D§7.3 step 2), or the begin is refused, fall through; when no row gives a page, the first refusal is shown. |
| 4 | `webauthn` only in `server.signup`, or `--register` | Passkey page with `action: "register"` (§4.10; P-m6). |
| 5 | `external` offered | The same flow with `scheme:"external"` (§4.12). |
| 6 | `guest` offered | As 2. |
| 7 | only `token` | Prompt for a token, without echo. |
| - | otherwise | Explain which schemes the server offers and that this client supports none. |

- **A choice when there is one** (V-UX-11). When no flag picks the scheme, the
  terminal is interactive, and the server offers more than one scheme that
  this client can use, `login` (also from the welcome screen) asks before it
  starts. The choices go on a line of their own, which may wrap, and the
  prompt that is redrawn stays short (D§7.1):
  `Sign in with: [p] passkey  [g] guest  [t] token`, then `Enter = passkey >`.
  `[p]` is the passkey (rows 3–4) and `[e]` the `external` page (row 5,
  named `sign-in page`), each shown when offered, so a user whose account
  has only the server's sign-in page can pick it; `[t]` asks for the token.
  Enter and a run without a question fall through rows 3–5 as the table
  says; a page picked by key (`[p]` or `[e]`) is begun alone, without
  falling through to one the user did not choose. A connection that died
  while the question or the token prompt waited is replaced, and the
  choice is checked against the new `server` frame. A cancel key read
  after the server already answered a guest or token sign-in does not
  discard it: an invite may be used up, or a guest made, so the result is
  kept and `login` says so. Enter takes the first
  row of the table that applies; another key asks again, and the cancel keys
  cancel. Without a terminal, the table decides alone; a server that offers
  only `token` then needs `--token-stdin`.
- A flag beats `$APRON_TOKEN`: `--guest` signs in as a guest even when it
  is set. `--guest`, `--token`, and `--token-stdin` exclude each other, and
  an empty `--token` is an error. A run that uses `$APRON_TOKEN` says so,
  since an exported variable outlives the run it was meant for.
- `--token` on the command line is visible to other processes (`ps`), so the
  help text recommends `--token-stdin`, and `pipe` refuses `--token` altogether
  (D§9.7). On a terminal, `login --token-stdin` and `tail --token-stdin` are the
  token prompt: raw mode, no echo, a paste whose wrap the paste reader removes.
  `--register` excludes the three token and guest flags, and with `--register`
  `$APRON_TOKEN` is not used. An empty `--token` exits 2. The token prompt
  refuses what it would change (longer than the paste limit, or other than
  printable ASCII) and asks again. When the given token is the stored one, the
  sign-in holds the token lock and stores a rotated token before releasing it
  (D§7.6, S-M5). When another process rotated the same user's stored token
  meanwhile, the current one is sent and stored; another user's account, or
  none, stored meanwhile is not used, and the given token is sent. Before
  that save the sign-in checks that its lock still holds and that no newer
  apron-tui wrote the file meanwhile (D§7.7). When the save of a new token
  fails, for another reason than a lost lock, the line that ends the run is
  followed by one that says so: the stored token may no longer work. An
  account that the store holds as this lock is released is not saved a second
  time (D§7.6).
- **Adding a passkey to an account** (`login --register` when an account is
  stored): the connection first signs in with the stored token, then runs the
  `register` flow, because "the code of an addition works only on a connection
  that is signed in to that account" (§4.10.1). This is the only case in which
  a login connection sends a token `auth` before a finish (D§7.3 step 9); a
  redial for the finish signs in with the stored token again first. The token
  auth runs under the token lock, and a token the server rotates is stored
  (S-M5). When the reply to that auth holds a new token and its save fails,
  for another reason than a lost lock, the line that ends the run is followed
  by one that says so: the stored token may no longer work. (A failed save
  after the passkey sign-in or the finish, and a stored account that became
  another user's, print their error alone.) A stored token that is denied
  ends the run, with how to make a new account instead (`logout`, then
  `login --register`). A finish that signs in another user than the stored
  one changes nothing and exits 1.
  Before the link, `login` says `Adding a passkey to @ada (the stored
  account).`; `--name` is not sent on an addition (N48), and an addition's
  finish result is read as N57 says. `Added a passkey to @ada.` ends a run
  that worked. A server may want a recent passkey sign-in on the
  connection before it adds another passkey (N59, apron-go): the stored
  account notes `passkey` once this client signed in to it with a passkey
  or added one, and an addition to such an account first runs a passkey
  `login` flow on the same connection, then the `register` flow (two
  links). For another account, a `denied` with `data.reauthenticate` brings
  the passkey sign-in and the registration once more, with a warning that
  the browser may keep an unused passkey. A stored guest account
  (no token) cannot be signed back in to, so `--register` then makes a new
  account, and replacing the stored one asks as usual.
- **A token that is the only way back** (§3.2.1 SHOULD): after a guest or
  token-only sign-in that returned a `token`, on a server that offers
  `webauthn`, `login` prints: `This token is the only way back into this
  account. Add a passkey with: apron-tui login --register <addr>`. After a
  token sign-in, whose returned token may be an invite's new account (B.3)
  or a rotation, the hint is conditional (`If this token is the only way
  back…`), and a token sign-in of the stored user gets none (N55). The
  result's token is stored instead of the given one.
- **A guest without a token** (P-M5; decision D1): `login --guest` stores the
  scheme. Later connections sign in as a guest again, automatically, and get
  a new identity each time (D§5.2, D§5.7). `login` says so (`Stored as a
  guest for <addr>. A guest has no way back into this account: each later
  run signs in as a new guest.`), and the UI marks it. A guest result with a
  token, on a server that offers `token`, stores the token instead (N47).
  A stored guest without a token has nothing to lose, so any sign-in
  replaces it without the question of D§7.6. Without a terminal and
  `--replace`, a guest sign-in (by `--guest` or picked by the table) over
  another stored account stops before it makes a guest; on a terminal, keeping the stored account says that the
  new account's token was not stored.

### 7.3 Passkey page and external sign-in

Per §4.10.1 and §4.12.2. The flow is OAuth 2.1 authorization code with PKCE.
**Pasting the redirect URL is the normal path** for this deployment
(decisions): the browser is on another machine, so the redirect to
`127.0.0.1` cannot load there.

1. Connect, read `server.auth`. Send
   `auth {scheme:"webauthn", action, step:"begin"}` (or `{scheme:"external"}`).
2. Take `result.external.url`. Reject it unless it parses as an absolute
   `https` URL, or `http` on a loopback host (§4.12.1; loopback as in D§9.5),
   with no userinfo and a valid host name (kept in its ASCII, lower-case
   form). Ignore `challenge_id` and `public_key`: a terminal cannot
   run the ceremony.
3. Create: `state` (32 random bytes, base64url), `code_verifier` (32 random
   bytes, base64url, 43 characters), `code_challenge = BASE64URL(SHA-256(
   verifier))`.
4. Listen on `127.0.0.1:<random port>` (`--callback-port` fixes the port, for
   an SSH port forward). If the bind fails, **abort** with the reason; never
   continue on a port that someone else holds (S-L1).
   `redirect_uri = http://127.0.0.1:<port>/callback`.
5. Build the URL: parse the query of `url`, remove any parameter that this
   client sets, add `response_type=code`, `client_id`, `redirect_uri`,
   `code_challenge`, `code_challenge_method=S256`, `state`, and `resource`
   (§4.12.1, §4.12.2), and encode the whole query again with
   `url.Values.Encode()`, so that no shell-active character survives (S-L4).
   - `client_id` is `io.github.laraande.apron-tui` (decision 11; §4.12.2
     "their own `client_id`, such as their app ID"). It is stable once
     released.
   - `resource` is the server's origin, worked out from the address that the
     client dialed, never from anything the server sent: `https://host[:port]`,
     or `http://` for a `ws://` loopback address (§4.12.1, §5.2). A `ws://`
     address on another host (only after a yes, N79) has the origin
     `https://host[:port]`, as §4.12.1 defines it for every address (N8).
6. Tell the user what to do (text below). The URL that is printed and copied
   is the `sanitize.URL` serialization of the URL built in step 5 (D§9.3), so
   what the user sees is what the browser gets. Show the page's host in ASCII
   (punycode for a non-ASCII host). **Warn when that host differs from the
   host of the server address.** Copy the URL through OSC 52 (D§9.3).
   Start a browser only when one is plausibly local (`$DISPLAY` or
   `$WAYLAND_DISPLAY`, or macOS without `$SSH_CONNECTION`), with
   `exec.Command` and no shell; `--no-browser` skips it. The sign-in does not
   use `$BROWSER` (D§9.3), in `login` or in the UI: the redirect to 127.0.0.1
   would not come back from a browser elsewhere (slice M3.10c,
   `docs/briefs/M3.10c.md`). `xdg-open` may still read `$BROWSER` itself where
   it finds no desktop environment (docs/BACKLOG.md).
7. Wait for the first of:
   - a request on the loopback listener;
   - a pasted redirect URL.
   The wait ends after 10 minutes (codes expire within minutes, §4.12.3), with
   a countdown. Pings continue meanwhile. `Ctrl+C` cancels (D§7.1). When the
   time is up, or after a paste from an older attempt, `Enter` starts a new
   attempt with a new `state`, verifier, and URL; nothing has to be restarted
   by hand. Until then, a redirect of the old attempt is still taken: the
   server decides whether its code is still good. A new attempt reuses the
   `url` of the begin (N52) and prints the text again, so it copies the link
   and starts a local browser again.
   - The cancel keys work in every phase, not only at this prompt: while the
     dial, the begin, and the finish wait for the server, the sign-in's
     reader (D§7.1) takes the keys and handles `Ctrl+C`, `Ctrl+D`, or a lone
     `Esc` as its step table says (raw mode turns off the terminal's own
     `Ctrl+C`). Other keys typed then are dropped, so none answers a later
     question.
   - A redirect that ends the sign-in (step 8: declined, failed, another
     issuer) ends it from either path. Any other fault (no code, a doubled
     parameter) is shown and the prompt stays open, from either path.
   - Without a terminal, the redirect is read from stdin; when stdin ends,
     what was read is the paste, with or without a line break. Stdin that
     ended with nothing read leaves the loopback listener, until the time
     is up; the sign-in then fails with exit 1. When the time is up and stdin
     has ended with nothing read, in either order, it fails at once, but a
     redirect that has already arrived is taken first.
8. Check the redirect. `state` must equal ours (constant-time compare) before
   anything else in it is used, **including `error`** (§4.12.2). Then:
   - `error=access_denied`: the user declined. Any other `error`: a failed
     sign-in. No `auth` is sent in either case.
   - `iss`, when present, must be the same origin as `external.issuer`, or as
     the server's origin when `issuer` is absent (§4.12.1, §4.12.3; RFC 9207).
     An `issuer` with a path is compared as a string instead. On a mismatch,
     refuse and redeem nothing (S-L2; N16, N50). A redirect without `iss` is
     taken (N50).
9. Send `auth {scheme:"webauthn", action, step:"finish", code, code_verifier,
   redirect_uri, client_id}` (for `external`: without `action` and `step`),
   with the action of the begin, and `name` when `--name` is given (N48). If
   the connection dropped while the user was in the browser, reconnect first:
   a code finishes on any connection (§4.10.1). A connection that heard
   nothing from the server for 2 × the ping interval + 10 s (the check of
   D§5.2 step 3) counts as dropped, since a NAT or Wi-Fi drop leaves it open
   but dead; the code is then sent once, on the new connection. A finish
   whose connection ends before the reply is sent once more on a new bare
   connection (N54), but never a third time: a code that already went out
   on a new connection is not sent again. Every error after the code went
   out that leaves its fate unknown (a lost connection, a failed redial, no
   reply within 30 s) says to run `login` again. **This connection is a bare one.** It is not a `client.Session`,
   and it never sends a token `auth` first: on a signed-in connection the
   finish would add the identity to whatever account the stored token belongs
   to (§4.12.4; S-L3). The one exception is the explicit `--register` above:
   there a redial signs in with the stored token before any finish, the
   passkey sign-in's (N59) included. A redial loses a passkey sign-in made
   on the old connection; a `reauthenticate` refusal after one brings the
   passkey sign-in once more, on the new connection (D§7.2).
10. Save the account (D§7.6). If the result has `you` but no `token`, or the
    server does not offer `token` (N47), say that the server gave no token to
    sign back in with: nothing is stored, the server is not added, and the
    exit status is 1 (N53). Whether the server offers `token` is read from the
    server frame that held when the finish was sent.

**The loopback listener** (S-L1):

- `GET /callback` with our `state` completes the wait, whether it carries
  `code` or `error`. A wrong or missing `state` gets 400, and the listener
  keeps listening. Any other path gets 404, and a method other than GET
  gets 405. A parameter that does not parse does not hide the others.
- The page is a fixed "go back to the terminal; you can close this tab" text
  that does not claim a sign-in (the redirect may be a decline), with no
  server data, sent with `Cache-Control: no-store` and `Referrer-Policy:
  no-referrer`.
- It closes when the wait ends, after the page of the redirect that ended it
  is sent (at most 2 s), so that browser does not get a broken connection.

**The paste** (UX-2, V-UX-2):

- Read in raw mode, so that the 1024-byte line limit of canonical input does
  not cut the URL. Only printable ASCII is echoed. Strip bracketed-paste
  markers, and all whitespace and line breaks (`\r`, `\n`, `\r\n`) that a
  multiplexer or a phone inserted. The paste is complete at the end of a
  bracketed paste, or at a line break that ends a read when nothing more
  arrives for about 100 ms: that line break was Enter. A line break that
  more bytes follow (inside the same read, or in the next one) was inserted
  to wrap the address, also in the middle of `state`. A `\n` right after a
  `\r` is not a second line. A lone ESC is told from the start of a paste
  marker the same way. (`auth.PasteReader`.)
- **What is accepted.** The redirect proves itself by its `state`; nothing is
  fetched from the pasted address. So the client takes whatever part of the
  address the browser let the user copy, as long as `state` and `code` (or
  `error`) can be read from it:
  - the whole address, `http://127.0.0.1:41234/callback?code=…&state=…`;
  - the same with `https://` (a browser that upgrades the scheme), or without
    a scheme;
  - only the query, `?code=…&state=…` or `code=…&state=…`.

  Each part of `redirect_uri` that **is** present (host, port, path) must
  match it. The scheme may be `http` or `https`. A fragment is ignored.
  `state` is then checked as in step 8, before anything else is used.
- On a mismatch, say exactly what was wrong: `wrong port (expected 41234)`,
  `this is the sign-in link, not the address the browser ended on`, `no state
  in this address — on an iPhone, tap the address bar first to see all of
  it`, or `this address is from an older sign-in attempt · Enter starts a new
  one`. The prompt stays open after a mismatch.

**The text** (a golden test pins it):

```text
Sign in to Example Chat (wss://chat.example/ws)

Welcome to Example Chat.

1. Open this link in a browser on any device
   (it was copied to your clipboard if your terminal allows it):

https://chat.example/passkey?action=login&...

   The page is on: chat.example

2. After you sign in, the browser goes to http://127.0.0.1:41234/callback
   and shows an error like "This site can't be reached".
   THAT IS EXPECTED: the browser is not on this machine.

3. Copy the whole address from the browser's address bar and paste it here.
   On an iPhone the bar shows only "127.0.0.1": tap the bar once to see the
   whole address, then Select All and Copy (or use Share, then Copy).

Waiting (9:58 left) · Ctrl+C cancels >
```

- The welcome line is `server.welcome`, rendered as in D§7.2, when the
  server sends one.
- The URL is printed on its own line, from column 0, never wrapped by us, so
  that a terminal's link detection and a selection get exactly the URL (as
  in the `o` view, D§8.6). The golden file is
  `cmd/apron-tui/testdata/login_text.golden`.
- The parenthesis of step 1 is there only when the OSC 52 copy was written.
  A page on another host adds `WARNING: that is not the server's host
  (<host>). Sign in there only if you trust it.` under the host (S-M4), and
  a started browser adds `A browser was started on this machine.`
- A new attempt (Enter after the time-out or a stale paste) keeps the page
  URL of the begin and makes a new `state` and verifier: the code is bound
  to them (§4.12.3), not to the begin's connection, which may be gone.
- Without a terminal, there is no prompt or echo: the redirect is read from
  stdin as a line.
- With `$SSH_CONNECTION` set, a fourth paragraph gives the alternative:
  `ssh -L 41234:127.0.0.1:41234 <this host>` together with
  `--callback-port 41234`.
- The sign-in page itself shows "the server and the host or scheme of
  `redirect_uri`" (§4.12.3), which is `127.0.0.1` for any terminal client.
  Nothing in this design depends on what the page shows.
- iOS Safari hides everything but the host in the address bar, on error pages
  too. Step 3 of the text says how to get the whole address, the paste rule
  above accepts what the user manages to copy, and the error for a missing
  `state` repeats the hint.
- Later, not in M1: `login --qr` prints the URL as a QR code. The M1 hand
  check records whether rex's phone app passes OSC 52. If it does not, the
  long URL has to be copied from a wrapped terminal line by hand, and `--qr`
  moves into M2.

### 7.4 Later connections

D§5.2 step 4. The token goes only to the address it came from (§3.2.1). The
account store is keyed by the normalized address, and `ws://host/` and
`wss://host/` are different keys, so a token saved for a `wss://` address is
never sent over `ws://`, also not with `--insecure`.

### 7.5 Logout

`apron-tui logout <addr>` deletes the stored account and the state directory
of that address, and removes the address from the server list. It is local
only (decision 10; the spec has no sign-out, N10). When it removed an
account file that may have held a token (one with a token, or one it cannot
read or parse, of a newer version or naming another address, which may still
hold a token valid on the server), it prints:

```text
Removed the local token and state for wss://chat.example/ws.
The server was not told: the token stays valid there. To end it, use what the server offers.
```

When the account file is this address's and is a guest without a token
(D§7.6), it prints one line instead, with nothing about the server:

```text
Removed the local guest account and state for wss://chat.example/ws; no token was stored for it.
```

When the state directory held no account file (`tail --token-stdin
--resume` saves state only, N68), it prints one line instead:

```text
Removed the local state for wss://chat.example/ws; no account or token was stored for it.
```

When another process holds the `token.lock` of that address (a sign-in is
running), it says so and asks before it goes on; unless stdin and stderr are
both terminals it refuses, and `--yes` goes on. A UI or `tail` that is
connected but not signing in holds no lock and is not asked about; its next
sign-in finds no account and ends signed out. While it removes, `logout`
holds the lock itself, so no sign-in saves into the directory meanwhile;
the account file is read, just before its removal, under that lock, and
what was removed picks the lines above. With `--yes` past a running
sign-in it removes without the lock: that sign-in may save after the
account file's removal, and its file goes with the rest of the directory,
so `logout` prints the two token lines then, whatever the file held, or
with none. When the account file can't be removed, it prints the error
alone and exits 1, with or without the lock. When the account file is
removed but the rest of the directory is not, it prints the two token
lines, then the error, and exits 1, keeping the server's entry in
servers.toml; run again, it finds state only and prints the one state
line. For a guest without a token, with the lock free, it
then prints the error alone: no token was removed, and the state did not
all go.

### 7.6 Account and token store

Decision 5, with S-M5.

- **Key:** the normalized server address (§1): RFC 3986 §6.2.2 (lower-case
  scheme and host, normalized percent-encoding, dot segments removed) and
  §6.2.3 (default port removed, empty path becomes `/`). `wss://Chat.Example:443`
  and `wss://chat.example/` are one server. `wss://chat.example/` and
  `wss://chat.example/ws` are two. Never the `title` (§1, §5.3).
- **File:** `servers/<key>/account.json`, mode 0600, with
  `{address, scheme, token?, user_id, passkey?}`. `passkey` (N59) says that
  this client signed in to `user_id` with a passkey or added one; a sign-in
  as the same user keeps it, one as another user drops it. The file stays
  version 1: an older build ignores `passkey` and drops it when it rewrites
  the file, and an addition then takes the refusal path (D§7.2). One file
  per address, so two processes that sign in to different servers never
  rewrite the same file.
- **Keychain:** opt-in, `token_store = "keyring"` in the config, through
  `go-keyring`. The token then lives in the keychain and the rest stays in the
  file. The default is the file: a keychain is missing or locked on a headless
  box. The help text says plainly that on macOS the keychain item can be read
  by any process of the same user without a prompt, so it is **not stronger**
  than the 0600 file (S-L10).
- **The lock** is a separate file, `token.lock`, because a lock on a file that
  is replaced by `rename` is lost with the old inode. It is held across the
  whole round trip: read the token → write `auth` → receive the result → save
  the new token → release. So two processes never present the same token at
  the same time, and none presents a token that another one just replaced
  (§5.2 says a server may treat a replaced token as stolen; N11). The lock is
  awaited for at most 30 s; then the attempt fails and the backoff runs.
- **Newest wins:** an `AuthResult.token` is saved before the client does
  anything else with the result (§3.2.1). The lock is released right after the
  save. A token from a server that offers no `token` scheme is not kept,
  and the account keeps its scheme (N47). Before the save, the sign-in
  checks that its lock is still the server's lock file (a `logout --yes` in
  the meantime removed it: nothing is written, the result stays in memory)
  and reads `account.json` again, so that a newer file is never written over
  (D§7.7). A stored sign-in whose result equals the account it read saves
  nothing and checks neither: its next sign-in reads the store again.
- **Once per sign-in.** `login --token` with the stored token saves nothing
  after it has released the lock its token was sent under, when the store
  then holds the account and token it signed in with: another process may
  have stored a newer token since, which a second save would write over with
  one that the server may reject (§3.2.1).
- **What is saved.** `login` saves. A session whose token came from the store
  saves rotations. A token given to `tail`, `pipe`, or the UI for one run
  (`--token`, `--token-stdin`, `$APRON_TOKEN`, `--guest`) makes an
  **ephemeral session**: nothing is written, the stored account is not
  touched, and a rotated token is kept in memory for that process only.
  `--save` turns that off.
- **Replacing another user's account.** When `login` or `--save` would
  replace a stored account whose `user_id` differs from the new `you`, it asks
  first (`--replace` for scripts). `tail --save` runs unattended and does not
  ask: without `--replace` it keeps the stored account, warns, and keeps the
  new token in memory for this run. A stored guest without a token has
  nothing to lose and is replaced without `--replace`, as `login` replaces
  it (D1; one rule, `auth.Replaceable`;
  docs/briefs/fix-tail-save-unreadable.md).
  An account file that does not read (invalid, or unsafe by mode, owner or
  symlink) is treated like another user's account: `tail --save` without
  `--replace` refuses it before connecting (exit 1, the file's path, and
  `tail: --save --replace writes over it`), and under the token lock keeps
  it and the new token stays in memory; `--replace` writes over it (a symlink
  is replaced, its target never written). An unsafe directory is refused
  either way. `login` follows the same rule
  (docs/briefs/fix-login-replace-unreadable.md): `--replace`, or a yes
  to the question on a terminal ("The stored account file of this server
  cannot be read: ..."), writes over such a file, never a newer one;
  without a terminal or `--replace` it refuses before connecting and
  names `--replace` and `logout`; `--register` refuses it and names
  `logout`. `login` without a terminal cannot ask
  either: it says so before it prints the link, and then stores another
  user's account only with `--replace`. The answer is `y` or `Y` alone, or
  followed by Enter in the same read; a paste that starts with `y` is a no.
- **Never cached across connections**, except in an ephemeral session: each
  `auth` reads the token from the store under the lock.
- One account per server address.

### 7.7 Compatibility and upgrades

Two builds of apron-tui share one config and one state directory: after an
upgrade or a downgrade, and when an old `tail` still runs beside a new
`login` on the same machine. The rules:

- **A newer build reads older files** and migrates them forward when it
  next writes them. A missing `version` in `servers.toml` is version 1.
- **An older build refuses a newer file.** It reads the `version` alone,
  before any other key, because a newer version may change any of them.
  It stops with "`<path>` was written by a newer apron-tui (version N);
  update apron-tui to use it": a session ends signed out, with no retry
  and no hint to sign in again. A newer file found only at a sign-in's
  save (a sync wrote it during the round trip) is not written over: a
  session warns that the new token could not be saved, keeps it in memory
  for this run and stays signed in; `login --register`, and `login
  --token` with the stored token, stop with this error, and say so when
  the sign-in with the stored token lost a new token (D§7.2). It never
  overwrites or deletes the file on its own: not on a sign-in, not on
  `tail --save` (checked before connecting, and again under the token
  lock), not on a change to the server list. It never suggests `logout`
  for such a file, because `logout` deletes it. `logout` asked for by the
  user still removes a newer `account.json`; with a newer `servers.toml`
  it stops before removing anything.
- **A version changes only for a key that an older build would misread.**
  A key that an older build can ignore is added without one, as `passkey`
  was (D§7.6). An older build writes such a key back unchanged beside the
  known keys it changed (below), so it must stay true when they change (a
  key derived from a checkpoint, a read cursor or the token records the
  value it was derived from, so that a newer build can tell); otherwise
  it needs a version. A new version stops every older build on the
  machine, so it is a last resort, and the release notes say so.
- **`account.json`**: version 1. A file of version 1 that is not an account
  file (bad JSON, unknown scheme, no version) is invalid, and the message
  says that `apron-tui logout` removes it. Unknown keys are ignored, and
  written back unchanged by a save, while the account stays the same
  user's (the file stored at that moment is read under the token lock);
  another user's sign-in drops them, as it drops `passkey`. A save that
  they would take past the file's size limit drops them too, so that the
  token always lands in a file that reads.
- **`servers.toml`**: version 1, written without a `version` key, so that
  builds from before this rule read it. Keys are only added. A key that
  this build does not know, in a version it knows, is an error, so a typo
  such as `[[servers]]` is still caught. A build that adds a key writes
  the version that has it. A newer file in TOML syntax that this build
  cannot parse is still recognized by a `version = N` line before the
  first table.
- **`config.toml`**: no version. The program never rewrites it, and an
  unknown setting is ignored, so a setting added later never stops an
  older build. The starter file (D§7.1) names the build that wrote it in
  a comment only, which nothing reads (the M2.2h6 mockup's decision 8A).
- **`state.json` and `tail-<name>.json`** (D§6.2): they hold positions only, and
  losing one costs output from now in `tail` (what was sent between runs is not
  printed) and unread marks in the UI (the room counts what it holds at start as
  read, N96), never a wrong resume. Unknown keys, at the top, in a user's entry
  and in a room's, are ignored and written back unchanged; a room or user entry
  this build forgets takes its unknown keys with it, and a save that they would
  take past the file's size limit (4 MiB) drops them all. A save that would
  still pass the limit, because room ids have no length bound, leaves out first
  the entries of every user but the live one (the `user_id` of the latest
  sign-in in the process; in `tail` also for the save a change of identity
  makes, while in the UI a write between a change to another account and the
  session's `Reads` still counts the previous user as the live one), then the
  live user's: each time room entries, longest room id first, then `active_room`
  values, until it fits (N139). User entries holding nothing are removed first,
  and so is each one these passes empty, as on every other path, with its bytes
  counted, so empty user entries never fill the file; a user that still holds a
  position is never left out. A huge user id's entry goes only once its rooms
  have, and a dead user's goes before any of the live user's rooms. A save that
  still cannot fit is an error that keeps the old file. The 4 MiB limit is part
  of the file format: a later build that raises it must bump the version, as an
  older build reads a larger file as oversized and replaces it. An invalid file,
  and a file over the limit (found by reading its `version` alone, as a stream),
  is discarded and written again, carrying nothing. A newer file, of any size,
  is never guessed at: the older build runs as if there were none, with
  persistence off, and says so. It does not write the file.
- **The folder of a server** is `servers/<key>`, made from the normalized
  address (D§6.2, D§7.6). A change to normalization or to the key that
  would move an existing folder hides the accounts people have: it needs a
  migration. `TestServerKeyGolden` pins a set of addresses to their folder
  names, and changes only with such a migration.
- **Release notes** list every change to a command, a flag, an exit code,
  a file location, or a file version.

---

## 8. UX

The UX review's main point was that revision 1 listed features, not states.
This section first defines the layout at every size (D§8.1), the modes
(D§8.2), and the keys that are certain to arrive (D§8.3), and only then maps
features to the protocol.

### 8.1 Layout and sizes

Sidebar (left) | message pane | input (bottom) | status bar (last row).

| Width | Layout |
|---|---|
| ≥ 90 columns | Full: sidebar 24 columns, pane, input, status bar. |
| 60–89 | Narrow sidebar, 14 columns: names cut with `…`, counts kept. |
| < 60 | No sidebar. A one-line room header shows `#room · server · 3 unread elsewhere (1)`, the mentions among them in parentheses; `3 unread` where that does not fit, the server's title giving way first. The switcher is the way to move. |
| 4–7 rows | Compact: the pane, the input and the status bar. The room header and the rule above the input are dropped; the sidebar still follows the width rows above, its `│` running down to the reply bar or the input. While the draft has rows out of view, `↑ 2 more · ↓ 1 more` is at the status bar's right, in the warning color, in place of the key hint, in WRITE, MESSAGES and ROOMS (the badge and the state keep their place; where the count and the server title do not both fit, the title and the guest mark give way to it, never a reason or `Ctrl+T now`: the count shows beside those when it fits and gives way to them when it does not; a question's keys, a notice, the away hint, a warning, a menu's and the completion popup's keys (`/`, `#`, `@`, `:`, an `/upload` path) keep theirs). The input shows one row. Under 60 columns, with no header, nothing names the room or counts the unread elsewhere; the switcher does. A pane of one row (4 rows with the reply bar) draws no newer-messages row, so the selection keeps it. The help, Preferences, the server panel, the switcher and the history popup give up the blank row or the rule under their title when their list would have no row left; the help also drops its group headings when fewer than two list rows fit. A mute, status or pause menu whose box would cut a choice has a short form (D§8.14). The completion popup (`/`, `#`, `@`, `:`, an `/upload` path) in a pane of exactly two rows (4 rows; 5 with the reply bar, a bar in its place or an attached file's row; 6 with a bar and that row) is its top border and one row, with no bottom border, the row on the pane's last row; it is a shown popup with its keys and hint. The position the bottom edge holds moves to the top one, before `Esc close`: `1 of 23 · Esc close` (`1 of 200+` where more matched); with one row in all only `Esc close` (in a path's list with names left unread `1 of 1+` too, D§8.8), and where both do not fit beside the title, `Esc close` gives way. With one pane row (4 rows with the bar or the file's row, 5 with both) it stays closed. |
| < 30 columns or < 4 rows | A single line: `apron-tui: terminal too small`. |

- **Status bar**, by priority; what does not fit is dropped from the right:
  mode badge, connection state, server title, outbox count, key hint, typing.
  The typing part (slice M3.9b1, `docs/briefs/M3.9b1.md`; D§8.9) is drawn last
  on the left, in the room the rest leaves, and the rest is fitted without it.
  On a picture in the `v` view (slice M3.12e2, `docs/briefs/M3.12e2.md`),
  a hint that names all there is to do (the keys that move it, where it
  moves, and `Enter` with a next size or `try again`) is worth more than a
  server that is fine: where none that long fits, and the server is `live`
  with no reason, notice or other line in its place, the guest mark goes,
  then the title, then `live`, only as many as it takes, and the longest
  form that then fits is drawn; at 44 columns ` VIEW  live  h/j/k/l · Enter
  whole · q close`. The outbox count, `dnd` and a pause stay. In any other
  state of the server, and under a notice, the hint gives way as above. So
  it does where no such hint fits even beside the badge and what stays (the
  outbox count, `dnd`, a pause): nothing on the left makes way for it.
  `j/k · Enter actual size · q close` needs 41 columns, so under that the
  bar of a full-width picture that moves shows at most `q close`.
  In the member list (slice M4.4a3, `docs/briefs/M4.4a3.md`, B10) its keys
  likewise push out the guest mark and the title, never `live`, on a server
  that is fine: where it holds a person, `Enter menu · c copy ID · Esc close`,
  else `Enter menu · Esc close` (slice M4.4a2, `docs/briefs/M4.4a2.md`, B16);
  with nobody, `j/k scroll · Esc close` where it scrolls (slice M4.4a6,
  `docs/briefs/M4.4a6.md`, B10); and before them all `r try again · Esc
  close`. `Esc close` alone, and the words shown while you are idle or away,
  push out nothing. With a person's menu open the badge is `MENU` and the
  hint the message menu's (slice M4.4a2, B7).
  Only the badge has a background, in the mode's color (`WRITE` blue,
  `MESSAGES` yellow; `INSERT` and `SELECT` until slice M4.1a1); without color
  it is reverse video. While notifications are
  paused (D§8.14), `paused until 15:30`, in the warning color, after the
  server's name, and never dropped before it; before it, `dnd` while your
  status is Do not disturb (`dnd (1 of 2)` with some of the servers that have
  `status`; M2.2h5, decision 6A). A pause's, a mute's or a status's result
  shows in place of the state and the name for 10 s, or until the next key
  (M2.2h3). The key hint is dim, on the right (M2.2b mockup). In the compact
  layout (4–7 rows) the count of the draft's rows out of view takes its place,
  and ranks before the server title, after a reason and `Ctrl+T now` (the
  table above). While the terminal is not attended (D§4.5) the hint is `away ·
  not marking read · any key` (or `idle`), in the warning color, shorter where
  it does not fit (M2.2f mockup).
  While a question asks (D§8.2 Confirm), it takes every item after the
  badge, until it is answered: the state, the title, the outbox count
  (the question says it once), the pause and `dnd`, and the reason. On
  the right, the question's keys, or in their place a notice, or else
  the away hint.
- **Attached files** (slices M4.2b1 and M4.2b5, `docs/briefs/M4.2b5.md`): one
  to four rows right above the input, under the reply bar, at every height. In
  the compact layout too; where they and the bar would leave the pane no row,
  they take the bar's place (D§8.7, "Attaching a file").
- **Lines:** a `│` between the sidebar and the pane and a `─` above the
  input, joined by `┴` (ASCII `|`, `-`, `+`). They cost one column and one
  row, and work without color (M2.2b mockup). The compact layout (4–7
  rows) has no `─`.
- **Input:** grows with its text to at most a third of the pane, then scrolls.
  The count of its rows out of view is on the rule, in the compact layout
  on the status bar (the 4–7 rows row above).
- **Terminal embed box:** at most `min(12, pane height / 3)` rows. When the
  pane is narrower than 80 columns the right edge is cropped and marked `›`.
  The expanded view pans sideways.
- **Colors:** every cue that uses color or weight also has a glyph (D§8.4,
  D§8.5). `NO_COLOR` and the detected color profile are honored. An ASCII
  mode (a non-UTF-8 locale; `ascii = true` or `false` in config.toml
  overrides the locale) replaces the glyphs.
- **Mouse** (decision D2; UX-15). Capture is **on by default**
  (`mouse = false` changes the default):
  - wheel, or a swipe that the terminal reports as wheel, scrolls the pane;
  - a tap or click on a sidebar room switches to it;
  - a tap on a message, pending, notice, or gap row **enters selection mode on
    that row**; a second tap on the selected row acts as `Enter` (the row's
    menu, or on a failed row a retry at once, D§8.6; slice M4.1e4,
    `docs/briefs/M4.1e4.md`). With the menu open a tap on a row chooses it, a
    tap outside the box closes it and does nothing else, a tap on the box's
    border does nothing, and the wheel moves the choice (slice M4.1e2,
    `docs/briefs/M4.1e2.md`);
  - a tap on a card's `p: preview`, `p: close` or `p: try again` acts as `p`
    (D§8.10; slice M3.12c3, `docs/briefs/M3.12c3.md`);
  - a tap on the input returns to it, and a tap on its text puts the cursor
    before the character in the tapped cell, on whichever half of a wide one; on
    the prompt or the indent under it, at that row's start, and past a row's
    text, where `End` goes there (D§8.3 "The input"; slice M4.1c,
    `docs/briefs/M4.1c.md`). One tap does both, from `MESSAGES` and `ROOMS` too;
    where the return opens a room that `/join` waits for, the cursor is placed
    in the draft of the room left. The cursor is placed only when the release
    finds in the cell the place in the same text that the press found: when the
    text, the room or the rows in view changed between them, or the press came
    right after a message's menu, or the question of `Try again` (D§8.7,
    "Sending a file", step 8), closed by itself, the tap only goes back to the
    input. With a completion list, a question or an overlay open at the press or
    at the release, it does nothing. No hint names the tap, and there is no
    double tap or drag;
  - taps on parts of a message (agreed on the M2.2d mockup; the details
    are settled on the M2.4 mockup): the reactions row opens the `v` view
    at who reacted; `(edited)` opens it at the earlier versions, once they
    exist (docs/BACKLOG.md); a reply's `↪` quote line goes to the quoted
    message when it is loaded; `↓ N newer messages · G` acts as `G`; a day
    separator does nothing. The pane records what each row it draws holds
    (message, and header, body, reactions, quote, or the newer row; on a
    card's first row also the cells of its preview hint, D§8.10), so that
    taps need no second layout;
  - a tap never opens a link, and never joins or sends but where it retries a
    failed row: a second tap on it, or one on the retry in its menu, sends the
    failed messages again, joining first in a room open to read (D§8.6; slice
    M4.1e4). The terminal itself opens a terminal link (D§9.3; slice M3.10l,
    `docs/briefs/M3.10l.md`): a click that reaches apron-tui on an address
    selects its message, and on iOS a tap on an address that is a terminal link
    opens it and does not reach apron-tui.

  On a phone this is the path to the selection keys (`r`, `e`, `+`,
  `y`), which are plain letters that a phone keyboard has.
  **`/mouse` toggles capture for the session**, so that the terminal's
  own selection and copy work (`Ctrl+Y` did too until slice M4.1d1,
  `docs/briefs/M4.1d1.md`, which gave the key to the input). The
  status-bar hint names it: `/mouse select text` while capture is on,
  `mouse off · /mouse` while it is off; where `/` opens no command line
  (in `WRITE` with text in the draft; in `MESSAGES` and `ROOMS` while an
  edit, a title or the command line is open) it says nothing while
  capture is on and `mouse off` while it is off. The welcome screen leaves
  the mouse to the terminal, whatever `mouse` says, a question or menu
  over it too. The view overlays (`v`, `o`) and the server panel turn capture
  off while they are open; the `v` view's picture takes it back while it has
  something to move over (D§8.10; slice M3.12e2, `docs/briefs/M3.12e2.md`).

  The member list keeps capture, as the room does, so the terminal's own
  selection works there only after `/mouse`, run before the list is opened;
  with capture off it takes no tap and no wheel and has no `× close` (slice
  M4.4a6, `docs/briefs/M4.4a6.md`, B11 to B16):
  - a tap on a person's row, any cell of it inside the box, moves the cursor
    there and scrolls nothing; on the person the cursor is on it opens their
    menu (slice M4.4a2, `docs/briefs/M4.4a2.md`, B1); the wheel scrolls two
    rows an event (D§8.9);
  - with the menu open a tap on a row takes it, one on its border does
    nothing, and one outside it or on `× close` closes the menu alone; the
    wheel moves the choice and not the list (slice M4.4a2, B9);
  - `× close` (`x close` in ASCII), at the right end of the title after `↓
    more` and two spaces, dim, and the cell at either side close the list.
    Where the title is narrow the name is cut to 6 cells, then the word
    `more` goes, then the name is cut to 1 cell, then the arrows go, then
    the number is cut; `× close` is always whole;
  - a release acts only when its cell holds what the press found there: the
    same person or `× close`. Opening and closing the list each forget a
    press, and with a question over it the mouse does nothing;
  - after the list closes, however it does, wheel events are dropped until
    300 ms pass with none, or a key or a click comes, as after a picture.

  As built in slice M2.4g (docs/briefs/M2.4g.md):
  - The wheel: each event is `k` (up) or `j` (down) in selection mode,
    with all those keys do (the load ahead, a gap or older row asking for
    its page), wherever the pointer is. From the input the first event
    selects the newest message and moves no further, as `Shift+Up` does;
    from the sidebar cursor it leaves the cursor, then moves. Five
    exceptions: over a picture that moves in the `v` view it moves the
    picture, and after such a view closes events are dropped until 300 ms
    pass with none, or a key or a click comes (D§8.10, "Its size, and moving
    over it"; slice M3.12e2); with a message's menu open it moves the
    choice (D§8.6; slice M4.1e2); with a person's menu open it moves that
    choice, and the list under it does not scroll (D§8.9; slice M4.4a2, B9);
    and in the member list it scrolls, and
    events are dropped after it closes too (the member list, above; slice
    M4.4a6).
  - A tap is a release of the left button in the cell of its press, with no
    movement between, and the cell must still hold what the press found there
    (`tapTarget`, `internal/ui/mouse.go`): the same message and part of it in
    the same room, on a card's preview hint the same words (D§8.10), the newer
    row of the same room, the same sidebar room, or the same server's heading.
    Anything else that moved in between (a message arrived, a room was listed)
    is not acted on, and the release does nothing. The input is the exception
    (slice M4.1c, above): when the place in the text that the press found is not
    there any more, a release on the input still goes back to it, and only the
    cursor is not placed, but under a completion list, a question or an overlay
    that opened in between it does nothing. Middle and right buttons, the
    horizontal wheel (but over a picture that moves, D§8.10), and a click or
    wheel with Shift, Ctrl or Alt do nothing.
  - Sidebar: a tap on a room switches to it and keeps the mode, as the
    number keys do (from the cursor, selection mode). A heading, its host
    row and its state row count as the heading: a tap puts the cursor on
    it (over selection mode), and a tap on the heading the cursor is on
    acts as its `Enter` (a signed-out server signs in). With no room
    listed on any server the cursor can't open, so a tap there does
    nothing, as `h` does (B6); `Enter` in the empty input signs in to
    the first signed-out server. The `↑ N more` and `↓ N more` rows and
    blank rows do nothing.
  - Pane: from the sidebar cursor a tap leaves the cursor first. A tap that
    selects counts as the user's move (M2.4h), so opening the room again leaves
    the selection where it was put, and it starts the load ahead as a move onto
    that row does: with the older or a gap row within one pane height of the
    view, its page is asked for. A gap row tapped asks for its page from below
    when the selection was below it or there was none, from above when it was
    above (B2), and from above at the memory limit too (N152). The reactions
    row opens the `v` view with the blank line above who reacted as its first
    row, or its last page when what follows is shorter (B3). A quote whose
    message the pane does not hold selects the reply and says
    `quoted message not loaded`, asking for nothing; one held, not deleted, in
    another room that is held says `quoted message is in <room>`, the sidebar's
    full name (slice M3.7a4, `docs/briefs/M3.7a4.md`, B9). An unsent post's
    quote is part of its row: a tap there selects the row and says nothing. The
    divider and blank rows do nothing, as do the rule, the status bar and the
    header without a sidebar. A state row the selection does not stop on is left
    alone.
  - Taps and the wheel do nothing on a terminal too small, under a question,
    and under help, Preferences, the switcher, the history popup or a mute,
    pause or status menu (a message's menu takes them, D§8.6); capture still
    follows the setting there. On the welcome screen apron-tui does not take
    the mouse at all (slice M4.1d1). On a pane with no room or
    still loading, taps on the pane and the wheel do nothing, and taps on the
    sidebar and the input work (B7). A loaded room with nothing in its pane
    takes taps (the sidebar, the input) and the wheel, which enters selection
    mode there as `Shift+Up` does.
  - `/mouse` says `mouse off · /mouse turns it back on` or
    `mouse on` (B4); `/mouse` with a word after it says `/mouse takes
    nothing after it`. The toggle lasts until apron-tui quits and is never
    written to config.toml; a reload that changes `mouse` replaces it.
    Terminal links (`terminal_links`, D§9.3) do not depend on `mouse`,
    color or ASCII mode, and `e` or `r` in the Preferences applies a change
    at once (slice M3.10l, `docs/briefs/M3.10l.md`).
    The hint ends the mode's
    longest hint in WRITE, MESSAGES and ROOMS, so a narrow bar drops it
    first (B5).
- **Time:** `HH:MM`, 24-hour, local time zone (`time_format` in the config). A
  separator row at each day boundary: a rule across the pane with the day in
  the middle, `── Today ──` (ASCII `-`): Today, Yesterday, then "Wednesday 2
  December", with the year once it is not this year. Consecutive messages of
  one sender share one header while each is within 5 minutes of the group's
  first message, so a header's time is never more than 5 minutes off; another
  sender, a day separator, or a notice ends the group. The header is the name,
  then the time, dim; a blank line goes between groups (M2.2d mockup).
- **Window title:** fixed, `apron-tui`. With `title_unread = true` it is
  `apron-tui (3)`: a local count, never server data (slice M3.11a,
  `docs/briefs/M3.11a.md`). The number is the sum of the status record's
  counts (D§8.11): each unread message that would ring under
  `notify_about`, once, on all servers, with the record's mutes and pauses.
  It needs no record: it works with `notify = []` and in a terminal that
  keeps none or has not answered. It stays until the messages are read, and
  at zero the title is `apron-tui`. The plain number, with no `99+` or `+`.
  It rises at most once a second, the last count always shown, and falls at
  once, on a time of its own, apart from the record's. A reload applies the
  setting at once.

### 8.2 Modes

UX-4. The UI is a **stack of modes**. The top one receives the keys.

| Mode | Badge | Enters by | Leaves by | Notes |
|---|---|---|---|---|
| Input | `WRITE` | default | - | The draft is per room. |
| Reply | `REPLY → alice` | `r` in selection, on a message of the room (not a tombstone) | `Esc` (cancels the reply, keeps the text, stays in the input; a second `Esc` is selection mode), Enter (sends) | A dim bar above the input: `↪ reply to alice: “first line…” (Esc cancels)` (`…` when the message has more) (`message unavailable` for a deleted target). The reply is the room's draft's: it stays when you switch rooms and back, and a line the client takes (a post, a command) ends it, but for `/refresh` (slice M4.1e1, `docs/briefs/M4.1e1.md`, B8); one it refuses keeps it. Built in M3.4a1 (`docs/briefs/M3.4a1.md`). A thread made by `t` opens with its input replying to the message it started from, the thread's link (N12): a command apron-tui runs itself leaves that reply, `/leave` aside, while a post and a server's command carry it and end it (slice M3.7a4, `docs/briefs/M3.7a4.md`). |
| Edit | `EDIT` | `e` in selection, on your own message | `Esc` (cancels; the draft and its reply come back, the input in `WRITE`), Enter (saves, and they come back) | A dim bar above the input: `✎ editing your message (Esc cancels)` (ASCII: `editing your message (Esc cancels)`); the hint `Enter save · Esc cancel`. The message's text, as typed (markdown source), with no bidi control, goes into the input; the room's draft and its reply are set aside. The edit is the room's draft's: it stays when you switch rooms and back, but one that comes back in a room open to read under another `user_id` than it was opened with ends, with a warning if its text was changed (slice M3.10k2, `docs/briefs/M3.10k2.md`). Enter with the text unchanged leaves the mode and sends nothing; with no text it says `empty — d on the message deletes it` (ASCII: `empty - d on the message deletes it`) and stays. A line that starts with `/` is text: no command runs and the `/` popup does not open; `@`, `#` and `:` completion work. The saved text is not added to the input history. Built in M3.5a2 (`docs/briefs/M3.5a2.md`). |
| Thread title | `THREAD` | `t` in selection, on a message of the room (not a tombstone) | `Esc` (cancels), Enter (makes the thread); either way the draft, its cursor and its reply come back, the input in `WRITE` | A one-line title in the input, prefilled from the message's first line, with a dim bar above it: `↳ new thread in #general (Esc cancels)` (ASCII: no `↳ `), `#general` the new thread's parent (D§8.7); the hint `Enter create · Esc cancel`. The title is plain text: no command, mention or `/`, `@`, `#` popup, `:` emoji only. A paste or a recalled line joins its lines with a space, and a paste asks no question. A recalled `/thread <title>` comes in as `<title>` alone (D§8.3); one typed or pasted stays as it is. `Alt+Enter` and `Shift+Enter` do nothing; `Ctrl+J` does nothing where the terminal tells it from Return, else it makes the thread. The draft and its reply are set aside; the title is the room's, kept across a switch, dropped at quit. It ends with a warning when its room goes while in view; one parked in another room stays parked, and is back if its room is, but in a room open to read under another `user_id` than it was opened with it ends, with that warning (slice M3.10k2, `docs/briefs/M3.10k2.md`). Built in slice M3.7a2 (`docs/briefs/M3.7a2.md`). |
| Selection | `MESSAGES` | `Esc` or `Up` in an empty input (unless `up_edits_last`, D§8.3) | `Esc`, `i`; `Down` on the last row it stops on, or in a room with no row to select (slice M4.1a1) | The selected row has a `▶` marker. `j`, `Shift+Down`, `Space`, `PgDn`, `G` and the wheel stay on the last row; with the mouse capture off, a terminal that sends the wheel as arrow keys leaves by it as by `Down` |
| Sidebar cursor | `ROOMS` | `Left` or `h` in selection, with a sidebar | `Enter`, `1`–`9` (switch, then selection mode in the new room); `Right`, `l` (back to selection); `Esc`, `i` (the input) | D§8.4. Over selection mode; the selected message's `▶` is dim meanwhile. A switch keeps the mode it came from, and the cursor counts as selection (slice M2.4h, `docs/briefs/M2.4h.md`) |
| Completion popup | (as below it) | typing `/`, `@`, `#`, `:`; `Tab` on such a word, or in the path of `/upload` | `Esc`, a choice | A list right above the input, at the word's column, that completes the text from its trigger to the cursor; not a mode on the stack: the badge stays `WRITE` (`COMMANDS` in the command line, below) and its keys come before the binding table. Built: `/` with the commands that run in apron-tui (slice M3.1c1, `docs/briefs/M3.1c1.md`), `#` with the current server's rooms (slice M3.1c2, `docs/briefs/M3.1c2.md`) and `:` with the emoji names (slice M3.1c3, `docs/briefs/M3.1c3.md`); the server's commands are c4's, `@` f's; the path of `/upload` is M4.2a5's (D§8.8), opened by `Tab` alone |
| Confirm | (as below it) | `d`, quit with unsent (`quit and drop 2 unsent? y/N`, D§5.4) or with a file being written, `/upload` (D§8.7; slice M4.2a4, `docs/briefs/M4.2a4.md`), a failed upload's `Try again` (D§8.7; slice M4.2a9, `docs/briefs/M4.2a9.md`; its question is as `/upload`'s in all that follows), a pasted path of a file that is no picture (D§8.7, "Attaching a file"; slice M4.2b1, `docs/briefs/M4.2b1.md`; also as `/upload`'s, but that its no puts the path in the text), several attached files that don't all have a row (D§8.7, "Several files attached"; slice M4.2b5, `docs/briefs/M4.2b5.md`; also as `/upload`'s), large paste, multi-line copy, a message or a reaction (slice M3.10k3, `docs/briefs/M3.10k3.md`), an edit, a deletion or a new thread (slice M3.10k2, `docs/briefs/M3.10k2.md`) that joins a room open to read first (D§5.4), `/leave` in a private room or a thread of one (D§8.7), `/invite` and `/remove` of a person found by a name that is not their `user_id` (D§8.15). An `Enter` that answers a question over the member list or a person's menu, or once the list closed under it, is followed by the menu's wait on a held `Enter` (slice M4.4a2, B3) | `y` (or `Y`); `n`, `N`, `Esc`, Enter (= no) | In the status bar (option A, agreed 2026-12-09, in place of the M2.3c mockup's row over the input): after the badge, the question in place of the rest of its left part, bold in yellow, any count worked in (said once); on the right, `y yes · n no`. A notice that comes meanwhile (a paste left out), or else the away hint (D§8.1), takes the keys' place. No row is added and an overlay below stays drawn, so nothing else moves; a paste that waits stays in the input under `Ctrl+C`'s question. When it does not fit, first the keys go (the question ends with `y/N`), then the question's long part (`, 1 may still post`, `21 lines`), then the badge; a notice or the away hint is shortened first, where it has a shorter form (a notice's: slice M3.10c), is kept over the question's long part, and goes where even the short question leaves no room. A short question still too wide is cut at its end, but the `/invite` and `/remove` one cuts its ID instead (D§8.15). Other keys do nothing while it asks; `Ctrl+C` still quits (the `/leave` question of a private room is the exception: any key but `y` answers no, `Esc` and `Ctrl+C` too, but a `\n` that is not Return does nothing; slice M3.1d2, B4; so do the delete's, the join's (slice M3.10k3, `docs/briefs/M3.10k3.md`), the copy's (slice M3.10a1), the `/upload` and the `/invite` and `/remove` question; the join's, the copy's, the `/upload` and the `/invite` and `/remove` one also drop keys for their first 500 ms, `Ctrl+C` aside, as the insecure-connection question does). The join question cuts the room's name so that `y/N` shows, and the `/upload` one the file's and the room's |
| Reaction picker | `REACT` | `+` | `Esc`, a choice | D§8.6 |
| Switcher | `SWITCH` | `Ctrl+O`; `Ctrl+K` with no text after the cursor, or outside the input | `Esc`, Enter | Enter switches and keeps the mode below: over the input, the input; over selection mode or the sidebar cursor (or by `Left` under 60 columns), selection mode in the new room (M2.4h) |
| Input history | `HISTORY` | `Ctrl+R` in the input | `Esc` (the draft stays), Enter (the text replaces the draft), `Ctrl+O` or `Ctrl+K` (the draft stays; the switcher opens in its place) | The switcher's box, D§8.3 |
| Command line | `COMMANDS` | `/` in selection mode or the sidebar cursor; `Alt+/` in the input, as `Esc` then `/` | `Esc`, its text emptied (`Backspace`, `Ctrl+U`, `Ctrl+K`, or a deletion of slice M4.1b, whose key held down then does nothing more), a command that ran, the view going to another room | Input mode holding one command over the draft (slice M4.1a2, `docs/briefs/M4.1a2.md`): the draft, its cursor, its reply and the popup's state are set aside and come back; the command list is above the input, and a bar says `command in #general (Esc cancels)` (`command for <server> (Esc cancels)` with no room), at every height. It never sends a message (`a command starts with one /`), sends no `reply_to` (a command that answers a message is typed in the input after `r`) and no typing notice, and acts on the room in view. It returns to the mode, row or cursor it was opened from (selection mode when there is no sidebar or a follow is under way; the input after a `/join` of a joined room, which moves the view). The view going elsewhere drops it (`your command in #general ended, not run` when it moved by itself and more than `/` was typed, unless that is a `/join` or `/add-server` that ran and still waits, or a command whose question is still open: those go on), the draft staying with its room. Selection mode over it (scroll, wheel, tap) keeps it; `r`, `e`, `t` then say `finish or Esc the command first`. An edit or a title refuses it |
| Member list | `MEMBERS` | `/members` (slice M4.4a3, `docs/briefs/M4.4a3.md`); *(planned, M4.4a7)* where the header is drawn (under 60 columns, from 8 rows) also a tap on the room's name in it | `Esc`, `q`, a tap on `× close` (slice M4.4a6) | The list of the room in view (D§8.9), over the screen under 60 columns or with too few rows for a box, else a box as tall as there is space for. Closes by itself when another room or none is in view, the server is signed out, or its session ends; an `Enter` then does nothing in the room for 500 ms (slice M4.4a2, B11; with a person's menu open, all that its row below says). A cursor on a person, moved with the keys (D§8.9; slice M4.4a6, `docs/briefs/M4.4a6.md`). Keeps the mouse, as the room does (D§8.1 "Mouse"; slice M4.4a6). `Enter` opens a person's menu and `c` copies their ID (D§8.9; slice M4.4a2, `docs/briefs/M4.4a2.md`); *(planned, M4.4a7)* `/` filters |
| Menu on a person | `MENU` | `Enter` on a person in the member list, or a tap on the one the cursor is on (slice M4.4a2, `docs/briefs/M4.4a2.md`) | `Esc`, `q`, a choice, a tap outside it or on `× close`, `Ctrl+O` or `Ctrl+K` (the switcher opens); by itself, saying nothing, when its person is not in the list, or the list closes, or you become another `user_id` (keys and taps meant for it are dropped for 500 ms) | Over the member list, which stays the mode below and is told as without it. `Mention in your message` and `Copy @id` (D§8.9) |
| Topic *(planned)* | `TOPIC` | `/topic` with no text | `Esc`, `q`, `× close` | The room's `description`, whole (D§8.9) |
| Help | `HELP` | `F1`, `Ctrl+/`, `?` in selection, `/keys` | `Esc`, `q`, `?`, `Ctrl+/` | `/` filters; the scroll keys (`PgUp`/`PgDn`, `Shift+Up`/`Down`) do nothing under it, whichever mode opened it |
| Preferences | `PREFS` | `F2`, `,` in selection and the sidebar cursor, `/prefs` | `Esc`, `q` | `e` edits `config.toml`, `r` reloads it (D§8.14) |
| Server panel | `SERVER` | `F3`, `/log` | `Esc`, `q` | One server's top and log; `Tab`/`Shift+Tab` the next or previous server (D§8.13, slice M2.4e1) |
| Menu (mute, status, pause) | (as below it) | `m` on a room or `s` on a server's heading in the sidebar cursor, `p` in the Preferences | `Esc`, `q`, a choice, `Ctrl+O` or `Ctrl+K` (sending nothing; the switcher opens over the cursor, or in the Preferences' place) | Only `Ctrl+C`, `Ctrl+L`, `Ctrl+T`, `Ctrl+O` and `Ctrl+K` work as anywhere: `Ctrl+L` redraws and `Ctrl+T` reconnects, the menu staying open; the other anywhere keys do nothing (D§8.14) |
| Message menu | `MENU` | `Enter` on a selected row, or a tap on it once selected, but where that tries again (D§8.6; slice M4.1e4, `docs/briefs/M4.1e4.md`) | `Esc`, `q`, a choice, `Ctrl+O` or `Ctrl+K` (the switcher opens); by itself when the selection leaves the message, another room comes into view, or you are signed out or signed in as another | D§8.6 "The message menu" (slice M4.1e2, `docs/briefs/M4.1e2.md`) and "The menu on the other rows" |
| View | `VIEW` | `v` in selection, `o` | `Esc`, `q`; `v` closes the `v` view, `o` the `o` view | Plain text, no mouse capture but over a picture that moves (D§8.6, D§8.10). Covers the screen above the status bar, whose hint is `q close` (in the `v` view of a message with a file, `p picture · q close` in the text where pictures can be shown, and on a picture `Tab next · p text · q close`, without `Tab next` for a single file and with `Enter try again · ` first after a failure; a picture with more than one size adds `Enter` with the next size and, where it moves, the keys that move it; narrower ones drop parts, D§8.10, and on a picture a live server's guest mark, title and `live` make way for the move and `Enter`, D§8.1), or for `o` `Enter go · y copy · q close` on an Apron link to a joined room (slice M3.10a3) and `Enter read · y copy · q close` on one that opens a room to read (slice M3.10j1) or asks about a room not known (slice M3.10j2), `Enter open · y copy · q close` on a link Enter opens here and else `Enter copy · q close` (`q close` where that has no room; slice M3.10a2); nothing opens over it but a question (Confirm: `Ctrl+C`'s quit question when posts wait in the outbox, a sign-in question), and only `Ctrl+C`, `Ctrl+L` and `Ctrl+T` work as anywhere (slice M2.4f2, B8, B9) |
| Expanded embed | `EMBED` | Enter on a terminal embed | `Esc`, `q` | D§8.10 |

**One rule for `Esc`**, in this order:

1. Close the topmost overlay, popup, or confirm (the command list of the
   command line is not closed alone: one `Esc` ends the line, slice M4.1a2).
2. Otherwise cancel the reply, edit or thread title, and restore the draft
   that was there before.
3. Otherwise, from the input, enter selection mode.
4. In selection mode, return to the input; from the sidebar cursor too,
   without switching (M2.2d4 mockup).

The box of a refusal (D§5.4) comes after rule 1 and before rule 2: while it
shows, `Esc` and `Enter` (also `Ctrl+J` without keyboard enhancements) close it
and do nothing else: also a followed link's wait for its message (D§9.3) goes
on. Its first 500 ms on the screen they do nothing, and an `Enter` within 1 s of
one that closed it, or was ignored, does nothing either. A completion list over
it has the keys first.

`Esc` never discards typed text, except the text of the edit or the thread
title it cancels (rule 2) or of the command line it ends. Every overlay shows
its exit key in its frame (`Esc close`), but two: the view overlay, which has
no frame (its exit key is the status bar's hint, `q close`; View, above), and
the member list, which has no row of keys (`Esc close` is in the bar's hint,
which a notice or the words shown while you are idle or away can replace). In a
short terminal two others may leave it out: a menu, whose keys row is cut, or
left out in its short form (D§8.14), and the completion popup's short form,
where the position does not fit beside it (D§8.1); `Esc` closes both all the
same. The badge is always the leftmost item of the status bar; only a question
too wide for a narrow bar drops it (Confirm, above).

A multiplexer may hold a lone `Esc` for its escape time (tmux: 500 ms by
default) before it passes it on. That is why `Up` in an empty input also
enters selection mode (unless `up_edits_last`, D§8.3), and why docs/GUIDE.md
names the setting. The reverse also happens: `Esc` then `k`, typed quickly,
arrives as `Alt+k`. So in the input, an `Alt+<key>` **that has no binding** is
handled as `Esc` followed by the key. `Alt+B`, `Alt+F`, `Alt+Left`,
`Alt+Right` and `Alt+Backspace` have one (slice M4.1b), so they edit. Where
that `Esc` stays in the input, another key of that slice or one of slice
M4.1d1's (`Ctrl+K`, `Ctrl+U`, `Ctrl+Y`, `Ctrl+Z`), or `Ctrl+X` or `Ctrl+G`
of slice M4.1d2, does nothing after it (D§8.3, "The input").

- **`Ctrl+C` is always "quit"**, in every mode and with any overlay open. It
  asks first when the outbox is not empty (D§5.4) or a file is being written
  (D§8.7). It never closes an overlay; `Esc` does. Three exceptions: while your
  editor runs, the Preferences' (`e`) or the input's (`Ctrl+X` `Ctrl+E`,
  `Ctrl+G`; slice M4.1d2), the editor gets the `Ctrl+C`, and apron-tui
  stays; at a question that any key but `y` answers no (a copy's, a
  delete's, `/invite`'s and `/remove`'s, `/upload`'s and a failed upload's
  `Try again`'s, `/leave`'s about a private room or a thread of one, and the
  one before a message, a reaction, an edit, a deletion or a new thread joins a
  room open to read, slices M3.10k3 and M3.10k2, `docs/briefs/M3.10k2.md`: the
  Confirm row above), `Ctrl+C` answers no too, at once (a `\n` that is not
  Return does nothing; slice M3.1d2, B4); and for half a second after the
  question of `Try again` closed by itself it does nothing (D§8.7, "Sending a
  file", step 8; slice M4.2a9).
- `Ctrl+O` or `Ctrl+K` while the switcher is open closes it.
- Selection can land on every row, also pending rows, local notices, and gap
  rows. `Up` in an empty input selects the bottom row, which is a pending or
  notice row when one exists, so a row that needs attention is the first one
  reached; from a waiting thread's row there it goes on to the newest row that
  needs you, if any (D§5.4, "Keys"). With `up_edits_last` set, it edits your
  newest row instead where it can (D§8.3).

### 8.3 Keys

The tables here say what is built. The whole set agreed in the key review
(the user, 2026-12-28), with the reason for each key and the ones that move
in M4.1, is in [KEYS.md](KEYS.md); each slice that moves a key updates both.

Decision 9, with UX-3. **Every action has at least one binding from the
legacy-safe set**: Ctrl+letter (other than the ones a terminal keeps), Enter,
Tab, Esc, the arrow keys, plain keys in selection mode, and slash commands.
Bindings that need Alt, Shift+Enter, function keys, `Home`, `End`, PgUp/PgDn,
`Ctrl+/` or Ctrl with an arrow are extras. A test walks the binding table and
fails if an action has only extras, but for four that it names: a word left and
right, and the start and end of the row on screen, which no key that every
terminal sends does (slice M4.1b, `docs/briefs/M4.1b.md`; [KEYS.md](KEYS.md),
"How the keys were chosen"). Two more, a retry and a move, have no key or
command of their own: `Enter` and the message menu run a retry, the menu a move
(D§8.6; slice M4.1e3). `Copy a link` counts as one action with `c`, but that key
copies only a room's or a server's link: a message's is copied in the message
menu alone. `Delete` counts as a key that every terminal sends.

| Action | Always arrives | Extra, where the terminal reports it |
|---|---|---|
| Send | `Enter` | - |
| Newline | `Ctrl+J` | `Alt+Enter`, `Shift+Enter` |
| Room switcher | `Ctrl+O` (always); `Ctrl+K` with no text after the cursor, and outside the input (slice M4.1d1) | - |
| Next / previous room | `Ctrl+N` / `Ctrl+P` | `Alt+Down` / `Alt+Up` (slice M4.1a1) |
| Next unread room | `n` in selection mode and in the sidebar cursor (slice M4.1a1, `docs/briefs/M4.1a1.md`) | `Alt+A` |
| Room by number | `1`–`9` in selection mode and in the sidebar cursor | `Alt+1`–`Alt+9` |
| Member list | `/members`; in it `j`/`k`, `Down`/`Up`, `Space`/`b`, `g`/`G` move the cursor, and a tap or the wheel too (D§8.9; slice M4.4a6, `docs/briefs/M4.4a6.md`); `Enter` (a person's menu; in it `j`/`k`, `Enter`, `1`/`2`, `c`/`y`, `Esc`/`q`), `c` copies the ID (slice M4.4a2, `docs/briefs/M4.4a2.md`) | `Shift+Down`/`Shift+Up`, `PgDn`/`PgUp` |
| Selection mode | `Esc`; `Up` in an empty input (unless `up_edits_last`, D§8.3) | - |
| Commands, keeping your draft | `/` in selection mode and in the sidebar cursor: the command line (D§8.2; slice M4.1a2, `docs/briefs/M4.1a2.md`) | `Alt+/` in the input, as `Esc` then `/` |
| Scroll the pane | `j`/`k`, `g`/`G`, `Space`/`b` in selection mode; mouse wheel | `PgUp`/`PgDn`, `Shift+Up`/`Shift+Down` |
| Sidebar cursor | `Left`/`h` in selection mode; in it `Up`/`Down`, `k`/`j`, `g`/`G`, `Enter`, `Right`/`l` (D§8.4) | - |
| Retry | `Enter` in selection mode, on a selected failure row, retry notice, or failed message; on another unsent message the retry in the menu that `Enter` opens (D§8.6, D§5.4; slice M4.1e3, `docs/briefs/M4.1e3.md`) | - |
| Discard | `d` in selection mode, on a selected unsent message (D§5.4; slice M4.1a1) or failed upload's row (D§8.7; slice M4.2a7) | - |
| Cancel an upload | `d` in selection mode, on a running upload's selected row (D§8.7; slice M4.2a3) | - |
| Edit and resend | `e` in selection mode, on a selected unsent message: its text back into the input (D§5.4) | - |
| Delete | `d` in selection mode, on a selected message of yours, where the server lists `edit` (D§8.6, slice M3.5a3) | - |
| Move | `Move to another room…` in the message menu, where the server lists `edit` (D§8.6, slice M3.5a4; the key `M` went in slice M4.1e3) | - |
| Thread from a message | `t` in selection mode, on a selected message, where the server lists `rooms` (D§8.6, slice M3.7a2) | - |
| React | `+` in selection mode, on a selected message, where the server lists `reactions` (D§8.6, slice M3.6a2) | - |
| Help | `?` in selection mode and in the sidebar cursor, `/keys` | `F1`, `Ctrl+/` (also `Ctrl+_`, slice M4.1a1) |
| Preferences | `,` in selection mode and in the sidebar cursor, `/prefs` (slice M4.1a1) | `F2` |
| Edit config.toml | `e` in the Preferences (D§8.14) | - |
| Reload config.toml | `r` in the Preferences (D§8.14) | - |
| Pause notifications | `p` in the Preferences (D§8.14) | - |
| Mute a room | `m` in the sidebar cursor (D§8.4), `/mute`, `/unmute` | - |
| Your status | `s` on a server's heading in the sidebar cursor (D§8.4), `/status` | - |
| Test a notification | `/notify test` (D§8.11; slice M4.5b, `docs/briefs/M4.5b.md`) | - |
| Server panel | `/log` (slice M3.10b); in it `Tab` the next server (D§8.13) | `F3`; in it `Shift+Tab` the previous server |
| Copy a link | `Copy link to message` in the message menu, on a message or a row of yours about one (a failed row that `Enter` tries again has no menu); `c` in the sidebar cursor, on a room, a thread or a server's heading (D§8.6, D§8.4, slice M3.10b; `c` there: slice M4.1e1, `docs/briefs/M4.1e1.md`; the key `L` went in slice M4.1e3) | - |
| Copy | `y` or `c` (slice M4.1a1) in selection mode, on a selected message, notice or row of yours (D§8.6, slice M3.10a1) | - |
| View | `v` in selection mode, on a selected message, notice or tombstone (D§8.6): the picture at once where there is one to show, else the text (slice M4.1e3, `docs/briefs/M4.1e3.md`); the menu has `View picture` and `Read as plain text`; in the text `j`/`k`, `Up`/`Down`, `Space`/`b`, `g`/`G` scroll and `p` shows the picture; on a picture `p` shows the text, `Tab`/`Shift+Tab` the next or previous file, `Enter` tries a failed one again and on a shown one with more than one size goes to the next, which the status bar names; on a picture larger than the screen `h`/`j`/`k`/`l`, the arrows, `Space`/`b`, `g`/`G` and the wheel move over it (D§8.10; slices M3.12e1 and M3.12e2) | In the text and on a picture `PgUp`/`PgDn` |
| Links | `o` in selection mode, on a selected message or notice (D§8.6, slice M3.10a2); in it `j`/`k`, `Up`/`Down` select, `g`/`G` first and last, `Space`/`b` scroll, `Enter` copies and opens, `y` copies, `o` closes | In it `PgUp`/`PgDn` |
| Open or close image previews | `p` in selection mode, on a message with a file card that has a preview (D§8.10; slice M3.12c2); in the `v` view it switches between the text and the picture (slice M3.12e1) | - |
| Reconnect now | `Ctrl+T`, `/reconnect` | - |
| Read a room not joined again | `/refresh`, in a room open to read (D§6.4; slice M4.1e1, `docs/briefs/M4.1e1.md`) | - |
| Mouse capture on/off | `/mouse` | - |
| All you can do with it; retry a failed one | `Enter` in selection mode, on a selected failed row or failure row: tries again at once (D§8.6 "The menu on the other rows"; slice M4.1e4, `docs/briefs/M4.1e4.md`); on every other row, a gap or older row among them: the menu; on a selected message or server notice: the message menu (D§8.6 "The message menu"; slice M4.1e2, `docs/briefs/M4.1e2.md`), whose first row unfolds or folds one over 30 drawn lines (D§8.5 "Long messages"; slice M3.4a2) | - |
| Mark read past unloaded messages | `/read`, `/read all` (D§4.5; slice M2.4b); on a selected gap, failure or older row also `Mark read past them` in the menu (the key `m` went in slice M4.1e3) | - |
| Input history | `Ctrl+R` (a search popup, as in a shell) | - |
| Complete | `Tab` opens the popup on a word it completes (slice M3.1c1), or in the path of `/upload` (slice M4.2a5, D§8.8); while it is open, `Up`/`Down`, `Ctrl+P`/`Ctrl+N`, `Tab` move, `Enter` chooses (puts the name and a space in the draft, sends nothing; sends when the text is the name; on most commands that take no words, data in the binding table (`/keys`, `/help`, `/prefs`, `/log`, `/mouse`, `/reconnect`, `/refresh`, `/unmute`, `/read`, `/read all`, `/members`, `/notify test`), it runs it at once with nothing after the cursor, after which `Enter` does nothing for 500 ms, slice M4.1a2, `docs/briefs/M4.1a2.md`, and after `/members` for 1 s in its list, each ignored press starting that again, slice M4.4a2, B3; the hint says `Enter run` then; a choice past the draft's limit is not put in and the popup stays open, D§4.6), `Esc` closes it and keeps the text | `Shift+Tab` moves up |
| Delete backward (in the input) | `Backspace`, `Ctrl+H` (some terminals send `^H` for Backspace); at the start of the text it takes the last attached file off (D§8.7, slices M4.2b1 and M4.2b5) | - |
| Edit the input | `Left`, `Right`; `Up`, `Down` by the rows on screen in a draft that holds text (slice M4.1c, `docs/briefs/M4.1c.md`); `Ctrl+K`, `Ctrl+U`, `Ctrl+Y`, `Ctrl+Z` ("Deleting and undo", D§8.3; slice M4.1d1, `docs/briefs/M4.1d1.md`) | - |
| Start, end of the line | `Ctrl+A`, `Ctrl+E` (slice M4.1b, `docs/briefs/M4.1b.md`) | - |
| Start, end of the row on screen | - | `Home`, `End` (slice M4.1b) |
| A word left, right | - | `Alt+Left`, `Ctrl+Left`, `Alt+B`; `Alt+Right`, `Ctrl+Right`, `Alt+F` (slice M4.1b) |
| Delete the word before | `Ctrl+W` (slice M4.1b) | `Alt+Backspace`, also as `Ctrl+Alt+H` |
| Delete the character after | `Delete` (slice M4.1b) | - |
| Write in your editor | `Ctrl+X` then `Ctrl+E`; `Ctrl+G` ("The editor", D§8.3; slice M4.1d2, `docs/briefs/M4.1d2.md`) | - |
| Return key | `/set return cr`, `/set return lf` (until quit; `return_key` keeps it) | - |
| Add a server | `/add-server <address>`: sign in to a server while the UI runs (D§7.1) | - |
| Redraw | `Ctrl+L` | - |
| Quit | `Ctrl+C` (asks when the outbox is not empty or a file is being written), `/quit` | - |

- **The input** (agreed on the M2.3a mockup, 2026-12-08; built in slice
  M2.3a). The draft is per room, in memory only (§4.6) but while it is open in
  your editor ("The editor", below). Rows after the first are indented under
  the text, a wrap and a line break alike (decision 1A). The input grows to a
  third of the rows without the rule and the status bar (one row at 4 to 7
  rows), then scrolls with the cursor, and the rule above it says
  `↑ 5 more · ↓ 2 more` at its right (2A; at 4 to 7 rows, with no rule, the
  status bar says it, §8.1). `Left` and `Right` move by grapheme cluster and
  over line breaks, `Up` and `Down` by the rows on screen (below), `Backspace`
  deletes a cluster.

  **Deleting and undo** (slice M4.1d1, `docs/briefs/M4.1d1.md`, which has
  the rules of each case). `Ctrl+K` deletes to the end of the line typed;
  at the end of a line with more lines under it, nothing; with no text
  after the cursor, or outside the input, it opens the switcher. After it
  deleted, the bar says `deleted to the end · Ctrl+Y puts it back`
  (`Ctrl+Y puts it back` where that does not fit), and a `Ctrl+K` within a
  second does nothing, each starting the second anew, until another key,
  a paste, a click or the wheel. `Ctrl+U` deletes from the line's start to
  the cursor. `Ctrl+Y` inserts what `Ctrl+K`, `Ctrl+U`, `Ctrl+W` or
  `Alt+Backspace` deleted last, deletions one after another joined; it is
  one buffer for all texts, in memory, and inserts as a paste does, without
  the question. `Ctrl+Z` takes back a step: a word typed with what follows
  it, a run of `Backspace` or of `Delete`, or one paste, deletion, list
  choice or history recall. Each draft, edit, title and command line has
  its own steps (the last 200, at most the draft's limit of deleted
  characters), which stay with it while parked and go when it is sent, run
  or cancelled; a change that is no step (`e` on an unsent post or a failed
  save, a refused command put back, a line that a sign-in or `/join` took
  out, two drafts joined) starts them anew. Outside the input
  `Ctrl+U`, `Ctrl+Y` and `Ctrl+Z` do nothing and `Ctrl+K` opens the
  switcher, as `Ctrl+O` does. An `Alt` with one of the four whose `Esc` stays in
  the input does nothing.

  **The editor** (slice M4.1d2, `docs/briefs/M4.1d2.md`, which has the
  rules of each case and order). `Ctrl+X` then `Ctrl+E`, or `Ctrl+G`, opens
  the text of the input (a draft, a reply's text, an edit, a thread's title
  or the command line, empty or not) in the editor, with the command,
  terminal and `Ctrl+C` rules of the Preferences' `e` (D§8.14). After
  `Ctrl+X` the bar says `Ctrl+X · then Ctrl+E for your editor` (`Ctrl+E:
  editor` where that does not fit); the wait ends at any other key, a paste,
  a click, the wheel or after 10 seconds. A second `Ctrl+X` starts it again,
  and `Esc`, also that of an `Alt` key without a binding, only ends it. The
  file is `draft.md` (0600) in a new folder (0700) of the system's folder for
  temporary files, with a line break at its end. A changed file comes back
  into the input, whatever the editor's status, cleaned as a paste is (a tab
  stays in an edit, a title is one line), as one step for `Ctrl+Z`, and
  nothing is sent; an unchanged one changes nothing. It goes only where it
  came from, holding the text that went out, with no question open: else
  `Ctrl+Y` has it (an emptied file leaves what that held, N207), and the bar
  says so, once a question is answered and the words of a failed or cancelled
  upload are gone. A text over the draft's limit, or a file that can't be read
  or is no ordinary file, is kept, and apron-tui prints its path when it ends;
  so is a changed text where the user quits, or a SIGTERM comes, before it is
  in the input or the bar has said where it is. After status 0 with the file as
  it was, the editor may not have waited: the folder stays until apron-tui
  ends, and a file changed by then is kept and named. Where `draft.md` is gone
  but its folder holds another file, the folder is kept and named. A kill, or
  the terminal's end (SIGHUP), leaves each folder still there, and prints
  nothing. A change that comes back counts as typing; from the key to the
  return nothing is read, and the return is input and reads nothing until the
  next key (N107). A `Return` within a second of the editor's end, held down
  since, or before its return is taken, does nothing: it was the editor's.

  **The rows** (slice M4.1c, `docs/briefs/M4.1c.md`). A line breaks where the
  message pane would break the same text at the same width (`render`'s rule,
  UAX #14, shared: also after a hyphen) where both draw the text alike. A text
  with tabs, marks that have no base, a U+2028 or U+2029 (a line break in a
  message), characters drawn as one across one not drawn (two flag letters), or
  a character dropped at a line's end is measured the input's own way. A word
  wider than a row is split at the last cell that fits. The spaces at a break
  stay on the row before it, and those that do not fit there are not drawn,
  with no `…`, nor do they start a row; a character that is not drawn (U+FEFF)
  stays with them. Only the plain space does this: a tab that does not fit goes
  to the next row without the word before it, the text after it follows on that
  row, and a line may break after it. A cursor before a space that is not drawn
  shows on the row's last cell; at the end of a line whose row is full, its
  spaces counted, it shows at the start of the next, empty row.

  `Up` and `Down` in a draft that holds text move to the row above or below,
  of the same line or another; on the first row `Up` stays, and on the last
  `Down`. The empty row after a full one is there only while the cursor is on
  it, so a `Down` after an `Up` off it goes by the rows left. They aim at the
  column, in cells of the text, that the cursor was drawn at when the first of
  several presses came, kept over a shorter row; the cursor goes before the
  character that covers it, and past a row's text where `End` goes there.
  Any other key, a paste, a mouse press or the wheel, another text or room in
  the input, or a new terminal width ends the column; what arrives from a
  server and changes none of these does not. These two and a tap (D§8.1) are
  moves: they are not typing, and they open no completion list (a list that a
  return to the input shows, the cursor still in its word, shows after a tap
  too). While a list, a question or a menu has these keys, or over an empty
  input, they act as before.

  Slice M4.1b
  (`docs/briefs/M4.1b.md`) adds the keys that go further. `Ctrl+A` and
  `Ctrl+E` go to the start and end of the line typed (screen's prefix is
  `Ctrl+A`: there it is `Ctrl+A` then `a`, or `Home`), `Home` and `End`
  to those of the row on screen the cursor is drawn on (on a row the line
  goes on from, `End` stops before the last character drawn, or the last
  space that does not fit; where the row has room left and ends in characters
  that take no cell, such as U+FEFF or U+200B, it stops after the last that
  takes one, and not after all of those). A word left or right goes to the
  start or end of a run of letters and digits, across line breaks;
  `Alt+Backspace` deletes back to where a word left goes, `Ctrl+W`
  the spaces and line breaks before the cursor and then back to the next one,
  and `Delete` the cluster after the cursor, a line break too. A move never
  stops inside a cluster. These edit also where there is nothing to do, so
  their `Alt` keys are no longer `Esc` and then the key; where the `Esc` of
  another `Alt` key stays in the input (it closed a list, dropped a reply, or
  ended an edit or a title) and the key alone is one of these, that key does
  nothing. A deletion that takes something is typing (D§8.9). Typed and pasted
  text keeps `\n` and drops other control characters and the bidirectional
  controls; a tab is a space (S-M11, §9.1), but a tab that an edit loads (`e`)
  stays a tab, drawn as spaces to the next stop of 4 columns counted from the
  start of its row, the cursor stepping over it as one character (N177). The
  prepended concatenation marks (U+0600 and its kind), U+FEFF, U+2028 and
  U+2029 stay in a typed or pasted draft and are sent as typed; the text an
  edit loads (`e`) has none of them (`sanitize.Load`, N177). The input draws
  them as `sanitize.Line` does, the marks and U+FEFF not at all and the other
  two as a space, except that a combining mark after a mark or U+FEFF stands on
  a ◌, not on the letter before. It places the cursor, a tap and the rows'
  breaks by what is drawn: the cursor shows where the drawn character around
  its place starts, and a tap gives the first place that shows there, or,
  where the cursor can stand at none that does, the nearest one before it.
  Characters drawn as one across one not drawn (two flag letters) stay on one
  row, a run of flags so paired anew that is longer than a row being cut into
  rows between the draft's characters, and a U+2028 or U+2029 that does not fit
  at a row's end starts the next row. Enter
  sends the draft through the outbox (§5.4) with `format: "markdown"` and,
  until M3's completion, no `mentions`; line breaks at its end are dropped,
  and a draft of spaces and line breaks sends nothing. A line that starts with
  one `/` is a command: `/set return cr|lf`, `/add-server <address>` (D§7.1,
  slice M2.3f), `/read` and `/read all` (D§4.5, slice M2.4b), `/reconnect`
  (D§8.7, slice M2.4d), `/mouse` (D§8.1, slice M2.4g), `/refresh` (D§6.4,
  slice M4.1e1), `/keys`, `/quit` and, where the server has no commands,
  `/help` (slice M3.1b2) run here, as do the others that D§8.7 lists as the
  client's own, and any other goes to the server as a `command` (D§8.7, slice
  M3.1b2, brief docs/briefs/M3.1b2.md), but for a line with another `/` in its
  first word (`\ ` does not end it), which looks like a path and stays (N116,
  slice M4.2b1, D§8.7); `//` sends the line without its first `/`. A paste
  never sends: it inserts, or attaches files (Paste, below). Rooms with a
  draft have no mark in the sidebar (7A).
- **`Up` in an empty input** (decision 1) enters selection mode on the newest
  message, or on the unsent row that needs you where the newest row is a
  waiting thread's (D§5.4, "Keys"). `e` then edits it if it is mine.
  `up_edits_last = true` in the config restores the Slack habit (built in
  M3.5a3, `docs/briefs/M3.5a3.md`; default `false`, under "Typing" in the
  Preferences, applied by `r`): `Up` acts on your newest row of the loaded
  view in the room or thread, tombstones and a waiting thread's row skipped.
  On an unsent post it edits and resends it, as `e` on its row does; on a
  message it does what `e` does there. With no such row, or when `e` would
  refuse it (a posted row the view lacks among them), or while the input's
  hint is `↑ retry or discard` (the row it points at is what `Up` selects),
  `Up` enters selection mode as before, saying nothing. A room open to read is
  no exception since slice M3.10k2 (`docs/briefs/M3.10k2.md`). In the EDIT
  mode, and with a thread's title open, `Up` is as before.
- **Input history** (slice M2.3e, its brief's decisions; no mockup). What
  Enter accepted in this run is saved, as typed: a post handed to the
  outbox (`//topic` as `//topic`), a local command that ran (D§8.7), and
  `/add-server <address>` only when it succeeded (D§7.1, slice M2.3f). A command
  that is sent is saved when it is queued (slice M3.1b2, B2). A thread's title
  (D§8.2) is saved as `/thread <title>`, and such a line recalled into an open
  title comes in as `<title>` alone, the history keeping the whole line;
  recalled anywhere else it is unchanged (slice M3.7a2, B5, B8). A line Enter
  refused (a server without commands, too long, no room, not
  signed in) is not; a post that later fails, or is discarded with `d`,
  stays. One history per room, keyed by the server's normalized address
  (as the token store keys it), the account's `user_id` on it and the
  room id; a post without a room (the placeholder pane of a server
  without `rooms`) under that server and account's room-less key. Another
  account on the same server sees none of it. The history follows the
  account's `user_id` when it changes for the same person at this
  terminal: the same account under a new `user_id` (§3.3.3 `old`, N70),
  and a guest without a token, new at each connection (D§5.7). Its
  entries move to the new `user_id`, merged per room, newest first, a
  text in both listed once. A sign-in as another account still sees
  none of the first's. On a server without `rooms`, the room-less
  entries move, when it first learns rooms (from a message, or several
  at once from the history probe), to the room the view moves to as the
  placeholder pane goes, the first in the sidebar, where those posts
  went (N6). When the server removes the account (§3.3.3), its history on
  that server goes (N94). A text sent again in a
  room moves to the top, listed once. A post accepted before the
  account's `user_id` is known (a server without `rooms`, between its
  server frame and the run's first sign-in) is not saved. In memory only
  (§4.6), lost on quit. The total across rooms is at most
  `input_history_mib` (D§8.14) in MiB of the saved text's bytes: a whole
  number from 0 to 64, default 5, `0` turning the history off, any other
  value keeping `config.toml` from loading, as a bad `away_after` does.
  Past it the oldest entry goes, from whichever room
  holds it, and an entry larger than the whole limit is not saved.
  `Ctrl+R` in the input opens a search popup over the current room's
  history, as a shell's: the mode `HISTORY`, in the switcher's box (near
  the top, at most 60 columns with borders, 10 rows; under 60 columns the
  whole screen above the status bar), the query line first, titled
  `history`. The query matches a substring, case ignored, marked as the
  switcher marks a match; rows are newest first, an empty query listing
  every text. A row shows the line of the text that holds the match
  (the first line for an empty query), after `… ` when it is not the
  first, and ends with `↵ +2 lines` (`+1 line`; no arrow in ASCII) when
  the text has more lines; a row too long is cut as the switcher's.
  With no history in the room the box says `nothing sent yet` (with the
  history off, `input history is off (input_history_mib = 0)`); with no
  match, `no match`. `Up`/`Down` and `Ctrl+P`/`Ctrl+N` move the `▶`,
  `Ctrl+R` moves to the next older match, typing and `Backspace` edit
  the query, `Enter` puts the chosen text in the input in place of the
  draft, the cursor at its end, and never sends; `Esc` closes and leaves
  the draft as it was; `Ctrl+O` or `Ctrl+K` closes it as `Esc` does and
  opens the switcher in its place; `Ctrl+C` quits as anywhere. With text
  in the draft the box's last line says `Enter replaces your draft`. The
  status bar's hint is `Enter use · Esc close`. The box covers the pane,
  so the room under it is not read, as under the switcher.
  `Alt+Up`/`Alt+Down` are the previous and next room, as `Ctrl+P` and
  `Ctrl+N` are (slice M4.1a1, brief docs/briefs/M4.1a1.md; until then they
  stepped through this history). `Esc` then `Up` typed quickly through a
  multiplexer can arrive as `Alt+Up` (the terminal input decodes both
  alike), and changes the room; the room left keeps its draft.
- **While a popup is open**, `Ctrl+N`/`Ctrl+P`, `Up`/`Down`, and
  `Tab`/`Shift+Tab` move in the popup, and Enter chooses (UX-13; in the command
  list it runs most commands that take no words, D§8.3). The completion popup
  (slice M3.1c1, `docs/briefs/M3.1c1.md`, B5–B9) also closes on `Left`,
  `Right`, `Ctrl+U`, `Ctrl+J`, `Shift+Up`/`Shift+Down` and `PgUp`/`PgDn`, and
  on `Ctrl+O`, `Ctrl+/`, `F1`, `F2` and `F3`, which then do what they do, as
  does `Ctrl+K` with no text after the cursor (with text there it deletes,
  and the list follows; slice M4.1d1, `docs/briefs/M4.1d1.md`); `Ctrl+Y` and
  `Ctrl+Z` close it when they change the text, and open none; `Ctrl+X`,
  `Ctrl+L` and `Ctrl+T` leave it open, and it closes when the editor opens
  (`Ctrl+E` after `Ctrl+X`, or `Ctrl+G`; slice M4.1d2); the moving keys of
  slice M4.1b close it and move, also with nowhere to go, and open none (a list
  closed so stays closed for its word until `Tab`, as after `Esc`; a word that
  they, `Up` and `Down` with no list open, or a tap (slice M4.1c) reach from
  outside it, a `/` word too, waits for typing or `Tab`; a room switch and back
  ends the wait of a `/` word and opens its list, as on a `/` draft that no key
  moved in), while `Ctrl+W`, `Alt+Backspace` and `Delete` leave it to follow
  the text, as `Backspace` does; an `Alt+<key>` with no binding is `Esc`, then
  the key, so it closes the popup and types the key (one of M4.1b's or M4.1d1's
  keys, `Ctrl+X` or `Ctrl+G` does nothing then: "The input", above). Without
  keyboard enhancements, a `Ctrl+J` on the popup is `Enter` (a `\n` may be
  Return, and a typed one runs a one-line command there anyway), as in
  selection mode; a chosen name holds the popup closed (as `Esc` does) until
  `Tab`, a room switch, or a draft that is no longer a command word
  (`compSync`), so the next `Enter` sends it (a chosen folder in the path of
  `/upload` does not: its list goes on, D§8.8).
- **`?` is an ordinary character in the input.** It opens help only in
  selection mode (UX-11), whose status-bar hint names it (`? help · i write`);
  the input's hint says `Esc messages`, the way there (in a bar too narrow for
  `Ctrl+O rooms` as well, `Esc messages` alone), and `/ commands` while the
  input is empty and nobody in the room in view is typing (D§8.7).
- **What the terminal can do.** Bubble Tea v2 asks for keyboard enhancements
  and reports what was granted (`KeyboardEnhancementsMsg`). The status-bar
  hint lists only bindings that work here: `newline: Ctrl+J` when
  Shift+Enter is not reported. The help lists extras dimmed whatever was
  granted (agreed on the M2.2g mockup): a terminal may send a key it did
  not report.
- **The help overlay** lists only the bindings that work now, and after them
  the version ("About", below): the bindings of the slices that are in
  (each binding-table entry is marked when it works), and not a key that
  the server's capabilities hide, such as `e` on a server without `edit`
  (changed 2026-12-03: such a key used to be greyed, with the reason). The
  capabilities are those of the current room's server. Extras are listed
  dimmed, after the key that always works. `/` filters
  the list; while it is typed, the help's last line reads `filter: <text>`,
  as when it is kept, so it is not taken for a slash command. Esc clears a
  filter first, then closes the help (§8.2, rule 1). Under the
  "Anywhere" group a dim note names keys of that group that need `Esc`
  first in a menu, the switcher, the input history or another overlay,
  which ignore them or give them another use (not all of them: the
  reaction picker also ignores `Ctrl+O`, `Ctrl+K` and `Ctrl+T`):
  `In a menu, the switcher, the input history or another
  overlay, Esc first for F1–F3,
  Ctrl+/, Ctrl+N/P, Alt+A, Alt+1–9, Alt+↑/↓, PgUp/PgDn and Shift+↑/↓; in
  the view also Ctrl+O and Ctrl+K.`
  (`Ctrl+/` closes the help itself; `-` and `Up/Down` in
  ASCII), wrapped to the width; with a filter it shows while an
  "Anywhere" entry matches (fix-help-keys-anywhere-screens). The list's
  last group, "About", is the version, the text `apron-tui --version`
  prints: `main.version` when the build set it, else what Go recorded of
  the build: `dev` with the commit, its day (UTC) and `modified` (also for
  untracked files); the module's version for `go install
  <module>@<version>`; `dev` alone when it recorded neither (`go run`, a
  source archive, also one unpacked inside another repository, whose commit
  is not apron-tui's). `reads.log` notes the same text (§9.6).
  It is wrapped, never cut. The filter finds it by "About" and "Version",
  not by its text, which would answer a search for a key.
  Servers are still sent `main.version` alone (`agent`).
  The welcome screen has no help: its few keys are on the screen.
- **`apron-tui keys`** is a diagnostic: it prints each key event as received,
  and the granted enhancements, focus events, mouse events, and paste events.
  It asks the user to press Return and says which byte arrived. It is how rex
  is checked by hand in M1. On the phone (rex iOS 1.0.4, its on-screen
  keyboard, 2026-12-28) every key of the recording script arrives; Return
  sends `\r`, so `return_key` stays `"cr"`; a word typed on an empty line
  gets no capital by itself; a swipe arrives as the wheel and a tap as a
  click; focus out and in arrive when the app is left and opened again; and a
  paste arrives bracketed, its line break kept. Whether a word typed by
  sliding, or a suggested one, arrives in one write with its Return was not
  tried: with the phone checks at M5.
- **Terminal baseline** (docs/TERMINALS.md). Every key of the "Always arrives"
  column is required of every supported terminal, but those not required yet
  (`assumedKeys` in `internal/ui/bindings_test.go`, `Delete` among them):
  Return, Tab, Esc, the arrows, Backspace, Space, the Ctrl+letters, and the
  plain keys bound in selection mode, the digits, `?`, `+`, and `/`. The mouse
  wheel is in that column for scrolling but stays optional, as do the extras.
  Return sent as `\n` is a gap that `return_key = "lf"` covers; `^H` for
  Backspace arrives as `Ctrl+H`, which deletes backward by default.
  `apron-tui keys --record` saves what a terminal sends for a fixed list of
  keys, and a test replays each recording through Bubble Tea's decoder: a
  required key that does not decode as expected fails CI, until a fallback
  binding is added or the gap is accepted with the user's OK. The supported
  terminals are rex (phone and macOS app), Terminal.app, Ghostty, and LXTerminal
  on the Pi; Windows only through WSL. When the binding table lands (M2), a test
  checks that every always-arriving key in it is a required step of the
  recording script or is in `assumedKeys`, with its reason, so the two lists
  cannot drift.
- **Settings, not rules.** `return_key` and every binding above are
  defaults that the config can change. Rebinding `Ctrl+H` in a terminal
  that sends `^H` for Backspace leaves Backspace without effect: the UI says
  so when it sees `^H`. This comes with the bindings in the config
  (BACKLOG "Key profiles"): until then `Ctrl+H` always deletes backward,
  and there is nothing to say (found in slice M2.3a, which was to build
  the notice).
- Bindings are to be changeable in the config (BACKLOG "Key profiles").
  docs/GUIDE.md notes that zellij's default keys take `Ctrl+T`, `Ctrl+N`,
  `Ctrl+P`, `Ctrl+H`, `Ctrl+O`, `Alt+Up` and `Alt+Down`; each of these actions
  also has a slash command or another key (`Ctrl+K` for `Ctrl+O`, in the input
  only with no text after the cursor), and zellij's locked mode passes them
  all. It takes `Alt+Left`, `Alt+Right` and `Alt+F` too (slice M4.1b):
  `Ctrl+Left` and `Ctrl+Right` move by a word instead, or `Alt+B` to the left.

**Line endings** (V-UX-3). A phone keyboard, a multiplexer, and a paste can
each deliver a line break as `\r`, `\n`, or `\r\n`.

- **In text** (a paste, a burst, a draft), each of the three is **one** line
  break. Drafts and sent text hold `\n` only.
- **As a key.** With keyboard enhancements, Return and `Ctrl+J` are different
  events; the one exception is a terminal's `\r\n`, below. `return_key`
  is for legacy mode only: with enhancements a bare `\n` and a real
  `Ctrl+J` reach the UI as the same key, so `"lf"` there would make
  `Ctrl+J` send (raised in the M2.3c spec review). In legacy mode Return is `\r` and `Ctrl+J`
  is `\n`, but some phone terminals send `\n` for Return. The setting
  `return_key` decides: `"cr"` (default; `\n` is the newline key, but in a
  thread's title, one line, it is Return: D§8.2) or `"lf"`
  (`\n` sends too; a newline is then only pasted or typed with an extra
  binding). `/set return lf` changes it for the session and prints the config
  line to keep it, because a phone user cannot edit a file mid-session:
  a note in the room, `Return sends now, until apron-tui quits. To keep
  it, add to config.toml:` and the line. A `\n` on a draft of one line
  that starts with one `/` runs it as Enter does, whatever `return_key`
  says: a command is one line, and otherwise `/set return lf` could not
  be run where Return sends `\n` (found in the browser check of the M2.3a
  mockup). This also sends a one-line server command, so in a terminal
  without keyboard enhancements a multi-line command is typed with
  Alt+Enter or Shift+Enter (slice M3.1b2). The Preferences show `return_key`
  from `/set, until quit`; a reload that changes `return_key` in the file
  wins over `/set`.
- **The hint.** In legacy mode, when a lone `\n` inserted a line break and no
  `\r` has arrived in this process, the status bar shows `Return made a new
  line? /set return lf`, on its right in place of the key hint and in the
  warning color, until a `\r` arrives or `/set return` runs (the M2.3a
  mockup's decision 3A). The client does not switch by itself: a guess in
  either direction would send a half-written message or never send one.
- A `\n` that directly follows a `\r` is the same key press: the key
  right before it, within 30 ms (both come in one read). The 30 ms count
  from when the screen after the `\r` is built, which the `\n` waits
  for, and which a room switch may make slow on the Pi. This holds with
  keyboard enhancements too, where `Ctrl+J` is an escape sequence and a
  bare `\n` after a `\r` can only be a terminal's `\r\n` (found by the
  M2.3c hand check in rex). It holds in every screen and popup, wherever
  the `\r` lands (the welcome screen, the input, selection mode, the
  sidebar cursor, a question, the switcher, the history popup, a menu,
  help, the Preferences, the server panel, the member list, the view
  overlay), not only
  where the `\r` sends: the `\n` is dropped and does nothing. Alt+Enter (a real
  one, or Esc then Return, 8.2) holds a `\r` too, and on the welcome
  screen signs in as Return does (Esc does nothing there). A `\n` that
  `return_key = "lf"` turns into Return (in the input, a question,
  selection mode, the links view, the welcome screen, where it signs in) is
  no `\r`.
- The prompts of `login` (address, scheme choice, token, the paste) accept
  any of the three as "done".

**Paste** (UX-9). A paste of several lines never sends.

- A bracketed-paste event only inserts text, whatever it ends with, or
  attaches the files whose paths are all of it (D§8.7, "Attaching a file").
- The code-block question of a long paste belongs to the room it was
  pasted in. When that room goes (left, removed by the server, or gone
  with its server's rooms at a sign-out) the question closes at once,
  the paste is dropped and nothing is inserted anywhere; the status bar
  says `paste dropped: its room is gone` (`paste dropped: the command ended`
  when it was pasted into the command line, whose command finished with the
  room still in view, slice M4.1a2), and an answer key pressed in
  the next half second is not typed into the new room's input.
  `Ctrl+C`'s quit question over such a paste stays, without the paste's
  preview, and its no brings no paste question back. A paste
  made in a placeholder pane (no room yet) belongs to no room until the
  view moves to a room: its question stays open, and from then on
  belongs to that room as if pasted there (the room counts as chosen,
  and the question closes when it goes). Its answer inserts into that
  room's input, as the draft typed there goes with the view (8.4).
- Without bracketed paste (a multiplexer passes it only if the outer terminal
  supports it), input that arrives as one burst is judged by where its line
  breaks are. A burst is one read from the terminal: the UI's input tap
  (`pasteTap`) looks at each read before Bubble Tea decodes it, and hands a
  burst that is a paste on between the bracketed-paste markers, so the
  shell sees a paste (agreed 2026-12-08, before the M2.3c mockup; timing in
  the shell, holding each Return, was the other way). Input that comes
  within 10 ms of such a read is more of the same paste, since a long
  paste arrives in several reads; Return is never held back. A read that
  ends at its first line break starts a paste only when more input is
  already waiting behind it (a terminal that writes a paste line by line).
  Only text is taken for a paste: a read with an escape in it is keys, and
  so is one of line breaks alone (Return pressed twice), one inside a real
  bracketed paste, or one after an unfinished escape sequence; other
  control bytes, such as a form feed in source code, go in and the input
  drops them (the M2.3c code review). The cost of the rule: a word, Return
  and more typing that a slow link delivers in one read is a paste, and
  the Return does not send. Known limits, where bracketed paste is
  missing (the M2.3c spec review): a read that starts with a terminal
  reply (a focus report) and holds the paste after it is keys, so its
  line breaks send; and a reply that arrives within 10 ms after a found
  paste becomes part of it, its ESC dropped, so its event is lost. Ending
  the paste at an ESC instead would let a paste with escapes in it
  arrive as keys.
  - a line break **followed by more text** in the same burst makes the burst
    a paste: every line break is inserted, a single trailing one is dropped,
    and nothing is sent;
  - a burst with **one line break, at its very end**, is typed text followed
    by Return. A phone keyboard delivers a composed word or a dictated line
    together with its Return in one write; treating that as a paste would
    make Return never send (V-UX-3). The cost: one pasted line that ends in a
    line break is sent, as it would be in a shell.
- A paste of more than 20 lines asks `paste 21 lines as a code block? y/N`
  in the status bar (D§8.2), except in a thread's title, which joins the
  lines (D§8.2). DESIGN first read `send as a code block?`,
  which a paste that never sends cannot be; the M2.3c mockup changed it. The lines count blank ones, not line breaks at the
  end. While it asks, the paste shows faint in the input at the cursor,
  and another paste is left out, the status bar saying so. `y` puts it in
  the input as a fenced code block (2A), on lines of its own at the
  cursor, the cursor after the closing fence; `n`, `Esc`, or Enter put it
  in as it is. Either way nothing is sent until Enter. The fence is
  backticks (3A), one more than the longest run of backticks in the
  paste and at least three, so a paste that holds its own fences shows
  whole (CommonMark). It shows line for line in a fixed-width font, with
  tabs as spaces (S-M11), and in apron-tui as written past 8 KiB (N75). A block that would pass the draft's limit loses the
  end of its text, never the closing fence.

### 8.4 Sidebar and switching

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| Joined rooms, grouped by server | `room_list {filter:"joined", members:true}`, then `room_update` `joined`/`left`/`updated` (§4.2.1, §4.2.3) | `rooms` | Rooms learned from messages; titled by `room_id` (§3.4) |
| Server heading | `server.title`, with the address host next to it (§3.1) | - | Address only |
| Your status after the host (or after an untitled server's name), the host cut first: nothing for Online, `no status` (dim) for None, `dnd` or `invisible` in the warning color (dim while not connected), an unknown value as `unknown: <value>`; `asking…` while a request waits (M2.2h5) | `you.status`, your chosen status (§4.5.1, §4.5.2); set with `me {status}` | `status` | None |
| Joined threads nested under their room | `parent_room_id` (§4.2) | `rooms` | Not shown |
| Private marker `🔒` (ASCII `[p]`) | `private: true` (§4.2.4) | `rooms` | None |
| Unread `●` and bold; mentions `(3)`; lower bound `(3+)`; not yet known `…` | D§4.5; `body.mentions` (§3.5.5) | cursor sync needs `activity` | Cursor kept locally only |
| Thread "changed" `◦` (ASCII `~`): a joined thread that is not open with news past its saved `T` (D§6.4); at the row's end, faint, only when the row has no other mark, the name not bold; in the switcher's rows too; no bell, and not counted in "unread elsewhere" or the Rex status record (M3.1a B6) | D§6.4 | `rooms` and `history` | None |
| Muted `🔕` (ASCII `[m]`) before the name, after a lock, and the row dim; a thread muted with its room dim only (M2.2h3) | `status` notifications `{room_id?, mute}` (§4.5.3); a room mute covers its threads | `status` | No mutes |
| Signed-out server | D§7.1 | - | - |
| Number `1`–`9` next to the first nine rows of the sidebar, threads included, across servers | Local | - | - |
| `Ctrl+K` fuzzy switcher | Joined rooms from the store; plus `room_list {filter:"not_joined"}` and, for the current room, `{parent_room_id, filter:"not_joined"}`, asked when the switcher opens. Enter on a room or thread that is not joined opens it to read (slice M3.10i, `docs/briefs/M3.10i.md`; D§6.4 "Reading without joining"): `history` is asked, nothing is joined, and the switcher and the sidebar cursor close, the mode kept. It has a row in the sidebar while it is in view, dim and italic, without a number (a thread's under its room when that is a joined row, else after its server's last joined row), and the line `not joined: new messages don't show · /join` above the input (`not joined · /join` under 43 cells; none under 8 rows). Nothing marks it read, it is not saved as the start room, a message, a reply or a reaction joins it first (slice M3.10k1, `docs/briefs/M3.10k1.md`; D§5.4 "A write that joins first"), after a `y` at the question it asks (slice M3.10k3, `docs/briefs/M3.10k3.md`), as do an edit, a deletion and a new thread (slice M3.10k2, `docs/briefs/M3.10k2.md`), and every other write is refused with `! not joined, nothing sent · /join first` (a session that ended or signed out says its own words); `/join` without a name joins it. Another room in view, a sign-out or another account ends it; a reconnect, a new room list and a new `user_id` of the same account keep it. A failed read keeps what was loaded and the status bar says why. The rooms not joined of every live server with `rooms` are a group under the joined rooms after a dim `not joined` heading, each with its member count when the server sends one, asked on each open (M3.1d5, `docs/briefs/M3.1d5.md`); the threads not joined of the room in view (of the topmost room from a thread), asked of that room's server on each open, come first under the heading, named `#room › thread`, and `Enter` opens one to read the same way (M3.7a3, `docs/briefs/M3.7a3.md`; M3.10i). | `rooms` | The sidebar's rooms only |

- **Order** (agreed on the M2.2c mockup, 2026-12-04). Servers in the order of
  `servers.toml`. Each server's rooms alphabetically, by the name shown
  (title, else `room_id`), case and a leading `#` ignored, then by
  `room_id`; each room's threads alphabetically under it. A thread whose
  parent is not among the joined rooms, or is itself a thread, is listed as
  a room (N80). The protocol has
  no favorites or per-user order (`room_list` gives an activity order when
  listing, §4.2.1); refining the order is in docs/BACKLOG.md. The order of
  rooms is stable while counts fill in after a start. The `active_room` of
  the last run is restored and recovered first (M2.2f3): it is current
  until the user moves, made current without a key (D§4.5), and named to
  its session at the sign-in, before the listing, so that its recovery is
  queued first (D§3, `Watch`). Without one, or once its server is live
  without it, the first row is current until the user moves; a later join
  of that room does not make it current. What counts as the user's move: a
  key or mouse choice of a room, and a change to the draft of the room in
  view (typed or deleted text, a recalled line, a send, or a command that
  empties it), or a paste that opens the code-block question (one opened
  in a placeholder pane chooses the room the view moves to while it is
  open, 8.3), and opening the reaction picker (`+`, 8.6; M3.6a3); a key
  that changes nothing does not, nor does a command that leaves the draft as
  it was (an unknown one, or `/add-server` until it succeeds). From then
  on a room that is joined, listed or restored and sorts first never
  takes the view; only the `/add-server` follow (7.1, B13), which starts
  after its line was typed, still moves it. Where there is no room
  (a placeholder pane, before any room is listed or learned) typing
  chooses nothing, and the draft typed there goes with the view, cursor
  included, to the room that becomes current (N6). When that room
  already holds a draft (parked there when a sign-out cleared its
  server's rooms), the two are joined: that draft, a line break, then
  the text typed in the placeholder, the cursor at the end. Only a room
  the user chose is saved as `active_room`: on its server, with none on the
  others, also on a server that signs in after the choice. A server that never
  connects in a run keeps its own (N101). When the current room goes (left, or
  signed out), the first row becomes current.
- **Rows.** A room is `#name` (a title that starts with `#` is shown as
  written, N82); a private room `🔒 name` (ASCII `[p] name`),
  without the `#` (an untitled top-level private room is named after its
  other members, `🔒 ken`, or `🔒 You` alone, as the web client does,
  N85); a thread is indented under its room with `↳` (ASCII
  `->`). A public thread has no `#` to tell it from a private one, so a
  lock (or `[p]`) at the start of its title is dropped; a private thread
  keeps its lock wherever it is named, `#room › 🔒 thread`. The current
  room is drawn in reverse video, in every mode. **Unread marks** (the
  M2.2f mockup's decision 1A): at the row's end, after a space, `●` (ASCII
  `o`) for unread messages, the mention count `(2)` in the mention color
  in its place when one mentions me, `(2+)` for a lower bound; the name
  bold. On the current room's row the mark keeps its weight in the row's
  reverse video. The switcher's rows carry the same marks. A room the session tracks shows `…` at
  the row's end until it has recovered once since the account signed in and
  since it became tracked, or its recovery failed (the failed mark
  comes with M2.2e and f) (D§4.5). The session says which rooms it tracks;
  the UI does not work it out. Under 60 columns there is no sidebar: the
  header names the room and its server (from 8 rows; the compact layout has
  no header).
- **Sidebar cursor** (the M2.2d4 mockup's agreed options). In selection
  mode, `Left` or `h` pushes the `ROOMS` mode with a cursor on the current
  room: `▶` (ASCII `*`) in place of its row's number, the row tinted where
  there is color (on the current room the `▶` sits in its reverse-video
  bar). `Up`/`Down` or `k`/`j` move it, stopping at the ends; `g`/`G` go to
  the first server's heading and the last room. Each server's heading is
  a stop too (M2.2h5, decision 2A): `k` from its first room goes onto it,
  with the `▶` before the name. Moving switches nothing: a room passed is not
  watched, so it is not loaded, opened (a joined thread, N91), or marked
  read (D§4.5), and the pane stays on the current room. `Enter` and
  `1`–`9` (and `Alt+1`–`9`) switch and leave you in selection mode in
  the new room: a switch keeps the mode it came from, and the cursor sits
  over selection (slice M2.4h, `docs/briefs/M2.4h.md`; this replaced the
  M2.2d4 mockup's decision 5, which went to the input). The selection is
  on the first unread message, under the divider, with the divider in
  view, also when posts of yours are unsent in the room (B2): the bottom
  row would scroll to the newest message and read every unread message at
  once. With nothing unread it is on the bottom row, a pending or notice
  row when one exists; at a read message an edit made mention you, on
  that message (N99, B3). `Up` in the room's empty input (when
  `up_edits_last` does not make it edit, D§8.3) differs in one case (B8):
  with unread messages and posts of yours unsent, it selects the bottom
  row, the newest unsent post (V-UX-14), or the row that needs you
  (D§5.4, "Keys"), and keeps it there when `R` becomes known. Before the room's
  `R` is known (the `…` mark) the bottom row is selected, and once it is, the
  selection moves to that row only if you have not moved it (B7). So too when
  `R` is known but the pane does not hold the first unread message yet (its
  last view, while a recovery or fill runs): a view that brings it moves the
  selection there; with a lower bound, or with only an edited mention unread
  (N99), the first view decides, and a message that comes later does not move
  it. `Right` or `l` go back to selection mode without switching, the selection
  where it was; `Esc` or `i` go to the input without switching. Meanwhile the
  selected message's `▶` is dim and untinted, so that one `▶` is bright.
  `Ctrl+N`/`Ctrl+P` switch as anywhere and the cursor follows; `Ctrl+K`
  opens the switcher over it, whose `Enter` also lands in selection mode.
  `Shift+Up`/`Shift+Down` and `PgUp`/`PgDn` scroll the pane as in
  selection mode, the cursor staying on its row (under the help opened
  from the cursor they do nothing; the wheel still leaves the cursor
  first, D§8.1). `m`
  mutes or unmutes the cursor's room (M2.2h3, D§8.14). On a heading, `s`
  chooses your status on that server (M2.2h5, D§8.14), and `Enter`, the
  digits and `m` do nothing but say so in the status bar (`s sets your
  status here`); `s` on a room says `s: on the server's heading`. Under
  60 columns there is no sidebar: `Left` opens the switcher in its place,
  whose `Enter` also lands in selection mode, and a
  terminal narrowed under 60 columns while the cursor is out goes back to
  selection mode. The badge is `ROOMS`, in cyan.
  `c` copies a link (A.4; D§9.3 "Apron links") to the room or thread under the
  cursor (`copied a link to #ops`, a thread's name with its room), or to the
  server on its heading (`copied a link to Chat Example`); the cursor stays
  (slice M3.10b, `docs/briefs/M3.10b.md`; `c`: slice M4.1e1,
  `docs/briefs/M4.1e1.md`). No hint names the key, and the help lists it.
  `L` and `S` do nothing here since slice M4.1e3 (`docs/briefs/M4.1e3.md`).
- **Scrolling.** With more rows than fit, the sidebar keeps its focus row
  in view: the cursor's in `ROOMS`, else the current room's. It moves from
  where it was only as far as that row needs. Where rooms are cut off, the
  first or last row says how many, dim: `↑ 3 more`, `↓ 5 more` (ASCII `^`,
  `v`), counting rooms and threads, not headings (M2.2d4 mockup). Rooms
  that are not joined are not in the sidebar (docs/BACKLOG.md).
- **Switcher** (the M2.2c mockup's options). A box near the top of the
  screen, like the help; under 60 columns, the whole screen above the
  status bar. The query line `Go to` is at the top, the best match under it,
  marked `▶`, its matched letters underlined; with more than one server
  each row ends with its server. A thread is named `#room › thread`,
  the room's part cut first where the whole passes 64 cells (slice
  M3.7a1). A query matches a room whose name holds its letters in order, case
  ignored; fewer cells between the first and last letter rank higher.
  With nothing typed, the list starts with the room before the current one,
  then the others visited, most recent first, then the rest in sidebar
  order, the current room last: `Ctrl+K` `Enter` flips between two rooms.
  A room open to read (slice M3.10i) is none of them: it is under `not
  joined`, and the first row is the joined room before it.
  `↑`/`↓` and `Ctrl+P`/`Ctrl+N` move, Enter goes, `Esc` closes at once, also
  with text typed (D§8.2). Enter keeps the mode the switcher was opened
  from: from the input, the input; from selection mode, over the sidebar
  cursor, or by `Left` under 60 columns, selection mode in the new room
  (slice M2.4h). `Ctrl+K` in the help closes the help and opens
  the switcher; the other room keys do nothing there. M2.2c lists joined
  rooms only; the rooms not joined came with M3.1d5, a room's threads not
  joined with M3.7a3, and Enter opens either to read since M3.10i, where it
  joined before (table above).
- With more than one server, the switcher shows a server tag, and two rooms
  with one name show `#general · chat.example`. The row `threads not
  available: <why>` leaves the tag out when it would be cut with it
  (M3.7a3, B6). `/join #x` resolves only within the current server.
- Joining happens on `/join` (M3.10i), and on a message or a reaction sent
  in a room open to read, which joins at its turn (slice M3.10k1,
  `docs/briefs/M3.10k1.md`; D§5.4), after `y` at the question it asks first
  (slice M3.10k3, `docs/briefs/M3.10k3.md`): a refusal fails the message, or
  ends the reaction, said in the box of a refusal (D§5.4). An edit fails as a
  message does, and a deletion and a new thread end as a reaction does (slice
  M3.10k2, `docs/briefs/M3.10k2.md`). It never
  happens because of `Enter` in the switcher or a link (A.4, §5.4). While a
  post would join, the empty input says `posting joins`.
- `Enter` in the `o` view on an Apron link or a `#room_id` to a known room or
  thread not joined opens it to read, as `Enter` in the switcher does, in
  selection mode (slice M3.10j1, `docs/briefs/M3.10j1.md`; D§9.3 "Apron
  links"): from a room open to read it takes that one's place, and the way back
  is `Ctrl+K`. The hint there is `Enter read · y copy · q close`. A message the
  link names is waited for, until one of the things D§9.3 lists ends the wait.

### 8.5 Message pane

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| Author and time, grouped | `from` through the kept user object (§3.3.1), shown as D§4.3 says; time from `message_id` (§2.1). Header `alice  09:15`: the name bold, in one of five colors from the `user_id` (a help, not a cue), then the time, dim (D§8.1) | - | - |
| Gutter | Every line of a message, including wrapped and continuation lines, starts in our own gutter column, a dim `▏` (ASCII `:`). Content cannot draw there (D§9.2). | - | - |
| Markdown | `body.format: "markdown"` is CommonMark; soft break is a hard break; no raw HTML (§3.5.2). The marks of code and headings stay visible (backticks, fences, `#`), in every color mode. `plain`, and markdown over 8 KiB, are shown as written (D§10.1). | - | - |
| Links | `text <url>`; once when the text equals the URL. A web address that may be opened in a browser is a terminal link (OSC 8) on its own text, also where it wraps behind the gutter, so that the terminal opens all of it (D§9.3, step 4; slice M3.10l, `docs/briefs/M3.10l.md`). `o` is the way to copy a link, and to open one that is no terminal link (D§9.3), and the help says so. | - | - |
| Reply quote | `reply_to` (§3.5.4); `↪` in the gutter column and one line of the target, or "message unavailable" | - | - |
| Link quote | Under a message or server notice, for each of the first three messages its text links to, a link drawn as a label "Message in …" (D§9.3), one linked twice once: two dim rows, `↗ #ops · Bob · Sat Dec 19 13:31` with the mark in the gutter column (ASCII `^`), then the message's first line with text after two blanks (else its embeds' labels; else no second row). After the text, cards, labels and `(edited)`, after a folded message's `more lines` row, before the reactions; it does not count towards the fold, and a click or tap on it does what one on the text does. Only for a message the client holds as a row of that room. A narrow first row loses a thread's room, then the end of the room's name (to 8 cells), of the author's (to 6), of the author's ID (to one cell and `…`); a room's ID stays whole. The time is cut only where that is not enough, sooner in a row with either ID. An ID also follows a name or title that holds the separator, and an author's name over 24 cells (D§4.3). A quote that comes or goes keeps the pane's place as unfolding does, or the selected message's row when scrolled back in selection mode. Slice M3.10m, `docs/briefs/M3.10m.md`. | (the client holds the message) | - |
| Embeds | After the text, in the embeds' order: a card for each (D§8.10), a shared file's (slice M3.12a, `docs/briefs/M3.12a.md`) and every other embed's (slice M4.6a, `docs/briefs/M4.6a.md`), but for an `append`, which is a label `[append]` until its text goes on after the message's (M4.6c, planned). A message with a file is never marked "(edited)" (N7; §3.5.2, §4.8.4). | (incoming needs none) | - |
| "(edited)" | D§4.4, N7. Dim, at the end of the text, so an edit does not split a group (M2.2d mockup). Earlier versions are a backlog item. | - | - |
| Tombstone | `deleted: true` (§4.4). Shown also without `edit` (§3.5.3). | - | - |
| Reactions row `👍 2  [🎉 1]` | Reaction sets (§4.7). My own reactions are in brackets, a glyph rather than color (D§8.1). A key that is not an emoji shows as its text, such as `:partyparrot: 1`. That is the terminal's form of §4.7's "placeholder, with the key as its hover text": there is no hover. Who reacted is listed in the `v` view (D§8.6), not in the pane. | `reactions` | Row hidden |
| Notices | `~server`, `~room`, `~private` (A.1) styled as notices; `~private` is transient. A notice has its own header naming the sender ID, never its free-text name: `~server`, `~room`, `~private (only you)`, in a color of its own; its text is italic and behind the gutter like any message (M2.2d mockup). | - | - |
| Newer messages below | Scrolled up in selection mode, the pane does not move when messages arrive; its last row says `↓ 2 newer messages · G`, right-aligned, in reverse video, counting those that arrived since the newest was last in view. It goes when they come into view. Back to the input (`i`, `Esc`) goes to the newest message (M2.2d mockup). The pane does move where that row would cover the last row of the selected message and the message fits above it: one row, or for the room's first message, unless its header is held in place (after an unfold, or a picture's answer), as many as it takes. It also moves to keep a `▶` in view, but for a message, the first apart, taller than a pane of two or three rows; a view that `Space` or `b` left moves only for that, one row. | - | - |
| Long messages | A message or notice whose body is over 30 lines as drawn at the pane's width (the text wrapped, the cards (D§8.10) and an `append`'s label, and an `(edited)` line of its own; not the reply quote, the link quotes, a preview's rows (D§8.10), the header or the reactions) is folded: the pane draws the quote, the first 10 body lines, a dim row `… 42 more lines · Enter` (ASCII `... 42 more lines - Enter`; behind the gutter, `▶` and the tint when selected) and then the reactions row. Your own messages and the server's notices (`~server`, `~room`, `~private`) fold by the same rule; an outbox row (a post that waits, or one sent whose message the room lacks), a tombstone, a state row, a command's echo and the client's own notices never do; nor, from slice M4.6c (planned), does a message with an `append` embed, which has no `Unfold` or `Fold` row while it grows, and is unfolded when it ends if this run showed it growing (D§8.10). Folded, the body lines past the tenth are hidden with all they hold, the cards' rows, an `append`'s label and the `(edited)` mark among them, until it is unfolded or shown as text: with `v`, or, where `v` shows the message's picture, with `Read as plain text` in its menu (N170; slice M4.1e3, `docs/briefs/M4.1e3.md`). The message menu's first row, `Unfold` or `Fold` (D§8.6; slice M4.1e2, `docs/briefs/M4.1e2.md`), unfolds it and folds it again: `Enter` twice, or a second tap on its header, body or marker row and a tap on the row (a tap on its reply quote or its reactions row keeps its own action: the quoted message, or who reacted; one on a card's preview hint is `p`, D§8.10). Unfolding keeps the view's top row, so the header stays on its screen row and the rest runs down past the pane's bottom (a pane at its newest rows is held there, and a message that arrives brings the `↓ newer` row); folding again puts the view back where it was before the unfold when it has not moved since (`p`, and a preview's picture or failure that comes with the header in view, count as a move: slice M3.12c2, B17), else keeps the header's screen row, or makes the header the top row when it is above the view. The state is the set of messages unfolded, by room and message (a message's `message_id`, a notice's place), for the run: it holds across width changes, room switches, a reconnect and a new snapshot, and is not saved, so a restart folds again; a message of 30 lines or fewer at the current width is drawn whole and has no `Unfold` row. `j`/`k` treat a folded message as one stop, and its text in the view is whole (slice M3.4a2, `docs/briefs/M3.4a2.md`, B1 to B10). | - | - |
| "New messages" divider | Read cursor `R` (D§4.5). A heavy red rule across the pane with `new messages` at its right, `━` (ASCII `=`), after a blank row and before the first unread message's header (M2.2f mockup, decision 2A). | - | Local cursor |
| Gap, older, start, discarded, no-history rows | D§4.4 | `history` | - |
| Loading | `loading…` until the room's first page arrives | `history` | - |
| Scrolling to the top loads older | `LoadOlder` (D§6.4) | `history` | "No earlier messages on this server" |

**Local notices** (UX-10). One row type, in the notice style and marked
`apron-tui`, placed in the room it concerns, just above the input:

| Event | Text | Key |
|---|---|---|
| Command error, permission error (`forbidden` on edit, delete, join, post) | `"/edit" refused: <message>`, the server's `message` sanitized after a prefix of ours that names the command (D§9.2). A failed command's text returns to the input. | - |
| Any other error reply, including a code the client does not know (§1.1 allows codes beyond its table) | `server error: <message>`, the message through `sanitize.Line`, in the room of the request, else in the server log, as an error that replies to no request is (D§4.6, N93). A failed read is that read's failure (D§5.3), and shows the message this way when the failure row does not. A failed write fails its outbox entry with the message (D§5.4): a message's row shows `failed: <message>`, an action that ends and a refused room write show the box (D§5.4), and any other write shows this notice. Not shown: a refusal that a capability fallback expects (`unsupported` where D§6.7 has a fallback, the history probe of N6, `unsupported` to `room_list` of N62), which is logged. | - |
| Request timed out | `"/kick" timed out — Enter to retry` | `Enter` |
| History failure | `history unavailable: <message> — Enter to retry`, as well as the failure row (D§4.4): the row marks where messages may be missing, the notice gives the server's reason and stays near the input. `Enter` works on either (M2.2e mockup; slice M4.1e4). | `Enter` |
| Text too large | `message is 310 KiB; the limit is 256 KiB` | - |
| Identity change, token advice, guest notice | D§5.7, D§7.2 | - |
| A server, not a room: not connected and why (N79), another protocol version (spec 3.1), a token that could not be saved (D§7.6) | `dev box is not connected: <reason>`, `Old Chat speaks Apron v12; some features may not work`, the `Warning` text. Once, in the room in view, or in the first room of that server opened. The sidebar keeps `not connected`. With no room at all, the reason is in the middle of the pane (M2.2e mockup). | - |

A retry (`Enter`, or the menu's retry) acts on the selected notice, failure
row, or pending row in selection
mode; selection mode stops on those rows and on notices, and skips the
other local rows. While one is selected, the status bar hint starts with
`Enter retry` (slice M4.1e4, `docs/briefs/M4.1e4.md`). When the session is too
busy to take a history retry (its command queue is full), a retry runs
nothing, the
row keeps offering its retry, and the status bar says `not retried: too busy;
press Enter again`, in the plain style, live or between connections (not after
the session ended, below) (N95). After the session ended (`Closed`), a retry
(of this row and of an outbox row that offers one) asks nothing: the row keeps
offering it, and the bar says `<server> is not signed in: nothing sent`, in
the warning style (the table of D§8.7). That case is only defensive: no room is
in view then (D§8.7). A signed-out server's rows are out of view until it signs
in again.

### 8.6 Selection mode

`▶` marks the selected row. Arrow keys or `j`/`k` move; `g`/`G` jump to the
ends; `Space`/`b` page (a page less two lines; `PgUp`/`PgDn` as extras).
A page never moves the view past a row that was not on the screen (a blank
one apart): it selects the first message that starts in the view and has a row
with `▶` there, else the one above it, and does not scroll on to show all of
it. Where no message would have such a row, the view moves less or, where that
would leave it in place, a row or two more; where none has one near (inside a
tall command echo or a failed upload's row of several lines, or in a pane of a
few rows), it moves the page without a `▶` in view. A running or failed
upload's row counts as a message here (slice M4.2a3). At the pane's bottom
`Space` selects the newest row, and the pane follows.
Where a page left the view off the bottom with a row below every message
selected (such as a running or failed upload's whose message is not loaded, or
an unsent post's or command's), messages that come push that row down, and the
pane's top row stays; a sent post's row there gives its place to its message,
with the same line of text on top, but where the message folds and hides that
line, the fold's row is on top, and where the room's end comes into view, the
pane fills from it and the text moves down. Where the top row is itself a row
below every message, they go above the view. Once the selected row has no `▶`
in view, the selection goes to the message that a page to this view would
select; where the upload's own message came and took the row under it, to the
next upload's or unsent row, if that has a `▶` in view. It so came by itself:
on another upload's or unsent row there, a `d` or a retrying `Enter` does
nothing for a second. The selected row keeps its place on the screen instead
while its menu is open, and where the item at the pane's top goes, such as a
message that left the room. The view can still move for other reasons, such as
the message at the pane's top changing its height (a reaction, an edit), link
quotes that arrive later, or a picture that opens or closes.
Entering selection mode selects the newest message; a room opened in
selection mode selects its first unread message instead (D§8.4, slice
M2.4h), or the message that the Apron link followed there names (D§4.5).
Day separators are skipped. The selected message has `▶` (ASCII `*`) in place
of the gutter on every line, so its extent shows without color; with color it
is tinted as well, and without color the gutter mark is in reverse video, the
text plain (M2.2d mockup).

**The message menu** (slice M4.1e2, `docs/briefs/M4.1e2.md`). `Enter` on a
selected message or notice, or a tap on it once it is selected, opens a box at
it with what can be done with it, its first row chosen, so that `Enter` twice
does the likeliest thing. The rows, in this order, each with its letter:
`Unfold` or `Fold`, `View picture` (`v`), the picture in the room (`p`), `Open
link` (`o`), `Reply` (`r`), `React…` (`+`), `Start a thread` (`t`), `Copy text`
(`c`), `Edit` (`e`), `Delete` (`d`), `Read as plain text` (`v`), `Copy link to
message`, `Move to another room…`, and in a room open to read `Read the room
again`. What can never be done to the message is left out; what is refused only
for now stays, and choosing it says why. The rows stay as they were when it
opened, but for the words of the fold row and of `p`'s, which follow what the
key would do now. Choosing a row closes the menu and does what the row's key
does, checked then. The keys that move stop at both ends, `y` is `c`, a capital
acts as its small letter (so `R` is `Reply`), and `1` to `9` choose the first
nine rows. After an `Enter` chose a row, another within a second does nothing,
unless another key, a paste, a click or the wheel came between; so does one in
`MESSAGES` within a second of an `Enter` that came there from another mode
(`ROOMS`, the switcher, a question, the reaction picker), or that closed a mute
or status menu over them (opened in `ROOMS`, before the terminal became too
narrow for the sidebar), as after a followed link (D§9.3): held down, it opens
no menu. Each starts the second again. Opening the menu makes the message and
the room the user's choice: neither a view that comes late nor a room list moves
them. A `/join` or an `/add-server` that waits to show its room waits while the
menu is open, and a choice of `Reply`, `Edit` or `Start a thread` that is not
refused ends that wait. The menu closes by itself, saying nothing, when the
selection is no longer on its message, another room comes into view, or you are
signed out or signed in as another. For half a second after that, while
`MESSAGES` is on top, the keys it takes (letters, digits, `+`, `Enter`, `Esc`
and the moving keys) and a tap on the messages, or one pressed then, do nothing;
the wheel scrolls, and the first other key ends it. The other rows' menu is
below.

**A picture from the menu and from `v`** (slice M4.1e3,
`docs/briefs/M4.1e3.md`). Where `v` would show a picture, the menu has `View
picture` (`v`) and, after `Delete`, `Read as plain text` without a letter,
which opens the text and fetches nothing; elsewhere `Read as plain text`
has `v`. Both rows keep their words and what they do while the menu is open:
`View picture`, where `v` would by then open the text, opens nothing and
says `no preview in this message` or `no preview: this terminal can't show
one`, and on a screen too small closes the menu and does no more. The
letters `L`, `M`, `R`, `x`, `S` and `m` are not keys on a message or a row.

**The menu on the other rows** (slice M4.1e4, `docs/briefs/M4.1e4.md`).
`Enter`, or a second tap, on a gap, an older row, a row just sent and a
command's echo opens the same box, and on an unsent row too: queued, joining,
rate limited, sending, with no reply, held behind another, or failed with no
retry. On a failed row that a retry would send again, on the failure row and on
its notice, `Enter` retries at once (while a read runs that no key asked
for it says `reading again…`, as `/refresh` does), unless that would send
anything as another account: then the menu opens. After it, as after a choice,
an `Enter` within a second does nothing, nor does a tap on that row, unless the
first could not ask: the session too busy, or in a room open to read the
server's wait still running or no rooms shown to those not in them. Nor does one
on a failed row the selection came to by itself less than a second ago. A retry
says which user the screen knew and which failed entries of the queue it showed
as another user's. The session refuses it whole, sending and queuing nothing,
where it would send a failed entry made as another user than the one signed in,
or shown as one, unless the screen showed both that user and that entry as
another's (N114); the bar then says `not sent: you are signed in as another
account now`. The rows, in this order: `Load them`, the retry row (`Try again`,
`Send as @you`, `Try all again as @you`, `Try the one above again`, `Send the
one above as @you`, or `Try the one it waits for again` and `Send the one it
waits for as @you`, D§5.4 "Held rows"), `Mark read past them`, `Edit` or
`Edit again`, `Copy text`, `Start a thread`, `Copy link to message`,
`Move to another room…`, `Discard`, `Read the room again`; what can never be
done is left out, what is refused only for now says why. The title is
`these messages`, `your message`, `your edit`,
`your deletion`, `your move`, `your reaction`, `your command`, `your new
thread`, `your upload`
(a failed upload's row, slice M4.2a7: `Copy text` and `Discard`, and before
them `Try again`, slice M4.2a9, D§8.7 step 8; a running
one's, slice M4.2a3: `Copy text` and `Cancel upload` alone) or `made as @<id>`.
A gap's menu stays with the gap while its pages land; it closes when the row is
gone or a row of another kind stands under its key. While the chosen row sends
as another account or marks read, an `Enter` within a second of the one that
opened it does nothing, unless another key or the wheel came between. The hint
is `Enter actions` with `d discard` and `e edit` on an unsent row, with `d
discard` alone on a failed upload's, `d cancel` on a running one's, and `Enter
retry` (`Enter retry in 5s`) where `Enter` tries again.

The box is drawn under the message's last row in view, else above its first,
else at the pane's bottom over it, 44 cells wide or the pane's width less 4. Its
title is `your message`, `<name>'s message` or `notice`, a long name cut before
the ID that tells it apart (D§4.3; `'s message` is left out where the ID would
be cut to make room for it, and under 12 cells, 14 in ASCII, the name is there
alone), and its bottom border says `Enter or its letter · Esc`. Where it is
taller than the pane it may cover the header and the input; taller than the
screen above the status bar, it is a window of its rows with `1–9 of 13` in the
top border, and the bottom border gives way before a row does. The badge is
`MENU` and the hint `↑↓ move · Enter · Esc`, or `Esc`. On a row with a menu the
selection hint is `Enter actions · i write · ? help · j/k move · ← rooms · r
reply`, its parts dropped from the right in a narrow bar.

Scrolled back, the pane lays out only a window of messages around the view,
a page above it and a page below, so that each key renders about three
pages however far back it is: a room scrolled back holds up to 50,000
messages, and `g` must not render them all. The pane tells the session
where it is scrolled (`Session.Scrolled`): at the bottom, or the oldest
message that the view and a page above it need, which eviction then keeps,
and the last message within two pane heights below the view, up to which
a middle trim keeps (D§4.6).

| Key | Action | Protocol | Capability | Fallback |
|---|---|---|---|---|
| `r` | Reply | The next `message`, or `command`, carries a bare `reply_to: {message_id}` (§3.5.4, §4.1) | - | - |
| `e` | Edit own message | In a room open to read, Enter on a changed text asks y/N before it joins and saves (slice M3.10k2, `docs/briefs/M3.10k2.md`; D§5.4). `message` with `message_id`, `room_id`, and every client field of the latest snapshot **except `ext`**, `body.text` replaced; embeds go back with their `embed_id`; `reply_to` bare (§4.4, §4.8.2, §4.13). Built in M3.5a2 (`docs/briefs/M3.5a2.md`): the EDIT mode (D§8.2); `body.mentions` is worked out again from the new text by a post's rule (M3.3a1), an empty list removing them. The text `e` loads is the message's `body.text` with only removals, but for line ends (N177): escape sequences whole, controls other than line breaks and tabs, bidirectional controls, U+FEFF, the prepended concatenation marks (U+0600 and its kind, which other clients may show), the marks past the limit, and a character that would join a cluster after it at a line's end go, with no `␛` or `◌` put in their place; `\r\n`, a lone `\r`, U+2028 and U+2029 are each one line break (`\r` the only one Block doesn't make one); a tab stays. When that differs from `body.text` in more than those line ends, the status bar warns once, `hidden characters removed`, as the EDIT mode opens (`too long to edit here` wins for a text too long, and `e edit again` on a save that may have been written says that instead). The same load serves `e edit again` and Up with `up_edits_last`. Refused, in this order and changing nothing else, with `can't edit a deleted message`, `can't edit someone else's message`, `not connected yet` (before the server's first server frame), `this server doesn't allow editing`, `still streaming; edit when it ends` (a live `append` or `terminal` embed in the latest snapshot: an `append` embed until it is removed, a `terminal` one while it has its `url` or, waiting for its writer, has neither `url` nor kept `output`, spec 4.8.5 and 4.8.6; an `upload` does not count), and, with a delete of it pending, `still deleting this message`, or failed when it may have been written, `may be deleted already — d on the row under it discards the delete` (M3.5a3: an edit behind it could only fail, or save over its tombstone), with an edit of it pending, `still saving your edit` (a pending or failed move of it is no refusal: the edit waits behind it); `too long to edit here` when the text does not fit the input. A pending save is a dim row under the message, `saving…` (`saving… (offline)` while queued and the server is not live), the message keeping the server's text until its snapshot arrives; a failed one holds nothing unless it may have been saved (D§5.4) and says `failed: changed meanwhile — e edit again · d discard` (`e` opens the edit on the message's current text), `failed: deleted meanwhile`, `failed: this server doesn't allow editing now`, `failed: the message is no longer loaded`, or the outbox's words with `Enter retry · d discard · e edit again` (a save made as another user has `Enter actions · d discard`, and `Send as @you` in its menu: the message is not yours to edit). `e edit again` is refused as `e` on the message is, before the failed save is discarded, and says so when the save may have been written. A save whose message the pane lacks is a row at the bottom, as an unsent post's, whose `d` discards it and `e` puts its text into the input as a draft, not an edit, so a tab in it becomes a space as in any draft (N177). A save counts in `N unsent` and in the quit question. | `edit` | The help's `e` is two rows, "Edit unsent message" always and "Edit your message" only while the focused room's server lists `edit`; the key is refused with `this server doesn't allow editing` |
| `d` | Delete own | Inline confirm `Delete this message? y/N`, then `message {message_id, room_id, reply_to?, deleted: true}` (§4.4). Built in M3.5a3 (`docs/briefs/M3.5a3.md`). In a room open to read it asks the one question before the join, `deleting joins #x, …: join and delete? y/N`, in place of `Delete this message?` (slice M3.10k2, `docs/briefs/M3.10k2.md`). Where no join question is due (D§5.4: one is on its way, or the join is confirmed) it asks `Delete this message? y/N` there too, and if at its `y` a join would have to be asked for after all (the one on its way was refused), the join question follows. On a failed upload's row (D§8.7; slice M4.2a7, `docs/briefs/M4.2a7.md`) it asks nothing, whatever the connection, waits the same second, says `discarded` and drops that row alone. On a running upload's row (D§8.7, step 6; slice M4.2a3, `docs/briefs/M4.2a3.md`) it cancels that write, asking nothing, whatever the connection, after the same second. On an unsent row it asks nothing and drops the row at once (D§5.4; slice M4.1a1, `docs/briefs/M4.1a1.md`), but not when the selection came to that row by itself, or a question or the reaction picker closed, less than 1 s before (`discardWait`). A `d` that did nothing there starts the second again, so a `d` held down drops one row, unless a repeat comes a second or more after the last. A key or a tap that moves the selection ends the wait after a row went, but not the second after a question or the picker closed. Refused, in this order and changing nothing else: `already deleted`, `can't delete someone else's message`, `not connected yet`, `this server doesn't allow deleting`, `finish or Esc the edit first` (the message the EDIT mode edits), `still saving your edit`, `still deleting this message`; nothing on any row that is no message (a notice, state, gap, older, failure, divider, sent or command row). A live `append` or `terminal` embed is no refusal, nor is an EDIT mode on another message. A message with a failed save of it asks too, and `y` discards that save first. The confirm is `Delete this message? y/N` in the status bar at every width (Confirm, D§8.2): any key but `y` says `not deleted`, and `y` acts on the message asked about, checking again first (`already deleted`, `nothing sent: you are signed in as another account now`, `this server doesn't allow deleting`, `<server> is not signed in: nothing deleted`). A pending delete is a dim row under the message, `deleting…` (`deleting… (offline)` while queued and the server is not live), with `d discard`, until the tombstone arrives; the selection stays on the message. A delete that did not run ends, with the box (D§5.4, fix-refused-actions-end). One that may have run keeps its row: `failed: this server doesn't allow deleting now` (`; it may have deleted already`) or `failed: the message is no longer loaded`, with `Enter actions · d discard`, or the outbox's words with `Enter retry · d discard` (`Enter actions · d discard` for one made as another user than you now: a retry would delete that user's message as you; while such a delete is in a room's queue, a retry of any failed or held row of that queue is refused with `discard the failed one made as another user first`, as it sends every failed entry of the queue again); never `e`, and never `changed meanwhile`. A delete whose message the pane lacks is a row at the bottom with the message's text dim and the same words, and `Enter actions · d discard`: no retry, no `e`. A written delete cannot be undone with this client (N171). | `edit` | The help's "Delete your message" is listed only while the focused room's server lists `edit` (hidden before its first server frame); the key is refused with `this server doesn't allow deleting` |
| menu | Move a message | `message {message_id, room_id: <destination>, body, reply_to?}`, built as an edit is from the latest snapshot, its text unchanged (§4.4: a save with a different `room_id` moves the message; the destination is a room of the same server that the caller can see). Built in M3.5a4 (`docs/briefs/M3.5a4.md`): the menu's `Move to another room…` (the key `M` went in slice M4.1e3) opens the room switcher as a picker, `Move to <query>`: the same box and widths, over the joined rooms and threads of the message's server but the message's own room, named as the switcher names them, no `not joined` listing; Enter moves the message to the room under the ▶, with no confirm, also from a private room to a public one; Esc, Ctrl+O and Ctrl+K close it saying nothing. Any message may be tried: the server decides who may move what, and its refusal (`denied`) ends the move, said in the box (N175; D§5.4). Refused, in this order and changing nothing else: on an unsent post's row or a save's row `not sent — d discards it`, then `can't move a deleted message`, `not connected yet`, `this server doesn't allow moving`, `finish or Esc the edit first`, `still saving your edit`, `still deleting this message`, `still moving this message`, `may be deleted already — d on the row under it discards the delete` and `no other room to move to`; nothing on any row that is no message. A failed save of the message does not refuse, except a failed delete that may have been written; Enter discards a failed move of it first, and a later `y` on `d` discards it as a failed edit or delete. Enter acts on the message the menu was opened on, checking again first (`can't move a deleted message`, `nothing sent: you are signed in as another account now`, `this server doesn't allow moving`, `<server> is not signed in: nothing moved`). A pending move is a dim row under the message, `moving to #ops…` (`moving to #ops… (offline)` while queued and the server is not live; the destination as the picker named it), with `d discard`; the selection stays on the message. A move that did not run ends, with the box (D§5.4, fix-refused-actions-end); the server's `not moved` lines below are not said for it. One that may have run keeps its row: `failed: deleted meanwhile`, `failed: this server doesn't allow moving now` (`; it may have moved already`), `failed: the message is no longer loaded`, each with `Enter actions · d discard`, or the outbox's words with `Enter retry · d discard` (`Enter actions · d discard` for one made as another user than you now, which also keeps its queue's failed and held rows from being retried); never `e`. A move whose message the pane lacks is a row at the bottom with the message's text dim. When it is done you stay in the room: the message leaves its view, the ▶ goes to the nearest newer row (else older), and the bar says `moved to #ops`, dim, for 10 s or until the next key; if the server answered but the message is still in its room (N176) it warns `not moved: the server kept the message in #design`, judged from the room's view: a move done after you left the room says `moved to #ops`, the view it had being stale. | `edit` | The menu's row is there only where the server lists `edit`; choosing it where it no longer does is refused with `this server doesn't allow moving` |
| `+` | React | The picker; then `reactions {message_id, emojis}` with my complete new set (§4.7). Built in M3.6a2 (`docs/briefs/M3.6a2.md`; the write is M3.6a1's, §5.4): `+` opens the REACT mode, a box drawn with the one box above the input, `react to <author>` with `Esc close`, my recent emojis on `1`–`5` (first 👍 ❤️ 😂 🎉 👀, a pick moves to the front, one list for the run and every server, never saved), the hint `1–5 pick · : search · Esc close` (no `: search` where `:` is refused), and a dim ` : search` row under the recent emojis. A digit sends the emoji as an add, or as a remove when it is in my set as it will be (the held set with the message's pending reactions applied in order, `client.MySet.WillBe`; marked `[👍]`), and closes the picker; the selection stays on the message. In a room open to read a pick, here or in the search, asks y/N before it joins and sends (slice M3.10k3, `docs/briefs/M3.10k3.md`; D§5.4 "A write that joins first"). On the recent line every other key, and a tap, does nothing, but `:`, which starts the search, and `Ctrl+C` and `Ctrl+L`, which work as anywhere (N180). The search (built in M3.6a3, `docs/briefs/M3.6a3.md`): the recent line turns dim and a query line under it starts with `:`; its first row is the emoji with a name in gemoji's table (M3.1c3's) equal to the text, on the message or not, so custom keys can't hide it; then come the message's own reactions, then the table's names, in each group the names that start with the text before those that only hold it, own ones in the reactions row's order, the table's in byte order, one row per emoji, at most 8; case is ignored, one closing `:` changes nothing, and a key that draws as nothing or only as blanks is left out. A bare `:` lists the message's own reactions, or `type an emoji's name` with none; nothing found says `no match`. A row is the emoji and its `:name:`, or the text of a key the table lacks, in double quotes unless it is one emoji (👍🏽) or a plain `:name:` (ASCII letters, digits, `_`, `+`, `-`), so that a key whose text is `💯 :100:` can't pass for 💯's row (B5; the quotes are only drawn); it is marked in brackets when it is in my set as it will be, with a dim `on this message` on an own one; a narrow box cuts the name, to no less than 8 cells, before that note goes, a cut key keeping its closing quote. The rows are worked out when the query changes and hold still until it changes again, the marks staying live. `Up`, `Ctrl+P`, `Shift+Tab` and `Down`, `Ctrl+N`, `Tab` move the `▶`, around the ends; `Enter` (and `Ctrl+J` where the completion popup takes it as `Enter`) picks, with the same checks and the same send as a digit; `Backspace` or `Ctrl+H` deletes a character, on a bare `:` returning to the recent line; any other text joins the query, up to 64 characters; a paste joins it by its first line and never picks, and on the recent line one that starts with `:` starts the search. A picked emoji the table has moves to the front of the recent list, a key it lacks does not. The hint is `Enter pick · ↑↓ move · Esc close`, or `Esc close` with no row to pick or no room for the box; the cursor stands at the query's end. Opening the picker makes the room in view your choice, so that a room list that arrives can't move the view under it. Where the emojis are wider than the box, the spaces between them go, and on a pane under four rows no box is drawn, the keys working (N180). On a pane of 6 rows or more the search's box holds the dim recent line, the query and as many rows as fit, scrolled to the `▶`; on 5, the query and one row; on 4 or fewer `:` is refused (`no room to search here`), and a pane that shrinks under 5 while searching keeps the query, draws no box and refuses `Enter` with the same words; on 4 the box holds the recent line alone (N180). The picker closes when its room leaves the list. Refused, in this order and changing nothing else: `can't react to a deleted message`, `not connected yet`, `this server doesn't allow reactions`, `can't react: this message has more reactions than the client keeps`, `can't react: later history isn't loaded` (`can't react: history not loaded` where the status bar can't hold the long text whole; N179, D§5.4; loading the history lifts it, but at the memory limit, where the earlier messages row loads nothing, and for a message moved with my set held, not empty, from its old room, which that room's later history or a new record of my set lifts; the message menu has no `React…` row for a cut set, slice M4.1e2); nothing on any row that is no message; a second reaction while one is pending is allowed. The pick checks again and closes either way (`nothing sent: you are signed in as another account now`, `<server> is not signed in: nothing sent`). A pending reaction is a dim row under the message, `adding 👍…` or `removing 👍…` (a key cut to 64 cells; ` (offline)` while queued and the server is not live; ` — it may have been added already` after a failure that may have sent it; `adding 👍: no reply yet` with `Enter actions · d discard` once stalled; the outbox's `rate limited — sending again …`, and `adding 👍: waiting for …` with `Enter actions · d discard`), with `d discard` and never `e`; the reactions row changes only with the server's record. A reaction that did not run ends, with the box (D§5.4, fix-refused-actions-end). One that may have run keeps its row, which says `failed: <the server's words> (<code>)`, the outbox's words, or `can't react: later history isn't loaded` (N179; `; it may have been added already` after a write that may have run), with `Enter retry · d discard`, or with `Enter actions · d discard`: `can't react: this message has more reactions than the client keeps`, `failed: this server doesn't allow reactions now` (`; it may have been added already`), `failed: deleted meanwhile`, and one made as another user than you now, which also keeps its queue's failed and held rows from being retried. A reaction whose message the pane lacks is a row at the bottom, `adding 👍 to a message no longer loaded…`, with `d discard`; failed or rate limited, it says so after ` — `, held or with no reply after `: `. Closing the picker puts the pane back where it was, if the box had scrolled it, except when the reaction is sent. | `reactions` | The help's "React to the message" is listed only while the focused room's server lists `reactions`, and the message menu's `React…` row likewise (slice M4.1e2, `docs/briefs/M4.1e2.md`); the key is refused with `this server doesn't allow reactions` |
| `t` | Start a thread | In a room open to read, Enter on the title asks y/N before it joins and creates; from a thread open to read it goes under a room you are in with no join, else it is refused (slice M3.10k2, `docs/briefs/M3.10k2.md`). Opens the thread title (D§8.2), prefilled from the message's first line that has text, without the marks markdown adds, the `[suspicious link]` warning, or a `␛` or `◌` the sanitizer added, through `sanitize.IdentWhole` (D§9.1), cut at a whole word within 64 columns (empty for a message with no text). Enter does what `/thread <title>` does (D§8.7): `room_set {parent_room_id, title}`, then switch to the new room (§4.2.4), and saves that line to the history. The new thread's input replies to the message (N12; slice M3.7a4, `docs/briefs/M3.7a4.md`), so that its first post is the link: the message as the room holds it at Enter (none if deleted then), parked in the thread from the create's result on, also when it does not open by itself, never under text, a reply, an edit or a title there, and, for a thread asked for as private, only once its row is private (N124). Refused, in this order: `finish or Esc the edit first` (or `thread title first`), `not sent yet: no thread can start from it`, `can't start a thread from a deleted message`, `<server> has no rooms`, `<server> is not signed in: nothing sent`. Built in slice M3.7a2 (`docs/briefs/M3.7a2.md`). | `rooms` | The help's "Start a thread from the message" is listed only while the focused room's server lists `rooms`; the key says `<server> has no rooms` |
| `y` | Copy | Copies **the text as drawn** (D§9.3; a link drawn as a short label as its address, M3.10f; a room drawn by its title as `#<room_id>`, M3.10g), through the client's own OSC 52 (`notify.Sequence`). Built in slice M3.10a1 (`docs/briefs/M3.10a1.md`). On a message or notice, its text only (D§9.3 "Copying"), a folded one whole; on a row of yours (an unsent post in any state, a sent row, a waiting command, an ended command's echo, an edit's save row) the text as typed, with the second `/` of a post typed as `//x` put back. A delete's or a move's row under its message and a reaction's row say `no text to copy`, as does a row whose text is empty; at the room's bottom a delete's or a move's row copies the message's text it draws. A deleted message says `can't copy a deleted message`; gap, earlier-messages and failure rows, and no row selected, do nothing. Then: `copied — if nothing was copied, press v`, or `copied — no paste? press v` where the status bar has no room for that whole; `copied — if nothing was copied, press Enter, then Read as plain text`, narrower `copied — no paste? try Enter`, where `v` would show the picture (D§8.10; slice M4.1e3, `docs/briefs/M4.1e3.md`); only `copied` on a row where `v` does not open, and when the message is gone or deleted, or its room left the view, by the time `y` answers the question. More than one line asks first: `copy 12 lines? y/N`; it drops keys for its first 500 ms, `Ctrl+C` aside, then any key but `y` or `Y` says `not copied`, and `y` copies the text as it was when first asked. More than 100 KiB is refused before any question: `too large to copy; press v` (`too large to copy; Enter, then Read as plain text` where `v` would show the picture; `too large to copy` where `v` does not open). It works in every connection state, asks the server nothing, and leaves the selection and MESSAGES as they were. The help lists it for every server. | - | - |
| menu | Copy a link | Copies an Apron link (A.4; D§9.3 "Apron links") to the selected message, in the room in view, a thread by its own ID: `copied a link to this message`, also for a system identity's and a deleted message. A sent row, and a row of yours about a message that has an ID (an edit, a delete, a move, a reaction), link to that message; where the room in view does not hold the message (it moved, or its room left the sidebar), the link names the room it is in now, as the session's records said since you made the row, else the one it was in then. An unsent post says `not sent yet: no link`, in the warning color; the menu of a command's row, a notice, or a gap, earlier-messages or failure row has no such row. A failed row that `Enter` tries again opens no menu: on an edit's, a delete's, a move's or a reaction's, the link is copied from the message itself, in the room it is in now, where it may have to be loaded first (slice M4.1e3, `docs/briefs/M4.1e3.md`, B13). The key `L` went in slice M4.1e3. Where the server's address has a query, the link leaves it out and the bar says `copied a link to this message, without the address's ?…` in the warning color (`copied, without the address's ?…` where that has no room; N125). It works in every connection state, asks the server nothing; a link over 100 KiB says `too large to copy`; a terminal that did not take the copy gets no hint, and the link is not shown (slice M3.10b, `docs/briefs/M3.10b.md`). | - | - |
| `o` | Links and embed URLs | Opens the view of the selected message's links (D§9.3), each `#room_id` drawn as a room among them (slice M3.10d, `docs/briefs/M3.10d.md`; D§9.3 "Apron links"). Built in slice M3.10a2 (`docs/briefs/M3.10a2.md`). On a message or notice, the server's or the client's own, a folded one with all its links, in every connection state; on an unsent, sent, command, save, reaction, gap, earlier-messages or failure row, and with no row selected, it does nothing. It lists each link of the text once, in the order drawn (those in code too), then the `url` of each embed that has a card (D§8.10), every one but an `append` (slice M4.6a, `docs/briefs/M4.6a.md`); with none, and on a deleted message, `no links in this message`. The list is the one taken when the view opened. It is the VIEW mode (D§8.2): no frame, no mouse capture, the pane not marked read. Each link is a line with its host in bold (a `[suspicious link]`'s host and mark in the warning color; `not a web link` otherwise), the embed's name (`title`, else `og.title`, never the kind's name; D§8.10) dim after the separator (cut, or left out, where there is no room; the host wraps and is never cut), then the address whole from column 0, then the shell-characters line (below); a blank row between links. The selected link's host line is in reverse video, the first at open. `j`/`Down`, `k`/`Up` and `g`/`G` select, stopping at the ends, and bring all of the link into view (its host line to the top when taller); `Space`/`PgDn` and `b`/`PgUp` scroll a page, then selecting the nearest link with a row in view if the selected one has none; a resize brings it back. `Enter` copies the address through OSC 52 and runs `$BROWSER` on it when that is set, else opens it when a browser is local (D§9.3; slice M3.10c, `docs/briefs/M3.10c.md`), except on an Apron link (below) and on any other address on the host `link.apron.chat`, which is only copied (D§9.3); `y` only copies; an `Enter` within a second of the `Enter` before it on the same link does nothing. The view stays open; `Esc`, `q` or `o` closes it. The status bar says `copied — if nothing was copied, select it here` (`copied — no paste? select it` where that has no room), `copied, and opened in a browser`, `copied; could not start a browser`, or, over 100 KiB, `too large to copy; select it here`; with `$BROWSER` set, `copied, and started $BROWSER`, or as a warning `copied; could not start $BROWSER` or `copied; $BROWSER can't hold quotes or %s`, or `copied; $BROWSER: no quotes or %s` where that has no room (then the hint is `Enter copy · q close`). A run that fails within 15 s says `$BROWSER failed (exit 3): the page may not have opened`, or `$BROWSER failed (exit 3)` where that has no room (without the parentheses for a signal), also after the view closed. An Apron link that is read (D§9.3; slice M3.10a3, `docs/briefs/M3.10a3.md`) has the host line `Apron link` in bold, ` · not joined`, not dim, for a known room you are not in, then dim where it led when the view opened, cut where there is no room (`#ops`, with ` in <server>` only when that is not the message's own, and `, a message` (slice M3.10g); `other.example/ws, not one of your servers`; `invite or sign-in link`; `names no room`; `can't be read`), the embed's name after it where there is room. On one that leads to a room you are in, the hint is `Enter go · y copy · q close` and `Enter` closes the view and shows that room in MESSAGES, copying nothing (the room already in view says `already in #ops`, or nothing when the link names a message). On one that leads to a known room or thread not joined, on a server that is live and has `rooms`, or to the room open to read in view (whatever its server's state), the hint is `Enter read · y copy · q close` and `Enter` closes the view and opens that room to read, or reads the open one again as `/refresh` does (slice M3.10j1, `docs/briefs/M3.10j1.md`; D§8.4), joining and copying nothing. Either way it ends the wait of `/join` or `/add-server` to open its room. A named message is selected, placed as the first unread message is, once the pane holds it, until the next key, paste, click or wheel (`Enter` on the failure row of the room open to read, or on that failure's notice, keeps the wait until a read has completed; `/refresh` ends it, slice M4.1e3, `docs/briefs/M4.1e3.md`); `that message is not loaded` is said once, as a warning, when the room is caught up as far as it goes or its server is down, or in a room open to read once a read has completed, never before (at once for one that is no `message_id`). After an `Enter` that followed a link, each `Enter` within a second of the one before does nothing in MESSAGES, until another key, a paste, a click or the wheel. On any other Apron link `Enter` copies it and says `copied; ` and why, in the warning color: `an invite or sign-in link is not followed here`, `that link names no room`, `that link can't be read`, `not one of your servers: /add-server <address>`, `<server> is not signed in`, `is still loading its rooms`, `is not connected`, `has no rooms`. On a link to a room not known whose server is live and has `rooms` the hint is `Enter read · y copy · q close` and `Enter` asks that server about the ID, with `asking about #nope…` in the bar, then opens the room to read, or says `can't open #nope: ` and why (slice M3.10j2, `docs/briefs/M3.10j2.md`; D§9.3 "Apron links"). A `#room_id`'s line is the room's title, `not joined` and the ID, or the ID, `not joined` and the title (D§9.3 "Apron links"; slice M3.10g, `docs/briefs/M3.10g.md`). It never connects, joins, or sends by itself (D§9.3). Each address the view lists that is a terminal link (D§9.3, step 4; slice M3.10l, `docs/briefs/M3.10l.md`) is one here too. The help lists it for every server, as `List the links`; while `terminal_links` is on, a note of its own, `Cmd-click or tap a web address to open it`, is wrapped under the group that lists it. | - | - |
| `p` | Open or close the image previews | D§8.10 (slice M3.12c2, `docs/briefs/M3.12c2.md`). Fetches by D§9.5's rules. In the `v` view it switches between the text and the picture, also with no preview open in the room, and opens none there (slice M3.12e1) | - | - |
| `v` | View | The picture at once, with no `p` first (D§8.10, slices M3.12e1 and M4.1e3, `docs/briefs/M4.1e3.md`), of the first file the view can show: one whose address the server no longer lists, and that the room keeps only made smaller, is left out; else (no such file, ASCII or no colors, a screen too small, a `ws://` server that is not loopback), a tap on the reactions, the menu's `Read as plain text`, and `p` there, the text: a plain overlay with the message as drawn, an Apron link with its address and not its short label (D§9.3, M3.10f), a room as `#<room_id>` and not its title (D§4.3, M3.10g), a card wrapped and without `o: link` (D§8.10), whole (a folded one too, D§8.5 "Long messages"), without mouse capture, so that the terminal's own selection works. Under it, who reacted: `🎉 bob, sam · 👀 carol`, names as D§4.3 says (M2.2d mockup). Characters that the sanitizer removed from the message's text are shown as placeholders, such as `⟨U+202E⟩` or `⟨ESC⟩` (decision 6); names, the reply quote, the cards and an `append`'s label are drawn without them. Built in slice M2.4f2 (`docs/briefs/M2.4f2.md`): no gutter or frame, from column 0, the message drawn by `render` as in the pane. The first line is the author as the pane names them (told apart from the message's reactors too, N86), then the day in the day separator's words and the time, dim: `Bob  Today 14:02`, `Yesterday 09:15`, `Wednesday 2 December 14:02`. A placeholder is in reverse video, with or without color, so that it is told from the same text typed; ASCII `<U+202E>`, `<ESC>`; an escape sequence shows its ESC as `⟨ESC⟩` and the rest as text. Who reacted comes after a blank line, the reactions in the pane's order, each reactor named as an author is (the kept name, else the `user_id`; `Name (@user_id)` when the name matches the name or the `user_id` of another of the reactors and authors), `+3 more` for those counted but not kept (N37), wrapped at `, ` and ` · `; no line without reactions. Open on a notice or tombstone too, not on an unsent or state row; it follows the message's latest snapshot, its scroll kept, and keeps its last copy once the message leaves the view. | - | - |
| `Enter` | Act on the row | On a message or notice, the message menu (below; slice M4.1e2); on a failed row or failure row, try again; on every other row, its menu (below; slice M4.1e4, `docs/briefs/M4.1e4.md`); expand a terminal embed | - | - |
| `Enter` / `d` / `e` | Retry (in a room open to read, slice M3.10i: read it again, unless an outbox row is selected, which a retry sends, joining first, slice M3.10k1, or an upload's row, failed or running, whose menu `Enter` opens, slices M4.2a7 and M4.2a3; `/refresh` reads again with no row) / discard / edit and resend | A pending row, local notice, or failure row (D§5.4, D§6.5). On a failed message, a retry sends the room's failed messages in order. After the session ended (`Closed`), a retry sends nothing and says why (D§8.5). `d` and `e` act on an unsent message (D§5.4: `e` puts its text back into the input), and `d` on a failed upload's row (D§8.7; slice M4.2a7) or a running one's, which it cancels (slice M4.2a3); `e` on your own message edits it (the row above); elsewhere they do nothing. The keys `R` and `x` went in slice M4.1e3. | - | - |
| menu, `/read` | Mark read | `Mark read past them` on a selected gap, failure, or older row, and `/read`: marks the room read, `R` at its newest loaded message, its counts and N99's edited mentions cleared (D§4.5). The key `m` went in slice M4.1e3. | - | - |
| `1`–`9` | Room by number | Local | - | - |
| `Left`, `h` | The sidebar cursor (D§8.4); under 60 columns the switcher | Local | - | - |
| `?` | Help | Local | - | - |
| `,` | Preferences (D§8.14) | Local | - | - |

- Editing is refused while the message has a live `append` or `terminal`
  embed, with the reason: `still streaming; edit when it ends` (a save that
  leaves the embed out would end the text, §4.8.5).
- **Reaction picker** (UX-16): a small popup with my recent emojis on `1`–`5`
  and a `:shortcode` search, the emoji with exactly that name first. Once
  `:` is typed, digits belong to the search (`:100:`), not to the recent
  list. A reaction that is odd text is listed in quotes, so it can't pass
  for an emoji's row. An emoji that is already in my set on this message is
  marked, and choosing it removes it (the request sends the complete set,
  §4.7).
- **OSC 52** is the only clipboard path, and the client writes it only on a
  key press (`y`, `c`, also in the member list, `Enter` or `y` in the `o` view,
  sign-in) or a menu row, a person's menu's too.
  `notify` writes the payload base64-encoded, so it cannot end the sequence, and
  refuses more than 100 KiB of text: `y` says `too large to copy; press v`
  (`Enter, then Read as plain text` in place of `press v` where `v` would show
  the picture; `too large to copy` on a row where `v` does not open: the `y`
  row), `Copy link to message` and the copy of a person's ID `too large to
  copy`, and the `o` view `too large to copy; select it here`.
  It may not arrive: tmux needs `set-clipboard`, and rex is to be checked in
  M3 (decision 7). So the view overlay always exists as the fallback, but for
  the link a menu row or `c` copies, which is not shown, and a person's ID
  (slice M4.4a2, `docs/briefs/M4.4a2.md`, B15), which the list shows only as
  far as it fits.
- **The `o` view** draws each URL from column 0 on rows of its own, with no
  frame, gutter, or prefix, and with mouse capture off, so that a drag gets
  exactly the URL, and a web address there is a terminal link where D§9.3,
  step 4, allows it (slice M3.10l, `docs/briefs/M3.10l.md`). A URL that holds
  characters a shell acts on (`$`, a backtick, `(`, `)`, `;`, `&`, `|`,
  quotes, `<`, `>`, a backslash, `!`) gets the line `contains shell
  characters: paste it into a browser, not a shell`. One that can't be
  opened, and any on the host `link.apron.chat`, which may hold a sign-in
  token, gets `contains shell characters: don't paste it into a shell`,
  whether or not a browser is on this machine (V-S-7; built in slice M3.10a2,
  `docs/briefs/M3.10a2.md`).
  A web address is printable ASCII, so what is drawn is what is copied. One
  that is no web address can hold characters that a terminal without mode
  2027 would get as a stand-in (D§9.1): flags, joined emoji and some letters
  of scripts such as Hindi or Thai among them. There their non-ASCII bytes
  are percent-encoded when the view opens, and that string is drawn, copied,
  measured against the 100 KiB and checked for shell characters. Its other
  characters stay as sent, and so does all of it with the mode; the mode
  reported while the view is open changes nothing in the list. An Apron link
  that is read has `Apron link` and where it leads in place of the host, and
  `Enter` on it goes to its room, with the hint `Enter go · y copy · q
  close`, when you are in it (slice M3.10a3, `docs/briefs/M3.10a3.md`). On one
  to a known room not joined, on a server that is live and has `rooms`, or to
  the room open to read in view, the hint is `Enter read · y copy · q close`
  and `Enter` opens the room to read, or reads it again (slice M3.10j1,
  `docs/briefs/M3.10j1.md`). On one to a room not known, on such a server, it
  asks the server about the ID and opens the room at the answer (slice
  M3.10j2, `docs/briefs/M3.10j2.md`). Any other link it copies, and says why
  (the `o` row above; D§9.3 "Apron links").
  Right above the status bar one row, dim and one cell in, says what `Enter`
  does on the selected link, at every size the view is drawn at (D§8.1) and
  whatever the bar shows, except a question, which `Enter` then answers: the
  row is blank until it is answered. Its words are `Enter goes to the room`
  (one you are in, or the one open to read in view), `Enter opens it to read`
  (also during the ask about a room and the server's wait), `Enter opens it in
  a browser` or `Enter copies it`. They follow what is true now, as the hint
  does; the list has the rows above
  (`docs/briefs/fix-links-enter-clue.md`).
- `g`/`G` differ only by case. A phone keyboard that capitalizes by itself
  would turn `g` into `G`, which acts only on rows where it means something;
  no key retries or moves by a capital since slice M4.1e3. The M1 hand check
  notes whether rex's phone keyboard capitalizes.

### 8.7 Input and commands

How commands are named, take arguments and answer: D§8.15.

`/` in selection mode or the sidebar cursor opens the command line over the
draft (D§8.2; slice M4.1a2, `docs/briefs/M4.1a2.md`). A command typed there
is the same line as in the input, with its words and `Enter`; `/leave`,
`/invite` and `/remove` run from it take only their own text away, so the
room's draft and reply stay, and a late failure goes to the draft set aside,
never into the line. The input's hint is `Esc messages · Ctrl+O rooms · /
commands` while the input is empty (a narrow bar drops the mouse's hint
first, then `/ commands`), but without `/ commands` while someone in the room
in view is typing, whose name it could shorten or push out.

Which session states refuse a write, a request or a retry is one table in
`internal/ui/gate.go`, which each write, request and retry listed here asks
before it starts: a write (a message, a command, `/nick`, a room write,
mark-read, the save of an edit, `y` at the delete's confirm, Enter in the
move's picker, a digit or the search's Enter in the reaction picker, Enter in a
thread's title, which `t` asks for before it opens the title) is queued while
connecting or reconnecting and refused when ended, signed out or not connected;
a request never queued (`/status`, `/mute`, the `s` and `m` menus, pause, the
`/` command list, the rooms-not-joined listing, `/upload` at its Enter and at
its `y`) is sent only when live; a retry (`Enter` or the menu on a failed row,
and `/refresh` in a room open to read, slices M4.1e1 and M4.1e4) asks in every
state with a session except ended and signed out. `y` at the question before a
join (slice M3.10k3, `docs/briefs/M3.10k3.md`; D§5.4) reads the same session
states again: ended or signed out refuses it, and in a room still open to read
so does every state but live; a message then asks the table too, as it is
queued. The words of each refusal stay with its row below. Not in the table,
each deciding for itself: `/join`'s lookup of a name (it asks for the listing
outside Live by its own rules, in its row below), `Ctrl+T` and `/reconnect`
(Backoff only), `/members` (its row below), the sign-in (`Enter` on a
signed-out row, `/add-server`) and
the loads of a page (D§6.4: a session ends `Closed` only before its first
sign-in, when it has no room in view, so no page can be asked of it).

How a lost, ended or replaced session, or a change of its account, ends ten
waits of the UI is one list in `internal/ui/sessionwaits.go`: for each wait
(the `/join` lines, the follow of a `/join` or a create, the create checks, the
command list, the status and mute asks, the sign-in's follow, the holds for a
late command answer, N145, the member list, D§8.9, the ask about a room not
known, D§9.3, and the look
at the file of an `/upload`, D§8.7) it says what each cause does, `kept`
included: the look is kept by each, and what changed is looked at when it would
ask. Other events end some of them too, in steps of their own, such as a server
frame without `rooms` (the join's follow and the ask about a room) or a first
room list with no room (the sign-in's); that file's header names them. What
else such a change ends is not in the list: a sign-out or another account also
drops the server's panes (`pane.go`), and `states.go` clears the `retrying`
mark of a failure row.

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| `Enter` sends | `message {room_id, body:{text, format:"markdown", mentions?}, reply_to?}` (§3.5.1). Through the outbox (D§5.4). Confirmed by the result's `message_id`; shown when the broadcast arrives. Signed out, or a session that ended (`Closed`): `<server> is not signed in: nothing sent`, the draft kept and not saved; offline or before the first sign-in it is queued. | - | - |
| Newline | `Ctrl+J`; extras in D§8.3 | - | - |
| `/...` | `command` with the text as typed, slash included, plus `room_id`, `reply_to`, `mentions` as arguments (§4.1); M3.1b2 sends `room_id`, M3.3a1 the `mentions` the line names (§8.8), M3.4a1 sends `reply_to` bare when the draft is a reply (`docs/briefs/M3.4a1.md`, B11). Through the outbox, in its room's queue (D§5.4; slice M3.1b2). | `command` | Status bar: `this server has no commands (// sends it as a message)`, nothing sent, the draft kept and not saved. Never sent as a message. A line with another `/` in its first word is never sent, whatever the server takes (N116; "Attaching a file", below). Its end is one entry of the server's log, with the answer under it (D§8.13; slice M3.1b4, brief docs/briefs/M3.1b4.md). With `command`, signed out or a session that ended (`Closed`): `<server> is not signed in: nothing sent`, the draft kept and not saved. |
| `//...` | A `message` whose text starts with one `/` (§4.1), with `Enter sends`'s gates (signed out or closed: `<server> is not signed in: nothing sent`) | - | - |
| Empty text | Not sent (§3.5.1: `invalid_params`) | - | - |
| Outgoing text | Bidirectional controls are removed from what the user sends as well (decision 6; D§9.1) | - | - |
| Errors | D§8.5 local notices | - | - |

Commands handled locally (§4.1 "Clients MAY handle a command themselves"):

| Typed | Request | Capability | Without it |
|---|---|---|---|
| `/join <name>` | `room_join {room_id}` (§4.2.2) for a room of the current server (the view's; with no room in view, the first server), through the outbox, in that room's queue (D§5.4; slice M3.1d3, brief docs/briefs/M3.1d3.md, B1-B11). The name is the rest of the line, spaces at either end dropped and one leading `#` dropped; none, with no room in view, says `/join takes a room name`, the draft kept and not saved; none in a joined room says `already in #ops`; none in a room open to read (slice M3.10i, `docs/briefs/M3.10i.md`) joins that room by its ID, as does its ID or title, with no lookup, and a second `/join` of it while the first waits queues nothing. The gates, first match wins: the frame is known to lack `rooms`: sent as a `command`, as typed, or without `command` too `<server> has no rooms`; no name; no server, `no server to send to: nothing sent`; signed out or a session that ended before any sign-in (`Closed`, B12), `<server> is not signed in: nothing sent`; then the lookup: among the joined rooms and threads, by `room_id` exactly, then by the name the sidebar shows (case, a leading `#` or lock ignored): one match moves the view to it as the switcher does (after a wait for the listing, only while that line's open still waits: an edit or a move since leaves the view, slice M3.1d4, B11; under an overlay, a popup or a status-bar question the bar says it at once and the move waits for that to close, unread until then, and ends when the room leaves first; an answer that puts a paste in the draft is an edit; fix-join-before-live-listing, F5), `already in #ops` dim, the line saved and nothing sent; then among the known rooms and threads not joined (D§4.3), by `room_id` exactly: it is queued, also when another listed room has that ID as its title, and no listing is asked for (slice M3.10d, `docs/briefs/M3.10d.md`, B15); then in the last listing of the rooms not joined (§3 `NotJoined`), by `room_id`, then by title (case and a leading `#` ignored; a room with no title matches by its ID only): one match is queued; two or more at either step say `#general matches 2 rooms: use the room_id`, the draft kept. With no match the listing is asked for once per line (`looking for #ops…` while it waits, the line staying in the input), and the name is looked up again with the gates checked again (a frame without `rooms` or a sign-out that ended the wait counts, from the snapshot's `Lost`, and says `<server> has no rooms` even on a server with `command`, sending nothing): no match and a valid `room_id` (no space or control character) is queued as typed and the server answers it; a name that is no valid `room_id` says `no room #no such on <server>; Ctrl+O lists the others` (only this text gets the hint, slice M3.1d5, B12), the draft kept (the listing may be partial without saying so, N153, B14). Typed while the connection is up but not live (`AwaitServer`, `SigningIn`, `Listing`: the bar's `connecting`, `signing in`, `syncing`), only a match among the joined rooms, or the room open to read (joined with no lookup, above), acts at once (N44; fix-join-before-live-listing): with none, whatever the known rooms or the last listing have, the line asks nothing and waits for Live with `looking for #ops…`, and `Enter` again does the same; at Live it looks up again in this order, with one ask for all such lines (a connection that ends meanwhile looks the name up in this order in what is kept, the gates first, and a match ends the line as one at Live does; with none it ends as an ask lost to the connection does, a sign-out or a `Closed` session with the signed-out text, a sign-in or a user notification (§3.3.3) as another account with `you are signed in as another account now`, queuing nothing; `Idle`, `Connecting` and `Backoff` keep the ask and its `not connected`; fix-join-leave-signed-out). Enter again on a line that waits waits with it, or, when the lookup finds the name by then (before Live, among the joined rooms only), acts on it at once and ends the wait; a sign-out or a `Closed` session ends the lines that wait with the signed-out text, and a new session drops them and the listing kept. When the listing could not be had, a valid `room_id` is queued as typed and any other name says `could not look up #ops on <server>: <reason>` (`not connected`, `no answer`, `the answer was not understood`, `the connection ended before it answered`, `the request could not be sent`, or the server's error; a wait that another `user_id` ended says `you are signed in as another account now` and queues nothing, a valid `room_id` included (B13)): a listing that waits already is waited for, with no second ask. When a join is queued after a wait, the line goes to the history of the room it was typed in, and that room's draft clears only if it still holds the line. Queued: the bar says `joining #ops…`, it counts in `N unsent`, quitting asks about it, and it has no row in any room. The room joins the sidebar with its `room_update joined` (§4.2.3), and it opens (slice M3.1d4, brief docs/briefs/M3.1d4.md): the follow starts at `Enter` on the line, so it covers `looking for #ops…` too, and the room opens once it is a row of its server's sidebar, however it got there (its `room_update`, a room list after a reconnect, a row there already at the answer; a thread's ID opens its thread row), moving the view as the switcher does, keeping the mode, as the user's choice (`active_room`; read once its newest message is drawn), with no text. An edit of the draft (typed or deleted text, a recalled line, a send; the `/join` line's own clearing is none) or a move to another room (the switcher, the number keys, next and previous, the sidebar, a `/join` that ends in `already in` another room, when it moves the view) ends the follow, and the room stays as it is; scrolling, selection mode, help, the switcher or the sidebar cursor left without a move, and a move to the room in view do not. Under an overlay, a popup or a status-bar question the open waits for it to close. The newest `/join` opens. The follow lasts across a reconnect before the join is written; after the join's answer, with no row yet, it waits with no time limit, and the connection ending ends it (a relist on a connection that stays up does not; a row there at the disconnect keeps it, unless the room list after the reconnect lacks the row); a sign-out, a session that ends, another account, a frame without `rooms`, the join's error, an outbox failure and a discarded entry end it too, each with its own text only. On the join's end the bar says nothing while the follow lasts (the `joining #ops…` goes); when it ended first the bar says `joined #ops`, dim, for 10 s or until the next key; the server's error or a third `retry_after` shows the box of a refusal (D§5.4), the client's own error `could not join #ops: <message>` as a warning; another failure of the outbox's kinds says `/join #ops failed: <words>; it is in the input history` (one written before a reconnect whose frame lacks `rooms`: `failed: this server has no rooms now; it may have joined already`, N146), and the entry leaves the outbox. A stall (no answer 30 s after the write, the server heard since, D§5.4) ends it the same way, with `: dropped, no reply in 30 s; the server may still do it` in place of ` failed: <words>`. | `rooms` | Sent as `command` if the server has `command`, else `<server> has no rooms` |
| `/create <title>`, `/create-private <title>` | `room_set {title}` (§4.2.4) creating a top-level room on the current server (the view's; with no room in view, the first server), through the outbox, in a queue of its own that waits behind no room's posts (D§5.4; slice M3.2a2, brief docs/briefs/M3.2a2.md, B1 to B12; D§8.15), `/create-private` with `private: true`. The title is the rest of the line, spaces at either end dropped, then one leading `#` dropped, sent as typed after `sanitize.Outgoing`; no check for a room of that title already. Also with a thread in view the room is top-level. The gates, first match wins, as `/join`'s: the frame is known to lack `rooms`: sent as a `command`, as typed, or without `command` too `<server> has no rooms`, the draft kept; a line break inside, `/create takes one line`; no title (none, or `#` alone), the synopsis `/create <title>` (`/create-private <title>`) as a warning, the draft kept and not saved; no server, `no server to send to: nothing sent`; signed out or a session that ended before any sign-in, `<server> is not signed in: nothing sent`. Otherwise queued, also offline or before the first server frame, the line saved and the draft cleared; a frame over the limit says `not sent: <error>`, the draft kept. Queued: the bar says `creating #ops…`, it counts in `N unsent`, quitting asks about it, and it has no row in any room. The new room opens through `/join`'s follow (D§8.7, slice M3.1d4), which both share, the newest line's replacing the one before: the room is known at the create's result (`room_id`), and it opens once it is a row of the server's sidebar (one already, when `room_update joined` came first), moving the view as the switcher does and keeping the mode, with no text; an edit, a move, a sign-out and the other ends of `/join`'s follow end it, and after the result, with no row yet, it waits while the connection lasts. The end, for 10 s or until the next key: opened, no text; the follow ended first (before or after the result; a newer line replacing it says its own text instead), or a result with no valid `room_id`, `created #ops`, dim; the server's error or a third `retry_after` shows the box of a refusal (D§5.4), which for `unsupported`, never retried, says `<server> has no private rooms: nothing created` (`/create-private`) or `<server> cannot create rooms: nothing created` (`/create`); the client's own error of a frame without `rooms` (N146) says `could not create #ops: <server> has no rooms`, a warning; another failure of the outbox's kinds `/create #ops failed: <words>; it is in the input history` (a lost reply says `it may have been created already` first, so that at 80 columns the bar shows it after a short name before it cuts the line: `/create #ops failed: it may have been created already: <reason>; …`; one written before a reconnect to a server without `rooms` says it last, `this server has no rooms now; it may have been created already`, N146), the entry leaving the outbox. A stall (no answer 30 s after the write, the server heard since, D§5.4) ends it the same way, with `: dropped, no reply in 30 s; the server may still do it` in place of ` failed: <words>`. The private-room check (N124; spec 4.2.4): once the result came, a `/create-private` room whose sidebar row lacks `private: true` is not opened, and the bar warns `#ops was created public on <server>; not opened: open it and /leave`; nothing leaves the room, and posting in it is not blocked. The check runs after an edit or a move too, and ends with no text on a disconnect, a sign-out, a session that ends or another account. | `rooms` | Sent as `command` if the server has `command`, else `<server> has no rooms` |
| `/rename <title>`, `/topic [text]` | `room_set {room_id, title}` or `{room_id, description}` (§4.2.4), only the field the command sets, for the room or thread in view on its server (a thread is a room), through the outbox, in that room's queue behind its unsent posts, with no row (D§5.4; slice M3.2a3, brief docs/briefs/M3.2a3.md, B1 to B14; D§8.15). `/rename`'s title is the rest of the line, spaces at either end dropped, then one leading `#` dropped, after `sanitize.Outgoing`; `/topic`'s text is the rest of the line, spaces at either end dropped, no `#` dropped, and none clears (`description` `""`). The gates, first match wins, as `/leave`'s and `/create`'s: the frame is known to lack `rooms` and has `command` or may: sent as a `command`, as typed (N116); a line break inside, `/rename takes one line` (`/topic takes one line`); the frame is known to lack `rooms` and `command`: `<server> has no rooms`, the draft kept (N116); `/rename` without a title, the synopsis `/rename <title>` as a warning, the draft kept and not saved; no room in view, `no room to rename` (`no room to change the topic of`); signed out, or a session that ended before any sign-in, `<server> is not signed in: nothing sent`; a frame known to say an `apron` below 10 (none counts as below, N158), `<server> is too old to rename rooms: nothing sent` (`… to change topics …`), never sent as a `command`; the value the room holds already (compared exactly with the client's record, N142), `#ops already has that name; nothing sent` (`already has that topic`, `already has no topic`), dim, nothing queued, the line saved and the draft cleared. The check runs only while the server is live and its room list came on this connection (the records the outbox's own check trusts); otherwise the line is queued and that check decides when its turn comes (B6). While an earlier change of the same field of the same room waits, a new line is queued behind it with no check, as `/nick`'s. Otherwise queued, also offline or before the first server frame, the line saved and the draft cleared; a frame over the limit says `not sent: <error>`, the draft kept. Queued: the bar says `renaming #ops…`, `setting the topic of #ops…` or `clearing the topic of #ops…` (the room's name as the sidebar draws it when the line ran), it counts in `N unsent`, quitting asks about it, and it has no row in any room. The end, for 10 s or until the next key, dim: `renamed #ops to #incidents` (the new name as the sidebar draws the room with the new title: its lock kept, a thread's full name), `set the topic of #ops to pager rota`, `cleared the topic of #ops (was: pager rota)` (the description the room held when the line ran); a change whose room held it at its turn, the `already` words again. The text typed and the old description are cut to 40 cells ending in `…`, the old one read from a bounded prefix and through `sanitize.Line`. The server's error or a third `retry_after` shows the box of a refusal (D§5.4), which for `unsupported`, never retried, says `<server> cannot rename rooms` (`<server> cannot change topics`). The client's own errors, warnings: `could not rename #ops: <server> has no rooms` (`could not set the topic of #ops: …`, `could not clear the topic of #ops: …`) for a frame without `rooms` (N146), and `… : <server> is too old to rename rooms` (`… to change topics`, N158). Another failure of the outbox's kinds `/rename #incidents failed: <words>; it is in the input history` (`/topic pager rota failed: …`, `/topic failed: …` for a clear; a lost reply says `it may have changed already` first, `/rename #incidents failed: it may have changed already: <reason>; …`, but not one too late to send again after a drop, whose check did not find exactly that value in the room's record, or had no record to read, as for a room no longer joined (D§5.4): it keeps `may not have been sent: <reason>`; a write that lacked `rooms` on a frame that has it says `<server> is too old for that now; it may have changed already`), the entry leaving the outbox. A stall (no answer 30 s after the write, the server heard since, D§5.4) ends it the same way, with `: dropped, no reply in 30 s; the server may still do it` in place of ` failed: <words>`. The description is shown nowhere else. | `rooms` | Sent as `command` if the server has `command`, else `<server> has no rooms` |
| `/invite @user`, `/remove @user` | `room_join {room_id, user_id}` and `room_leave {room_id, user_id}` (§4.2.2) for the room or thread in view on its server (a thread is a room), through the outbox, in that room's queue behind its unsent posts, with no row (D§5.4; slice M3.2a4, brief docs/briefs/M3.2a4.md, B1 to B13; D§8.15). The argument is the rest of the line, spaces at either end dropped, then one leading `@` dropped, looked up as D§8.15 says (slice M3.2a5): the person found, else a valid ID (`proto.ValidOpaqueID`) sent as typed. The gates, first match wins: the frame is known to lack `rooms` and has `command` or may: sent as a `command`, as typed (N116); a line break inside, `/invite takes one line` (`/remove takes one line`); the frame is known to lack `rooms` and `command`: `<server> has no rooms`; no argument (or `@` alone), the synopsis `/invite @user` (`/remove @user`) as a warning, the draft kept and not saved; no room in view, `no room to add people to` (`no room to remove people from`); signed out, or a session that ended before any sign-in, `<server> is not signed in: nothing sent`; a frame known to say an `apron` below 7 (none counts as below, N158), `<server> is too old to add people to rooms: nothing sent` (`… to remove people from rooms …`), never sent as a `command`; no one found and not a valid ID, `no one here is called @Bob Smith`, a warning, the draft kept (the lookup comes after the gates above it); `/remove` of yourself, by ID or by name (the person's ID equals your `user_id` on that server), `/leave leaves the room`, a warning, nothing sent (`/invite` of yourself is sent, and the server answers). Nothing is checked against the members the client holds. A person found by a name, whose `user_id` is not exactly the argument (one that differs only by case is another), is asked about first, in public and private rooms and threads, and `y` queues (D§8.15, Questions); no other line asks. Otherwise queued, also offline or before the first server frame, the line saved and the draft cleared; a frame over the limit says `not sent: <error>`, the draft kept. `/invite` typed in full, then Enter, runs this command where the server lists a longer name that starts with it (`/invite-device`); it does not complete to that name. Queued: the bar says `adding carol to #ops…` (`removing carol from #ops…`; the room's name as the sidebar draws it when the line ran, the person as D§8.15 names them, the name cut to 40 cells ending in `…` and any `(@user_id)` after it kept, or the ID as typed without `@`, cut to 40 cells the same way, read from a bounded prefix and through `sanitize.Line`), it counts in `N unsent`, quitting asks about it, and it has no row in any room. The end, for 10 s or until the next key: `added carol to #ops` (`removed carol from #ops`), dim; the server's error or a third `retry_after` shows the box of a refusal (D§5.4), which for `unsupported`, never retried, says `<server> cannot add people to rooms` (`… cannot remove people from rooms`, N126); the client's own errors say `could not add carol to #ops: <server> has no rooms` (`could not remove carol from #ops: …`, N146) and `… : <server> is too old to add people to rooms` (`… to remove people from rooms`, N158), warnings. Another failure of the outbox's kinds `/invite @carol failed: <words>; it is in the input history` (`/remove @carol failed: …`; the argument as typed, cut as above, the ID when no note is held; a lost reply says `it may have been added already` (`removed already`) first, `/invite @carol failed: it may have been added already: <reason>; …`; a write that lacked `rooms` on a frame that has it says `<server> is too old for that now; it may have been added already`), the entry leaving the outbox. A stall (no answer 30 s after the write, the server heard since, D§5.4) ends it the same way, with `: dropped, no reply in 30 s; the server may still do it` in place of ` failed: <words>`. A membership change is drawn nowhere in the pane (docs/BACKLOG.md). | `rooms` | Sent as `command` if the server has `command`, else `<server> has no rooms` |
| `/leave` | `room_leave {room_id}` (§4.2.2) for the room or thread in view (a thread leaves only itself), through the outbox, in that room's queue behind its unsent posts (D§5.4; slice M3.1d2, brief docs/briefs/M3.1d2.md, B1-B9). It takes nothing after it: `/leave takes nothing after it`, the draft kept and not saved. The gates, first match wins: the frame is known to lack `rooms`: sent as a `command`, as typed, or without `command` too `<server> has no rooms`; words after it; no room in view, `no room to leave`; signed out, or a session that ended before any sign-in (`Closed`), as `/join`'s gate counts it, `<server> is not signed in: nothing sent` (also for the `y` of a private room's question still open when the session signs out, which stays open); a private room or a thread of one asks `leave 🔒 ada, bob? you can only come back if a member adds you y/N` (short: `leave 🔒 ada, bob? y/N`): `y` queues it, any other key (`Esc` and `Ctrl+C` too) says `nothing sent` and keeps the draft; `y` after a sign-in as another account (the server's `user_id` changed while it asked) sends nothing and says `nothing sent: you are signed in as another account now`; otherwise it is queued. Offline or before the first server frame it is queued as a post is. Queued: the line is saved, the draft cleared, no row; the bar says `leaving #ops…`, it counts in `N unsent`, and quitting asks about it. The room goes from the sidebar only with its `room_update left` (§4.2.3), and the view then moves as it does for any room that leaves (the first row becomes current). On its end the bar says `left #ops`, dim, for 10 s or until the next key; the server's error or a third `retry_after` shows the box of a refusal (D§5.4), the client's own error `could not leave #ops: <message>` as a warning; another failure of the outbox's kinds says `/leave #ops failed: <words>; it is in the input history` (one written before a reconnect whose frame lacks `rooms`: `failed: this server has no rooms now; it may have left already`, N146), and the entry leaves the outbox. A stall (no answer 30 s after the write, the server heard since, D§5.4) ends it the same way, with `: dropped, no reply in 30 s; the server may still do it` in place of ` failed: <words>`. The name is the room's as the sidebar draws it, taken when the line ran. | `rooms` | Sent as `command` if the server has `command`, else `<server> has no rooms` |
| `/nick <name>` | `me {name}` (§3.3.2), through the outbox, in a queue of its own that waits behind no room's posts or commands (D§5.4; slice M3.1b3, brief docs/briefs/M3.1b3.md, B1). The name is the rest of the line, trimmed, with bidi controls removed. Saved to the input history, the draft cleared; no row and no echo: the status bar says `› /nick Ada` while it waits, it counts in `N unsent`, and quitting asks about it. On its result the `you` it carries is applied (your name changes everywhere) and the bar says `<server>: your name is <name>.` with the name that came back, sanitized (B3); the server's error or a third `retry_after` shows the box of a refusal (D§5.4), the client's own error says `› /nick Ada — <message>` as a warning, nothing back in the input; another failure of the kinds of a command with no room says `/nick Ada failed: <words>; it is in the input history`, and the entry leaves the outbox. A stall (no answer 30 s after the write, the server heard since, D§5.4) ends it the same way, with `: dropped, no reply in 30 s; the server may still do it` in place of ` failed: <words>`. With no name: `/nick <name>`, nothing sent, the draft kept (B2). Your name already the one typed, exactly (N142): `your name on <server> is already <name>; nothing sent`, the line saved (B4), but a name over 4 092 bytes is always sent, since the one held may be cut (N142, N203); while an earlier name write waits it is queued behind it instead, and the check decides when its turn comes, so the newest `/nick` wins. Signed out, or a session that ended (`Closed`): `<server> is not signed in: nothing sent`, the draft kept; offline or before the first sign-in it is queued as a post is (B5). | - | - |
| `/status <value>` | `me {status}`, on the `s` menu's path: `online`, `dnd`, `invisible` or `none`, in any case, and only what the server takes (§4.5.1). Words as the menu's (`setting your status on <server>…`); a value not taken: `<server> does not take Do not disturb: nothing sent.`; the status in effect: `<server>: already Online; nothing sent.`, the line saved; anything else: `/status online, dnd, invisible or none` (only what the server takes), the draft kept (slice M3.1b3, B6). | `status` | Known to lack `status` in its `server` frame: sent as a `command` as typed, with its line breaks (slice M3.1b2's rule); without `command` too: `<server> has no status.`, the draft kept (B10). Not live: `<server> is not connected: nothing sent.`, never queued (D§5.4's exceptions). |
| `/thread <title>` | `room_set {parent_room_id, title}` (§4.2.4): a thread of the room in view on its server, through the outbox, in the parent's queue behind its unsent posts, and written when the connection is live (D§5.4; slice M3.7a1, brief docs/briefs/M3.7a1.md, B1 to B12; D§8.15). The title is the rest of the line, spaces at either end dropped, sent as typed after `sanitize.Outgoing`; a leading `#` stays; no check for a thread of that title already. The parent: the room in view when it has none; with a thread in view its parent room, so the new thread is its sibling (N80), going up past a thread of a thread to the first room with no parent, stopping at a parent not held (not joined), whose ID is sent for the server to judge, and where the parents make a cycle the direct parent of the thread in view. `private: true` is sent when the room in view, or any held room on the way up to the parent, is private; else `private` is left out and the server gives the parent's value (spec 4.2.4). The gates, first match wins, as `/rename`'s: the frame is known to lack `rooms` and has `command` or may: sent as a `command`, as typed, line breaks too (N116); a line break inside, `/thread takes one line`; the frame is known to lack both: `<server> has no rooms`; no title, or one that draws as nothing in a thread's name (only lock or muted marks, or only invisible characters), the synopsis `/thread <title>` as a warning, the draft kept and not saved; no server or no room in view, `no room to start a thread in`, a warning, the draft kept; signed out or a session that ended before any sign-in, `<server> is not signed in: nothing sent`. Otherwise queued, also offline, the line saved and the draft cleared; a refusal by `CreateRoom` says `not sent: <error>`, the draft kept. Queued, it is `/create`'s: the bar says `creating <name>…`, it counts in `N unsent`, quitting asks about it, and it has a row only while it waits (D§5.4, "Where it shows"); it also waits while the parent is recovering or its failed post is not dealt with, and holds the posts typed in the parent after it. `<name>` is the thread's as the sidebar's full name draws it, `#general › Deploy`, or `🔒 ops › Deploy` under a private room, without a lock on the thread itself; a parent not held shows its ID; where the whole passes 64 cells the parent's part is cut first, with `…`, to 24 cells at the least, so the title still shows, in the sidebar's full name too (D§8.4; a hostile room title of very many bytes can still hide it: D§9.10). The thread opens through `/join`'s follow (D§8.7, slice M3.1d4), and ends as `/create`'s does: opened, no text; the follow ended first, or a result with no valid `room_id`, `created <name>`; the server's error, its parent's join refused or unanswered, or a third `retry_after` shows the box of a refusal (D§5.4); the client's own error of a frame without `rooms` says `could not create <name>: <server> has no rooms`; another failure of the outbox's kinds `/thread <title> failed: <words>; it is in the input history`, the title cut to 40 cells ending in `…`, as `/rename`'s (a lost reply says `it may have been created already: <reason>`, as `/create`'s, last too on a server without `rooms`); for `unsupported`, never retried, the box says `<server> cannot create threads: nothing created`, or when `private: true` was sent `<server> cannot create a private thread here: nothing created`. A thread asked for as private whose row lacks `private: true` is not opened and warns `<name> was created public on <server>; not opened: open it and /leave`, as `/create-private`'s (N124); one asked for without `private` opens whatever its row says. | `rooms` | Sent as `command` if the server has `command`, else `<server> has no rooms` |
| `/mute [time]`, `/unmute` | `status {room_id, mute}` (§4.5.3) for the room or thread in view, on the `m` menu's path (slice M3.1b3, B7-B9): `muting #general on <server>…`. The time is a positive whole number of seconds (`90`) or of hours and minutes (`30m`, `2h`, `1h30m`); none mutes until unmuted; anything else says `/mute [30m, 2h or seconds]`, the draft kept. In a thread muted with its room (N104) `/unmute` unmutes the room, and `/mute` says `<thread> is muted with <room>: /unmute unmutes the room`, nothing sent. `/unmute` of a room that is not muted says `<room> is not muted; nothing sent`, the line saved. With no room in the pane: `no room here: p in Preferences pauses every server`. | `status` | As `/status` (B10). A request of the same kind that waits: `<server>: asking…`, nothing sent, the draft kept and not saved (B11). |
| `/members` | Local: opens the member list of the room or thread in view (D§8.9; slice M4.4a3, brief docs/briefs/M4.4a3.md, B1, B2), joined or open to read, also while the server connects or waits to. Saved to the input history, the draft cleared. With anything after it, `/members takes nothing after it`; with no session or signed out, the signed-out words; with no room in view, `no room here`: the draft is kept each time. | - | **Never sent as a `command`**, whatever the server's capabilities (N116); a server's own `/members` cannot be reached from the input; `//members` sends a message. |
| `/set return cr\|lf` | Local; every other `/set` line goes to the server as a `command` (N116; slice M3.1b2, B12). Its usage warning is `/set return cr\|lf`. | - | - |
| `/keys` | Local: opens the help overlay (D§8.2; slice M3.1b2, B11). Saved to the input history, the draft cleared. With anything after it, `/keys takes nothing after it`, the draft kept. | - | **Never sent as a `command`**: so a server's own `/keys` cannot be reached from the input; `//keys` sends a message. |
| `/log` | Local: opens the server panel on the current room's server, else the first, as `F3` does (D§8.13; slice M3.10b, brief docs/briefs/M3.10b.md, B8 to B10). Saved to the input history, the draft cleared; `Esc` goes back to the input. With anything after it, `/log takes nothing after it`, the draft kept. | - | **Never sent as a `command`**, whatever the server's capabilities (N116): so a server's own `/log` cannot be reached from the input; `//log` sends a message. `/server` stays the server's (D§8.15). |
| `/quit` | Local: what `Ctrl+C` does, with its question when entries wait (D§5.4; slice M3.1b2, B11) or a file is being written (D§8.7; slice M4.2a4). Saved, the draft cleared. With anything after it, `/quit takes nothing after it`, the draft kept. | - | **Never sent as a `command`**, as `/keys`. |
| `/mouse` | Local: mouse capture off or on until apron-tui quits, with a notice (D§8.1; slice M2.4g, brief docs/briefs/M2.4g.md) | - | **Never sent as a `command`**, now or after M3 (N116): so a server's own `/mouse` cannot be reached from the input; `//mouse` sends a message. It is saved to the input history, the draft cleared. With anything after it, it says `/mouse takes nothing after it`, the draft kept. |
| `/reconnect` | Local: what `Ctrl+T` does, every server that waits to reconnect connects at once (D§5.5; slice M2.4d, brief docs/briefs/M2.4d.md) | - | **Never sent as a `command`**, now or after M3: so a server's own `/reconnect` cannot be reached from the input; `//reconnect` sends a message. When no server waits to reconnect it says `no server is waiting to reconnect`, the draft kept and not saved; when one does it runs, saved to the input history, the draft cleared, with no notice (the status bar's state changes). With anything after it, it says `/reconnect takes nothing after it`, the draft kept. `Ctrl+T` says nothing when no server waits. On the welcome screen the input takes an address, so there `/reconnect` is one. |
| `/refresh` | Local: reads the room in view again where it is open to read, also from the room list (D§6.4; slice M4.1e1, brief docs/briefs/M4.1e1.md) | - | **Never sent as a `command`** (N116), in any room or state: so a server's own `/refresh` cannot be reached from the input; `//refresh` sends a message. When a read is asked or already runs, the line is saved to the input history and cleared, a reply open in the input staying; where the read is refused (the server asked to wait, can't show the room, too many asks wait, not signed in) it stays. In a joined room, on a server's own row and with no room it says `only in a room not joined`; with anything after it, `/refresh takes nothing after it`. |
| `/read`, `/read all` | Local: mark the current room read, or every room of its server (D§4.5; slice M2.4b) | - | **Never sent as a `command`**, now or after M3: so a server's own `/read` cannot be reached from the input, as for `/add-server`; `//read` sends a message. Any other line whose first word is `/read` says `/read or /read all`, the draft kept. |
| `/add-server <address>` | Local: the sign-in to a server, from inside the UI (D§7.1; slice M2.3f) | - | **Never sent as a `command`**, now or after M3: so a server's own `/add-server` cannot be reached from the input, as for `/upload`; `//add-server` sends a message. |
| `/notify test` | Local: sends one test notification with the banner and the bell, where they are on, after 5 s (D§8.11; slice M4.5b). Saved to the input history, the draft cleared. `/notify` alone or with any other words says `/notify test`, the draft kept; but while the `/` list is open on its row, `Enter` runs the test, also after `/notify` alone (D§8.3). | - | **Never sent as a `command`** (N116); `//notify` sends a message. |
| `/prefs` | Local: opens the Preferences, as `F2` does (D§8.14; slice M4.1a1, brief docs/briefs/M4.1a1.md, B14). Saved to the input history, the draft cleared; `Esc` goes back to the input. With anything after it, `/prefs takes nothing after it`, the draft kept. Works in a room open to read; in an edit or a thread's title the line is text. | - | **Never sent as a `command`** (N116); `//prefs` sends a message. |
| `/upload <path> [caption]` | `message` with `embeds: [{kind: "upload", title}]`, then a `PUT` of the file to `write_url` (§4.8.3, §4.8.4). Below. | `embed:upload` | Local notice `this server doesn't take files`. **Never sent as a `command`**: that would send a local path to the server. So a server's own `/upload` cannot be reached from the input (§4.1: which commands exist is server policy); `//upload` sends a message. |
| `/help` | With `command`: sent to the server, which knows its commands; under the server's answer, or its error, the client adds one local line, `apron-tui keys: /keys (or Esc, then ?)` (slice M3.1b2, B10). With words after it (`/help kick`) it goes as typed, without the line. Without `command`, or when the current server has no session (signed out, or closed) or its capabilities are not known yet (no `server` frame in this run): the local help overlay, saved and the draft cleared, nothing queued (agreed by the user, 2026-12-16). With words after it, `/help` goes the way of any command (signed out or closed: `<server> is not signed in: nothing sent`; before the `server` frame: queued, B8), and only without `command` says `/help takes nothing after it`, the draft kept. | - | - |

The commands the client runs itself in this table, so far `/read`,
`/set return`, `/mouse`, `/reconnect`, `/refresh`, `/add-server`, `/keys`,
`/quit`, `/log`,
`/notify`, `/prefs`, `/nick`, `/upload`, `/members`, and `/status`, `/mute` and
`/unmute` unless the server's
frame is known to lack `status` and the server has `command` (B10),
and `/leave`, `/join`, `/create`, `/create-private`, `/rename`,
`/topic`, `/invite`, `/remove` and `/thread` unless the frame is known
to lack `rooms` and
the server has `command` (slice M3.1d2, B2; slice M3.1d3, B3; slice
M3.2a2, B2; slice M3.2a3, B3; slice M3.2a4, B2; slice M3.7a1, B4),
(and `/help` without `command`,
a session or a known `server` frame), are one line each: a
draft that starts with one and has a line break inside (`\n`, U+2028 or
U+2029) says `<name> takes one line`, nothing runs, and the draft is
kept and not saved to the history; line breaks and spaces at the end do
not count (slice M3.1b1, brief docs/briefs/M3.1b1.md). A line sent to
the server as a `command` is not checked this way: it keeps its line
breaks, and loses only the spaces and line breaks at its end (slice
M3.1b2, B4; N144). `/log` is local from slice M3.10b and opens the server panel
(D§8.13); it is never sent, `/log` with anything after it says `/log takes
nothing after it` and keeps the draft, and `//log` sends a message
(`/server` stays the server's, D§8.15;
`/leave` is local from slice M3.1d2, `/join` from slice M3.1d3,
`/create` and `/create-private` from slice M3.2a2, `/rename` and
`/topic` from slice M3.2a3, `/invite` and `/remove` from slice
M3.2a4, `/thread` from slice M3.7a1, `/upload` from slice M4.2a4).
`/notify` is local from slice M4.5b (`docs/briefs/M4.5b.md`): `/notify
test` runs the test (D§8.11), `/notify` alone or with other words, the `/`
list closed, says `/notify test` and keeps the draft, and it is never sent; one
with a line break inside says `/notify takes one line`, as any local command.
The help lists the commands that run here (B15): `/help` is among them, though
on a server with `command` it goes to the server, which lists its own.

**Commands from a server.** The tables above are for what the user
types. A command that comes from a server, as a button of an `actions` embed
(C.3), never runs a client-side command (such as `/add-server`, `/set return`,
`/read`, `/reconnect`, `/refresh`, `/mouse`, `/log` or `/upload`): it goes to
the server as a `command` request, where it reaches the server's own command of
that name. One that matches a spec request (`/join`, `/leave`, ...) still goes
as that request (C.3, §4.1). Since slice M4.6a an `actions` embed is a card
without buttons, and its `commands` are not read (D§8.10); the rule applies
once there are buttons (slice M2.3f, NOTES N116).

**Sending a file** (`/upload`). Slice M4.2a1 (`docs/briefs/M4.2a1.md`) built
what is below the screen: the open and its checks (step 1), the type and the
server's limits, the result's `write_url` (step 4) and the write (step 5).
Slice M4.2a2 (`docs/briefs/M4.2a2.md`) built, in the session, steps 3 to 6
below the screen: the message with the open file, which stays open while it is
in the outbox; the server's `embed:upload` and limits looked at again before
each write, except one sent again with an unanswered `id` (D§5.4, "A post with
a file"); the write, which goes on when the connection drops and stops when
the session ends; and how much is sent and how it ended. Slice M4.2a3
(`docs/briefs/M4.2a3.md`) built the cancel of step 6. Of step 4 the
`write_origins` are M5's; what becomes of the message after a failed write,
steps 7 and 9, is slice M4.2a8 (`docs/briefs/M4.2a8.md`). Slice M4.2a4
(`docs/briefs/M4.2a4.md`) built the screen's part: the command, the look at the
file off the UI's loop, the question (steps 1 to 3), what a failed write says
in the status bar (the progress row of step 6 is slice M4.2a6's, a failure's
row slice M4.2a7's) and the question at quit. The
file must be on the machine that runs apron-tui: under rex the phone or the
Mac is often another machine. Rex copies a file dropped on its window to that
machine and pastes the path of the copy, so such a path works; a path of the
other machine does not. A path that is not found says so, with the host name:
`not found on pi5: /Users/ada/shot.png (the file must be on this machine)`.

1. `<path>` is the first word after the command, read as a shell reads it:
   `'…'` literal, `"…"` all but `\"` and `\\`, and outside quotes `\` takes
   the next character; quotes may start and end inside the word. The rest of
   the line, without spaces at its ends, is the caption. A line without a path,
   with an open quote or with a trailing `\` says so and stays, as does a line
   break. It runs only while the server is connected (in every other state it
   says why, and nothing is opened), and only with `embed:upload`. The path is
   taken relative to the directory apron-tui started in; a
   leading `~/`, or `~` alone, is the home directory, and `~name` is not
   expanded. Where the start directory is not known, a
   relative path is refused. `Tab` completes it (slice M4.2a5,
   `docs/briefs/M4.2a5.md`; D§8.8, "The path of `/upload`"). The file is
   **opened once**, before anything else, without blocking and without taking a
   terminal (`O_NONBLOCK|O_NOCTTY`: a FIFO cannot hang the open, and a tty
   path cannot become `send`'s controlling terminal). The checks that
   decide are made on what was opened:
   - `fstat` on the open descriptor: it must be a regular file (no
     directory, device, or FIFO: reading `/dev/zero` never ends). The size
     in step 2 comes from it. An empty file is taken, a symlink is followed,
     and there is no size limit of our own. A file whose size is given as 0
     but that has a first byte, as files in `/proc` do, is refused
     (`can't open <path>: the system doesn't give its size`): it would be
     sent empty.
   - The file must not be one of apron-tui's own, which hold the account
     token: the descriptor's device and inode must not be those of any
     file under the state or config directories (D§6.2), at any depth,
     listed after the open, and its path, as resolved
     (`filepath.EvalSymlinks`) or as read from the descriptor, must not be
     under one of them. Either refuses. This also covers a symlink, `..`, a
     symlinked parent directory, and a hard link. The directories themselves
     may be symlinks, and a symlink inside counts as what it points to.
   - Where that cannot be told, the file is refused: a directory or an entry
     there that cannot be read, or more than 10,000 entries. An entry gone
     by the time it is looked at is passed over, as is a missing config or
     state directory and a loop of symlinks. The refusal is no fault of the
     file, so it names the folder at fault
     (`docs/briefs/fix-upload-large-state-folder.md`):
     `can't send any file: too many files in <folder> (limit 10,000)`, where
     `<folder>` is the config or state directory under which more entries
     were counted, or `can't send any file: can't read <folder>: <the
     system's words>`, where it is the folder that can't be opened, listed
     or looked into, the symlink whose target can't be looked at, or the
     entry that can't be looked at for a reason of its own (a dead mount).
     The home directory at its start is `~`. A narrow status bar says
     `too many in <folder>` or `can't read <folder>`. A caller that names no
     config or state directory, or an empty one, is refused with `can't
     tell if <path> is one of apron-tui's own files`.
   - The name in step 2 is read from the descriptor (`/proc/self/fd/N` on
     Linux, `F_GETPATH` on macOS), so the question names what was opened.
     Where it cannot be read, or no longer leads to the opened file, the
     file is refused (`<path> changed while it was opened`).
   - The same descriptor is what step 5 reads, so a file swapped for
     another after the question (in `/tmp`, say) is not what gets sent.
   - A server reached by `ws://` from another machine takes no file: as
     the write is built now it could not go (D§9.5), so the session refuses
     the message of step 3 and nothing is posted (slice M4.2a2). It takes none
     also with an `https` origin listed in `write_origins`, which M5 brings
     (the user, 2026-12-30).
   - The server's limits (`ext:media` `upload`) refuse a file whose type no
     pattern matches, or one over the deciding `max_bytes`, before the
     message of step 3 is sent, so nothing is posted for it; a file of no
     known type is refused only by `*/*` or an empty `upload` (N105, N106).
2. The status bar asks first, every time, as the upload publishes the file
   to the room: `send shot.png (2.1 MB) to #general? y/N` (on a server without
   rooms, the server's name). The default is no, and any key but `y` is one,
   after the half second of D§8.2 (`Ctrl+C` at once). When
   the file opened is not at the path typed (a symlink), the question names
   it too:
   `send shot.png (→ /home/ada/pics/a.png, 2.1 MB) to #general? y/N`. In a room
   open to read it asks `join #ops and send shot.png (2.1 MB)? y/N`; where a
   join is on its way, the plain question, and a join that failed by the `y`
   asks the join's. Sizes are by thousands, with one decimal from MB up. A
   narrow bar cuts the names, never the size or `y/N`, but one too narrow for
   4 cells of each name cuts the question at its end. The limits, the type
   and the size are looked at as soon as the file is open, and with the
   connection, the account and the room again at the `y`. The question opens
   only with the input on top and nothing over it; a change of the line or of
   the room before it ends the look and closes the file.
3. The request goes through the outbox (D§5.4) as one `message`, built as
   `Enter` builds one (D§8.7): `text` is the caption (may be empty: text
   with an embed is valid, §3.5.1), with `format: "markdown"` and the
   caption's `mentions`, and a bare `reply_to` when a reply is pending (`r`);
   `embeds` is one `upload` with `title` the base name of the file, through
   `sanitize.Outgoing`. The full path is never sent.
4. The result's `embeds` gives `write_url`. Its origin is checked as `pipe`
   checks it (D§9.7); until M5, which brings `write_origins` and the notice
   that names an origin and how to allow it (D§8.12), the server's own origin
   only. Refused: nothing is written, the server drops the embed when its write
   does not start in time (§4.8.3), and what is left of the message follows
   step 9.
5. The file is the body of one `PUT` (D§9.5), with `Content-Length` from the
   file's size and `Content-Type` as N105 says. A file that changes size while
   it is read fails the write, before its last bytes are given to the
   connection. Reading is streamed: the file is never held in memory.
   Connecting may take 30 s; after that the write fails when for 2 minutes
   neither a byte was taken nor an answer came, and the reason of a refusal may
   take 10 s to read. The system holds at most about 512 KiB that the other
   side has not got (up to twice that on Linux), so the 2 minutes do not end
   a write whose last bytes are still on their way over a slow line, as long
   as the line carries more than about 5 KiB/s (about 10 KiB/s where Linux
   holds twice as much). A read of the file that hangs (a
   network mount), or the look at its size before the write connects, holds up
   neither a cancel nor the 2 minutes, after which the write fails with `the
   file could not be read`. An answer counts whenever it comes, a 2xx before
   the whole file is sent too (N206).
6. While it runs, a row shows `↑ shot.png  1.2 of 2.1 MB`. It runs in the
   background: rooms can be switched. The progress row is slice M4.2a6
   (`docs/briefs/M4.2a6.md`): a row of its own, shown once the write has run
   for a second, under the message with the card, or where the message is not
   loaded at the room's bottom among the unsent ones; with all bytes out it
   reads `↑ shot.png  2.1 MB, waiting for the server…`, and it goes when the
   write ends. Each file of a message has such a row, one that waits its turn
   too (slice M4.2b3, "Several files in one message"). The cancel is slice
   M4.2a3 (`docs/briefs/M4.2a3.md`, the user, 2026-12-30): the selection
   stops on the progress row as on a failure's, and `d` on it, or `Cancel
   upload` in its menu (with `Copy text`), cancels without asking.
   The client sends nothing for it but the end of its request
   (§4.8.3, N109). The row reads `cancelling…` until the write has ended, then
   goes, with no failure row, and the status bar says `shot.png cancelled`
   (`…, but the server may have it already` where the whole file had been
   taken and no answer came; `…; may be sent` in a bar too narrow for that), or
   `shot.png was sent before the cancel` where the 2xx came first
   (`shot.png sent before the cancel` in a bar too narrow for that). The
   message stays as the server leaves it where it has text; one left with no
   text and no file is deleted (step 9). A write that fails leaves the failure
   row (slice M4.2a7, `docs/briefs/M4.2a7.md`, the user, 2026-12-29 and 30):
   `shot.png was not sent: <reason>`, or `may not have been sent: no answer
   from the server` when none came, red, where the progress row stood (under
   the message, else at the room's bottom; in the server's first room, naming
   the room, once the room is gone), in the UI's memory only, until `d`
   discards it without a question, a `Try again` posts its file anew (step 8),
   the server shows the file after all (step 7), the user signs in as another,
   a new session cannot take the old outbox over (a failed `Adopt`) or
   apron-tui ends. The selection takes it; `d`, `Enter` (the menu: `Try
   again`, step 8, `Copy text`, `Discard`), a second tap, `c` and `y` act on
   it, and no other key does. The status bar counts it in `1 failed` and says
   the failure only when the row's first line is not on screen, when the
   session's end stopped the write, or when the write's end closed the quit
   question; several said together are `2 uploads failed; the last: …`,
   counting those alone (a narrow bar cuts the names first). Quitting with a
   write running asks `quit and stop 1 upload? y/N`, with unsent messages
   `quit, drop 2 unsent and stop 1 upload? y/N` (slice M4.2a4).
   The connection can drop and come back meanwhile: the `PUT` is a separate
   HTTP request and goes on.
7. **The server's word** (slice M4.2a8, `docs/briefs/M4.2a8.md`). A write
   ends as its `PUT` does: no row waits for the server after a failure or a
   cancel, and there is none for an unknown outcome (the user, 2026-12-30). The
   session follows every write that ended with anything but a 2xx, cancelled or
   not, in the store's current snapshot of the message (the highest `log_id`,
   §2.3), by its `message_id` (a message can move, §4.4) and by the embed's
   `embed_id` (§4.8.2; without one, the message's one `upload` embed, and of
   several nothing is concluded). Where the embed has a `url`, the file came:
   a failure row for it goes, and the status bar says `shot.png was sent after
   all`, as a cancel's words are said (§4.8.3 does not order the snapshot and
   the `PUT`'s answer). Where the snapshot shows it already as the end is
   told, no row comes (after a cancel, `shot.png was sent before the cancel`).
   Where the embed is gone, the server took the card away (§4.8.3, N109); the
   row stays. A member that cannot be read never says that the embed is gone.
   A snapshot is read once for each new `log_id`, and, with several files in
   the message, again for a file that failed since. Not followed: a write with a
   2xx, one whose result gave no usable `message_id`, and a message already
   deleted. The server's plain-text reason is shown sanitized and never the
   URL (D§9.6).
8. A retry of the `message` request after a dropped connection keeps its
   `id` (§1.2, D§5.4). An entry that became `failed` because its retry
   expired (D§5.4; not one with an error result, which was not run, nor
   after an identity change) may still have been run by the server: its
   row adds `may have been sent`, and a retry sends it again with the same `id`,
   as D§5.4 does for a creating write. A result without `write_url` (N18): a
   failure row, and the server drops the embed in time (§4.8.3). `pipe`'s
   delete-and-post-again (D§8.12) is not used for a retry: it would leave a
   tombstone and notify the mentioned users a second time.
   **Trying a failed upload again** (slice M4.2a9, `docs/briefs/M4.2a9.md`;
   the user, 2026-12-29 and 30). `Try again` is the first row of the failure
   row's menu (`Try again as @<id>` where your user ID is not the one the file
   was sent as, and then an `Enter` held from opening the menu does not choose
   it). It goes only to the room or thread the message was sent to; where that
   is gone, or `/upload` would refuse, it says why and opens nothing. Else it
   opens the file anew from the path as first typed, off the UI's loop, with
   the checks of step 1, and asks as `/upload` does, or, after a write with no
   answer and after one that the session's end stopped with the whole file
   taken, `shot.png may already be sent; send it again? y/N`. The question
   opens only with the messages on top; leaving the room or going back to the
   input ends the look. There is one look at a time, `/upload`'s among them;
   an attached file's runs beside it (slice M4.2b1).
   At the `y`, once the outbox took the post, the failure row goes and the file
   is posted as a new message: no text, no mentions, the first one's
   `reply_to`, also where the caption stayed in the first one. A file that came
   after all before the `y` ends the look and closes the question, and for half
   a second the keys and taps meant for it do nothing, as after a menu that
   closed by itself (D§8.6), nor does `Ctrl+C`; after the `y`, the status bar
   says `the first shot.png was sent after all`, and nothing is cancelled or
   deleted.
9. **What is left behind** (slice M4.2a8, `docs/briefs/M4.2a8.md`; the
   user, 2026-12-30). A message with no text (white space is text) and
   nothing in its embeds but this upload, without a `url`, is deleted by
   itself (`message {message_id, room_id, reply_to?, deleted: true}` with the
   bare `reply_to` of the latest snapshot, as `d` sends it, D§8.6; N106):
   once its snapshot lacks the upload, or at once where the write never
   started (no usable address, no connection, or an end before the request's
   headers were out). For one with a caption nothing is sent: the server
   takes the file's card away (§4.8.3). No save that removes or adds an embed
   is sent. It is asked for once, while connected as the user who sent the
   file, with the message's room joined (on a server without `rooms`, any),
   that room's recovery not failed and the snapshot known to be current. In a
   room that recovered on this connection it is where it lies in the newest
   segment (D§4.4), so with no gap after it: one that came live and then lies
   before a gap, as after a second recovery that stopped at its page cap, is
   not. In a room that is not recovered, as on a server without `history`, it
   is where it came live on this connection and no room record's
   `latest_log_id` lies past it; a room record that only renames the room
   holds the deletion back there too. What came live before a room stopped
   being tracked, as every room does when the server's frame loses `history`,
   counts no more: what the room had missed is then forgotten (D§6.3). Until
   the snapshot is current it waits, and no room is joined for it. Where the
   server's frame has no `edit` then, the message stays. While the message is
   being edited it waits, and once an edit of it was saved in this run, or a
   deletion of yours asked for, it is never deleted by itself. At its turn to
   be written it is looked at again, and how its entry ends is D§5.4's.

**Several files in one message** (slice M4.2b2, `docs/briefs/M4.2b2.md`,
which has the tables of its states). Built in the session, below the screen,
and on screen by slice M4.2b3 (`docs/briefs/M4.2b3.md`, below): `/upload` and
`Try again` send one, and attached files go together (slice M4.2b5, below). A
message carries at most 10 files, and a file's place is its number in it, from
0.

- **Addresses.** The result's `upload` embeds are the files', in order
  (§4.8.3, "in request order"). Where there are not as many as files, or two
  of them have the same `write_url`, every file fails with no address and
  nothing is dialed, so that no file lands under another's name (N18); else
  one without a `write_url` fails alone. Addresses are compared by path and
  query: a server that maps two different paths to one file can't be told. A
  message with one file takes the first address.
- **Order.** The files are written one after another: the first at the
  result, the next when the one before it has ended, however it ended. One
  minute after the result all that still wait start, in order: aprond drops
  a file whose write has not started 5 minutes after the post. Separate
  messages' writes run side by side.
- **Cancel.** It ends one file, a waiting one too, which then never starts.
  The others go on. Once the session holds the message as deleted, its
  waiting files end as cancelled ones do; a running one goes on.
- **The server's word** (step 7) is per file, by its `embed_id`. Where that
  is missing or is shared by two of the result's uploads, or where the count
  of addresses differs or two are the same, nothing is concluded about the
  file (N204).
- **The cleanup** (step 9) is for the message as a whole: it is deleted once,
  when it has no text and nothing in its embeds but these uploads, none with
  a `url`, none of its files waits or is being written, and each is gone from
  the snapshot or its write never started. One file that ended with a 2xx, or
  that was shown to have come, keeps it for good. Only an embed known by its
  `embed_id` counts as one of these uploads: any other keeps the message
  while it is there. At its turn the deletion is looked at again by the same
  rule.
- **On screen** (slice M4.2b3, `docs/briefs/M4.2b3.md`, which has the table of
  a row's states). Every file that is written or waits has a row of its own,
  from a second after the message's result, all of them at once; one that has
  ended and is not told yet gets none, and a message whose files are all done
  by then shows none. A waiting file's row reads `↑ b.png  waiting its turn`,
  or `waiting` where the name would get fewer than 8 cells and is longer; a
  file that starts says how much is sent on the same row, at once, and keeps
  the waiting words until its bytes were read. The rows of a message stand in
  the order of its files, waiting, running and failed mixed, so that a row
  that turns red stays where it is; where the message's room has gone, the
  running and waiting files have no row and the red ones stand in the server's
  first room. `d` or `Cancel upload` on a waiting file's row cancels that file
  alone. The selection is a file's row: rows that go above it leave it, and
  its menu open. Each failed file has its own red row, with its own `d`, and
  one that came after all takes its own. `Try again` sends the file of its row
  alone, from that file's path, as a new message without the caption, and `the
  first b.png was sent after all` is said of that file only. The unsent row,
  and a sent one that waits for the room to reload, lists every file, and a
  copy takes them all. Where the server's limits refuse one of several files,
  the words name the first that does not fit: `failed: b.png: too large for
  the server now, at most 1.0 MB`, `failed: b.png: the server doesn't take
  this type of file now`.

**Attaching a file** (slice M4.2b1, `docs/briefs/M4.2b1.md`, which has the
rules of each case and the tables of its states). A bracketed paste, or a
burst read as one (D§8.3), that is only the path of a file attaches that file
to the message being written; `Enter` sends the two in one message. The rest
of the send, its row, its write and its failures are `/upload`'s.

- The paste counts when, without the spaces and line breaks at its ends, it
  is one line of at most 8 KiB, starts with `~/` or with `/` and has another
  `/` before its first space (a quote before it is passed over). It is read
  as `/upload` reads a path and must be one word; where it is not, or that
  file is not found, the line is tried once more as it stands, since Finder
  copies a path without quoting its spaces.
- It goes in as text at once, with nothing opened, in an edit, a thread's
  title, the command line or a draft that is a command, where there is no room
  to send to, on a server that takes no files, is reached by an insecure
  address or has not said what it takes. In `MESSAGES` and `ROOMS` the bar says
  `not attached: go back to the input first`. A command, here and in the rules
  below, is a draft that starts with one `/` and does not look like a path (the
  last rule): such a line is ordinary text for attaching since slice M4.2b5.
- The file is opened once, off the UI's loop, with step 1's checks, and that
  open file is the one sent; of a converted HEIC photo it is the JPEG made of
  it ("A HEIC photo", below). What is no file to send goes in as text, with
  `/upload`'s words for a refusal other than a path not found or not a
  regular file. A PNG, JPEG, GIF or WebP by its name's ending and its first
  bytes, and a converted HEIC photo, the file itself no symlink, attaches at
  once; any other asks `attach report.pdf (2.1 MB)? y/N`, or for a HEIC photo
  that can't be converted the question below, and a no puts the path in.
- The result waits until the input is on top with the draft in it (and the
  editor's text is back). Leaving the room, or signing in as another user,
  ends the look: `shot.png was not attached`.
- One row right above the input, under the reply's bar, shows
  `▤ shot.png (2.1 MB)  ⌫ takes it off` (in ASCII `Backspace` stands for `⌫`,
  here and in the bar); the hint goes first, then the name is cut. Where it
  and the bar would leave the pane no row, it takes the bar's place. It
  belongs to the room's draft, as the reply does.
  `Backspace` or `Ctrl+H` at the start of the text takes it off, but not
  within 300 ms of the last one, so that a held key stops there: the bar says
  `press ⌫ again to take the file off` (during a look, which it ends in the same
  way, `press ⌫ again to stop attaching`). `Ctrl+Z` before any change of the
  text, in the same visit to the room, puts the path there instead, but never
  in a command. Another user's sign-in closes it, and the
  bar says so, with the count where several drafts had one; so does each new
  connection of a guest without a token (D§5.7). A new `user_id` of the same
  account does not. The file of a pane with no room, on a server without
  `rooms`, waits there while another server's room is in view.
- `Enter` sends the text as the caption, with its mentions, the reply and the
  file, and does not ask; in a room open to read it asks `/upload`'s join
  question. A file whose size changed is not sent (`Stat` off the loop,
  waited for 100 ms at most). `e` on an unsent message made so puts the text
  back and looks at the file again from its path; one that can't be attached
  puts its path after that text, a word of its own, and the bar keeps the words
  that the message may have been posted. Where nothing can be opened (no files
  taken, an insecure address, the message's room gone), the message has no text
  and the draft is a command, `e` is refused and the message stays.
- A line that starts with one `/` and has another `/` in its first word (a
  space after a `\` does not end it, as in `/My\ Files/shot.png`) is never run
  or sent as a `command`, however it got there (N116; the user, 2026-12-30). It
  stays, with any file, and the bar says `that looks like a path: nothing sent;
  another / in front sends it as a message`, on the command line (D§8.2) and in
  a narrow bar `a path: nothing sent` alone. `/photo.png` and
  `/My Files/a.png` (a plain space) are still commands. The line is
  looked at in one place, before anything else about the command
  (`looksLikePath`).

**Several files attached** (slice M4.2b5, `docs/briefs/M4.2b5.md`, which has
the rules of each case and the tables of its states). What is said above of one
file holds for each.

- A paste of one line whose words, read as `/upload` reads a path, are two or
  more and each start as one path does names several files; where any is not
  found, the line is tried once more as one path. Their opening is one look,
  one file after another, off the UI's loop; a paste made meanwhile waits
  behind it and is opened at its turn, unless the server takes no files by
  then. A message takes 10 files: a paste that would pass that, counting those
  attached, looked at and waiting, goes in as text with nothing opened. Where
  one of a paste's files can't be sent, none attaches.
- The files that are no pictures have one question, which names them; the HEIC
  photos that can't be converted have another, after it. Nothing attaches until
  both have a `y`.
- The last three files have a row each, under a line with the number of the
  others and the size of all. The rows and that line take at most 4 rows from a
  height of 16, 3 from 12, 2 from 8 and 1 under that, and fewer while the pane
  would have under 3, never under 1. One row for several files reads `▤ c.png
  (2.1 MB) and 2 more, 6.3 MB in all`.
- `Enter` posts one message with the files in order. Where a file has no row it
  asks first, and in a room open to read its join question is that one
  question. All sizes are asked for side by side in the one wait of 100 ms; one
  file over the limits or changed stops the message.
- `Backspace` takes off the last file, and `Ctrl+Z` those of the last paste;
  while a paste is looked at or waits, either ends the newest one.
- `e` opens each file again from its own path. Those that can be sent attach;
  the paths of the others, and of those a question's no left, go in the text.
  Where the input was filled meanwhile and has no room for them, the bar says
  that instead.
- A line that looks like a path (N116, above) is ordinary text for attaching: a
  paste attaches over it, and a path that goes into the text stands apart, at
  the end of the text where the cursor is at the line's start or inside its
  first word, which it would part into a command. Between the two `/` that
  start a message it goes to the end too. A path stands apart as well where its
  paste waited, where another's text went in during its look, and where the
  paste would pass 10 with files attached, looked at or waiting; with the
  cursor at the start of the text it then goes to the end.
- Attached files and looks that one change of account ends are said in one
  notice with their count together, and so are those of a draft that moves to a
  room which has files.
- In a window too narrow for their words the question about files that are no
  pictures and the one before a send drop some, and keep the count, the size
  and `y/N` in view (the user, 2027-01-01). Where `and 9 more` leaves the first
  name under 4 cells (under about 34 cells in all), the first says the count as
  `+9`, and where that does not fit either it goes without `attach`:
  `notes-0.txt +9 (40 B)? y/N`. Where 4 cells of the room's name do not fit,
  the question before a send goes without it: `send 10 files (12.3 MB)? y/N`,
  and with a join `join and send 10 files (12.3 MB)? y/N`, then `join, send 10
  files …`, `join+send 10 files …` and last `join+send 10 (12.3 MB)? y/N`.

The mockup (`docs/mockups/m4.1-input.html`, decision 7) was changed by the user
on 2026-12-31: the last three files show, not the first three, and one question
names the files that are no pictures.

**A HEIC photo** (slice M4.2b4, `docs/briefs/M4.2b4.md`, which has the rules
of each case and the table of its states). A photo attached by a paste, or sent
by `/upload` or `Try again`, goes as a JPEG, made by a tool the machine already
has; apron-tui holds no HEVC code. It is a file whose name ends in `.heic` or
`.heif` and whose first bytes are an `ftyp` box naming `heic`, `heix`, `heim`
or `heis`.

- The conversion is a stage of the look at the file, off the UI's loop, and
  what ends the look stops it, as does the end of apron-tui. The bar says
  `converting IMG_1.HEIC…` until the look has its result, but not beside an
  open question, nor, once the first words are gone, over the countdown or the
  result of `/notify test` (D§8.11); the words said as the look starts, or at
  `Enter`, stand as any notice does, and come back after it, or after another,
  only while the server shown is live, so that a lost connection's state shows.
- macOS runs `/usr/bin/sips`; Linux, WSL too, `heif-dec`, else
  `heif-convert`, from an absolute folder of `PATH`. It runs without a shell
  on a copy of the open file, in a folder of mode 0700 that is its working
  folder, with `PATH`, `HOME`, `TMPDIR` (that folder) and `LC_ALL=C` alone.
  One runs at a time, within the limits of D§4.6.
- Of the tool's JPEG only the frame, the tables, the scans, the restart
  interval, an ICC profile and an Adobe segment are kept, so no date, place
  or camera goes. From `sips`, which leaves the pixels as they lie, the Exif
  turn mark is put back, alone.
- The JPEG is opened and the folder removed; that open file is the one sent,
  named as the photo with `.jpg`. It is a picture, shown with `from HEIC, `
  before its size in the row above the input and in the questions.
- Where it can't be converted, a question says why and offers to send the
  file as it is, details and all: `can't convert IMG_1.HEIC: <why>; attach it
  as it is? y/N`, or `…; send it as it is to #general? y/N`. In a bar too
  narrow for the names, every form still says that the file goes as it is,
  that `y` joins where it does, and that the file may be sent already where
  it may. The one exception: the last form for a try that may be sent and joins
  needs 35 columns, and is cut at its end under that. Where the server's
  limits don't take it as it is, the bar says so and nothing asks.

Images pasted from a clipboard cannot be sent: a terminal pastes text only.

### 8.8 Completion and mentions

| Trigger | Source | Capability | Fallback |
|---|---|---|---|
| `/` | Local commands plus `ext:command_list` `commands[]` (name, hint, description), asked when the user first types `/` on a connection, kept for one `user_id` (ext_command_list). The local commands, the rows of the binding table that the help lists (apron-tui's own commands; `localRow` sends some of them to a server that takes them), with the help's text, are built (slice M3.1c1, `docs/briefs/M3.1c1.md`: the popup opens on `/` as the draft's first character (also in the command line of D§8.2, and `Enter` in it runs most commands that take no words, D§8.3, slice M4.1a2, `docs/briefs/M4.1a2.md`), matches the start of a name, case as typed, and shows nothing for `//`, a line break or no match); the server's commands are built (slice M3.1c4, `docs/briefs/M3.1c4.md`): asked at the first `/` word typed or opened with `Tab` on a connection, when the server is live and its frame lists both `ext:command_list` and `command` (N149); a dim `asking <server>…` row, never chosen, shows while it waits (a list with room for one row leaves it out while a command matches); the rows come after the local ones, in the server's order, each `/name hint` and its description, at most 200 of them (`+` on the edge's count when one left out matches), without the names apron-tui always runs itself (`upload` among them), `notify` and `set return`, with a server name equal to a local row's shown once, as the local row, and a name `sanitize.IdentUnchanged` refuses marked `[≈]` and never inserted; a failure (an error, no reply in 30 s, a result that is no list) leaves the local rows and logs one line; a list is kept for one `user_id` (N149) and each server keeps its own | `ext:command_list` | Local commands and `/help` |
| `@` | The room's members and kept user objects (§4.2.2, §3.3.1). Each choice shows `user_id` and name. Built (slice M3.3a2, `docs/briefs/M3.3a2.md`): titled `people`; `@` at the start of a word (not after an ASCII letter or digit, not before `&`, not inside a URL) opens it in a message, in a line sent as a `command`, in `/remove` and in the caption of an `/upload` (slice M4.2a4), not in `/invite` or a line another local row runs, and in a room open to read only in a message, an edit or the caption of an `/upload` (slices M3.10k1 and M3.10k2); one row per user `IsMember` counts for the room in view (a public thread's parent's members too; with no complete list the users its memberships name and its senders, never `~` or a leaver), not you (your own ID typed in full lists no row, so `Enter` sends), each `@user_id` and, dim, the name (left out when it equals the ID ignoring case, or when nothing visible is left of it); a row matches by the start of its ID or name shown, case ignored; the order is the ID typed in full, then IDs that start with it, then names, each in byte order, at most 200 (`1–8 of 200+`); a choice puts `@<user_id> ` in the draft and sends nothing; the rows are kept until the word, the room or the index changes. A look-alike (same `sanitize.Key` as another user the people index counts: the server's people, the senders of its rooms with no complete member list, and the members past the 50 000) is marked `[≈]` and its dim column says `looks like @<other> · <name>`, cut from its end so a narrow box keeps `looks like @<other>` whole (the ID column gives way down to 8 cells); an ID that `sanitize.IdentUnchanged` refuses, or that is no whole A.3 ID, is marked and inserts nothing (V-S-3, N148). A name that itself reads `looks like @…` is drawn as any name: the `[≈]` mark and the `@user_id` before it are what tell a look-alike (the user, 2026-12-19, after the spec review). The box, `Esc`, `Tab`, a paste and a recalled draft are as for `#` | member lists need `rooms` | Users seen as `from` in the room |
| `#` | Known rooms. Built (slice M3.1c2, `docs/briefs/M3.1c2.md`): the joined rooms and threads of the current server, in sidebar order, each `#room_id` and its name; `#` at the start of a word (not after an ASCII letter, digit or `#`, nor in the path of an `/upload`: slice M4.2a4) opens it, a row matches by the start of its ID or its name shown, case ignored, at most 200 rows (`1–8 of 200+`); a choice puts `#<room_id> ` in the draft; the `▶` starts on the room whose ID is typed in full (exactly, else with case ignored), and `Enter` sends the draft as typed only when the text after the `#` equals the chosen row's ID exactly (a match with case ignored puts the server's form); a cursor move to a `#` word, a recalled history entry and the draft of another room the view moves to do not open it, typing in it or `Tab` does. An ID that `sanitize.IdentUnchanged` refuses, or that is no whole A.3 ID, is marked `[≈]` and inserts nothing (V-S-3); the server's rooms not joined are slice d's | - | - |
| `:` | Embedded emoji shortcode table; inserts the emoji itself. Built (slice M3.1c3, `docs/briefs/M3.1c3.md`): gemoji's `db/emoji.json` at v4.1.0 (MIT, notice in `internal/ui/gemoji/LICENSE`), embedded and read once at the first `:` word, each alias its own row (1,913 names). A `:` at the start of a word (not after an ASCII letter or digit: `10:30` and `https:` open nothing; nor in the path of an `/upload`: slice M4.2a4) followed by two or more of `a-z 0-9 _ + -` opens it, titled `emoji`, and `Tab` opens it at one; once shown it stays open down to one character, and a bare `:` closes it. A row is the emoji and `:name:`; a name matches by its start or by containing the text (names only, never gemoji's tags), the name equal to the text first, then the others that start with it, then those that contain it, each in byte order, all listed (`1–8 of N`). `Enter` puts the emoji and a space in place of the `:` word and never sends, also on a name typed in full. `Esc`, the waiting of a word reached without typing, and the box's place are as for `#`; with `#` and `:` both reaching the cursor (`#:ta`, `#ops-:e`) the `#` word takes the popup while it lists a room, else the `:` word does (slice M3.1c3, `docs/briefs/M3.1c3.md`, B7); the two are one word for the popup's state, so a close by `Esc` or a choice, a list shown and a wait carry over when the rows move the popup from one to the other, and a `/` command word still comes first | - | - |

**The path of `/upload`** (slice M4.2a5, `docs/briefs/M4.2a5.md`):

| Trigger | Source | Capability | Fallback |
|---|---|---|---|
| `Tab` in the path | The files and folders of this machine whose names start with the text from the path's last `/` to the cursor, case ignored, an accented letter alike whether it is written as one character or as a letter and its accent (as on many a Mac's disk), those with a `.` first only when the text has one; also symlinks to them (all of a folder's symlinks get one second, one not told by then is listed as a file), never a pipe, device or socket. Sorted by name ignoring case, `/` after a folder's. Never opened by typing, and no folder is read before a `Tab`; in the input and on the command line, whatever the server's state, since nothing of the path is sent; not in an edit, a title, the caption or a draft with a line break. One name is filled in, only while the line, the cursor and the room are as at the newest `Tab`, nothing is over the input and no name of the folder was left unread (over 20 000: D§4.6; the edge then shows the count with a `+`, also where all rows fit); a chosen or filled folder gets `/` and is listed, a chosen file one space, and the list closes; each is one step of undo. The keys are those of the other lists; `Enter` runs the line on a file typed in full (cursor at the path's end, no quote open), else chooses. Typing narrows it, a `/` typed or deleted lists that folder, a cursor that leaves the path closes it, as do the other things that close a list, drawn or not. `~` alone and `..` become `~/` and `../` at a `Tab`. The name is written so that the line reads back as it (a `\` outside quotes, `'\''` in single quotes, `./~` for a name `~` at the start). The folder is read apart from the UI's loop, with a dim `reading <folder>…` row and no time limit; the box's edge names the folder, a long name is cut in the middle so that its end shows, and a name the input can't hold as it is (a control or direction character, a line break, a tab, bad UTF-8, or nothing that shows) is marked `[≈]` and inserts nothing. What there is nothing to list for is said in the status bar (`nothing in <folder> starts with "sh"`, `no such folder: …`, `can't read …: permission denied`). A file looked at waits for the list to close (step 3 of "Sending a file") | - | - |

Whatever a completion inserts goes through `sanitize.Ident` first (D§9.1).
That is the one function for completion, here and in D§9.1. A server's ID
goes in as the server sent it only once it is checked equal to its
`sanitize.Ident` form (below). There are two exceptions. One is `:`: an
emoji comes from apron-tui's own table, not a server, and goes in as the
table has it, since `sanitize.Ident` would change a joined emoji; a test
checks that no entry holds a control, escape or bidi character (slice
M3.1c3). The other is a path of `/upload` (slice M4.2a5): a name comes from
this machine's disk, not a server, and `sanitize.Ident` would change it, so
it goes in as it is, but a name with a character the input would not keep
is marked and goes in nowhere.

**A completion never changes an ID** (V-S-3). `sanitize.Ident` removes
invisible characters, so a server ID `ali<U+200B>ce` would be inserted as
`alice`, which is **another** user's ID, and the mention would reach the
wrong person. So a `user_id` or `room_id` is inserted only when it is equal
to its sanitized form. Otherwise the choice is shown, marked `[≈]`, but
choosing it inserts nothing and says `this ID holds characters that cannot be
typed safely; not inserted`. A look-alike ID (D§4.3) is listed with `looks
like @alice`.

Mentions (§3.5.5, A.3; decision 8):

- Completing `@user` writes `@<user_id>` into the text.
- On send, `body.mentions` of a message is the set of `user_id`s of **room
  members**, and of those picked in the member list (slice M4.4a2, below),
  whose `@<user_id>` token is in the text, whether it was completed
  or typed in full (token rule from A.3). The match is on the exact code
  points of the `user_id`, never on a collision key. A token whose `@` lies
  inside an escape sequence that the pane draws as one `␛` (D§9.1) is not
  listed (N202; an edit and a `//...` line too); one outside every sequence
  is, though its ID is also hidden in one. Text that the pane draws as written
  (not markdown, over 8 KiB, or with too many table cells: N75, N76) hides
  nothing. Nothing else in a message's text is a mention; a line sent as a
  command carries every token, one in a sequence too (N167, below).
  Built (slice M3.3a1, `docs/briefs/M3.3a1.md`): found once, at `Enter`, in
  the text as it is sent, for a message (a `//...` line too) and for a line
  that goes to the server as a `command` (spec 4.1's `/kick @bob`). A line
  sent as a `command` carries every token the rule finds, member or not
  (N167): a command notifies no one, and a server command such as aprond's
  `/webhook remove @bot` acts on the caller when no mention comes. A line a
  local row runs in the client sends none; a line a local row hands to the
  server (`localRow` gives it no row) is a command and carries them. A post
  from a server's own row (no `room_id`, the server's default room) and a
  line with no room in the pane send none (B6). A queued post or command
  keeps the list it was given. Each ID is
  listed once, in the order of its first token; with none, the field is left
  out. The token is A.3's: an `@` not preceded by an ASCII letter or digit and
  not followed by `&`, its ID the longest run of `[A-Za-z0-9_.+@:-]` shortened
  to end with a letter, a digit or `_`. A token inside a URL (a run that
  starts with `http://` or `https://`, ASCII case ignored, and ends before
  the next whitespace or `>`) is no mention; a code span or block is not
  skipped.
- **Who counts as a member** (slice M3.3a1, B1, B2): the members of the room
  in view as the client holds them (the list, then the memberships above it),
  each under the newest `user_id` of their account (so a typed old guest ID is
  not one), read from the people index (§4.3) without waiting on the session
  loop, up to a second behind. In a public thread its parent's members count
  too; in a private thread only its own. A truncated list counts only the
  members it holds. While a room has no complete member list held (a server
  without `rooms`, or a list not arrived yet), it counts the users seen as
  `from` in its held messages, never a system identity (`~...`), together
  with the members any memberships name; a complete list held, empty or not,
  replaces both and never falls back. You count like anyone else.
- **Someone picked in the member list** (slice M4.4a2, `docs/briefs/M4.4a2.md`,
  B23; §3.5.5) is mentioned whatever the index holds: the text they were
  written into keeps their `user_id`, and its token of exactly that ID is sent
  and highlighted as a member's is, by the same rules on which tokens count.
  The ID goes with the text: to a parked draft or one set aside and back, to
  the editor and back, and where an unsent text or a line that ran is joined
  to it or taken from it. `Ctrl+Z` past the pick, or past a recalled line,
  gives the text the picks it had, and `Ctrl+Y` in the same room brings back
  those its text names. They go when the text is sent or another takes its
  place. An ID typed, chosen in the `@` popup, or in a text that `e` brings
  back goes by the members above. One ID is kept for each person picked.
- **The input shows who will be pinged** (slice M3.3a1, B7): a recognized
  `@<user_id>` is highlighted as the user types, in the mention style of the
  mockup `docs/mockups/m3.3-mentions.html` (style A: cyan and bold; bold alone
  with `NO_COLOR` or without color; the same in ASCII mode). A typed `@Ada`
  that is a display name and not a `user_id` stays plain, and Tab offers the
  completion (slice M3.3a2). A token not listed because it lies in an escape
  sequence (N202) is plain; a command's tokens are all highlighted. One
  function scans the text for both the highlight and the list sent, so what
  is highlighted is what is sent; the draft is scanned once per change of the
  draft, of those picked into it, of the room in view, of the published index,
  or of whether it is an edit or markdown (an edited message's format can
  change meanwhile), and the result is kept in the input's own mention cache
  (keyed by all of these), so a draw scans nothing.
- On an edit, the same rule runs over the new text.
- Incoming highlights use only `body.mentions`.
- A token that starts with `@&` is a role (A.3). It is never matched as a
  user, never completed, and sent as plain text: this client does not expand a
  role into `body.mentions` (N21).
- How `@user_id` and `#room_id` are shown in messages: D§4.3.

### 8.9 Presence, typing, read state, members

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| Send typing | Built in slice M3.9b2 (docs/briefs/M3.9b2.md); its times and the cap: docs/briefs/fix-typing-send-limit.md. A *message draft* is the current room's draft when `Enter` would post it: not blank, no command (one `/`; `//` is none), no edit and no thread's title. Two exceptions, where nothing is sent: on a server's own row there is no message draft, also on a server without `rooms`, where `Enter` posts to the default room (N192); nor is there one in a room open to read, where `Enter` posts and joins first (slice M3.10k1). `activity {room_id, typing: 15}` at the first change of its text (a key, a tap, a paste or a completion choice), and again at the first change 12 s or more after that; no timer. `typing: 0` for a told room as soon as the draft is no longer a message draft of it (sent, cleared, made a command, set aside, or another room current); a room is told until a stop or 15 s after its last start. At most 8 of these updates, starts and stops together, all rooms of the server together, go in any 60 s (N196): a start goes only where its stop fits too (so none after 7 in the last 60 s), a held one is dropped with no timer, a told room stays told and a stop is never held back. The count is the session's: it goes on over a reconnect and for another account, and a new session starts at 0. Text that comes into the input without being written (a recalled line, a put-back or kept draft) is no change. Nothing while the chosen status is `invisible` or asked for (N191; a told room gets a stop). A change that cannot be sent is dropped, never kept: not live, no `activity`, an id-less `retry_after`, or a room not held or not joined (N182's rule); what was told is then forgotten, as at a connection's end, a new listing, another account or a failed write. Quitting sends nothing. No setting. | `activity` | Nothing sent |
| Show typing | Built in slice M3.9b1 (docs/briefs/M3.9b1.md). Incoming `activity` with `typing > 0`, **not from me** (another connection of mine echoes it): kept for that many seconds, at most 30 (D§9.8), or until a new message from that user arrives there; `0` stops (§4.6). Only for the room or thread in view, last on the left of the status bar: `Ada is typing…`, `Ada and Bob are typing…`, `4 people are typing…`, a name cut to 16 cells, the ID in place of a shared, empty or `~`, `@`, `#` name. Shared: another user of the people index (a person, or one it knows only as a sender or a member past its cap) or another typist has its collision key, as their name or their `user_id` (`NameTaken`), or one of the pane's authors, as their name or their `user_id` (`nameOwned`, as for a mention). The ID is marked `[≈]` where a mention's is, and also where the typist is not in the index and the ID looks like that of a user it holds or of the other typist (D§4.3). Where it does not fit beside the hint: `Ada typing…`, `2 typing…`, `typing…`, then nothing. The hint may be short or gone already; where any other part is shortened, cut or dropped, nothing. A shared name as the ID alone: N187. | `activity` | Not shown |
| Read cursor | D§4.5 | `activity`, and not `read_cursors: false` | Local only |
| Idle | Built in slice M3.9a (docs/briefs/M3.9a.md). After `idle_after` (5 minutes) without input: `status {idle: <seconds since last input>}`; on the next input: `status {idle: false}` (§4.5.3). The same timer ends "attended" (D§4.5); losing focus alone is not reported. A new connection starts attended: one that signs in while nobody attends (focus out, or idle) is told right after the sign-in, before the listing. One request at a time per server, the latest state; refused with `retry_after` it is sent after the wait (five refusals in a row stop it until the state changes), and another error or no answer in 30 s is not asked again. An editor or a sign-in that holds the terminal sends no new idle report, and its return is input. `tail` (M4) and `pipe` (M5) send `status {idle: 0}` after sign-in: nobody attends them. | `status` | Nothing sent |
| Member list (the screen, `/members`: slice M4.4a3, `docs/briefs/M4.4a3.md`; the cursor, taps, the wheel and `× close`, slice M4.4a6, `docs/briefs/M4.4a6.md`; the menu of a person and `c`, slice M4.4a2, `docs/briefs/M4.4a2.md`; *(planned)* the search and the tap on the room's name, M4.4a7, and removing from the menu, M4.4a8; built below them, slice M4.4a1, `docs/briefs/M4.4a1.md`: the status, roles and `seen` of others are kept (D§4.3), and both numbers of a cut list follow later joins and leaves (N35); slice M4.4a4, `docs/briefs/M4.4a4.md`: the session's list of one room's people, in order, marked and kept up to date (D§4.3); slice M4.4a5, `docs/briefs/M4.4a5.md`: the people of a room not joined, asked for once (D§4.3); the mockup `docs/mockups/m4.4-members.html`, agreed 2026-12-31) | People only, in groups by status, then by name: here now (`online`, `idle`, `dnd`), other, `offline`. Other holds an unknown value (`unknown: away`), an empty one (`no status`) and a user without a status (no word). Your own row shows your chosen status, also `invisible`, among those here now. One row for a person: name, `(@user_id)` where it fits and always for a shared name, a look-alike, a name that D§4.3 adds the ID to whoever else there is (`passesForOther`), or a system identity, then at the right `you` on your own row, in bold, which no role is, also without color, so that a role whose text is `you` does not pass for it; the roles, as written; and the status. A cursor is on one person while the list holds any, on the first until moved, and then stays with them by `user_id` (else by You) on the same row of the screen where there is room, as the list, the rows above it or the size change; a person who is gone leaves it to the one with their number (M4.4a6, B1 to B9). Known gap: another person's account that gets a new `user_id` counts as gone, as the session tells the list with the new ID alone. A tap on a person's row selects them and scrolls nothing; the wheel scrolls two rows, and the cursor stays on its person while in view, else goes to the nearest one in view, or, with none in view, to the first or last person, by the side the page is on (M4.4a6, B12, B13). `Enter`, or a tap on the selected person, opens a menu (M4.4a2, B1 to B17): `Mention in your message` writes `@<user_id> ` at the input's cursor and closes the list, the message then mentions them whatever the people index holds (B23, D§8.8), and is not there for you, a system identity, or, where the list is not a joined room's own, someone not known to be in the room; `Copy @id` copies the ID, as `c` does in the list, and leaves the list open. An `Enter` repeated within a second of the one that ran `/members`, that only brought a person into view, that chose a row of the menu or that answered a question over the list does nothing (B3); else two quick ones open the menu and mention. The first `Enter` or `c` on a cursor out of view only brings its person into view. *(M4.4a7)* `/` filters by name and ID. *(M4.4a8)* the menu removes a person (asks first, and the question never cuts the `[≈]`; not in a room you have not joined, nor where the server has no `rooms`); until then `/remove` is the way. Where the server sends no list of people, or asking for it failed, the screen shows those who wrote under the reason, and `r` asks again after a failure, not during a wait (M4.4a3, B12 to B15). In a room open to read, not joined, the people are asked for as the list opens (`room_list {room_id, members: true}`), and later changes are not followed. Members from `members` plus memberships (§4.2.2); status from kept user objects: `seen` only while `offline` (§4.5.2); roles as badges (§3.3.4). When the list is cut, by the server (`member_count`) or by the client's own limit (D§4.6), the title says `200 of 3214` and the last row how many are missing; each later join or leave moves both numbers, but a leave of someone the list did not name lowers the total alone, and a membership dropped past the limit (N37) moves neither | `rooms`; status needs `status` | Senders seen in the room; no status |
| Topic *(planned: slices M4.4b1 and M4.4b2; the same mockup)* | The room's `description` (spec 4.2) in a view of its own, opened by `/topic` with no text, which until then clears it; `/topic -delete` clears it (D§8.15). On a join that this client makes (`/join`, or a write in a room open to read), a local line under the messages says `You joined #ops · 12 people`, with at most three rows of the description under it, one in the compact layout; it does not change later | `rooms` | As the `/topic` row says: sent as a `command` if the server has `command`, else `<server> has no rooms` |

### 8.10 Embeds

| Kind | Rendering | Protocol | Capability | Fallback |
|---|---|---|---|---|
| `upload` | A file card (slice M3.12a, `docs/briefs/M3.12a.md`), after the text in place of a label, cards and an `append`'s label in the embeds' order. First row: `▤` (ASCII `[file]`), the title (`title`, else `og.title`, else `file`, the first that shows something once sanitized: `title` is optional, §4.8.4), the media type of `og.video`, else of `og.audio` (that word where it names none; §4.8.1; `og` has no size), and the hint `o: link` (the card's link to `url`, §4.8.4; slice M3.10a2 built `o`), after the `p` hint on a card with a preview (slice M3.12c2, below). The type of `og.image` is not shown: it is the preview's (a `before.png` may have a WebP thumbnail), not the file's. Which title wins, the type taken from `og` and a pending file that has `og` already: N200. Pending (no `url` that `o` would list): `uploading…` in the hint's place. The title is cut at 64 cells at any width, in the `v` view too. The row never wraps: where it does not fit, the type goes first, then `o: link` where there is a `p` hint, then the title is cut further, and the hint goes only where it would leave the title under 4 cells. A second dim row is `og.description`, indented two cells, on one line, cut; none when blank or the same as the title. A shared file with no text, or white space only, starts with its card. The `v` view draws the card without the hint, wrapped, the description at most 1024 cells. A member of the wrong type counts as missing. One-line places (the status bar and server log, a command's answer, `tail`) keep the label `upload: <title>`, and `y` copies no card. With `auto_pictures` at `off`, the default (slice M4.3a, below), nothing is fetched until you ask for the picture, by `p`, `v` or a row of the menu (slices M3.12c2 and M4.1e3, below), and then only the preview's picture, which is the file itself where `og.image.url` names it (D§9.5): `o` lists `url` to copy or open (D§8.6; built in slice M3.10a2, `docs/briefs/M3.10a2.md`). An upload that failed is not in the snapshot (§4.8.3), so nothing is drawn for it. | §4.8.4 | (incoming needs none) | - |
| `append` | `body.text` followed by the text from `GET url`, as one text in the body's format; U+0008 removes the code point before it, U+000C removes all text from `url` before it; no card (§4.8.5). Under it one dim row: `waiting for text…` without `url`, `still writing…` while it grows, `connection lost, trying again…` when the GET failed and is asked again, `the text shows here when it is finished` for a `url` that D§9.5 refuses. When the GET ends or fails, keep what is shown until the closing snapshot. At most 256 KiB is shown, the first part (D§4.6). Redrawn at most four times a second, fewer when drawing is slow; the markdown is parsed whole each time, since it is drawn up to 8 KiB only (N75), and past that only the lines after the last whole one are wrapped again, unless an edit reaches further back (S-M9). Mockup `docs/mockups/m4.6-append-embeds.html`; planned, slices M4.6b to d. | §4.8.5 | (incoming needs none) | - |
| `terminal` | `output`, or the bytes of `GET url`, through the VT emulator: a region inside **our own border**, the last rows that have text, sized as in D§8.1; `Enter` opens the expanded view (§4.8.6). Past its budget: a card `output too complex to show` (D§9.4). | §4.8.6 | (incoming needs none) | - |
| other | A card as an `upload`'s, after the text among the files' cards in the embeds' order (slice M4.6a, `docs/briefs/M4.6a.md`; mockup `docs/mockups/m4.6-append-embeds.html`), also for an embed with no kind, a kind that is no string or no plain word (ASCII letters, digits, `-` and `_`), or one that is no object: its kind's name is then `embed`, so that none reads as a host (N209). First row: `▤` (ASCII `[card]`), the title (`title`, else `og.title`, else the kind's name, the first that shows something once sanitized, cut at 64 cells; N200), then, each after two blanks, the kind's name (cut at 64 too), the host and `o: link`; the title is bold and the rest dim. A title holds no two blanks in a row, nor do stand-ins draw it with two (D§9.1); some fonts may draw as nothing a character that `sanitize.Ident` keeps, such as U+1D159, and there only the bold tells the title's end from a host. The kind's name is left out where it is the title already, and, but for `terminal` and `actions`, where `og.title` or `og.description` shows something. The host is that of an `http` or `https` `url` whose host can be read, read from the address itself as `o` shows it (ASCII, a written port, no user name), since the title is only what the server says; `terminal` and `actions` show none. `o: link` is there exactly where `o` lists a `url` (D§8.6); no word stands where there is none. Where the row is short the kind's name goes first, then the title is cut to no fewer than 4 cells, then `o: link` goes, then the host loses its port, then its name is cut at its start (`…` and its end); a title under 4 cells is never cut, and where the host has no room for `…` and one cell beside 4 cells of title, the title stands alone. A dim second row is `og.description`, else `og.site_name`, the first that shows something and does not repeat the title, cut to one row (a file's card has no `og.site_name`). The `v` view wraps the card, without the hint, the second row up to 1024 cells; where the title, the kind's name and the host don't fit in one row, the last two start a row of their own, each of its rows indented 4 cells, twice as far as the second row's: no row of the title or of the description starts there, as what draws nothing at the start of a description's row is left out. A `terminal` that waits for its writer says nothing of it (N210). One-line places keep the label `kind: title`, the kind as sent, and `y` copies no card. No media is loaded (§4.8.1), and `p` is for files alone (a tap on a card selects its message). `actions` has no buttons, and its `commands` are never read or sent (C.3). A `terminal` is drawn so until it is built. | §3.5.2 | - | - |

- **Image previews** (fetch and decode built, M3.12b; made small, fetched in
  turn and kept, M3.12c1; drawn with `p`, M3.12c2, `docs/briefs/M3.12c2.md`; a
  tap on the hint built, M3.12c3, `docs/briefs/M3.12c3.md`; mockup
  `docs/mockups/m3.12-image-previews.html`). `p` in selection mode, on a
  message or server notice with a card whose `og.image` is on the server's
  origin or one it lists (`ext:media`), fetches that preview (D§9.5) and draws
  it under the whole card, its description too, behind the gutter and two
  blank cells. The box is at most 40 columns and 12 rows, never wider than the
  room there, in the picture's shape by the terminal's cell size, at least 1
  by 1, and no larger than the picture at one of its pixels to one of the
  screen. A new width or cell size works it out again with no fetch. A message
  opens and closes them together: at most the first ten files that have a
  preview, the cards after them keeping only `o: link`; one that finishes
  uploading later is not fetched by itself (but with `auto_pictures`,
  below). Every counted card shows the same
  hint: `p: close` while any is loading or drawn (`p` closes all, failed ones
  too), else `p: try again` when one failed, else `p: preview`; with
  `auto_pictures = "show"` one of these two also stands beside an open
  picture, where another was held back or failed (slice M4.3b, below). The
  hint stands before `o: link`, and the message menu has a row for it, `Show
  picture in the room`, `Close picture in the room` or `Try the picture
  again` (D§8.6; slice M4.1e2, `docs/briefs/M4.1e2.md`). With no preview in the
  message `p` says `no preview in this message`; on a state, outbox or command
  row it does nothing.
  - **A tap on the hint** (slice M3.12c3, `docs/briefs/M3.12c3.md`). Only the
    hint's own cells count, from the `p` to the end of its words, as the
    card's row was drawn (never found by a search of its text). A tap there
    selects the message and does what `p` does, at the first tap, never as the
    `Enter` of a second one. The release acts only when its cell holds the
    same words of the same message in the same room, on whichever card;
    otherwise it does nothing. The rest of the card is tapped as before, and
    taps do nothing where D§8.1 says.
  - **The server's media addresses** (`ext:media`; built in slice M3.12d,
    `docs/briefs/M3.12d.md`). Each valid `server` frame replaces the list of
    `ext.media.origins` whole, and it holds through a dropped connection
    until the next; a session with no frame yet has none. An entry is a
    scheme, a host and at most a port, and any other is ignored alone; one
    on a loopback host counts only from a loopback server; one on `0.0.0.0`,
    `::` or the IPv4-mapped form of those or of `127.0.0.0/8` never counts;
    and `http` counts for no other host (D§9.5).
    From a `ws://` server that is not loopback nothing is fetched, whatever
    it lists. Cards follow the list at once. A preview whose address the
    list drops: a drawn one stays until it is closed (spec 3.1: what is
    shown is not removed), counts for `p` and the hint, and keeps its place
    among the first ten; a waiting or loading one is cancelled and closes
    with no words, a failed one closes; a drawn one whose picture was
    dropped from memory closes, with no request, when its turn to be fetched
    again comes. The list is looked at at the ask and again right before the
    request.
  - **The picture** (built in slice M3.12b, `docs/briefs/M3.12b.md`;
    `internal/preview`). PNG, JPEG, WebP and the first frame of a GIF, told
    apart by their first bytes, never by the `Content-Type` or `og.image.type`.
    An animated WebP can't be read. A GIF whose first frame covers only part of
    its screen gives that part alone, its pixels counted by the screen. A JPEG
    whose EXIF orientation is 2 to 8 is turned or mirrored upright (a view over
    the decoded picture, no second copy); any other value, and other formats,
    stay as stored. The pixels are those the picture's header states, checked
    before the decode, as is the memory the decode would take (D§4.6);
    `og.image`'s `width` and `height` only keep a picture's rows free with
    `show` (below), and the picture that came decides (N205). One picture is
    decoded at a time, and the decoder gets at most 512 bytes a read, none once
    the time is up or the fetch is cancelled.
  - **Small, in turn, kept** (built in slice M3.12c1,
    `docs/briefs/M3.12c1.md`; `internal/preview`, `internal/client`). A
    decoded picture is made small before the next is decoded, or for the
    view's picture (below) copied at its own size (D§4.6). The client fetches
    a server's previews one at a time, in the order asked, servers not waiting
    for each other's fetches. A fetch needs no WebSocket: it goes on while the
    session reconnects, and ends, as a cancel, with its context or with the
    session (a sign-out, a quit). The pictures kept share one limit for all
    servers (D§4.6).
  - **A failure's words** (built in M3.12b): `the server says <status>`;
    `the server sent another address` (301, 302, 303, 307, 308); `too large`
    (over a limit of D§4.6 other than the headers', also the time ending
    while the decoder still reads); `not a picture I can read` (another
    format, a broken or empty one, one without pixels); `the server's
    certificate is not valid`; `no answer` (no connection, one that ends
    early, anything not HTTP over the expected transport, headers over their
    limit, the time ending before the last byte); `the connection is not
    secure` (a `ws://` server that is not loopback). They hold nothing from
    the server but the status number. A cancel is no failure and has no
    words.
  - **How it is drawn.** apron-tui sends the terminal a picture it encoded
    itself: the sender's bytes never reach the terminal. Bubble Tea picks how,
    in every terminal, apron-tui having no rule of its own: kitty graphics
    where it finds them (rex among them), with 256 colors or more; else iTerm2
    images, sixel or half-blocks. The terminal is asked at the first `p`, `v` or
    `View picture` that opens one, or with `auto_pictures` when the first one
    starts to load by itself (slice M4.3a), or with `show` when the first rows
    are kept (slice M4.3b), once in a run (slice M4.1e3); the
    loading line stands until it answers or a second has passed, and a later
    answer still makes the picture sharp. In ASCII mode, or without colors
    (`NO_COLOR`, or a terminal with none), no card has a `p` hint, nothing is
    fetched, `v` shows the text, and `p` says `no preview: this terminal can't
    show one` in the status bar; turning ASCII mode on closes every preview.
  - **What is fetched.** Only an open preview that is in view (with
    `auto_pictures`, below, others too), one ask at each server at a time, the
    topmost first. One that leaves the view before its
    turn no longer waits, and does again when back; a fetch that has started
    goes on. A popup over the pane changes nothing; the reaction picker makes
    the pane shorter; in another room, or with the terminal too small, none is
    in view. While it waits or loads a dim `loading the preview…` stands in
    its place; a failure is one line, `no preview: ` and the words, that stays
    until `p`, never retried by scrolling.
  - **Downloaded by themselves** (slice M4.3a, `docs/briefs/M4.3a.md`; mockup
    `docs/mockups/m4.3-pictures.html`). `auto_pictures` is `off` by default;
    with `download`, the counted pictures of a joined room whose cards are in
    view (any row, as laid out, a card under a fold not) are fetched with no
    key, one at a time at a server, the topmost first, yours and the `v`
    view's before them: theirs cancel one that loads by itself. One starts
    only while the room counts as being read (D§4.5) and the connection is
    live, never from a `ws://` server that is not loopback or where pictures
    can't be shown; one that started finishes. **Your own network** (slice
    M4.3a2, `docs/briefs/M4.3a2.md`): the chat server's own address (scheme,
    host and port) is not judged; a listed one is. A `localhost` name, and an
    address that is private, link-local, in `100.64.0.0/10`, loopback,
    unspecified, multicast or in the subnet of one of this computer's
    interfaces (read for each fetch; an IPv4 address inside a mapped or
    `64:ff9b::/96` one judged as itself), is not contacted. A name is looked
    up once, within the fetch's 30 s; if any of its addresses is on your
    network nothing is dialed, else only the judged ones: in the resolver's
    order with the two IP versions in turn, the next 300 ms after the one
    before or at once when that one failed, eight at most, the first
    connection used and the rest closed, the certificate checked against the
    name. One held back says `p: preview · your network`; `p` and `v` fetch
    it as ever, and `p` on one being looked up asks for it again as yours. A
    file is judged by the session's list: one that left it is not asked for
    again, also before the server's frame reaches the UI. At most 5 MiB
    each, and none starts once 200 MiB have come, until quit (D§4.6), every
    byte of a body counted.
    While it loads, and once it is ready, nothing on screen changes. One too
    large says `p: preview · large` on its card, the reason going after
    `o: link` and before the title is cut; one that failed makes the hint
    `p: try again` with no line. `p` on a ready one draws it with no request,
    `p` on the loading one makes it yours (asked again under your limits if it
    is over 5 MiB), and closing a preview keeps its picture, or puts one
    without it away until `p`; one held back before you opened it, or found on
    your own network after `p` made it yours, says its reason instead. What is
    known of one goes with its message, file, room, URL, listing, account or
    the setting; a session that ends puts the one being fetched away, or, where
    it is an open preview with such a reason, closes it and it says its reason.
    The terminal is asked how it draws pictures when the first one starts.
  - **Opened by themselves** (slice M4.3b, `docs/briefs/M4.3b.md`; mockup
    `docs/mockups/m4.3-pictures.html`, decisions 6 and 7). With
    `auto_pictures = "show"` the pictures that `download` fetches are drawn in
    a joined room with no key: the counted ones of every laid-out message and
    notice whose card no fold hides, not held back, failed, put away or
    closed, and none where nothing may load. Their rows are there as soon as
    the message is laid out: the box of `p`'s, from `og.image`'s `width` and
    `height` where both are whole numbers from 1 up, else one row; the
    picture that came decides, and only one with a row of its card or box in
    view is fetched. `p` in a joined room keeps the rows the same way. The
    first row says `loading the preview…` while the picture is fetched or
    waits its turn, and is blank while none may start. Rows that come, go or
    change hold the pane's place as `p`'s do, and a picture opened by itself
    never moves the view to its message. One held back or failed gives its
    rows back. Once the 200 MiB have come the rows kept free go, but for one
    being fetched, and a shown one that is dropped closes. Under 8 terminal
    rows `show` acts as `download`. Where a message has an open picture and a
    held or failed one whose card is shown, the hint is `p: preview` (or
    `p: try again`) and `p` opens the rest; the next closes all. A picture
    closed by `p` (in a room open to read too) stays closed until you open it
    or quit, by its file (N204), the last 1,000 of them in memory; a sign-out,
    another account and `off` forget them. That one is opened by itself is
    not stored: it is worked out at each layout (`internal/ui/autoshow.go`).
  - **Clipped.** A picture is drawn only where the finished screen shows its
    rows: not over a popup, a menu, the reaction picker, the `↓ N newer
    messages` row, the input or the sidebar, and cut at the pane's edges; the
    parts beside what covers it stay. A tap on a preview's rows does what a
    tap on the card does.
  - **The view's picture** (slice M3.12e1, `docs/briefs/M3.12e1.md`; `v`
    with nothing open, slice M4.1e3, `docs/briefs/M4.1e3.md`). `v` on a
    message with a file the view can show, where the terminal can show
    pictures, shows its first one over everything above the status bar,
    also with no preview open in the room, closed again, all failed or
    hidden by a fold; nothing opens, closes or unfolds in the room, and
    nothing is asked first. Elsewhere (no such file, ASCII or no colors, a
    screen too small, a `ws://` server that is not loopback) the text, which
    fetches nothing. A tap on the reactions always opens the text. In the view
    `p` switches between the text and the picture (the file shown last, else the
    first), `Tab` and `Shift+Tab` go round the files, `Enter` tries a failed one
    again, and `Esc`, `q` and `v` close it. The files are those `p` counts (the
    first ten, and open ones past them) whose address the server lists, that the
    room keeps at its own size, or that the view is at. Line one is `Ada  Today
    10:05 · deploys.png · 1 of 3` and, at the right, `whole picture` where the
    whole is made smaller, `full width` at that size (below), else `actual
    size`; with half-blocks `coarse: no graphics in this terminal`
    follows the count. Where that does not fit, the size goes, then the
    reason is cut to `coarse`, then the time goes, then the author, then the
    name is cut. Under it the picture, at the left edge, as large as the rows
    above the status bar and the width allow, its shape kept, never
    enlarged, at most 297 cells a side; or `loading the preview…`, also until
    the terminal has said how it draws pictures, or `no preview: ` and why.
    The picture is fetched by the rules above, at its own size (D§4.6),
    unless the room keeps it at its own size, no larger than 800 by 480. It
    takes its turn after the room's preview that is being fetched, and the
    room asks for no other while the view shows a picture or its lines.
    Closing, `p` and `Tab` cancel the view's fetch. The picture is let go, and
    the view goes to the text, with nothing said, when its message or file
    goes, or its room is no longer in view, its URL changes, you sign out, its
    session ends for good, another account or session comes, or pictures can't
    be shown; when the address leaves the server's list, a shown one stays
    until the view leaves it, and a waiting, loading or failed one goes to the
    text, as does one whose fetch answers that its address has no preview.
  - **Its size, and moving over it** (slice M3.12e2,
    `docs/briefs/M3.12e2.md`). `Enter` on a shown picture goes on to the full
    width, then to actual size (one of its pixels to one of the screen), then
    back to the whole, which starts at the top left. The full width is a size
    only where it is more than 1.1 times as large as the whole and actual size
    more than 1.1 times as large as it; actual size only where it is more than
    1.1 times as large as the size before it; none is larger than actual size.
    Where the picture then has more columns than the screen or rows than the
    picture rows, `j`/`k` and `Up`/`Down` move two rows, `h`/`l` and
    `Left`/`Right` four columns, `Space`/`PgDn` and `b`/`PgUp` the picture
    rows less two, `g` and `G` go to the top and the bottom. Line one then has
    at the right `actual size · 40% down, 0% across`, `0%` only at the very
    start and `100%` only at the very end; where it does not fit, that is
    `40%↓ 0%→`, which stays, and the rest goes as above. The status bar names
    the keys that move and `Enter` with the next size, the first form that
    fits. Where the server is fine, the left of the bar makes way for a hint
    that names the move and `Enter` (also `Enter try again`; D§8.1). The
    mouse is apron-tui's only while a shown picture moves and
    capture is on: a wheel event moves as a key does, one with a modifier or
    under a question does nothing, and clicks and drags do nothing. After a
    picture that moved closes with the view, the room drops wheel events
    until 300 ms pass with none, or a key or a click comes. The size and the
    place are kept, in the picture's pixels, through a resize (a size that is
    no longer one shows the one the picture is now about as large as), `p` to
    the text and back, and a fetch made again; `Tab`, opening the view,
    another file or URL, and other dimensions start whole. In a terminal too
    small to draw the room `Enter` and the moving keys do nothing. With kitty
    graphics and half-blocks an enlarged picture is drawn in pieces, each at
    most a quarter of the screen each way and 297 cells, sent when first on
    screen; those seen last are kept, up to a screenful of cells (D§4.6). With
    sixel and iTerm2 images it is one cut-out of what is on screen, made anew
    at each move.
  - **How long.** It stays open through a reconnect and in another room, by
    server, room, message and `embed_id` (the file's place where that is
    missing or repeated: N204). It closes, and its picture is freed, with its
    message (deleted or dropped from memory), its file or its room, at a
    sign-out, another account on the connection (a guest without a token gets
    one at each reconnect), and when its `og.image` URL changes. When its
    session ends without apron-tui asking, one that is being fetched, or is
    asked for after that, closes with no words; a drawn or failed one stays.
    A room open to read goes with its previews when you leave it. What
    happened in a room out of view is seen when its new view comes. Pictures
    are kept in memory only, within a budget (D§4.6): those longest out of
    view are dropped first, and fetched again when back in view, their rows
    staying blank but for `loading the preview…` meanwhile.
  - **In the pane.** Whenever a preview's rows change in number (opening,
    closing, a picture, a failure, another cell size): at the newest rows they
    stay and what is above moves up, in selection mode only as far as the
    selected message stays shown; scrolled back, the selected message's header
    keeps its row; where it is out of view, and in the input, the top row
    stays. `p` then moves the view as little as it takes to show all of the
    selected message, or its header at the top where it is taller than the
    pane. Scrolled back, so does each picture that this `p` asked for, when it
    comes and neither the selection nor the view was moved since (a resize, a
    fold and an unfold are such moves; new messages are not). One that comes
    after such a move, or again after it was dropped, leaves the header on its
    row. After an unfold `p` counts as a move (D§8.5): a later `Fold` folds
    with the header on its row. A preview's rows do not count towards the 30
    lines that fold a message, nor in `more lines`. On a folded message `p`
    unfolds it and opens the previews, except where a card still shown says
    `p: close`: then it closes them. A card that the fold cuts, its
    description under it, counts as hidden. With all open ones hidden, `p`
    closes nothing, and a cut card says `p: preview`. Closing leaves it
    unfolded; folding hides the pictures, which stay open and count as out of
    view.
- Live text is fetched only for messages in the visible part of the active
  room, at most four streams at a time, and each new response replaces what
  was shown (§4.8.5). It needs no key and no setting: it is a message's text,
  from the server's own origin. Fetch rules are in D§9.5. Planned, slices
  M4.6b and c:
  - Of more than four in view, the four lowest on the screen stream. Another
    shows what it has, under its row (`waiting for text…` with none), and
    starts when one of them ends or leaves the view.
  - One that leaves the view is no longer fetched. Its text is kept (D§4.6),
    so its rows stay as they are, and it is asked for again when it is back.
  - A response starts from the beginning of the text. What was shown stays
    until the new response has as much text, ends, or brings nothing for 1 s;
    then it takes its place, so that a long text does not collapse.
  - A GET that ends cleanly is not asked again: the text is done, and the row
    stays `still writing…` until the closing snapshot.
  - A GET that fails is asked again after 1 s, then 2, 4 and so on up to 30 s,
    while the message is in view and its embed has a `url`. The row says
    `connection lost, trying again…` only once the first new try has failed
    too: after the text ends the GET may fail (§4.8.5), and the closing
    snapshot is then on its way.
  - `o` never lists the `url` of an `append` embed, and no error or log holds
    it: it is an address that lets anyone read the text.
- While an `append` text grows (the user, 2027-01-01; slices M4.6c and d), the
  pane follows it only at the bottom: scrolled back, or with a message
  selected, nothing moves. Its message does not fold (D§8.5), and stays
  unfolded when it ends if this run showed it growing. Then it has no
  `(edited)` either; loaded from history it still has (N7). `v` and `y` use the
  text shown so far, and `o` lists its links; each takes the text as it is when
  the key is pressed. One-line places (a reply's quote, a link quote, the
  status bar, the server log, a command's answer) name the embed `[still
  writing]`; `tail` keeps `[append]`.
- Terminal embeds are rendered only while they are in view; a render that is
  still queued when its embed leaves the view is cancelled (D§9.4).
- **Expanded terminal embed** (UX-17): full screen, with the title, a `live`
  or `ended` badge, and the line `Esc/q close · ↑↓ scroll · ←→ pan · f
  follow`. Follow is on while the output is live. It shows the 80×40 screen
  and up to 500 lines of scrollback. It closes by itself if the message is
  deleted.

### 8.11 Notifications and status bar

| Feature | Rule |
|---|---|
| Trigger | A **live** creation snapshot (`log_id == message_id`), not from me, in a room that is not in view (while the terminal is not attended, no room is in view; D§4.5), that matches a chosen trigger of §4.9.2: it mentions me (`body.mentions`), replies to a message of mine (held, or embedded in the reply), is in a `private` room or a thread of one, or is in a room I joined (not for a joined room with no row, on a server with `rooms`, past the room limit — the overflow case of §4.6, held by the store as joined or noted as dropped, or, with the flag, one this connection's listing could have named: it rings only for a mention or a reply, and no missed-while-away ring comes for it; a room learned without a listing is no such room). `notify_about` in config.toml chooses them, as the web client's "Notify me about" (`notify-scopes.ts`); the default is mentions, replies, and private. Also a live edit that adds me to `mentions` (§4.4): it rings in the room in view too while that message is not drawn; when it is at or below `R`, it counts as an unread mention until it is drawn, and the room opens at it (N99). Records from recovery, and live records buffered during one, never ring one by one: a recovery after the first rings once for what it brought (mentions, and new messages, private or not), and so does the first load of a room joined while running; the first load at start rings nothing (N96, N100). The default room (no `room_id`) never rings: no pane shows it. |
| Suppressed by | My chosen status `dnd` (from `you`, §4.5.1); a global mute; a room mute, except for mentions (the suggested convention of §4.5.3, as the web client). M2.2f2 honors the ones the server sends; M2.2h3 sets them from the terminal: `p` in the Preferences, `m` in the sidebar cursor (D§8.14). |
| Rate | The bell: at most one per room in 10 s and one a second overall, further ones dropped (S-L7). The banner has a rule of its own (below). |
| Output | `notify` in config.toml: `"status"`, the default (M2.2f4); `"bell"`, the terminal's bell (M2.2f2); `"desktop"`, a banner of the desktop, off by default (slice M4.5a; the rows below); `notify = []` for none. |
| Banner: the sequence *(built: slice M4.5a, `docs/briefs/M4.5a.md`; mockup `docs/mockups/m4.5-notifications.html`, decision 1)* | `"desktop"` picks it from the terminal: OSC 777 in Rex, Ghostty, WezTerm and foot, OSC 9 in iTerm2, OSC 99 in Kitty, nothing in a terminal that is not known. `"osc9"` and `"osc777"` send that one in any terminal. However many of the three are listed, a banner is sent once; a forced one goes before `"desktop"`, and `"osc777"` before `"osc9"`. The terminal is known by its environment first, the first match of: `TERM_PROGRAM` (`rex`, `ghostty` or `WezTerm`: OSC 777; `iTerm.app`: OSC 9; in any case); `TERM` (one that holds `kitty`: OSC 99; one that holds `ghostty` or starts with `foot`: OSC 777); a variable that is set (`KITTY_WINDOW_ID`: OSC 99; `GHOSTTY_RESOURCES_DIR` or `WEZTERM_EXECUTABLE`: OSC 777; `LC_TERMINAL=iTerm2`: OSC 9). Else, as over SSH, by its answer to XTVERSION (Rex: `rex 1.0.1`), asked once in a run, when `"desktop"` is on and no word forces one, and never of `Apple_Terminal`. The sequence is written by `internal/notify`: Bubble Tea's own `Notify` (2.4.1) does not know Rex and would send nothing there. |
| Banner: the text *(built: M4.5a, decision 3)* | A title and a body: `apron-tui · #ops`, with ` · <server>` after it when there is more than one server; then `Ada mentioned you`, `Ada replied to you`, `Private message from Ada` or `New message from Ada`, by the first of these that matches and that `notify_about` has chosen. OSC 9 takes one text: title, `: `, body; OSC 99 takes both in base64 under an id of its own. Never the text of a message. The sender is named as the pane names an author (D§4.3, N86), not as a typist is: `Ada (@mallory) mentioned you` where another user has the name too, and for a name that starts with `~`, `@` or `#` or as a quote does, or looks like `apron-tui`; `@user_id` where the name shows nothing; a system identity as its ID alone, `~room`. All in 32 cells, of which an ID after a name gets what the name leaves, 20 at the least; of an edit it is the message's author (N208). Of a thread and its room, which share 40 cells, the room's part is cut first, to 12 at the least. What a recovery brought has no sender: its body is counts, once for its room (slice M4.5c, `docs/briefs/M4.5c.md`), as `2 mentions, 5 private messages while disconnected`, and the first load of a room joined while apron-tui runs, also one that someone added you to while disconnected, says the same without the end, `3 private messages`. The counts have only what `notify_about` has, each message once: a mention, else, in a private room or a thread of one, a private message, else, with `joined`, a message, in that order. With mentions left out of `notify_about` a mention counts as the kind its room gives, and in a muted room only mentions count. A missed reply is no kind of its own, so alone it sends nothing of itself (N100). An unread message that an edit made mention you meanwhile is a mention, and not a new message besides. The kinds come from these counts, also where unread messages were deleted meanwhile; whether a banner goes is decided as the bell's ring is (N100). Numbers are in full, with no `+` where messages may be missing, and are those of when the recovery ended; a join's first load counts all that is unread in the room then. The words are fixed; the room's title, the server's name and the sender's name are sanitized (D§9.1), a look-alike keeps its mark, each is cut, and `;`, `<` and `&` are removed before a name is compared and cut, so that `A;da` counts as `Ada` and shows as `Ada (@evil)` where Ada is known, and another user's name or ID `R&D` counts as `RD` (`NameTakenInBanner`, `bannerOwners`). The members that an untitled private room is named after count the same way, compared also with the people index and the room's own pane. Where such a name is cut, a member that does not fit is left out whole, and `, …` stands for the rest, so that no name loses its ID or mark (only the first, always there, is cut itself where it must be). An ID that lost a character is marked, a room's too. Where nothing is left, or no sender is named, the sender is `someone`, and a room or a server is left out with its separator (a `#`, an `@` or a lock alone is nothing). `internal/notify` removes the three and every control once more. |
| Banner: when *(built: M4.5a, decision 4)* | What rings the bell under "Trigger" and is not under "Suppressed by", but only while the terminal is not attended (D§4.5): while you use apron-tui no banner is sent, also for a room that is not in view. A terminal that reports no focus counts as attended for `idle_after` after the last input. A known limit: while the editor or a sign-in holds the terminal, Bubble Tea's loop waits, so nothing is sent then; its end counts as input (N107), so what waited sends nothing either, unless a focus loss is handled first. In tmux the banner is wrapped (the row "In a multiplexer"). |
| Banner: rate *(built: slice M4.5c, `docs/briefs/M4.5c.md`)* | Every message that may send a banner sends one of its own, also right after another in the same room, and grouping them is left to the system. Against a flood, at most five banners in any 10 s, over all rooms and servers together (S-L7): what comes past that is dropped, not counted and not sent later; the sidebar still counts it, and so does the mark on the tab where there is one. Only a banner that is written counts, and coming back, `r` and a pause leave the limit as it is; `/notify test` neither asks it nor counts in it. There are no sums and no shared banner: this replaces the mockup's decision 5 (the user, 2027-01-01). |
| Status record | With `"status"`, while something that would ring under `notify_about` is unread (in a muted room only mentions; nothing while `dnd` or a global mute is on), the UI keeps one Program Status Protocol (OSC 7501, Rex's, revision 0.4) record in the terminal, so the terminal can show it on the tab and in its panels while another tab is in front (the M2.2f4 mockup's agreed options). **Only if the terminal answers:** the UI asks once at start (`OSC 7501 ; ?`), followed by a primary device attributes query (`CSI c`), which every terminal answers; that answer first, or none within 2 s, means no record in that run (tmux does not answer: the record is not wrapped for it). Bubble Tea reads the reply and writes the record (`tea.View.ProgramStatus`); any reply means yes, whatever states it lists (a terminal that does not take `done` ignores the report). **The record:** `state=done`, `id=unread` (a clear of it leaves other programs' records), `app=apron-tui`, and a message of counts in fixed words, each message counted once (a mention, else a reply to me, else a message of a private room, else one of a joined room when `joined` is chosen): `2 mentions · 1 reply · 1 private message`. No room title or other server text. Whether a message is a reply is decided when it is counted, from what the store holds then (N100). A read message that an edit made mention me counts as a mention only (N99). From a sign-in until the connection is Live, the dnd and mutes last told to the UI stay, as the server's mutes come after the `auth` result with no end marker (N102); a new session, after a sign-in from the UI, starts with nothing silenced. It stays while the UI is in front, and goes when nothing counts. **When:** only when the message changes, at most once a second, the last always; fewer at once. A clear of `id=unread` right after the terminal answers (what a killed run left), and on every exit (a quit, a signal, an error): a `done` record outlives the program. |
| In a multiplexer *(built: slice M4.5b, `docs/briefs/M4.5b.md`; decision 7)* | tmux swallows OSC 9, 777 and 99 unless they are wrapped. Where `$TMUX` is set and not empty, every banner, a message's or a test's, is wrapped (`ESC P tmux;`, the sequence with each `ESC` doubled, `ESC \`), but not where `TERM_PROGRAM` names a terminal known by it (the row "Banner: the sequence") and `TERM` starts with neither `tmux` nor `screen`: that one was started from a shell in tmux and only inherited `$TMUX` (the user, 2027-01-01). A known limit: Kitty and foot set no `TERM_PROGRAM`, so one started that way is still wrapped and shows no banner; `env -u TMUX apron-tui` gets round it. There is no setting (`notify_passthrough`, planned until 2027-01-01, goes); the bell and the status record are not wrapped. tmux itself needs `set -g allow-passthrough all`, which docs/GUIDE.md and the Preferences name: with `on` tmux passes a banner only while apron-tui's tmux window is the one that shows (tmux 3.8a, tried 2027-01-01). Where tmux hides the terminal around it, `"desktop"` knows none and sends nothing: `"osc777"` or `"osc9"` names it. Rex 1.0.1 on the Mac shows a banner for OSC 9 and OSC 777 while another app is in front (tried 2027-01-01); it shows none for the status record, whose `id` is not the root's, nor for the bell. |
| `/notify test` *(built: slice M4.5b, `docs/briefs/M4.5b.md`; decision 7)* | Sends one banner, however many of its three words `notify` lists, and rings the bell if it is listed, 5 s after `Enter`, so that you can switch away: a terminal may show nothing for the pane in front. What is on when it is due counts. It is sent attended or not, and whatever is paused or muted, outside the limits of "Rate" and "Banner: rate", but not while the editor or a sign-in has the terminal, and is then not made up for. Where nothing can be sent (neither a banner word nor the bell in `notify`, or `"desktop"` alone in a terminal that is not known and not being asked) the bar says so at once, and nothing counts down. The bar counts down, then says what was sent, or why nothing was; the result has no time limit and stays until the first key, paste, click or turn of the wheel that sees it (a click or the wheel not within 1 s after focus came back, or an editor or a sign-in returned; nor a key that is dropped, or a key or a tap that closes a refusal's box). A notice, or a question in the bar, covers both; a server's notice without a room waits. The status record has no test. |
| The phone *(built: slice M4.5b, `docs/briefs/M4.5b.md`; decision 6)* | Rex on the iPhone has no notifications (looked up 2027-01-01), so nothing written to the terminal reaches one. The server's push does (spec 4.9), to a phone signed in to the web client: apron-tui reports `idle` (D§8.9), from which a server may push; it does so only after `idle_after` (5 minutes), never for the loss of focus alone, so a phone may hear that much later. apron-tui registers no push of its own. docs/GUIDE.md says so. |
| Status bar | D§8.1 |

### 8.12 `tail`, `pipe`, and `send`

**`apron-tui tail [<addr>] ['#room']`** signs in with the stored account, lists
rooms, and prints each applied message change as one sanitized line. For one
run, `--token-stdin`, `--token`, `$APRON_TOKEN`, or `--guest` signs in
instead, and nothing is written (an ephemeral session, D§7.6); `--save`
stores that account and adds the server to `servers.toml`, as `login` does,
and `--replace` lets it replace a stored account of another user, and write
over an account file that does not read (a stored guest without a token is
replaced without it; D§7.6, docs/briefs/fix-tail-save-unreadable.md). Without
any of them and with no stored account, `tail` exits 2 and says how to sign
in. A stored account that the server denies ends with how to sign in again:
`apron-tui login <addr>` when `login` can sign the user back in there (a
passkey in `server.auth` or an `external` page, and `token` offered so that
something can be stored, N53), otherwise how to store a token.

```text
14:02 #general <ada> text of the message [upload: report.pdf]
14:03 #general <ada> new text (edited)
14:04 #general <bob> (deleted)
14:05 #general * a transient notice
14:06 #general <bot> build log [append: make] (updated)
14:07 #ops <ada> text of the message (moved from #general)
```

- Without `<addr>`, the one server of `servers.toml` is used; with several,
  one must be named.
- `'#room'` (quoted: an unquoted `#` starts a shell comment) or `--room`
  names the room by `room_id` or by title. A title shared by several joined
  rooms is refused with their ids (N44). A name no joined room has is
  matched again at each later listing and join until one room has it; when
  a later room list first has it for several rooms, `tail` ends with exit 2.
  A room matched by its title that a later full room list no longer has (a
  leave, a new identity) is matched again in that list by the same rules.
  On a server without `rooms` the no-match line says to name the room by
  its id. On a server with `rooms` that refuses the room list (N62), a
  connection that goes live with no full listing can't resolve a title,
  whether it is the first listing of the connection or one again (D§5.7):
  an unresolved name gets a line: it prints only if it is a room id, not a
  title. The line prints once per run, and once more after each line that
  promises `printing it once you join it`; a later connection's full
  listing still resolves the name. An empty name is refused before any
  connection. A move out of the room and a notice without a room are
  printed too.
- The time is the `log_id` (§2.1); a notice, which has none, shows its
  arrival time (N17). Text is folded to one line and cut at 512 cells; each
  embed follows as `[kind: title]` (§3.5.2).
- `(updated)` marks a later snapshot of a live embed (N7).

- `--json` prints one JSON object per change, with the record as received and
  all strings ASCII-escaped, for scripts.
- `--resume[=name]` starts from the persisted checkpoint, paged forward
  without a cap; without it, only live messages print: each room starts at
  its head (N63), and nothing is saved. Across a restart no change is
  skipped; the few that printed after the last save (at most 2 s, or the
  rest of a page) print again (I3). The exception is the file's size
  limit (D§7.7): a save that would pass 4 MiB leaves out other users'
  positions first, then the signed-in user's rooms with the longest ids,
  and tail warns once with the count of the latter; those rooms,
  and every room of a file found over the limit, print from now on the
  next run, skipping what was sent in between. `name` (default
  `default`) is `[A-Za-z0-9_-]{1,32}` and picks the file
  `tail-<name>.json` (D§6.2); it takes `=`, since `--resume name` reads
  `name` as the address. A room without a saved position says `no saved
  position for #room; printing from now`; rooms with one say `resuming N
  rooms from the positions saved by --resume=name`. With `--room`, only
  that room's position is saved; the others keep theirs (N68), unless
  the size limit drops them. An account
  that is not stored (`--token`, `--token-stdin`, `$APRON_TOKEN`) resumes
  too: the file holds positions, never credentials. `--guest` without
  `--save` is a new identity each run, so `--resume` with it is a usage
  error (N68); so is a guest that the server gives no token, even with
  `--save` (D1): `tail` says so and saves nothing. A server without `history` or without `rooms` has no
  positions to start from: `tail` says so and prints from now (`rooms`:
  N6, M2.1d). So it does on a server that refuses the room list (N62), where
  no new position is saved either: no room is tracked.
- Within one run, a reconnect recovers as D§6 says, so nothing is skipped:
  the changes made while it was disconnected print after `live`, in `log_id`
  order, then the live ones. A page may be compacted (§4.3.4): a message
  edited three times while `tail` was away prints once, as its last state.
  A room whose history was discarded meanwhile prints what the server
  kept, from its floor (D§6.8). A room whose recovery fails says so on stderr
  (`tail: #general: messages sent while disconnected may be missing (…)`),
  and `tail: #general: caught up` when a later recovery succeeds. A failed
  room that gets more than 5 000 live messages before it recovers (or hits
  the byte budget) loses the oldest of them to eviction (D§4.6); its
  recovery pages them again, and they print a second time (N69). A room
  that failed as too large (N13) is not retried in the run, and prints
  `not retried in this run`; since nothing runs alone, a room whose request
  was pending at 10 when another room's page was too large fails so too.
  When the server delays the history (a long `retry_after`, N65), live
  messages keep printing and `tail` says
  `the server delayed the messages sent while
  disconnected; catching up in 30s`; the missed ones print when the wait is
  over. Joined threads count as opened, so they recover too. When a room's
  log starts over (N3), `tail` says `the server's
  history for this room restarted; printing from now`.
- `tail` takes its events through `client.Relay`, as the UI does: while
  its output is paused, up to 4 096 events or 64 MiB wait (D§4.6), and the
  session goes on reading and answering pings meanwhile. An event is
  handled when `tail` gets to it, so the time of a status line or a notice
  that waited is the time the output went on. When the session ends, also
  after Ctrl+C, `tail` handles every event held before it saves its
  positions and exits. Two exceptions: once `tail` has ended the run
  itself (a `#room` title that several rooms have), it drops the events
  still held; and a second Ctrl+C, or a SIGTERM after the first, ends the
  process at once, with no save.
- Status lines go to stderr with the local time: `tail: live at 14:31:35`,
  `tail: reconnecting in 4s at 14:31:35: connection lost (reset)`. A new
  identity after a reconnect (a guest, D1) is printed; the same one is not.
  After a reconnect without `history`, `tail` says that missed messages are
  lost; a `#room` the new identity has not joined is named. On a server with
  `rooms` that refuses the room list (N62), nothing recovers: after each
  reconnect with no full listing `tail` says `this server refused the room
  list; messages sent while disconnected are not loaded` (without `history`,
  the line above instead), and with `--resume`, with or without `history`, it
  says once `this server refused the room list; --resume prints from now`.
  `tail` ends when the session does (D§5.5): exit 1, or 2 for a usage
  error; and itself, with exit 2, when a `#room` title it had not found
  turns out to name several rooms (N44).

**`apron-tui pipe --room R [--title T] -- <cmd>`** streams a command's output
into a room as a terminal embed. Security rules are in D§9.7.

1. Print `posting to #room "Title" on Example Chat (wss://chat.example/ws)`
   and `everything this command prints will be visible to the room`.
2. Send `message {room_id, body:{text:"", embeds:[{kind:"terminal",
   title}]}}` and take `write_url` from the result's `embeds` (§4.8.3).
   **Check its origin before anything runs** (decision D3; D§9.7). If it is
   not allowed, the command is not started, the empty embed message is
   deleted (`message {message_id, room_id, deleted: true}`, with `edit`), and
   `pipe` exits non-zero with:

   ```text
   pipe: this server wants the output uploaded to https://uploads.example,
   which is not the server's own origin (https://chat.example).
   Nothing was run and nothing was uploaded. The empty message was deleted.
   To allow this origin for this server, add to ~/.config/apron-tui/config.toml:

     [server."wss://chat.example/ws"]
     write_origins = ["https://uploads.example"]
   ```

   Only the origin is printed, never the URL. On a server without `edit` the
   third line is `An empty message was left in #room: this server has no
   edit.`
3. Run the command in an 80×40 pseudo-terminal (§4.8.6), and stream its output
   as the body of one HTTP `PUT`. The end of the body ends the text. The
   output is also copied to the local terminal.
4. `Ctrl+C` goes to the command. `pipe` exits with the command's exit status.
   At the end it prints the message's link (A.4, `https` form).
5. If the `PUT` fails halfway, say how much was sent and why (the reason
   without the URL, D§9.6), keep running the command, and exit non-zero.

- Needs `embed:terminal`. Without it: collect the output, strip control
  functions, and post it as a fenced code block when the command ends
  (§4.8.6).
- The pseudo-terminal stays 80×40 whatever the local window size: that is the
  screen readers render (§4.8.6).
- If the connection drops between the request and its result, `pipe` retries
  with the same `id` (D§5.4). If the repeated result has no `write_url` (N18):
  with `edit`, delete the message and post again as a new operation; without,
  stop with an error.

**`apron-tui send [<addr>] --room R [--write-origin O] [--file PATH]... [TEXT]`**
posts one message from the command line, for scripts: `TEXT` as the text,
each `--file` as an `upload` embed, uploaded as `/upload` does (D§8.7, steps 1,
3–5, and 7–9). Every `write_url` comes in the one result and expires if it is
not used (§4.8.3), so all the `PUT`s start at once; `--file` may be given at
most 10 times. The result's `embeds` are matched to the files by position
(§4.8.3: request order), never by `title`, and only when their count is the
number of files: a result with another count trusts no position, so every file
fails, and the server drops their cards. An entry without `write_url` follows
step 8; one without `embed_id` fails its file. A message left with no text and
no file is deleted (step 9) only after every `PUT` has ended.
`--write-origin` allows one more origin for this run, as for `pipe` (D§9.7).

- `--room` is required, as for `pipe` (D§9.7). Sign-in is as for `tail`:
  the stored account, `--token-stdin`, `--token`, or `$APRON_TOKEN`.
  `--token` is allowed, as for `tail`: `pipe` refuses it because its child
  could read it; `send` runs no child (the `ps` warning of D§7 applies).
- Nothing asks: the flags say what is sent. A file that is not a regular
  file, or that is under apron-tui's own directories, fails before anything
  is sent.
- `--file` needs `embed:upload`. Without it `send` sends nothing and exits 1:
  `this server takes no attachments; nothing was sent`. `TEXT` alone works on
  any server.
- With `rooms`, `--file` also needs the room joined: after a failed `PUT`,
  only the room's snapshots tell whether the file came after all (step 7) or
  the server dropped it (step 9), and a connection receives them only for
  joined rooms (§3.4, §3.5.3). Not joined: `send` sends nothing and exits 1
  with `join #room first: an upload is followed through the room's
  updates`. Without `rooms`, every room is delivered (§3.4), so there is no
  check. `TEXT` alone posts without joining (§3.5.1).
- Progress goes to stderr on a terminal only. At the end `send` prints the
  message's link (A.4, `https` form) and exits 0 once every `PUT` answered
  2xx. A failed `PUT` prints the reason (never the URL), is handled as N106
  says, and exits 1. After a failed `PUT`, `send`, unlike `/upload`,
  waits for such a snapshot, at most 30 s, then exits 1 with `the message may
  still show an unfinished upload`.

### 8.13 Server panel and log

Agreed with the user, 2026-12-04, after a server restarted unnoticed:
a status bar that shows only the current state cannot say afterwards that
the connection dropped, or why. The details are settled on the M2.4
mockup; this is what it must cover.

- **One overlay per server**, opened by a key (`F3` anywhere, the key
  `S` having gone in slice M4.1e3; `/log` opens it too, on the
  current room's server, else the first (never a local `/server`,
  D§8.15); slice M3.10b, `docs/briefs/M3.10b.md`; D§8.7).
  Its top shows the server: address (without its
  query, which may carry a secret, as in `debug.log`, D§9.6; the CLI's
  lines and the UI's ws:// questions show it so too, and a command
  printed to copy shows `?…` in its place, with a note: once per CLI
  run, once in each UI sign-in's pane, and with each status-bar notice:
  fix-address-secret-query-labels),
  `title`, its `description` (spec 3.1; CommonMark through
  `internal/render`), protocol version, state and when it last went live,
  the account (scheme and `user_id`, never the token), the capabilities,
  where its files are, and, from M5 (with `pipe`'s `write_origins`, its
  first key), its section of `config.toml` (its header names the address
  without the query too). Under it, the
  **server log**, newest last.
- **The server log** extends the per-server notice log (D§4.6, ring of
  500): every line has the local time to the second, and the log holds
  the connection events (connect, sign-in, listing, live; `connection
  ended` with the close code or socket error and its reason, D§9.6, so
  that `1012 service restart` is told from a drop; backoff and the next
  try; reconnected after how long), a server frame that changes the
  capabilities, an identity change and a new guest identity, the server's
  notices without a room, the session's warnings, why a room's
  recovery failed, and the commands run on the server (below).
- **The commands in the log** (slice M3.1b4, brief docs/briefs/M3.1b4.md,
  B1-B8; N145): each command sent as a `command` (D§8.7: `/help`, every
  `/set` line but `/set return`, the names that still go to the server,
  and `/status`, `/mute`, `/unmute`, `/leave` when they fall back to
  one) gets one entry when it ends, at the time it ended: `#general › /kick @bob
  spamming`, the room as it was named when the command was queued, cut to
  24 cells with `…`, `(no room)` for a command typed where the pane has
  no room; a command of several lines shows its first, with `…`. How it
  ended follows ` — `: a result adds nothing (plain); an error adds its
  words (warning style); `d` adds `discarded`, `e` `back in the input`,
  each with `; it may still run` or `; it may have run` where the status
  bar's words say so (faint); a command with no room that fails adds
  `failed: <words>` (warning). A failed row that waits for a retry has no
  entry yet. Local commands get none (among them `/nick`, `/keys`, and
  `/status`, `/mute`, `/unmute`, `/leave` on their local paths), nor does the
  `apron-tui keys:` line. A `~private` notice that comes while the
  command is written and has no result is its answer (N145's interim),
  unless a late answer of an earlier command may still come: then its
  room, or the commands with no room, are held, at the latest until the
  connection ends (N145 says when).
  It is linked by the room (or both having none), shown in its room as
  before, and in the log under the command's line, without the sender:
  its first 3 lines (split at its line breaks; several notices count
  together), then `… N more lines in #general`, or `… N more lines` when
  a linked notice was in no room of the sidebar. A linked notice with no
  room of the sidebar (none, or one left meanwhile) is no entry of its
  own, and still shows in the status bar. The line and its answer are
  one entry of the 500, dropped together, and keep at most 3 lines and a
  count while the command waits. Every server string on it is drawn
  through `sanitize`.
- Every server-supplied string in it (the title, a close reason, a
  notice's text, an error's `message`, the capabilities) is drawn through
  `sanitize`. No token or code is ever in it, and no room's messages: the
  only message text is the server's own notices, as they show in a room.
  It is kept in memory only; `--debug` is still the record on disk.
- **The panel as built** (slice M2.4e1, brief docs/briefs/M2.4e1.md, on
  the M2.4e mockup `docs/mockups/m2.4e-server-panel.html`): the mode
  `SERVER`, its badge on white as `PREFS`, in the Preferences' box (D§8.14,
  full width under 60 columns). `F3` opens it anywhere but over another
  overlay or popup (the help, the Preferences, the switcher, the input
  history, the member list), a y/N question or a menu. It
  shows the server of the sidebar cursor's row (a heading or a room),
  else the current room's, else the first server; with no server it opens
  nothing. A fixed first row names the server (its title, or its address
  without the query), its state as the status bar names it, `server 2 of
  3` with more than one server (`2/3` when the box is under 50 columns
  inside), and `↑ more`, `↓ more` or `↑↓ more` at the right. Under a blank
  row, one page that scrolls: the top, a blank row, a bold `Log` row, and
  the log, newest last; the last row is its keys, dim, `Tab next` with
  one server too (where `Tab` does nothing), dropping keys from its
  start where they do not fit, so that `Esc close` stays. e1's top has
  four rows, each a dim label in a 14-column field and its value, labels
  above their values
  (indented 2) when the box is under 50 columns inside: `Address` (without
  its query), `Title` (`not yet` before the first server frame, `none`
  after one without a title), `Protocol` (`apron 11 (apron-go/11)`, or
  `not yet`), `State` (`live since 14:21:43`, or the state then `· last
  live 14:21:43`, when the live connection ended, once it was live in this
  run; a room-list refresh on a live connection shows its state alone; a
  time of another day has the day before it, `Mon 7 Dec
  14:21:43`). Slice M2.4e3 (brief `docs/briefs/M2.4e3.md`) adds four
  rows, in the same field, for eight in this order: `Address`, `Title`,
  `Description`, `Protocol`, `State`, `Account`, `Capabilities`, `Files`.
  `Description` is the latest server frame's `description`, rendered as
  CommonMark by `render.Markdown` (the message pane's rules without the
  gutter: sanitized, no raw HTML, a tag shown as its text) at the value
  column's width, and rendered again only when the text or the width
  changes; the row is left out before the first server frame and when
  the latest frame's has none, is empty or renders to no text, so a new
  frame without it removes the row. `Account` is the scheme of the
  latest sign-in in this run and its `user_id`, `token · @alice` or
  `guest · @guest_7`, with `· new each connection` for a guest without a
  token (a passkey sign-in stores a token, so it shows as `token`); an
  identity change changes the `user_id` only; `signed out`, dim, while
  the server is signed out, `not yet`, dim, in any other state before the
  run's first sign-in; after one, connecting, reconnecting and
  disconnected keep it. A sign-out forgets it, so the next sign-in's
  connection reads `not yet` until it signs in (the user, 2026-12-13,
  on the M2.4e3 code review). Never a
  name, never a token. `Capabilities` is the latest server frame's, each
  through `sanitize.Name` (`sanitize.Ident`, with `?` for one with
  nothing visible), once,
  sorted, joined by `, ` and wrapped at its spaces, never cut (`not yet`
  before the first frame, `none` when the frame lists none, both dim).
  `Files` is the server's state directory with `~` for the home directory, in
  every state, left out only when the state directory is not known.
  `Title`, `Description`, `Protocol` and `Capabilities` stay the latest
  frame's while the server is not live. An entry is its local time
  `15:04:05`, dim, two spaces and
  its text wrapped under the text's first column; the message pane's day
  separator goes before an entry of another day than the one before it,
  and before the first entry when it is not today's (the user,
  2026-12-13, on the PR's code review). It opens at the log's end and
  follows new entries there; scrolled up, the same lines stay, also when
  the ring drops entries from its start. `j`/`k`, `Up`/`Down`,
  `Shift+Up`/`Shift+Down` scroll a line, `Space`/`PgDn` and `b`/`PgUp` a
  page, `g` to the top, `G` to the end, never the pane under it; `Tab` and
  `Shift+Tab` move to the next or previous server, wrapping, each at its
  log's end; `Esc` or `q` close it; `F1`, `F2`, `F3` and `,` do
  nothing, and `Ctrl+K` swaps it for the switcher. The status bar shows
  the panel's server (its state, name and reason) and `Tab next server ·
  Esc close` on the right, with one server too. The room under it is not
  read, as under the Preferences (D§8.14).
- **The log as built** (slice M2.4e1, brief docs/briefs/M2.4e1.md): one
  ring of 500 entries per server, in memory, kept across the server's
  sessions while apron-tui runs. One entry per event (a Backoff adds two,
  its reason and the next try; a server frame of another Apron version
  adds its `warning:`; a sign-in as another user its `identity
  changed:`), each with the local time it came at: `connecting`
  (AwaitServer and SigningIn log nothing);
  `server: <title>, apron <n>` on each server frame (an untitled server's
  address without the query); `signed in as @<user_id>`; `rooms listed:
  <n> joined`, with `, <m> without a row` when joined rooms are past the
  room limit (§4.6; a re-list on a live connection logs nothing); `live`, or
  `live · reconnected after 5s` in green after a live connection ended,
  counted from the Backoff that ended it in the status bar's duration
  words; on a Backoff its reason in the client's own words, the same as
  `debug.log` (`the server closed the connection (1012 service restart:
  "deploy")`, `connection lost (reset)`), in the warning color, then `next
  try in 2s (14:02:10)` dim (`next try now` with no wait, `next try at
  15:04:05` past ten minutes); `signed out: <reason>` and `disconnected:
  <reason>` in the warning color; `identity changed: now @<new> (was
  @<old>)`; `warning: <text>` for each session warning and the other
  Apron version's notice, which still show in a room; and `<room>: history
  unavailable: <reason>` for a failed recovery, whose failure row stays.
  Past ten minutes `reconnected after` goes on in minutes (`25m 10s`),
  and from an hour on in hours (`1h 05m`). Slice M2.4e3 (brief
  `docs/briefs/M2.4e3.md`) adds two lines. `capabilities: added <a>, <b>;
  removed <c>` (or only `added` or only `removed`), each list sorted and
  through `sanitize.Name`, a list over 230 cells cut to the names that
  fit with the count of the rest, `and 12 more`, in the warning color,
  when a compared set (the names as the frame gives them, so two that are
  drawn alike still
  differ) differs from the last set compared on the server in this run,
  on the same connection or after a reconnect: the set is compared when
  the connection goes live (the latest server frame's, before the `live`
  line) and on each server frame while it is live (after its `server:`
  line and its `warning:`, if any). A frame before the connection is live
  is not compared, since aprond without guests sends a reduced frame
  before sign-in and the whole one after it (spec 3.1); the run's first
  compared set and a set that is the same log nothing. A known limit
  (NOTES N19): a server without `rooms` goes live at the `auth` result,
  so a reduced frame before sign-in logs `removed` at each reconnect's
  live and `added` when its whole frame follows. `new guest
  identity: @<new> (was @<old>)`, plain, right after `signed in as` when a
  guest whose sign-in got no token signs in with another `user_id` than
  the connection's before; `identity changed:` is not logged for it.
- **Notices and errors as built** (slice M2.4e2, brief
  `docs/briefs/M2.4e2.md`): a notice without a room of the sidebar
  (D§4.6) is an entry `<sender>: <text>` in the notice color; a server
  error without a request is `server error: <message>` in the warning
  color, logged when it comes. A welcome (a notice without a room before
  the connection signed in) removes the welcomes of the server's earlier
  connections, whatever their text; the welcomes of one connection all
  stay. Scrolled up, the panel keeps its lines where they were when an
  entry is removed; only the removed line goes.
- **The status bar's notice** (slice M2.4e2): each server keeps its
  latest notice without a room (a welcome only on the server's first
  connection in the run, the first it answered on with its server frame
  or a welcome, N134; an unlisted `~server` message's first install)
  for one minute from arrival; a newer one replaces it and starts a new
  minute. Opening the panel on that server (`F3`, `/log`, `Tab` or
  `Shift+Tab` onto it) clears it, and one that comes while that panel
  is open is seen there and not kept (N133); keys and a change of state
  do not clear it. The
  bar shows the current server's only, so switching to another server
  within its minute shows its notice for the time left. It is drawn in
  the notice color after the server's name and guest mark, or while the
  server is not live after the reason and `Ctrl+T now`, on one line. It
  is cut first and dropped first where the width runs out, before the
  reason, the tail and the pause; the key hint goes before it. A
  status-bar result (10 s) or the held hint takes its place while they
  show, and it comes back after them within its minute. It shows in
  `WRITE`, `MESSAGES` and `ROOMS` only: under the help, the Preferences,
  the panel, the switcher, the input history, the member list, a menu or a
  question the bar is as before. Its hint replaces the mode's, longest form
  first: `F3 log · Esc messages` or `F3 log` in `WRITE`; in `MESSAGES`
  `F3 log · i write` or `F3 log`, and on a row with a message menu (D§8.6)
  `Enter actions · F3 log · i write`, `Enter actions · F3 log` or
  `F3 log`; in `ROOMS` on a room
  of the notice's server `F3 log · Enter go` or `F3 log`, on its heading `F3 log
  · i write` or `F3 log`, and on another server's row the usual hint. The away
  hint, `Return made a new line?`, the outbox's `↑ retry or discard`, a menu's
  `Esc back`, the message menu's `↑↓ move · Enter · Esc` and the selection
  mode's `Enter retry` and outbox-row keys win over it.
- After a reconnect the status bar says so for a minute (D§5.1), so a
  restart is noticed at the time too.
- Editing is by actions, not by an editor of the files: adding a server is
  the sign-in (D§7.1), removing it is signing out, with a confirmation. The
  UI never rewrites `config.toml` (D§7.1). Opening it in `$EDITOR` is
  Preferences' `e` (slice M2.2h2, docs/PLAN.md).
- `apron-tui servers` (`docs/briefs/fix-servers-command.md`) lists, from
  the files alone, each server's address without its query, the stored
  account's scheme and `user_id` (never the token), and its state and log
  directories. The panel differs: its `Account` row is this run's latest
  sign-in, not the stored account, and it has no row for the logs. The
  command reads no `config.toml`, connects to nothing, takes no lock and
  writes nothing.
- `apron-tui check [<address> ...]` (2026-12-05, ahead of the panel)
  prints what the panel's top shows of the server frame (title, protocol
  version, `agent`, sign-in schemes, capabilities) without signing in:
  `client.DialBare`, then close. It asks about an insecure address as
  `tail` does (N79).

### 8.14 Preferences

Added 2026-12-05 at the user's request, after the web client's
Preferences dialog; split into slices h1–h6 (docs/PLAN.md row h). Slice
h1 (the M2.2h1 mockup, agreed 2026-12-06) shows the settings; slice h2
(the M2.2h2 mockup, agreed 2026-12-06) applies `config.toml` without a
restart; slice h3 (the M2.2h3 mockup, agreed 2026-12-06) sets the
server's pause and mutes; slice h6 (the M2.2h6 mockup, agreed
2026-12-06) creates a starter `config.toml`. The program never rewrites
it (D§7.1).

- **An overlay, as help** (decision 2A): `F2` anywhere, as htop's setup
  next to `F1`'s help, and `,` in selection mode and the sidebar cursor,
  where a comma is not typed, so the phone keyboard reaches it (decision
  1A). `Esc` or `q` closes it; `j`/`k`, the arrows, `Shift+↑`/`↓` and
  `PgUp`/`PgDn` scroll it, never the pane under it; `F1`,
  `F2`, `F3` and `,` in it do nothing; `Ctrl+K` swaps it for the switcher, as
  in the help. The badge is `PREFS`, on white (cyan is the sidebar
  cursor's). Like the help, it covers the pane: nothing is read under it.
- **The file:** `Read at 09:02 from ~/.config/apron-tui/config.toml` and
  `To change: e edits it in nano; or edit it elsewhere, then r`; without
  a file, `No config.toml: every setting is its default` and `To change:
  e creates it, every setting commented out, and opens it in nano.`
  (slice h6); `config.toml` a symlink to a missing file: `To change: e
  opens it in nano. config.toml is a link to ~/dotfiles/apron.toml,
  which is missing.` The path is the one read, with `~` for the home directory. Keys
  the build does not know are named, in the warning color: `! Unknown
  key notfy: ignored (a typo, or a newer apron-tui's).` (at most five);
  the file has no version (D§7.7), so they are never an error.
- **Each setting** (decision 4A): `notify`, `notify_about`, the status
  record, `title_unread` (Notifications; slice M3.11a,
  `docs/briefs/M3.11a.md`, `false` by default), `away_after`,
  `idle_after`, `return_key`, `input_history_mib` and `up_edits_last`
  (Typing; slices M2.3a, M2.3e and M3.5a3, the last
  `false` by default), `ascii`, `mouse` (Display; slice M2.4g,
  `docs/briefs/M2.4g.md`), `terminal_links` (Display; slice M3.10l,
  `docs/briefs/M3.10l.md`, `true` by default), `auto_pictures` (Display;
  slice M4.3a, `docs/briefs/M4.3a.md`, `off` by default), and colour, in
  sections.
  Name, value and source on one row (a name longer than its column,
  `input_history_mib`, followed by one space), the source at the right
  (`config.toml` in bold, `default`, `locale`, `NO_COLOR`, `/set, until
  quit` for `return_key`, `/mouse, until quit` for `mouse`), or
  before what it does where it does not fit; what it does and the values
  it takes below, dim. A value set to its default in the file still says
  `config.toml`. The status record row says `on`, `asking the terminal`,
  or `off` and why (the terminal did not answer, or `notify` leaves it
  out). The row `banner` follows it (slice M4.5a, `docs/briefs/M4.5a.md`):
  `on` with the sequence (`on, OSC 777`) and whether `notify` forces it,
  `asking the terminal` (for 2 s), or `off` and why (`notify` leaves out
  `"desktop"`, or `This terminal is not known: "osc777" or "osc9" in notify
  forces one.`). In tmux (slice M4.5b, `docs/briefs/M4.5b.md`) the line
  under an `on` row says `Sent while you are away. tmux needs
  allow-passthrough all.`, or `notify forces it, in any terminal. tmux needs
  allow-passthrough all.`
- **When config.toml has changed** (decision 5A): each opening reads the
  file again, off the update loop, and compares it with what was read
  last. Changed: `! Changed at 14:31. r applies it.`, in the warning
  color; a file that does not load (the config's own error, with the
  paths as shown): `! Changed at 14:31, and it does not load: ... e
  edits it again.`, in red; changed with a `servers.toml` that a
  restart would not load: `! Changed at 14:31. r applies it; a restart
  would fail: ...`; a file as read that a restart would still not load
  (its mode, a broken `servers.toml`): `! A restart would fail: ...`.
  The last recheck's notice stays until the new one answers, so the
  rows do not jump. Nothing watches the file, and opening never applies
  it (h2's decision 4A).
- **Reload, `r`** (slice h2, decision 1A): reads `config.toml` again,
  off the update loop, with the checks of a start (the parse, the
  values, the ownership of V-S-7; not `servers.toml`, read at the start
  only), and applies all of it or nothing. Every setting applies at
  once: `notify` (the bell from the next message; `status` taken out
  clears the record, as on exit, and put back asks the terminal again;
  the banner from the next message, D§8.11: the terminal is asked for its
  name only if it was not asked in this run and nothing names it),
  `notify_about` (the record counts again), `away_after` and
  `idle_after` (measured again from the last input or focus change; as
  `r` and the editor's return are input, a new time starts from them),
  `return_key` (winning over `/set return`), `mouse` (when it changed,
  winning over `/mouse`; one that did not keeps its
  toggle), `up_edits_last`, `terminal_links` and `auto_pictures` (at once),
  `title_unread` (turned on, the count is in the title at once; turned
  off, the title is `apron-tui` at once),
  `input_history_mib` (a lower limit
  drops the oldest entries at once, D§8.3), and `ascii`
  (everything is drawn again). `servers.toml`, the locale and `NO_COLOR`
  need a restart; the overlay says so. The overlay stays open and marks
  each setting that changed with a green `✓` (`*` in ASCII), with `✓
  Applied at 14:32: notify, ascii.` at the top, until it opens again
  (decision 3A), an `e` ends, or a reload finds the file changed or not
  loading. The file as before: `Read again at 14:32: nothing has
  changed.`; while the marks of an apply show, they stay, and the line
  says `✓ Already applied at 14:32: notify, ascii.`, with the time and
  the settings of that apply (`e` applies on the editor's exit, which
  clears the marks first, so an `e` that leaves the file as it was says
  `nothing has changed`). Only comments changed: `no setting changed`. A
  file that does not load: `! Not applied: ... In effect: as read at
  14:02. e edits it again.`, in red, and every setting stays.
- **Edit, `e`** (slice h2): runs `$VISUAL`, else `$EDITOR`, else `vi`
  (decision 2A; as git), through `/bin/sh -c '<editor> "$1"' sh <path>`,
  so `EDITOR="code -w"` works and the path is never part of the shell's
  text, on the file itself (a symlink into a dotfiles checkout stays
  one). It creates the config directory (0700) when it is missing,
  and, when there is no `config.toml`, the starter file (slice h6,
  D§7.1) before the editor opens: decision 4A, so the editor opens the
  real path. Anything at the path, a symlink to a missing file
  included, is opened as it is. On return, status 0 says `✓ Created at
  14:32: no setting changed.` or `✓ Created at 14:32 and applied:
  notify.`; any other status adds `config.toml was created, every
  setting commented out.`, and the file stays (it sets nothing): `e`
  then edits it. The terminal goes to the editor (Bubble Tea's
  `tea.ExecProcess`), and a Ctrl+C there goes to the editor, not to
  apron-tui (it ignores SIGINT until the editor's exit is reported). The
  input's editor (`Ctrl+X` `Ctrl+E`, `Ctrl+G`; slice M4.1d2,
  `docs/briefs/M4.1d2.md`) shares the command, the terminal and the Ctrl+C
  rule, on a file of its own; what its exit does is in "The editor", D§8.3.
  After `e`, status 0 reloads as `r` does, any other applies nothing, as `git
  commit` aborts: `! Your editor (nano) exited with status 1: nothing
  applied.`; 127 (not found) says to set `$VISUAL` or `$EDITOR`. An
  editor back within a second with the file as it was (one that opens a
  window and does not wait): `! Your editor (code) returned at once. If
  it opens a window, set $VISUAL to a command that waits for it, such as
  "code -w".` Coming back counts as input, but reads nothing: the
  overlay still covers the pane (N107). While the editor has the
  terminal, Bubble Tea's loop waits for it, so each session's events are
  held in a queue of up to 4 096 events or 64 MiB (D§4.6), a room's views
  coalesced to its latest (`client.Relay`): the sessions keep reading
  their connections and answering pings, and the screen, the bell and the
  status record catch up on return. The events held are judged by the
  settings in effect when they are taken, which on return may be before
  the edit's reload: at most one bell (the rate rule) for a `bell` just
  taken out. A transient notice held is placed when it is taken (N17).
- **Each server** (decision 3A): a section per server of
  `servers.toml`, its name drawn as in the sidebar, marked `on the
  server` (`set in another client` before slice h3): `status`, your
  chosen status (§4.5.1), read-only, with what others see (`dnd` before
  slice h5), notifications paused and
  until when (a mute of everything, §4.5.3), and the muted rooms by
  sidebar label, each with its end, in sidebar order; a thread of a
  muted room is not listed, and a thread muted on its own shows as
  `#room › thread` (N104). An end shows its day when not today and its
  year when not this year; a mute past the client's cap of a year shows
  none. They follow the events live, and a timed pause or mute drops out
  by the local clock at its end, without waiting for the server's `mute:
  false` (§4.5.3, N103; the session sends no event of its own then). A
  server not signed in, or signed out, says `Not known until signed in`;
  between a sign-in and Live, `Not known until the connection is live`
  (N102), and so does a server signed in to again from the UI, from the
  new session's start, before its sign-in is in: nothing of the old
  session's pause, `dnd` or status is kept. While disconnected after it was
  Live since its latest sign-in, the last values, `As of the last
  connection`, in the warning color: `Not connected: p and m send
  nothing.` A server whose frame lists no `status` says `No status or
  mutes on this server (no status capability).` The overlay ends with `s
  on a server's heading in the sidebar sets your status; p pauses every
  server; m in the sidebar mutes a room.`
- **Pause and mute** (slice h3, the M2.2h3 mockup, agreed 2026-12-06).
  Both are the server's setting, a `status` request with `mute`
  (§4.5.3), never `config.toml`'s. `p` in the Preferences opens the pause
  menu, for every server that is live and lists `status` (decision 1A),
  naming the others (`Home Lab has no mutes`, `is not connected`); a
  server that connects later is sent nothing. `m` on the sidebar cursor
  (D§8.4) opens the room's menu; under 60 columns there is no sidebar,
  and `/mute` and `/unmute` do it for the room in view (slice M3.1b3;
  the user's choice). A menu is
  a numbered box (decision 5A): a digit, or `j`/`k` and `Enter`, chooses;
  `Esc` or `q` sends nothing; `Ctrl+L`, `Ctrl+T` and `Ctrl+K` work as
  the D§8.2 Menu row says. The pause menu: `Resume all` first while a
  server is paused (also by another client), then `For 1 hour`, `For 8
  hours`, `Until tomorrow` (9:00 by the local clock, `Until this morning`
  before 9:00, sent as the seconds until then, as the web client) and
  `Until I resume`. A room's: `Unmute` first while it is muted, then for
  1, 2 or 8 hours and `Until I unmute`; a thread muted with its room
  offers only `Unmute #room`, which unmutes the room and its threads
  (N104). Only the `status` that comes back changes the screen (decision
  3B): `Example Chat: #random muted until 15:30.` in the status bar; a
  `{}` without it changes nothing on screen and goes to the debug log
  (N110). An error says nothing changed, in the server's words through
  `sanitize` and cut at 200 characters, as a failed post's, with the
  wait of a `retry_after` as the outbox says it (`in 5s`, `in 2m 00s`,
  `at 14:52`): `! Example Chat: Too Many Requests; try again in 5s.
  Nothing changed.`; nothing is retried on its own. A server that is
  not live, or lists no `status`, is sent nothing (no queue: these
  writes stay outside the outbox, D§5.4), and a connection that ends
  before the answer says `the connection ended before it answered. Its
  mutes come back when it reconnects.`
  (§4.5.4). A session that ends for good (a sign-out, or a failure
  before the first sign-in) answers no request it had not sent: the
  `asking…` ends with it, and its notice is the sign-out's or the
  failure's; a menu still open then sends nothing and says the server
  is not connected (the pause menu, with no server left to send to,
  says `No connected server has mutes.`). A request with no answer in
  30 s ends with
  `! Example Chat: no answer in 30 s.`, so the key can
  ask again; a `status` that comes later still changes the screen. One
  request at a time per room and per server's pause: while one waits, the Preferences row says
  `asking…`, and the key says so again instead of sending. The sidebar's
  muted mark is D§8.4's; `paused` in the status bar is D§8.1's (decision
  7A).
- **A menu in a short terminal.** The message menu has a placing of its own
  (D§8.6 "The message menu"; slice M4.1e2, `docs/briefs/M4.1e2.md`). Where the
  rows above the status bar (the height less 1) are fewer than the box's top
  border, title, rows under the title, blank row and all choices together, so
  that it would cut a choice, a mute, status or pause menu has its short form:
  the title in the top border, then the choices, with no blank rows and no keys
  row; spare rows take first the rows under the title (all or none), then the
  bottom border. Where not all choices fit, the window of them keeps the
  cursor's in view (the last row once it moves down past the first window) and
  the top border's right end says which show, `1–2 of 4` (ASCII `1-2 of 4`). The
  box is as wide as the full box, or wider where the title and the count need
  it, up to the menu's maximum (52 cells, 60 for the status menu, no more than
  fits beside the sidebar; all of the screen under 60 columns), and is placed as
  the full box is. Only a title too long even for that is cut, with the
  ellipsis, the count whole. The keys are the same: a digit chooses its choice
  also when that is not in view.
- **Your status** (slice h5, the M2.2h5 mockup, agreed 2026-12-06). Your
  chosen status is the server's, kept with your account and shown to
  others, and can differ by server (§4.5.1), so it is set on the server's
  heading in the sidebar (D§8.4), not here: `s` there opens a numbered
  menu as h3's, for that server only, its cursor on the status in effect,
  marked `●` (ASCII `*`). It offers what the server takes, each with what
  others see: `Online` (others see online, or idle), `Do not disturb`
  (dnd; nothing rings) and `Invisible` (offline) when `server.status`
  lists them, and `None` (no status); a server that takes neither says
  `Online and None only`. Other values of `server.status` are not offered
  (N111). Choosing the status in effect sends nothing. It is sent as `me
  {status}`; only the `you` that comes back, in the result or a `user`
  notification, changes the screen (decision 5A, §4.5.2): a server that
  keeps another value is shown as it is, `! Example Chat: your status is
  None; it did not keep Invisible.` Errors, a server that is not live or
  lists no `status`, and a connection that ends before the answer say
  that nothing changed, as h3's (a session that ends for good ends the
  `asking…` with no notice of its own, as h3's); no answer in 30 s says
  so, and an answer
  that comes later still changes the screen unless a newer one came
  first. A `you` without `status` keeps the status shown (N112). Another
  account (§3.3.3), or a server frame without `status`, drops it and
  your mutes too; a connection's first frame leaves the mutes to the
  sign-in that follows it (N159). While the current frame lists no
  `status`, at the sign-in too, a mute or a chosen status of yours that
  comes is not in force and changes nothing on screen, also one a server
  sends in answer to `/mute` or `/status` as a command (D§8.7). If no
  frame of the connection has listed `status` yet, what comes from the
  sign-in's result on is held, the latest status and the mutes within
  their limits (D§4.6), and the first frame that lists `status` puts it in
  force; it ends with the connection, and another account drops it. Once a
  frame has listed `status`, what comes without it is ignored, until a
  frame lists `status` again and the server sends it anew (N159 (c)). One
  request at a time per server, `asking…` on the heading meanwhile. Under
  60 columns there is no sidebar: `/status` does it (slice M3.1b3). Idle
  reports do not change: they report the presence, which is apart from the
  chosen status.

### 8.15 Command conventions

How the commands of the input (D§8.7) and of the command line are named,
take their arguments and answer, so that each new command follows them
instead of deciding them again (agreed by the user, 2026-12-18, at the
start of M3.2, as an answer to revisit as the project learns more). A
slice that adds a command cites this section, and states only where it
departs from it. What came before it keeps its names and texts (below,
"Exceptions").

**Names.**

1. The word other chat clients use (IRC, Slack), where one exists:
   `/join`, `/leave`, `/nick`, `/status`, `/mute`, `/thread`, `/quit`,
   and for rooms `/create`, `/rename`, `/topic`, `/invite`, `/remove`.
   The user chose familiar words over one word per object (`/room
   create`), after a side-by-side mockup (docs/mockups/m3.2-room-
   management.html).
2. A variant is a word of its own, with a hyphen: `/create-private`.
   Never a keyword inside free text: `/create private beta` would take a
   room titled "private beta" for a private room titled "beta".
3. With no familiar word, the object then the action, as the server's own
   commands and the convention of spec 4.1 are (`/server title`, `/emoji
   add`).
4. No aliases: each command has one name.
5. A local command hides the server's command of its name while the
   server's frame has the capability it needs (N116): a server's own
   `/invite` or `/topic` cannot then be reached from the input. Accepted
   for these words; a new one is checked against aprond's commands.
6. On the command line the same words: `apron-tui <command> [flags]
   [arguments]`, a group as `<object> <action>` (`config init`).

**Fields.** A command that sets one field of the room (`/rename` its
`title`, `/topic` its `description`) sends only that field (spec 4.2.4).
`/topic` with no text clears it, as spec 4.1's convention clears, and its
end says what it held (`cleared the topic of #ops (was: pager rota)`), so
a stray Enter can be undone by typing it again. `/rename` with no title
gives its synopsis. The value the room has already, compared exactly with
its record as the client holds it (as N142): `#ops already has that
topic; nothing sent`, the line saved. Only while the server is live and
its rooms are listed on this connection; otherwise the line is queued
and the outbox checks it when its turn comes (D§8.7).

**Arguments.**

- Free text is last and is the rest of the line, with spaces at either end
  dropped. Inside it nothing is a keyword. One exception, agreed 2026-12-31
  (the user) and built with slice M4.4b1: `/topic -delete`, as the whole
  text, clears the topic. Any other single word that starts with `-` is
  then refused with the synopsis and nothing is sent, so that a slip such as
  `-del` does not become the topic.
- A room is written `#name`, a person `@name`. One leading `#` or `@` is
  dropped first, as `/join` does, so the bare name works as well.
- A room is looked up as `/join` does (D§8.7). A person is looked up by
  `user_id` exactly, then by the name the client keeps for them (D§4.3), as
  `sanitize.Ident` shows it, case ignored (Unicode simple folding), among the
  members of the rooms the client holds on the server in view (the listed
  members, then the memberships above the list), joined or not, through the
  people index (D§4.3; slice M3.2a5, brief docs/briefs/M3.2a5.md, B1 to B11).
  Two or more matches say `@Bob matches 2 people: use the user_id (u_17, u_42)`,
  a warning, the draft kept and the line not saved: the count is every match,
  the IDs the first three sorted by `user_id`, then `, …`, each through
  `sanitize.Ident` and cut to 20 cells, with ` [≈]` (ASCII ` [~=]`) after one
  that `sanitize.Ident` would change. One match is sent to its exact `user_id`,
  also when `sanitize.Ident` would change it. No match and a valid ID (spec
  2.4): sent as typed, and the server answers. No match and no valid ID: the
  command says so, the draft kept. The texts name a person found by ID or by
  name as the pane names an author (D§4.3): the kept name, or `Name (@user_id)`
  when another user of the index has the same collision key, as their name or
  their `user_id`, or the name could pass for something else, as one that starts
  with `~`, `@` or `#` (D§4.3); the ID as typed when the index holds no name for
  it. The name is cut to 40 cells, ending in `…` (ASCII `...`), and an ID after
  it is not counted
  among them: it is cut to 20 cells, with ` [≈]` after one that `sanitize.Ident`
  would change or cut, or that holds an ellipsis of its own. A person found by
  name, whose `user_id` is not exactly the argument, is named `Name (@user_id)`
  in the waiting, done and error texts (the failed line stays as typed, B7),
  whatever that says: `/invite @u_42` that finds someone named u_42 with the ID
  `u_99` says `adding u_42 (@u_99) to #ops…`, so that an ID a name took is seen
  (B10). The name is cleaned and cut as above, then the ID follows, marked and
  cut as below.
  The ID of a person found by name is shown through `sanitize.Ident` in at most
  20 cells and compared with the argument as typed (one leading `@` dropped).
  - Both are compared as `sanitize.Ident` shows them, cluster by cluster. A
    difference is one of case (of ASCII letters alone), a look-alike or a plain
    one, as one ID ending before the other is. In a look-alike `sanitize.Key`
    gives both sides the same key, as many clusters on either side as that
    takes: `rn` looks like `m`, and the one character `ﬃ` like `ffi`. A blank
    (white space or U+2800, whose key alone is empty) that only one ID has is
    a look-alike too.
  - It carries the mark ` [≈]` (ASCII ` [~=]`), once, when any of these holds:
    - The whole IDs have the same `sanitize.Key` and differ by more than the
      case of ASCII letters: `/invite @alice` that finds the ID `aIice` (a
      capital I) says so. Case alone is no look-alike here, so `/invite @Carol`
      that finds `carol` has no mark (the user, 2026-12-21), while the Kelvin
      sign against `K` has one.
    - The whole keys differ, and a look-alike and at least 5 cells of the ID
      come before the first plain difference: `aIice-on-call-rotation-2` for
      `alice-on-call-rotation-1`. With fewer cells there is no mark, so that an
      unrelated ID that only begins with a look-alike has none: `0193af…` of
      someone named Olivia (the user, 2026-12-21).
    - The whole keys differ, but no difference is a plain one, and one is a
      look-alike, at any length: `ab` for `a b`.
    - `sanitize.Ident` would change it.
    - It holds an ellipsis of its own, `…` or, with `--ascii`, also `...`,
      since it then reads as a cut one.
    - `sanitize.Ident` cuts it at 64 cells (`sanitize.IdentCut`), since what
      comes after them is neither compared nor shown.
  - One wider than 20 cells is cut as the matches' IDs are, unless that would
    hide its difference from the argument: the first plain one, or, when the
    whole keys are the same or no difference is plain, the first of any kind.
    Then it is the first 5 cells, `…`, and in the cells left a part that
    starts 4 cells before the difference, with `…` at its end when more
    follows; when all from there to the end fits, as much of the ID's end as
    fits. Both ellipses count among the 20 cells (`...`, three cells each,
    with `--ascii`), and a cluster that doesn't fit is left out, never the
    first that differs: `3f2a9c10-7b1e-4c55-9d02-aa10ffee1235` typed with a 4
    at its end shows `3f2a9…2-aa10ffee1235`, and the ID ending in `rotation-2`
    above `aIice…all-rotation-2 [≈]`. One that `sanitize.Ident` shows the same
    as the argument is cut as the matches' IDs are. The `…` of
    `sanitize.Ident`'s own cut counts as the ID's last cluster and is drawn as
    the others are (`...` with `--ascii`).
  - The short question on a narrow bar gives the ID fewer cells (Questions,
    below), by the same rules. Where they are too few for them, the cells
    before the difference go first, then those of the ID's start, as many as it
    takes for the difference's first cluster to show.

  Such a person is also asked about before anything is sent
  (Questions, below): a valid ID can't be told from a name, so the typed one
  may have found someone else.
- A command that takes nothing says `<command> takes nothing after it`
  when it gets words, the draft kept.

**Target.** The room or thread in view, on its server; a thread is a room
(spec 4.2), so `/rename` in a thread renames the thread. `/create` makes a
top-level room on the server in view, `/thread` a thread of the room in
view, and of its parent room when a thread is in view (slice M3.7a1,
docs/briefs/M3.7a1.md; N80). `/create-private`,
and a `/thread` asked for as private, check the room they get for
`private: true` (spec 4.2.4; N124).

**Capabilities and the server's commands** (N116). A command that matches
a request runs locally when the server's frame has its capability, or is
not known yet. Known to lack it: the line goes to the server as a
`command`, as typed, where the server has `command`; else `<server> has
no <what>` (`has no rooms`), the draft kept. Commands of the client
itself, which match no request, are never sent (the "never sent as a
`command`" rows of D§8.7), nor is a line that looks like a path (D§8.7,
"Attaching a file"). `//` sends a line that starts with `/` as a
message.

**Texts.** As `/join` and `/leave` (D§8.7):

| When | Text |
|---|---|
| Waiting | `<verb>ing <target>…` (`renaming #ops…`), counted in `N unsent`; quitting asks about it |
| Done | on the request's result, dim, for 10 s or until the next key, with the value typed (`renamed #ops to #incidents`) |
| The server's error | the box (D§5.4), titled `not <done>: <target>` |
| `unsupported` | the box, with words of its own (`Example Chat cannot add people to rooms`), never retried |
| An outbox failure | `<line> failed: <words>; it is in the input history`; where a write of `/create`, `/thread`, `/rename`, `/topic`, `/invite` or `/remove` may have run with no usable answer, `<words>` starts `it may have <did> already: ` (the exceptions, which say it last or not at all: a server that has no `rooms` now, N146, or is too old, N158, and a `/rename` or `/topic` too late to send again, D§8.7) |
| Nothing to change | `… already …; nothing sent`, the line saved |
| Wrong arguments | the command's synopsis (`/invite @user`), as a warning, the draft kept and not saved |
| Signed out, or the session ended (`Closed`) | `<server> is not signed in: nothing sent`, the draft kept |
| Offline | queued in the outbox, as a post is (D§5.4); except what D§5.4 never queues (`status`, `me {status}`): `<server> is not connected: nothing sent` |

Server text in any of them is sanitized (D§9.1). A line that ran is saved to
the input history and the draft cleared; a line refused keeps the draft.

**Questions.** The commands of this section ask a `y/N` question in the
status bar only before what is hard to undo (leaving a private room, sending
a file; the app's other questions: D§8.2, Confirm), and before `/invite` or
`/remove` of a person found by a name that is not exactly their `user_id` (one
that differs only by case is another person's: the user, 2026-12-21), in
public and private rooms and threads: in a private room the wrong person added
can read it until `/remove` (docs/briefs/fix-typed-id-name-question.md).
Anything but `y` sends nothing. A person found by `user_id`, exactly as typed,
and a valid ID that no one held has or is named, are not asked about; the
gates, `matches N people`, `no one here is called` and `/leave leaves the
room` come before the question. Nor is a member chosen in `/remove`'s
`@` popup (D§8.8), also one listed for their name: `Enter` there puts their
`user_id` in the line, and the next `Enter` finds them by it. It is kept that
way (the user, 2026-12-21), since the chosen ID shows in the input before
anything is sent.

The member list's menu has no row to remove someone, so it asks nothing here
(slice M4.4a2, `docs/briefs/M4.4a2.md`; removing from it is planned, M4.4a8):
`/remove` is the way.

The `/invite` and `/remove` question:

- It asks `add u_42 (@u_99) to #ops? y/N` (`remove u_42 (@u_99) from #ops?
  y/N`), the person and the room named as in the waiting text, as they were
  when the line ran; where that does not fit, `add @u_99? y/N` (`remove
  @u_99? y/N`), the ID marked and cut as in Arguments: at most 37 cells, 38
  with `--ascii`. On a bar where that does not fit even without the badge, the
  ID is cut to the cells left, so that its mark and `? y/N` show whole at every
  width the app draws (from 30 columns). The bar's width when it is drawn
  counts, so a resize while it asks cuts the ID anew; the long form and the
  other texts do not change with the width.
- For its first 500 ms keys are dropped, `Ctrl+C` aside, which is a no at
  once. Then `y` or `Y` queues; any other key says `nothing sent`, the draft
  kept and the line not saved, but a `\n` that is not Return (`Ctrl+J`)
  does nothing.
- `y` queues the write to the `user_id` named, in the room named, whatever
  the people index holds or the view shows by then. When the view moved, the
  line goes to that room's history, and that room's parked draft clears if it
  still holds the line: any other draft and its reply stay (slice M4.1a2),
  and so does the input.
- At `y`, first match wins, each sending nothing and keeping the draft:
  another `user_id` of yours than the one known when it asked, `nothing sent:
  you are signed in as another account now`; signed out or the session ended,
  `<server> is not signed in: nothing sent`; a `/remove` whose person is you,
  your ID not known when it asked, `/leave leaves the room`.

**One line.** A local command is one line: a line break inside says
`<command> takes one line` (slice M3.1b1). Bidi controls are removed from
what it sends (decision 6).

**Help.** Each local command has a synopsis and one line of help, and
`/keys` lists the ones that work here (D§8.2). The help says where a
command of the server does nearly the same thing (aprond's `/kick` beside
`/remove`).

**The command line.** Flags are long, lower case, with hyphens
(`--token-stdin`); a flag that is on or off takes no value; a new
command's one question is answered by `--yes`. A server address is an
argument. Server data goes to stdout and stderr only through
`internal/out` (D§2); messages for the user go to stderr. The exit status
is 0 for success, 1 for an error, 2 for a mistake in the command line. A
command that is added or changed updates docs/COMMANDS.md (a UI
command or key, docs/GUIDE.md) in the same PR.

**Exceptions.** What came before this section keeps working as users
learned it:

- Names: `/add-server <address>`, `/read` and `/read all`, `/set return
  cr|lf`, `/reconnect`, `/mouse`, `/keys`, `/notify test` and `/upload`.
- Texts: `/nick` (`› /nick Ada — <message>`) and `/status`, `/mute` and
  `/unmute` (the `s` and `m` menus' words), D§8.7.
- Flags that answer a question under their own names: `login --replace`,
  and `--insecure` on `login`, `tail` and `check` (D§7).

A change to one of them is a decision of its own. The server panel is
opened by `/log`, never a local `/server`, which would hide aprond's
`/server` (D§8.13; slice M3.10b).

---

## 9. Security

A terminal executes what it is sent. Every server string is hostile input.

### 9.1 Sanitization pipeline

`sanitize.Safe` is a struct with an unexported field. Only package `sanitize`
can make one. Every drawing helper in `ui` and `render` takes `Safe`, not
`string`, for anything that came from a server. So an unsanitized string does
not compile into a draw call.

| Function | For | Keeps |
|---|---|---|
| `sanitize.Line(s)` | Error messages, status values, file titles, notification text, labels | No line breaks: `\n`, `\t`, U+2028, U+2029 become one space |
| `sanitize.LineCells(s, cells)` | A card's description, or its site's name (D§8.10) | As `Line`, cut at the caller's width, without what draws nothing: each run of white space, U+2800 included, is one space, none at the ends, and default-ignorable characters stay only inside a word, at most 8 in a row |
| `sanitize.Ident(s)` | **Identity fields:** names, titles, `user_id`, `room_id` | As `Line`, and also removes every default-ignorable code point and format character (step 5), and collapses each run of white space to one space, trimmed |
| `sanitize.IdentWhole(s)` | A thread's title prefilled from a message (D§8.6), which the caller cuts at a word | As `Ident`, without the cut of step 8: the caller bounds `s` |
| `sanitize.IdentBanner(s)` | A name in a desktop banner (D§8.11) | As `Ident`, without `;`, `<` and `&`, which go before the cut: the caller bounds `s` |
| `sanitize.Block(s)` | Message text, descriptions, `welcome`, code blocks | `\n` and `\t`; U+2028/U+2029 become `\n` |
| `sanitize.Load(s)` | Message text that `e` puts into the input (N177) | Block's removals and nothing added: no `␛`, no `◌`; `\n` and `\t` kept; `\r\n`, U+2028 and U+2029 become `\n`, and so does a lone `\r`, which Block removes. Returns a plain string, not `Safe`: it goes into the input, which draws it through `Line` |
| `sanitize.URL(s)` | Every URL that is shown, opened, or copied | D§9.3 |
| `sanitize.Outgoing(s)` | Text that the user sends | Removes only the bidirectional controls of step 4 |

`Line`, `Ident`, and `Block` do, in this order (`Load` does too, but puts
no `␛` (step 2) and no `◌` (step 6), keeps `\t`, and makes a lone `\r` a
`\n`):

1. Replace invalid UTF-8 with U+FFFD.
2. Remove complete escape sequences: CSI, OSC, DCS, APC, PM, SOS, and
   two-byte ESC sequences, in their 7-bit and 8-bit forms, so no `[31m`
   residue stays. `Block` leaves one visible `␛` in place of each removed
   sequence, so that a reader here can tell that another client shows
   something different (S-M3). `Line` and `Ident` remove them without a trace.
3. Remove every remaining C0 control (U+0000–U+001F, except as kept above),
   DEL (U+007F), and every C1 control (U+0080–U+009F).
4. Remove **all** bidirectional controls (decision 6): the overrides and
   embeddings U+202A–U+202E (§3.5.2), the isolates U+2066–U+2069, and the
   marks U+200E, U+200F, U+061C. A terminal cannot isolate the direction of a
   string as §3.5.2 asks, so the client removes what could reorder the text
   around it (N1). The view overlay shows them as placeholders (D§8.6).
5. `Ident` only: remove Unicode `Default_Ignorable_Code_Point` (zero-width
   characters, U+2060–U+2064, Hangul fillers, tag characters, variation
   selectors, U+FFF9–U+FFFB, ...). `Line` and `Block` remove U+FEFF and the
   prepended concatenation marks (U+0600–U+0605 and their kind), which join the
   cluster after them and make the width table count it 0 cells.
   This breaks some legitimate names: ZWJ emoji sequences fall apart
   (`👩‍💻` shows as `👩💻`), and Persian or Sinhala names lose a ZWNJ or a
   conjunct. Identity fields are where invisible characters do harm, so the
   cost is accepted. `Ident` also makes each run of white space one space, with
   none at either end, and takes the blank U+2800 (an empty braille cell) as
   white space, so that padding a name with it changes neither what is drawn
   nor its collision key. `LineCells` does so too; `Line`, `Block` and `Load`
   keep U+2800.
6. Limit combining marks to four on one base. Put U+25CC before a mark (or
   ZWJ, ZWNJ, variation selector, tag character, emoji skin-tone modifier)
   that has no base: at the
   start of the string, after `\n` or `\t`, or after a zero-width format
   character, so that it cannot attach to our own delimiter (S-L8). This works
   on runs of marks by Go's Unicode tables, not on the width table's grapheme
   clusters: a terminal with newer tables attaches marks that an older width
   table puts in clusters of their own.
7. Drop from the end of each line what would join with what the layout
   draws after it: a ZWJ or ZWNJ (`Line`), and a character that forms one
   cluster with a following space, such as U+0600 (a prepended
   concatenation mark). Text then measures the same alone as in a row.
8. `Line` and `Ident` only (not `IdentWhole`): cut to a maximum display width
   (512 and 64 cells; `LineCells` and `IdentCells`: the caller's), by grapheme
   cluster, ending in `…`.

Each row is then padded or cut to an exact number of cells from the client's
own width table (`sanitize.Fit`, with `sanitize.StringWidth`), so that a
cluster whose width the terminal disagrees about cannot shift a border or the
gutter. The table is the one Bubble Tea's renderer uses in grapheme mode
(x/ansi: `clipperhouse/uax29` clusters measured by `clipperhouse/displaywidth`),
which it turns on when the terminal grants Unicode mode 2027; `sanitize`
uses those two libraries directly, since it imports no Charm package (§2).
The layout and the renderer then measure every row alike: `FuzzShellView`
checks both.

A terminal without mode 2027 (Bubble Tea does not ask in Apple's Terminal or
over most SSH sessions, and some terminals do not know it) measures each
code point on its own, and so does the renderer. Until the terminal reports
the mode, the view draws each cluster whose width by code point differs from
the client's table, and every flag (rex draws one 4 cells wide there, the
renderer counts 2), as a stand-in of the same width (`sanitize.StandIns`):
a flag's letters (`US`), else the cluster's first code point, padded with
spaces (`👨‍👩‍👧` → `👨`, `❤️` → `❤ `). The layout does not change, and no row
moves a rule. Measured in rex: docs/TERMINALS.md. An address in the `o` view
never gets one: its bytes are percent-encoded there instead (D§8.6). The title
of a card that is no file's gets them before the card is laid out, and the
blanks that pad them are collapsed with the title's own, so that no stand-in
draws a title with the two blanks that stand before a host (`standInTitle`,
slice M4.6a; D§8.10).

Where it is applied:

| Data | Path to the screen |
|---|---|
| Names, titles, IDs | `sanitize.Ident` |
| A card's `og.description`, or `og.site_name` of one that is no file's | `sanitize.LineCells` at 1024 cells: it is prose, so joined emoji and letters stay whole |
| Any other single-line server string | `sanitize.Line` |
| `plain` message text | `sanitize.Block`, then wrapping; URLs in it through `sanitize.URL` |
| `markdown` text, `description`, `welcome` | goldmark parse, then the renderer calls `sanitize.Block` on **every leaf it writes** (text, code, link text). Sanitizing only the input is not enough: CommonMark turns `&#27;` into ESC after parsing. Before the parse, each escape sequence of the source (`sanitize.EscapeRanges`, run on a view of the source in which each character reference to a C0 control, DEL or a C1 control is read as that character, except after a backslash) is replaced by a marker that no markdown element can start, end or split (two copies of a sequence are one marker, so a link label that holds one still matches its reference definition when both hold the same bytes; copies that differ, in letter case or white space too, do not match; a space, `)` or `[` inside an escape neither ends nor starts a link: the user's decision, 2026-12-20), and the sequence is put back where a leaf is drawn: so an escape is drawn as in plain text (one `␛`, nothing inside it styled, no mention or link from inside it), and a URL that holds one or runs on into one is no URL (an `http://`, `https://` or `ftp://` URL, in any case, that starts after an escape is drawn as a URL, whatever came before that escape, so a look-alike host in it shows as punycode, D§9.3, though right after an escape that ends in a letter, a digit or `_`, such as a CSI, it is text and cannot be opened; a `www.` one only where GFM starts one, at the text's start or after white space or one of `( * ~`, so right after an escape it stays text as written unless the escape's last character is one of those, as in `ESC[3~`; as in plain text; each host that a bare URL running into a sequence names still shows in ASCII, up to it, D§9.3). A link's destination gets the sequence back, as the source wrote it (but for a control string that a `&#13;` or `&#10;` ends, in a destination that is only text: it gets a terminator after its bytes, so that it hides nothing after it), before `sanitize.URL` reads it; a URL that opens, or is marked `[suspicious link]`, though it holds a control character (`net/url` takes a C1 control in the path and any after a `#`) is drawn whole, percent-encoded, so the text inside an escape in it shows where plain text hides it (accepted by the user, 2026-12-21; FuzzMarkdownHidesNothing leaves out that case only). A sequence that is open where it ends (a control string with no terminator, a lone ESC, a CSI or an nF escape with no final byte) hides nothing after it, a control string ending at a carriage return written as a reference (`&#13;`) as it does at a line end, even where what ended it is drawn as something else (a line end in a code span as a space, CommonMark 6.1; a `&#10;` in code or in a URL as written): it is put back as a whole sequence, which draws the same `␛`, in the view overlay too, which shows the source's bytes in its place and the text after it as the pane does (`sanitize.BlockShownAs`). A sequence spelled with control references (`&#27;]0;…&#7;`, alone or mixed with raw bytes) is taken out with the raw ones, wherever it is: so a code span or block holding `&#27;[1m` draws one `␛`, and a bare URL or autolink holding it is no URL; a backslash before the `&` (`\&#27;`) keeps the reference as written, unless the backslash is inside an escape sequence or ends one (ST, the final byte of a CSI or an nF escape such as `ESC ( \`), which makes it part of that sequence and escapes nothing (a backslash-escaped reference is inside a control string only if it comes before where the string ends with it unread, so one on a later line, past a `&#10;` or `&#13;` too, ends no unterminated string before it, unless a later sequence takes in that reference or its backslash, such as a C1 OSC on the next line that the reference ends or a CSI whose final byte is the backslash: the reference is then read for both, and the first string ends at it, as in the raw form; the cut depends only on the reference the string would end at, so an escaped terminator further on that a later sequence reads leaves it standing, and the string's later lines show where the raw form hides them: accepted by the user, 2026-12-26); inside a sequence only control references are read, and any other (`&#65;`, `&amp;`) stays as written, so `&#27;[&#65;bc` draws `␛c` as its raw form does and `[a](https://x.example/&#27;[&#65;bc)` opens `https://x.example/c` (the user's decision, 2026-12-20); a named reference and a reference outside every sequence are left for goldmark. |
| Raw HTML in markdown | The HTML block and inline parsers are removed from goldmark, so `<b>` is ordinary text (§3.5.2 "disable raw HTML"). |
| Links and every other URL | `sanitize.URL` (D§9.3). The client writes an OSC 8 link of its own only on an `http` or `https` address it can open, and only where the visible text is exactly that address (D§9.3, step 4; slice M3.10l, `docs/briefs/M3.10l.md`). |
| Terminal embed bytes | Only into the VT emulator (D§9.4) |
| `append` live text | Decoded, edited (U+0008, U+000C), then treated as message text above |
| Window title | D§8.1. Never server data. |
| Everything a CLI command prints (`login`, `logout`, `tail`, `pipe`, `check`, `servers`) | `out`, which takes `Safe` and `render.Line` (D§2; besides, the echo of what is typed, printable ASCII only): a line's SGR is `render`'s own (the sign-in's welcome, D§7.2). The sign-in URL is printed as `sanitize.URL` gives it. A raw-mode prompt echoes printable ASCII only. |
| Notification text (OSC 9/777/99) | D§8.11 |

**The input widgets are outside the `Safe` type** (S-M11). Bubbles' textarea
takes a `string` and removes only control characters, not format characters.
So each path that puts server text into an input sanitizes it first:

| Path | Call |
|---|---|
| Edit: the server's copy of my message | `sanitize.Load` (N177: removals only, but a lone `\r` becomes `\n`; a tab stays) |
| Thread title prefilled from a message | `sanitize.IdentWhole`, on the message's first line as rendered (`render.TitleLine`), without the `␛` and `◌` that sanitizing adds |
| Completion inserts a `user_id`, `room_id`, or title | `sanitize.Ident`; an ID is inserted only when that leaves it unchanged (D§8.8) |
| A failed command or send returned to the input | `sanitize.Block` |
| The user's own typing and pastes | `sanitize.Outgoing` when the text is sent, and control characters by the widget |

The store keeps raw data. Sanitizing happens at the draw boundary, because a
save must send back the original fields (§4.4), and the emulator needs the
original bytes. The one case in which sanitized text goes back to the server
is an edit: it sends the message's text with only N177's removals
(`sanitize.Load`), plus what the user typed.

**Out of band, to the terminal** (D§8.11): the bell is one byte; the
status record's message is fixed words and counts, never server text, so
nothing from a server reaches the terminal's tab or panels. The terminal's
replies to the UI's queries (its background, the status query) are input:
Bubble Tea's decoder parses them, they are never echoed, and the shell
acts on their type only (`FuzzStatusReply`).

### 9.2 Names, mentions, and forged layout

- **Look-alike names** (§5.3; S-M2). The collision key of D§4.3 uses a small
  confusables table in `sanitize` (`golang.org/x/text` has NFKC and case
  folding, but no UTS #39 skeleton). Two users whose names have the same key
  are both shown with `(@user_id)`, but for one whose shown name is exactly
  their own ID (in a room's name, that one too); when a name has the key of
  another user's `user_id`, only the user with that name is, and the ID's owner
  keeps their name alone (D§4.3). The key uses NFKD, so that a look-alike base
  with a mark matches too, and maps the whole family `i I l 1 |` to `l`, and
  letters and symbols drawn like `#` or like `. ! , : ?` to that mark (`♯`, the
  click letter U+01C3 for `!`), but not the Arabic zeros, drawn like a full
  stop: room 10 would read as room 1 (D§4.3); a false positive costs only a
  longer label.
- **Mentions in text** (S-M1) show the `user_id`, not the free-text name. Two
  users cannot have the same `user_id`, but where users choose their IDs, two
  IDs can **look** the same. So IDs are compared under the collision key as
  well, and a look-alike ID is marked `[≈]` wherever it is shown (D§4.3;
  V-S-3).
- **Forged message lines** (S-M3). A body can contain lines that look like the
  pane's own lines, such as `12:04 alice  ship it` or `> bob: I approve`.
  Three things make the difference visible without color:
  - every line of a message sits behind the gutter column, which is drawn by
    us and which content cannot reach, so a forged header is visibly inside
    another message;
  - a reply quote has the `↪` marker (ASCII `>`) in the gutter column and its
    own style; a markdown block quote is drawn with `│` behind the gutter, and
    a `↪` written in text stays behind it too; an Apron link in it is drawn as
    its short label, in the quote's style, unless the quoted message is over
    1024 bytes (D§9.3; slice M3.10f, `docs/briefs/M3.10f.md`);
  - the quote of a linked message has the `↗` marker (ASCII `^`) in the gutter
    column, its second row two blank cells there and no gutter mark, and both
    its own style; a text that writes such rows stays behind the gutter. A
    display name is drawn from column 0, so one that starts with a quote's or a
    reply's mark, or is only `^` or `>`, is followed by its ID, which a narrow
    pane keeps. In the quote's first row a name or title that holds the row's
    separator is followed by its ID too (D§4.3; slice M3.10m,
    `docs/briefs/M3.10m.md`);
  - local rows carry the `apron-tui` mark; a local row that holds a
    server's error text starts with a prefix of ours (`server error: `,
    `"/edit" refused: `, `history unavailable: `, `failed: `; D§4.6,
    D§8.5), so the server cannot write a row that reads as one of ours.
- **Terminal embeds** can draw anything in their cells, also a fake pane. They
  are always inside our own border, and their colors end at it (S-L11).

### 9.3 URLs and links

Decision 7, with S-M4 and S-M10. **What is shown is exactly what is opened or
copied.** `sanitize.URL` produces that one string (the `o` view may
percent-encode an address that is no web address further, D§8.6). The two
exceptions, both drawn in a message, are the short label of an Apron link
to a joined room, in place of the address ("Apron links" below), and
`#` and a room's title in place of its `#room_id`, of which `y` copies the ID
(D§4.3; slice M3.10g, `docs/briefs/M3.10g.md`):

1. Parse with `net/url`. Accept only `http` and `https` for opening. Anything
   else is shown as text and cannot be opened. Each host that such a text
   names, and the userinfo before it (each part between `:` on its own), is
   shown in ASCII when it has a character outside ASCII (`sanitize.Hosts`): as
   step 3 converts it, and where that fails as punycode without IDNA's checks,
   else percent-encoded. A text names a host right after any `://`; after
   `http:`, `https:`, `ws:`, `wss:` or `ftp:`, in any case, and any run of `/`
   and `\`, which a browser reads the same (with none only at the text's
   start), but not when an ASCII letter, a digit or `_` comes right before the
   scheme (`news:/x` is a path); and at the text's start after two or more `/`
   and `\`, and from a `www.`. White space and characters that draw nothing in
   between are passed over, but for the latter alone between a `//` and a `/`
   or `\`, or the end: they are a host themselves, as for a browser. A host
   ends at a `/`, `?`, `#`, `\`, white space or the end; its
   port stays. An Apron link stays as written, whole: its `server` is an
   address to join. So do the rest of the text and an ASCII host. The `v` view
   shows the same hosts, with what sanitizing removed from one right after it
   (fix-unopenable-url-host).
2. A URL with userinfo (`https://chat.example@evil.example/`) is shown as
   text, marked `[suspicious link]`, and cannot be opened.
3. The host is converted with `idna` lookup mapping, without the STD3 rules
   that browsers do not apply either (so `dev_box.internal` opens). A non-ASCII host is
   therefore shown as punycode (`xn--…`). If the conversion fails, the URL is
   shown as text, its host in ASCII by step 1. So it is when the host is not
   ASCII and becomes one with a character that no browser or `net/url` takes
   in a host (`⁇` gives `??`, U+02DC a space, `｛` a `{`), or one that IDNA
   refuses in its turn (`0ℵ`): it would show two ways, or open as another.
4. The result is re-serialized, and every byte outside printable ASCII is
   percent-encoded (`net/url` leaves the query as it came). That string is
   what is drawn, what `o` lists,
   and what is opened or copied. It is never cut in the `o` view. There it
   starts at column 0 on rows of its own, with nothing of ours before or
   between its characters (D§8.6). In the message pane a long URL wraps behind
   the gutter. So that a terminal can open all of it, apron-tui writes it as a
   terminal link (OSC 8) in the message pane, threads included, and in the `o`
   view (slice M3.10l, `docs/briefs/M3.10l.md`), by these rules:
   - only an address that `Enter` in the `o` view may open in a browser: an
     `http` or `https` one that can be opened, not on the Apron links' host,
     with or without a browser on this machine; in `text <url>` the address
     alone. The address an image inside a link draws as `<url>` is one of its
     own, and so is one in the text of a link with no target
     (`[https://good.example/]()`), which draws nothing else; one in the text
     of any other link is not;
   - only where the visible text is exactly the address, and only in a frame
     that shows all of it: none while a part is scrolled out, folded, cut or
     covered by a popup;
   - none on two addresses drawn with nothing between them, or only ASCII
     punctuation other than brackets and quotes (`( ) [ ] { } < > " '` and a
     backtick), as they read as one. A bracket (other than `<`) or a quote
     right before the second leaves it its link, but not the first;
   - none on one over 2,048 bytes (limits table, D§4.6). A frame's links
     take at most 2,088 bytes for each of its rows: from the top down, an
     address that no longer fits in that has none, and a shorter one below it
     still may. It takes a screen full of very long addresses to reach it, as
     a table with one in each column;
   - none on an address with text against it that could read as part of it:
     right before it an ASCII letter or digit or one of
     `/ ? # = & @ % - . _ ~ +` (a `<` is looked past), or right after it an
     ASCII letter or digit or one of `/ ? # = & @ %`, also past ASCII
     punctuation (`<https://good.example>.evil.example`). It is decided on the text as
     drawn, whatever the styles, with the `~~` of struck text, and before it
     is wrapped; `o` still lists the address, except on an unsent message,
     where it does nothing;
   - for these rules on what stands beside an address, a character that takes
     no cell (U+200B, U+2060) counts as nothing, one with a mark on it as the
     character alone, and a full-width form (U+FF01 to U+FF5E), `。` (U+3002),
     `｡` (U+FF61) or `․` (U+2024) as the ASCII character it looks like. Other
     look-alikes (`∕`, U+2215) change nothing;
   - none in the `v` view, code, a reply quote, the status bar, the server
     panel, `tail` or the sign-in; terminal embeds are not touched (D§9.4);
   - each piece carries the whole address and an `id` of our own from a
     counter, never a server's ID; the pieces of one drawn address share it,
     no two on screen do, it stays while nothing moves, and the link closes
     before the gutter, a border or the padding;
   - nothing looks different, and `terminal_links = false` writes none. No
     terminal is detected.

**In running text**, plain or markdown, `http://`, `https://` and `ftp://`, in
any case, start a URL, but not right after an ASCII letter, a digit or `_`
(`xhttps://`), and so does a small `www.` at the text's start or after white
space or one of `( * ~`. Outside a URL, the host right after any other `://`
(`wss://`), and from a `www.` in capitals where a small one starts a URL, is
shown in ASCII as in step 1, but is no link: plain text, not listed by `o`. So
are the hosts of a URL that runs into an escape sequence (D§9.1). The other
forms of step 1 (`//host`, `https:/host`) stay as written there, as
`// комментарий` is ordinary text, and so does an `apron:?` link, unless a
letter, a mark, a digit or one of `_ + - . : / \ ? # = & @ %` right before it
makes it the end of something else (`web+apron:?`). There a host also ends at
one of `< > " '` and a backtick, as a URL does. What follows the last letter or
digit of a host that is only shown, with the marks on that (a closing `”`, a
`…`, a `™`, an emoji), is not part of it and stays as written; a symbol that
reads as a letter (`ⅿ`, `℮`) is. In markdown, a host that emphasis or another
inline element splits, or separates from its `://`, stays as written
(`wss://**bаnk**.example`): each run of text is read on its own. A mention that
runs into a host changed this way is plain text, without its name and its `[≈]`.

A URL's end drops ASCII punctuation (`? ! . , : ; * _ ~ ' "`), a `)` or `]` with
no opening one in the URL, and outside ASCII a closing quote or bracket
(`” ’ “ ‘ » « › ‹ 〞 〟 ） ］ ｝ ｣ 〉 》 」 』 】 〕 〗 〙 〛`) or a `…`, in any
order and number. A quote or bracket stays while the URL holds no more of it
than of the marks that open it (`/“Heroes”`). A quote outside ASCII also stays
while the URL holds an even number of it and none of its other opening marks, as
Swedish and Finnish open and close with the same one (`/”Heroes”`). A `…` never
stays. A no-break space (U+00A0, U+202F) right before a mark outside ASCII that
is dropped goes with it, as French writes `« … »`. Where such a mark is dropped,
markdown ends the URL as plain text does, but a character reference at the end
is not cut in two. Where none is, markdown's own rule for ASCII holds: it drops
a whole `&name;` of letters and digits, a real reference or not (`/?a=1&b;`
gives `/?a=1`), and leaves a `]`, a numeric reference (`&#38;`) and any other
`;` on the URL. So the two formats can differ where such a `&name;` follows a
closing mark: `/a”&b;` gives `/a` in markdown, and in plain text `/a”&b`, with
the `”` percent-encoded. Every other character stays, `。`, `，`, `！` and `？`
among them.

In messages a link is `text <url>`, or the URL once when the text equals it.
In the `o` view each URL has its ASCII host on a line of its own, emphasized.

**The list** (slice M3.10a2, `docs/briefs/M3.10a2.md`, `render.Links`). A link
of the text is what the pane draws as a URL: a markdown link's destination, an
image's, an autolink and a URL in running text, with `http://` before a
`www.`. Addresses in code spans and code blocks are listed too, by the rule
for running text. An `http` or `https` URL right after an escape sequence is
listed and opened like any other, though after one that ends in a letter, a
digit or `_`, such as a CSI, the pane draws it as plain text (D§9.1); after
any other it draws it as a URL. In an address that is no web address, what
the draw would replace with a stand-in is percent-encoded (D§8.6). Not
listed: an email address, a link reference that nothing uses, a table's cells
past the header's, the reply quote's links, a label that equals its URL and so
is not drawn (but for one that opens where the destination is only text:
then it is the one listed), a `www.` address inside a link's label (the pane
draws it as the label's text), an address on a code block's fence line, after
the language, and a destination of white space only.
Each `#room_id` the pane draws as a room is listed among them, in the order
drawn and once, with the Apron link to the room as its address (slice M3.10d,
`docs/briefs/M3.10d.md`; "Apron links" below).
Then comes the `url` of each embed that has a card (D§8.10; slice M4.6a,
`docs/briefs/M4.6a.md`), the shared files (§4.8.4) among them, in the embeds'
order and whatever its origin (N194); one without a `url`, or with a blank one,
is left out, and so is an `append` embed's, which lets anyone read the text. A
`terminal`'s lets anyone read its output just so, and is listed: until terminals
are built it is a fallback card, which §3.5.2 gives a link.
Two links are the same when their `Text()` is; an embed whose address the text
has too is listed once, at the text's place, with the embed's name (`title`,
else `og.title`, never the kind's name). Of two such links the one that opens is
kept, else one written as its `Text()` before one whose host was changed to it
(step 1), which can't be followed as an Apron link (`sanitize.Supersedes`).

**Opening.** `o` shows the URLs and copies nothing by itself. Without
`$BROWSER` (below) and on a host without a local browser, `Enter` in its view
copies the selected one through the client's own OSC 52, as `y` does. A local
browser (a display, or macOS outside SSH, as the sign-in decides) is started
with `exec.Command`, the URL as one argument, no shell (S-L4), and in a
session of its own, on `Enter` only, and only for an address that can be
opened. No address on the host `link.apron.chat` (any `http` or `https` one,
N193) is given to a browser, since some carry a sign-in token. `Enter` on an
Apron link that leads to a room you are in goes there at once instead, and on
one to a known room not joined it opens that room to read (below).

**`$BROWSER`** (built in slice M3.10c, `docs/briefs/M3.10c.md`). Where it is
set, to more than white space, `Enter` runs it in place of the local browser,
whether or not one is on this machine, and never the local one when it fails.
It is one command with optional arguments, split at white space, the URL as
the last one; no shell reads it. A value with `%s`, `'` or `"` starts nothing;
a colon-separated list is one program's name. The same addresses may be opened
as by a local browser. The program gets no terminal: its input and output are
`/dev/null`, and it runs in a session of its own, so a terminal browser can't
draw. The UI does not wait for it: a run that ends within 15 s with another
status than 0, or by a signal, is said in the status bar, wherever the user is
by then, without the address; while a sign-in has the terminal, the sign-in's
result is said in its place, and beside a status-bar question with no room for
its short form it is not said (D§8.2). Quitting neither waits for a run nor
ends it. rex sets `BROWSER=rex-open` in new terminals on a Linux server, unless
it is already set or `REX_BROWSER=off`, so that a page opens on the device the
Pi is viewed from.

**Copying** (`y`) copies the text as drawn: after rendering and sanitizing,
without our gutter, with the address of a link drawn as a short label ("Apron
links" below), and with `#<room_id>` as the message has it for a room drawn by
its title (D§4.3, slice M3.10g). Built in slice M3.10a1
(`docs/briefs/M3.10a1.md`, `render.CopyText`). The copy holds the text's own
line breaks only: a line that the pane wraps is one line, whatever the window's
width. The marks drawn around code are left out (a code block's fence lines
with their language, a code span's backticks); the other marks are copied as
drawn (bullets and numbers, `#`, a quote's `│`, `~~`, `<url>`,
`[suspicious link]`, `[image: …]`). A table is one line per row, the cells
separated by the column separator, with no padding and no header rule, so the
copy stays in proportion to the text. A mention is `@<user_id>`, a tab the
spaces it is drawn with, a thematic break three rule glyphs; spaces at a line's
end and blank lines before and after the text are left out, as is the `␛` drawn
for a removed escape sequence (one the text writes itself stays). A code span's
backticks, both, and such a `␛` are copied where leaving them out would join
the line's text into a URL that runs across one of them, in its scheme, host or
path, so that a look-alike host the pane draws broken is not copied whole
(`render.copyLine`). A URL there is one as the pane finds it in text
(`http://`, `https://` or `ftp://` in any case, or `www.`), and also with a
`www.` in capitals or a scheme right after a letter. The `␛` of an escape
removed inside an address with another scheme (`wss://`) is left out. A mark
beside a whole URL is left out. Text that was not drawn is not copied: link
reference definitions, link titles, a table row's cells past the header's, the
payload of removed escape sequences. Markdown that is drawn as written (over 8
KiB, or a table with too many cells: N75) is copied as written, marks included.
A copy of more than one line asks first, because pasted into a shell it runs
line by line (S-M10).

**Apron links** (A.4, §5.4; S-L9). The `o` view follows them; built in slice
M3.10a3 (`docs/briefs/M3.10a3.md`). Nothing joins, connects or signs in
because of a link, and nothing is posted; an `Enter` may ask for a room's
history (slice M3.10j1, `docs/briefs/M3.10j1.md`; D§6.4 "Reading without
joining"). An `Enter` that neither goes there, opens nor asks about the room
(slice M3.10j2, `docs/briefs/M3.10j2.md`) copies the link and says why; only
one that may not ask now (a server's wait, an ID too long, too many commands
waiting) copies nothing and just says why.

- Two forms are read: `https://link.apron.chat/#` (also with no slash before
  the `#`) and `apron:?`, each followed by the keys, capitals in the scheme
  and host aside. Any other `http` or `https` address on that host (`http`, a
  port, `:443` too, a user name, a dot after the host, a path, a `?` before
  the `#`, no `#`) is no Apron link: it is only copied (N193).
- The keys are parsed as `application/x-www-form-urlencoded`, from the address
  as drawn. The **first** value of a repeated key is used. Unknown keys are
  ignored. A pair that does not decode, a first `server` that is no `ws` or
  `wss` address with its scheme, or a first `room` that is no `room_id`
  (§2.4: white space, a control character, invalid UTF-8) or holds the blank
  U+2800, drawn as a space, leaves the link unread (N195): with such blanks a
  link's author could put a sentence where the client names a room. An ID
  without them, such as `ops_on_Example_Chat`, is still shown as a name.
- A link without `server` means the server of the message it is in. Two
  addresses are the same server when `addr.Normalize` gives the same string.
  But a `server` with no query also means a listed server whose address is the
  same without its query, when none is equal to it (N125): of several, the
  server the link's message is on, else the first in the list with the room in
  its sidebar, else the first. A `server` with a query that differs matches
  none. (`/add-server` still tells two addresses apart by their query.)
- A copied link is the `https` form (slice M3.10b, `docs/briefs/M3.10b.md`): the
  keys `server`, `room`, `message` in that order, as
  `application/x-www-form-urlencoded` with `:` and `/` left as they are. The
  `server` is the address as `addr.Normalize` keeps it, a `ws://` one too,
  without its query and its `?`, which may hold a secret; never a `token`
  (N125).
- A link to a room you are in, on any listed server and in any connection state,
  goes there at once, as the switcher does; a `message` it names is selected
  once the room's pane holds it, until your next key, paste, click or wheel, but
  for the keys and the tap of a refusal's box (D§5.4), and no older page is
  asked for. With `room` and `user`, the person is ignored.
- A link to a known room or thread not joined (D§4.3), on a listed server that
  is live and has `rooms`, is opened to read, in selection mode, by its ID
  (slice M3.10j1, `docs/briefs/M3.10j1.md`; D§8.4): one read is asked, no
  `room_join` is sent and nothing is copied. A link to the room already open to
  read closes the list; with no `message` it reads again as `/refresh` does, a
  `message` the pane holds is selected with nothing read, and one it does not
  hold is read for, also while the server is not connected or its frame lost
  `rooms`. A named message is selected as soon as it is held, also before the
  read ends; no older page is asked for. In a room open to read, `that message
  is not loaded` is said only once a read has completed without it (at once for
  a `message` that is no ID), so a failed read's text stands. The wait ends when
  the message is selected, another room comes into view, or at a key, a paste, a
  click or the wheel, but for `Enter` on the failure row or its notice, before a
  read has completed, and for the keys and the tap of a refusal's box (D§5.4). A
  read such a link asks for, or finds running, says no `nothing new`, nor does
  one that ends during the wait. A server that is signed out, loading, not
  connected or without `rooms` leaves a link to a room not joined only copied.
- A link to a room not known, on a listed server that is live and has `rooms`,
  asks that server about the ID (`AskRoom`, D§3; slice M3.10j2,
  `docs/briefs/M3.10j2.md`). The hint is `Enter read · y copy · q close` (`q
  close` where that has no room), and stays so during the ask. The view stays
  with `asking about #<id>…` in the bar, past the 10 s of other texts; nothing
  is copied or joined. Whatever makes the room known ends the ask by opening it
  as above, a room not joined once the server is live, and one you are in by
  then in any state, chosen and so read as after a followed `/join`. Any other
  key, a paste, a click or the wheel cancels it: nothing opens later, the key
  does what it does, and an `Enter` asks again at once. An `Enter` on the same
  link changes nothing. The answer to a cancelled ask still makes its room
  known, and says nothing. A failure stays in the view, in the warning color,
  as `can't open #<id>: ` and the server's message (its error's name or number
  for an empty one), `the server doesn't list it`, `no answer · Enter tries
  again`, `the server's answer can't be read · Enter tries again`, `you are in
  it, but it is not listed yet`, `its ID is too long` (over 4 096 bytes), `too
  busy · Enter tries again`, `the connection was lost`, `<server> is not signed
  in`, `you are signed in as another account now` or `<server> has no rooms`.
  When one change of the session ends a `/join` line still waiting too, only
  the `/join`'s text is said, whatever the cause (the user, 2026-12-25). A
  `retry_after` says `the server asks to wait 30s` (past a minute `1m 20s`);
  until it is over an `Enter` on any link to a room not known of that server
  asks nothing and says the time left, also over a reconnect, but not after a
  sign-out or another account. Nothing asks again by itself. In these texts the
  room is `#` and its ID cut at 24 cells.
- Each `#room_id` the message's text draws as a room (D§4.3; not one in code,
  the reply quote or a URL) is listed once, in the order drawn among the text's
  links, the embeds' last (slice M3.10d, `docs/briefs/M3.10d.md`). Its
  address is an `https` link as `c` in the sidebar cursor writes one, on the
  message's own server; `Enter` and `y` act as on that link, but the server is
  held beside the address, not read back from it, so another listed server with
  the same address without its query is never taken. A link in the text with the
  same address that leads to the same room is one entry with it, at the first
  one's place; two that lead to different servers are both listed. Its host line
  (slice M3.10g, `docs/briefs/M3.10g.md`) is, where the message draws the
  title, `#` and the title in bold, ` · not joined`, not dim, for a room you
  are not in, and ` · #<room_id>`, dim; the title is cut at 24 cells and the ID
  left out where it does not fit whole, and in a row too narrow the title is
  cut further, down to 8 cells, before `not joined` is. Where the message draws
  the ID, the line is `#<room_id>` in bold (cut in the same way), `not
  joined`, then ` · #Title` dim, cut where the row ends and left out when the
  room has no title, one that shows nothing, or the ID's own ignoring case (a
  private room without a title is its ID alone, not the name the sidebar gives
  it from its people).
  It names no server and no thread's room, and ` · without the address's ?…`
  comes last, dim, left out where it does not fit whole.
- The host line of an Apron link that leads to a room is `Apron link` in bold,
  ` · not joined`, not dim, for a known room not joined, then dim where it
  leads: the room (a thread after its room), ` in <server>` only when that is
  not the message's own server, and `, a message`, cut where the row ends
  (slice M3.10g). Where the room and ` in <server>` do not both fit, the room
  (a thread with its room, as one) is cut first, down to 8 cells, so that the
  other server stays in view; `, a message` gets only the cells both leave.
  A known room or thread you are not in is named by its ID, without its title,
  where a message of its server would not draw that title in place of the ID
  (D§4.3, such as another room's title or ID, or one that could read as a
  user; also a title of only locks and muted marks): `#r9`, a private one
  `🔒 r9`. A thread stays after its room (`#ops › t9`), and stands alone
  (`#t9`) when that room is not in the sidebar. The ID is drawn as that of a
  room without a title: a private room, and a thread drawn after its room,
  lose the locks and muted marks at the ID's start (the address under the line
  has it whole), and an ID that starts with `#` gets no second one, so it can
  read as another room's (accepted). A title that is the ID ignoring case is
  kept, also beside a room with the same title: the address under the line
  tells them apart, and `Enter` goes by the ID (M3.10j1). The texts of
  `/join` keep the title. A room open to read (slice M3.10i) is the
  exception: the line keeps the name its sidebar row has, title included,
  while it is open. The lines of an open view keep the names they had when it
  opened.
- A room not known or not joined is never answered with a text about joining
  it: where its server is live and has `rooms`, a known one is opened to read
  (M3.10j1) and one not known is asked about (M3.10j2), and elsewhere the
  text says what is wrong with the server.
- A server that is not in the server list is never connected to; `Enter` says
  to add it with `/add-server`, the address without `wss://`, and without its
  last `/` only when that is the whole path: `/ws/` and `/ws` are two servers.
  `server` is only ever an Apron address; it is never opened as a page.
- A link with a `token` key is only copied, also to a room you are in ("Only
  servers write links with `token`", and a message is not the server
  speaking).
- **Short labels** (slice M3.10f, `docs/briefs/M3.10f.md`), an exception to
  "what is shown is what is opened or copied": where a message's, a notice's or
  an unsent post's text draws an Apron link as a URL (running text, a markdown
  link, an autolink, an image, a heading, a table), and it leads to a
  joined room or thread of a listed server (no token, readable), the pane
  draws a label in place of the address, so also in the quote of a reply and
  in the reply bar. A command's row, the
  client's own notes (one may hold another server's title, whose link would be
  named as a room of the pane's server), a bare `apron:?…` in running text, a
  URL drawn as text after an escape sequence, a server's description and
  welcome text, code, `v`, `y`, `o`, `tail`, `pipe`, the title `t` takes from a
  message and the text an edit loads keep the address. Every other link stays
  as written: a token, one that can't be read, a host changed to ASCII, a room
  not joined, known or not, and a server not listed. The label is `↗ ` (ASCII
  `link: `), `Message in ` when the link has a `message` that is not empty, the
  room as the sidebar names it (a thread after its room, `#ops › Friday's
  deploy`, alone when that room is not there), and ` on <server>` for another
  server than the message's. The room, the thread and the server are each cut
  at 24 cells. The room's ID follows in parentheses, cut in its middle over 24
  cells, when another room or thread of that sidebar has the collision key of
  its title as title or ID (D§4.3), or the same label by collision key; a room
  with no title, named by its ID, gets none. A titled server is followed by its
  host in parentheses where its title could pass for another listed server
  (N78): its name has the collision key of the other's, or its title, by
  collision key, white space left out, contains the other's host, as stored in
  ASCII or in Unicode, or has an opening parenthesis, as our own host after a
  title. (Only the title's front is searched, 530 cells: a host that starts in
  the drawn part ends there.) Host and path follow when the other's host is the
  same. An ordinary title stays short. A host, and an untitled server's name,
  which is its address, are cut from the left at 24 cells. Where two rooms or
  servers would still look alike, their links keep the address; two titles that
  differ only after the cut are not told apart. The form follows the link's own
  text as without labels: the label alone, `<label>` for an empty text, else
  `text <label>`, and what is beside it is read as with the address. Names are
  made safe as identifiers; the brackets are ours. The label has an address's
  color, underlined without color, dim in the quote and the bar, and wraps
  between words, but not right after the arrow, or `link:`: the first word goes
  with it, unless the two do not fit in a row together; where a long word is
  glued before the arrow, the row ends between them. (An arrow that a message
  writes itself wraps as any text.) It is no terminal link and no key: a click
  on it does what a click on the message does. It is only drawing: it joins
  nothing and asks the server nothing. A label changes at the next draw after
  what it names does, on whatever server the pane is; a lost connection changes
  nothing. Where the quote or the reply bar reads only the front of a message
  (its first 1024 bytes), every link in it keeps its address, since one cut
  there could name another room; the message's own row has its labels. One
  render reads each address once for the text and once for the reply quote, and
  names each room and server once, which rooms
  look alike is worked out at most once per change, and a change renders again
  only the messages with an Apron link in their text or quote.
- **The quote of a linked message** (slice M3.10m, `docs/briefs/M3.10m.md`;
  S-L9). A label "Message in …" has, under its message, two rows with that
  message's room, author, time and first line (D§8.5). The room is named as in
  the label, without the server, and also followed by its ID where a title holds
  the row's separator (D§4.3); authors of another server are told apart only
  among themselves. The quoted text is drawn as a reply's quote is: one line,
  its own links as labels worded for the pane, `on` another server included,
  mentions and `#room_id` as written, its addresses no terminal links, and no
  quote of its own. It shows the latest version the client holds, and goes with
  a delete, a sign-out and another account.

### 9.4 Terminal embeds

- Bytes from `output` or `GET url` go to `vtembed` and nowhere else. `vtembed`
  returns a grid of cells (grapheme, colors, attributes). The UI draws cells
  with its own styles; cell text passes through `sanitize` as well.
- A new emulator for each `output` and each GET response: the initial state,
  80×40, default colors (§4.8.6). Default colors map to the user's terminal
  defaults, not to fixed black and white.
- A line feed also returns to the first column (§4.8.6): the feeder writes
  `\r\n` for each `\n`. This is stateless, so it is correct one byte at a time
  and cannot be switched off by the output.
- Nothing acts outside the embed (§4.8.6, §5.4):
  - OSC 0, 1, 2 (titles): no-op handlers. The emulator's `Title`, `IconName`,
    and working directory are never read.
  - OSC 52 (clipboard): the emulator has no handler; a test pins that.
  - OSC 4, 7, 10–12, 104, 110–112: no-op handlers. In `x/vt` OSC 10–12 also
    *set* the default colors, so without the no-op, output could make text
    invisible (S-L11).
  - Device queries: the emulator's reply pipe is drained and discarded, so a
    query can neither block the writer nor reach anything. The emulator is
    closed on release, which ends the drain goroutine.
  - OSC 8: the link text is shown as text. The URL is not attached to the
    output and never opened. `o` can list it, through `sanitize.URL`.
  - Bell: ignored.
- Unsupported control functions are ignored and never shown as text (§4.8.6).

**Resource limits** (§5.6; S-H1, V-S-1). Any room member can write terminal
output, so the emulator's cost must be bounded by the input size. Measured on
`x/vt` v0.1.1 by the security review and its verification:

- `x/ansi` collects parameter digits in an `int` with **no cap** and masks the
  result to 31 bits. `ESC[99999999b` (REP, 11 bytes) took 2.16 s;
  `ESC[2147483646b` would take about 45 s. A time budget cannot interrupt
  this, because it is one `Write`.
- The parser enters CSI, OSC, DCS, SOS, PM, and APC on the raw bytes `0x9B`,
  `0x9D`, `0x90`, `0x98`, `0x9E`, and `0x9F` as well, from any state except
  inside a UTF-8 sequence. `GET url` delivers raw bytes.
- One emulator reached 100 MB after 12 000 colored lines at the default
  scrollback, and an OSC 8 URL of 1 MiB was accepted.

So a **pre-filter** in `vtembed` sits between the input and the emulator, and
it is the only bound on the work of one sequence.

**The filter has no parser of its own.** A hand-written scanner would have to
agree with `x/ansi` on every detail: where a UTF-8 sequence hides a C1 byte,
what CAN, SUB, and ESC do inside a sequence, which C0 bytes execute inside a
CSI, colon sub-parameters, leading zeros, more than 32 parameters. One
disagreement lets a sequence through unbounded. Instead the filter drives its
own `ansi.Parser`, the **tracker**, one input byte at a time with `Advance`,
and reads the tracker's state before the byte, its state after, and the
action. The tracker is the same parser type that `x/vt` uses inside, and one
build holds one version of the `x/ansi` module, so the two cannot differ. The
tracker has no handler and a minimal data buffer; it only says where the
input is.

**The filter only ever does two things to the stream**, and passes every
other byte in place and unchanged, 7-bit or 8-bit, whatever it is:

| Input byte, as the tracker classifies it | The filter |
|---|---|
| A **parameter digit**: `0`–`9` with a parameter action, in a CSI or a DCS header | Holds it. It keeps one number: the value of the current digit run, **saturating at 3200**, and nothing else. A run of 10 000 digits costs no memory. |
| The first byte after a digit run (a separator, an intermediate, the final byte, or a byte that aborts the sequence) | First emits the run as one decimal number of at most four digits: the value, or `3200`. Then passes the byte. |
| A **string payload byte** (OSC, DCS, SOS, PM, APC): the action is "put" and the tracker's state did not change | Passes it until 8 KiB of this string were passed; drops it after that. |
| Anything else: introducers in either form, separators, intermediates, final bytes, C0 inside a sequence, CAN, SUB, ESC, ST, BEL, C1 bytes, UTF-8, text | Passes it in place. |

**Why it cannot fall out of step.** In the parser's table every digit has the
same row in every state where a parameter digit can occur, so a run of one or
more digits can be replaced by another run of one or more digits without
changing any state. A dropped string byte is a byte on which the parser stays
where it is. Nothing else is changed. So, by induction over the input, **after
every input byte that is not a held digit, the emulator's parser is in exactly
the tracker's state**; only the parameter values and the string lengths
differ, which is the purpose. No sequence is buffered and written out again,
so there is no serializer that could disagree with the parser, and the ways a
sequence can end early (CAN, SUB, ESC, a C1 byte, a UTF-8 lead byte, and the
bytes that a DCS header treats differently from a CSI) need no cases of their
own. A string that was cut still ends at its own terminator, because the
terminator is never a dropped byte.

The verification report asked for each CSI to be buffered until its final
byte and written again with clamped counts. This design holds one number
instead, for two reasons. A buffered sequence that ends without a final byte
has to be replayed so that the emulator's parser takes the same path, and the
header states do not agree on those bytes (in `x/ansi`, ESC ends a CSI but is
payload at a DCS entry). And per-command clamps need the final byte, which is
what forces the buffering. A bound on **every** parameter needs neither.

Two tests pin this (M4):

- a **differential fuzz test**: a reference `ansi.Parser` reads the filter's
  output. After every input byte that is not a held digit, its state equals
  the tracker's. The sequences it dispatches are the tracker's, with every
  parameter replaced by `min(value, 3200)` and every string cut at 8 KiB;
- for inputs whose parameters are at most 3200 and whose strings are under
  8 KiB, the filter's output is the input, byte for byte, except for leading
  zeros. `terminal.json` runs with the filter in place, whole and one byte at
  a time.

**The bound: 3200 for every numeric parameter of every CSI and DCS.** The
screen is 80×40 (§4.8.6), which is 3200 cells.

- No command can address or change more cells than the screen has. For cursor
  moves, erases, inserts, deletes, scrolls, and tabs the emulator itself
  limits the count to the screen, so 3200 and any larger number give the same
  screen. REP with 3200 fills the whole screen with one character, and a
  larger count only pushes more of the same rows into scrollback.
- The numbers that are selectors and not counts are all below it: SGR
  attributes and color indexes (at most 255), and the mode numbers in use
  (such as 1049, 2004, 2026). A number above the bound becomes exactly 3200,
  which is no known mode or attribute and is ignored. Saturating, unlike
  cutting digits, cannot turn a meaningless number into a meaningful one.
- One bound for **all** parameters, whatever the final byte, also covers a
  handler that loops on a count and that nobody listed, now or in a later
  `x/vt`.
- **Cost.** The most expensive single sequence is then REP 3200: about 70 µs
  (22 ns per repeat, measured), for a sequence of at least 6 bytes. That is a
  fixed bound of about 12 µs per input byte, and no single sequence can hold
  the worker for longer than that. A megabyte of them would take about 12 s,
  so the time budget below ends it; the budget is now checked often enough to
  do so. (A tighter clamp of REP to one row would change what `ESC[200b`
  draws; N26.)

The `\n` to `\r\n` rule above runs first, on the raw input, and the filter
reads its output.

| Limit | How |
|---|---|
| Work per input byte | The pre-filter, as above. |
| String payloads | 8 KiB per OSC, DCS, SOS, PM, or APC string, in the pre-filter. (The review suggested `parser.SetDataSize`; in `x/vt` v0.1.1 the parser is an unexported field that `NewEmulator` sets to 4 MiB, so it cannot be reached. An upstream option would also cut the allocation.) |
| Scrollback | `SetScrollbackSize(500)`; the default is 10 000 lines of 112-byte cells. |
| Input | `output`: at most the 16 MiB frame (the read limit, N13). Live: 4 MiB per response; past it, the stream is cut and marked. |
| Emulators alive | Two (each allocates about 5 MB at creation). Others wait. |
| Time | Emulation runs in a worker, never on the Bubble Tea goroutine. The worker writes to the emulator in chunks of **at most 4 KiB** and checks the budget between chunks: at the bound above, at least every 50 ms. The budget is 2 s of CPU per embed. Past it: the card `output too complex to show`. |
| Finished embeds | Rendered once into a compact grid (runes plus a style index, not emulator cells), then the emulator is released. Grids are kept in an LRU with a total budget of 16 MiB; an evicted one is rendered again when it comes back into view. |
| Repeated renders (V-S-2) | Only embeds in view are rendered. A queued render is cancelled when its embed leaves the view. The "too complex" result is cached per `embed_id` and content version (the snapshot's `log_id`, or the response for live text) and is not computed again. |

### 9.5 Network

**Loopback** (S-L12) means exactly: an IP literal in `127.0.0.0/8` or `::1`
(tested with `net/netip`), or the names `localhost` and `*.localhost`, which
the client dials as `127.0.0.1`/`::1` itself and does not resolve.
`127.0.0.1.nip.io` and `localhost.evil` are not loopback.

| Request | Rules |
|---|---|
| WebSocket | `wss://`. `ws://` only to loopback, or after the user says yes or with `--insecure` (D§5.2, N79). Redirects refused through our own `CheckRedirect` (D§5.2). No `Origin`. TLS verification is never turned off. |
| `GET` live text `url` (§4.8.5) | `https` only (`http` only when the server address itself is loopback). Only when the URL's origin is the server's origin (§4.8.5 "SHOULD NOT connect to live text URLs on other origins", §5.5). No cookies, no `Authorization`, no token, no redirects, no proxy credentials. Read as a stream; UTF-8 decode without BOM, invalid bytes to U+FFFD. |
| `PUT` `write_url` (§4.8.3, `pipe`, `/upload`, `send`; the write of a file built in slice M4.2a1, `docs/briefs/M4.2a1.md`, `internal/safeget`) | The same scheme rule, **the server's origin or one listed in `write_origins`, and no redirects** (D§9.7; `write_origins` comes with M5, so for now the server's origin only). A URL over 8 KiB is refused as none. No credentials: the URL is the credential. One request, no proxy, TLS verified, nothing sent twice. Connecting may take 30 s; then 2 minutes with no byte taken and no answer fails it, with no limit on the whole; the connection's send buffer is about 512 KiB, so that bytes on their way over a slow line do not use up those 2 minutes, as long as it carries more than about 5 KiB/s (about 10 KiB/s where Linux holds twice as much); a 1xx answer changes nothing. What the server sends before the request's headers are written is not read until they are. Error status: show the plain-text reason, sanitized (read for at most 10 s and 4 KiB). |
| `GET` `og.image.url` of an `upload` (§4.8.1; the GET built in slice M3.12b, `docs/briefs/M3.12b.md`, `internal/safeget`; asked for in turn and kept, slice M3.12c1, `docs/briefs/M3.12c1.md`; asked for by `p`, slice M3.12c2, `docs/briefs/M3.12c2.md`) | For a preview the user opened with `p` (D§8.10): then, and again when a dropped one is back in view while it is still open; and, with `auto_pictures = "download"` or `"show"`, with no key for a picture in view (slice M4.3a, `docs/briefs/M4.3a.md`; D§8.10), but for a listed address on your own network, which is judged by what its name resolves to, only the judged addresses then dialed (slice M4.3a2, `docs/briefs/M4.3a2.md`); and for the `v` view's picture, asked for by `v`, by the menu's `View picture` or by `p` there (slice M4.1e3, `docs/briefs/M4.1e3.md`), then by `Tab` or `Shift+Tab` for another file and by `Enter` for a failed one again (slice M3.12e1, `docs/briefs/M3.12e1.md`), again at its own size unless the room keeps it so. Whatever `og.image.url` names, also the shared file itself; nothing else of an embed. `https` only (`http` only when the server address itself is loopback), on the server's origin (that of its WebSocket address) or one listed in its newest `server` frame's `ext.media.origins` with `ext:media` (slice M3.12d, `docs/briefs/M3.12d.md`), scheme, host and port compared once normalized, a relative URL not resolved: N201; no user name or password. A listed entry is a scheme, a host and at most a port, nothing more; a loopback one counts only when the server address is loopback, with `http` or `https`, and `http` counts for no other host; an entry on `0.0.0.0`, `::`, or the IPv4-mapped form of those or of `127.0.0.0/8` never counts (interim: N201); any other, this machine's own network address or a name that leads to it among them, counts over `https`, which needs a certificate valid for it. A URL that meets none of this has no preview and is not requested, and from a `ws://` server that is not loopback nothing is fetched at all. The list is that of the newest frame, through a reconnect; a picture drawn before its address left the list stays until closed (D§8.10). One GET: no cookies, no `Authorization`, no token, no `Referer`, no proxy, no redirect followed, no compressed answer asked for or unpacked, TLS verified, `localhost` names dialed as the WebSocket's are, nothing retried, nothing written to disk. At most 20 MiB, 64 KiB of headers and 30 s; the picture's stated size is checked before it is decoded. Kept in memory only. |
| Other `og` media, avatars, upload contents (but for a file that its `og.image.url` names: the row above) | Never fetched: our rule, stricter than the spec: §4.8.1 only keeps `og` media to the server's origin, and `ext:media` to the ones it lists, and §4.8.7 leaves avatar sources to the client. |
| Sign-in page | Opened in the system browser only, or shown for the user to open; `https` or loopback `http` (§4.12.1, §4.12.2). |
| Apron links (A.4) | D§9.3. |

### 9.6 Tokens, files, and logs

- Tokens are sent only inside `auth` frames, only to the address they came
  from (§3.2.1). Never in a URL, header, or query. Never printed.
- **Files** (S-L5). The state directory and each file are checked with
  `Lstat` before use: owned by the current user, mode 0700 (directories) or
  0600 (files), a regular file or directory and not a symlink. Otherwise the
  client refuses, and says which path. Files are opened with `O_NOFOLLOW`.
  Writes are a temp file from `os.CreateTemp` in the same directory, then
  `rename`.
- **Reading a config or state file** goes through `internal/safeopen`: a file
  that is not regular (a named pipe, a device, a socket, a directory) is
  refused before it is opened, as `<path> is not a regular file (a named
  pipe)`, because opening a pipe waits for a writer and opening a device can
  have side effects. One swapped in after that check is opened with
  `O_NONBLOCK` and refused by the check on the descriptor. A config or
  account file over its limit (the File limits table of D§4.6 has each) is
  refused as `<path> is larger than <size>`, never read cut; the positions
  file is discarded instead, and the command starts with none, unless a
  newer apron-tui wrote it: to know, `persist.streamVersion` scans the whole
  file through a 64 KiB buffer, the one read of a file over its limit, which
  holds no more than that buffer. `--debug` and
  `reads.log` are opened for append the same way. `internal/safeopen` is a
  leaf, imported by `config` and `persist`, with each of which the owner and
  mode rules above stay, by `sendfile`, which opens the file to send with it
  (D§8.7), and by `ui`, which opens the file of the draft's editor with it
  (D§8.3).
- **The config directory** (V-S-7). `config.toml` and `servers.toml` decide
  which servers are dialed and which origins `pipe` may write to, so another
  user must not be able to change them. Each file, and the directory, must be
  owned by the current user (or root) and not be writable by group or others;
  otherwise the client refuses and names the path. A symlink is followed
  here, and the rule applies to its target: keeping `config.toml` in a
  dotfiles checkout is common, and the file holds no secret. Creating the
  starter `config.toml` (D§7.1) applies the directory's rule first.
- **Process memory** (S-L5). On Linux every command calls
  `prctl(PR_SET_DUMPABLE, 0)` at start. That stops core dumps, and stops
  another process of the same user from attaching with `ptrace` or reading
  `/proc/<pid>/mem`, where the token lives while a sign-in runs. The child of
  `pipe` is not affected: the flag is reset by `execve`, so the user's command
  dumps core and can be debugged as usual, and `pipe` sets nothing else that a
  child inherits. An M5 test runs a helper that reports
  `prctl(PR_GET_DUMPABLE)` from inside the child. On other systems, `login`,
  `tail`, and the UI set `RLIMIT_CORE` to 0; `pipe` does not, because its
  child would inherit the limit.
- **Errors never carry URLs** (S-M7). Go's `*url.Error` embeds the full URL,
  so an error from the `PUT` would print `write_url`, and one from a GET would
  print a capability URL. One helper, `safeget.Redact` (built in M3.12b),
  unwraps `*url.Error` and keeps the URL's origin at most. Every error from
  `safeget`, `preview` and `livetext` passes through it before it is shown,
  printed, or logged. The PUT of a file returns fixed words and keeps no
  cause of the transport's, so it holds no URL to take out.
- **The read-state log** (`logs/<key>/reads.log`, D§6.2) is always on in
  the UI. It is written by the same code as `debug.log` (the `opened`
  header, `run` on every line, redaction and ASCII escaping, the same
  rotation, at its own size in the File limits table), and records why
  each room's read cursor `R` and its
  divider are where they are (D§4.5): the build's version (`start`), the
  saved cursors loaded, each
  connection going Live, each listed or updated room (title, head,
  parent), each `R` set (`first-recovery`, `failed-recovery`,
  `direct-start`, `thread-opened`, `was-direct`, `joined`,
  `account-change`; `failed` when its recovery failed), moved by a read
  (`r-read`; with `why` `mark` when marked read on purpose, slice M2.4b),
  or forgotten (`left`, `not-listed`, `restarted-log`, `account-change`),
  each read cursor the server sent for you (`cursor-received`, its outcome
  `moved`, `already-there`, `held` or `dropped`; a repeat that changes
  nothing has no line; `r-set` has the server's in `server`), each one
  sent to it (`cursor-sent`) or held back or dropped (`cursor-not-sent`,
  with the reason; D§4.5 says which have no line), each room
  whose history was discarded (`room-cleared`:
  `floor-past-checkpoint` or `overtaken`; `R` stays), each message a
  direct room counts (`edit` when its snapshot is a later one than its
  creation, `moved` when it was moved in), each count again at another
  user_id (`recounted`, one line a room), each ring (its triggers by
  name), each divider placed (with the message of yours it went after, `own`),
  and each cursor saved (`state-save`; to `state.json` when the process
  writes it, N101). The version, ids, counts and reasons only: no
  message text or tokens, and no user names beyond what a room's title
  holds. A log that cannot be opened is skipped, as a debug log is; a
  write error is dropped.
- **`--debug`** writes frames to the server's `debug.log`
  (`logs/<key>/debug.log`, D§6.2: the same key as `servers/<key>/`, in its
  own tree, so `logout` leaves it and it is never taken for a stored
  account). Two commands on two servers never mix their lines, and each log
  rotates on its own. The first line of each file, at the start of a run
  and after a rotation (`opened`), names the server's normalized address
  without its query, which may carry a secret. Every line carries `run`: the process id and six
  random hex digits, which tell apart two commands on one server (a pid
  alone repeats across runs and PID namespaces). The file is shared by the
  commands on one server: every 64 lines or 64 KiB, and before a rotation, a command
  checks the path; one rotated by another process is reopened (never
  renamed again, which would lose the rotated log), a removed one is
  re-created, and the size counts every writer's lines. There is no lock: lines
  that a command writes into a file another one just rotated (until its
  next check) are lost if the other one rotates again before then, and two
  that rotate in the same instant can lose a few lines. Redaction works on the decoded
  JSON, before it is written:
  - by key, at any depth: the value of a member named `token`, `code`,
    `state`, `code_verifier`, `credential`, or `write_url`, whatever its
    kind, becomes `"[redacted]"`. The name counts in any case, in camel
    case (`codeVerifier`, `writeUrl`) and with a hyphen (`code-verifier`,
    `write-url`), also as the end of a longer one (`access_token`,
    `access-token`): the names are the ones of the rule inside strings,
    below. This takes more than is secret on purpose (a server's
    `exit_code` or `unicode`). A name that does not end in one of them
    (`token_type`, `tokens`, `state_id`) is left alone. One exception: a
    number under exactly `code`, directly inside an object under exactly
    `error`, is kept, because the code of an error (§1.1) is not a secret
    and the log is useless without it;
  - **every** `url` and `avatar` key, at any depth, keeps only its origin
    (hosted embed, `og` media, and avatar URLs are unguessable capabilities,
    §4.8.2, §4.8.7);
  - in every string value, the value after the name `token`, `code`, `state`,
    `code_verifier`, `credential`, or `write_url` is redacted (an Apron link,
    A.4; a sign-in redirect, §4.12.2; an email link, §4.11.2; an error message
    that quotes a request). The name counts in any case, in camel case
    (`codeVerifier`) and with a hyphen (`code-verifier`), also as the end of a
    longer one (`access_token`), when it is followed by `=` (or `==`, `===`,
    `!=`, `:=`, `=>`), by a percent-encoded `=` (`%3D`, `%253D`), or by its
    closing quote and a colon, as in quoted JSON; white space may stand around
    the separator. One rule says how much goes: a value that is plainly quoted
    (`"…"`, `'…'`) goes up to its closing quote; one that is plainly bare
    (letters, digits and the punctuation of a URL) goes, after `=`, up to `&`,
    `#`, `"` or white space, and after a colon up to `,`, `}`, `]` or white
    space; any other takes the rest of the string with it: cut short, JSON
    quoted twice, an object, `Some("…")`, `&{…}`, another name inside the
    value. This takes more than is secret on purpose (`exit_code=1` in a
    message). A secret in another form is not found, such as percent-encoded
    JSON, HTML-escaped text, a quote or `=` written as `\u0022`, `\u0027` or
    `\u003d`, a value after a colon when the name has no quotes (`token:
    "…"`), `Bearer …`, a token alone, the part of a bare value after one of
    those ends (`&sig=…` in a `write_url=`), or a secret in a member's name;
  - the value of every `ext` object is replaced by its key names and sizes;
  - the line is written with all non-ASCII characters escaped, so that
    `cat debug.log` cannot inject C1 or bidirectional controls;
  - a frame that does not parse is logged as its length only;
  - the log is rotated at its size in the File limits table, one old
    file kept; a file passes that
    size by at most its last line, and one frame's line can be larger
    than the 16 MiB read limit (its non-ASCII text escaped);
  - every line carries local time with its offset;
  - both rules, by key and by name inside text, hold for the client's own
    diagnostics too. By key: they never use a key that the rule takes,
    nor `url`, `avatar` or `ext`, which are rewritten, for a value they
    mean to show. The two exceptions are `conn_state` and `close_code`,
    which end in a secret's name and are none: they stay readable as
    members of the client's own log line, at its top level, where no server
    chooses the name. In a frame, or deeper in a diagnostic, they are
    redacted like any other longer name. By name: in the text of a message
    or error, such a value does not stand after a name that ends in one of
    these and an `=` (`close_code=1012` is logged as
    `close_code=[redacted]`);
  - each end of a connection writes a `connection ended` line: the state
    (`conn_state`),
    the reason, the socket error or the WebSocket close code and reason,
    how long the connection lasted, and how long since the last frame or
    pong. The reason shown to the user names the close code
    (`the server closed the connection (1012 service restart)`) or what
    happened to the socket (`connection lost (reset)`), so that a planned
    restart can be told from a drop. `tail`'s status lines carry the
    local time to the second, to match them with the log.
- A unit test feeds one frame of each kind and searches the log for the
  secrets. The debug log still holds message text. `--debug` says so when it
  starts.

### 9.7 `pipe`

S-H2 and S-M8. `pipe` publishes local output to other people, so its defaults
are the careful ones.

- **The child's environment** has `APRON_TOKEN` and every other `APRON_*`
  variable removed. Neither a token nor `write_url` is ever put into the
  child's environment or arguments. Otherwise `pipe -- env`, `set -x`, or a
  crash dump would post the bearer token into the room (§5.2: a bearer token
  "works for anyone who copies it").
- **The room is explicit.** `--room` is required. Without it, an interactive
  `pipe` shows the default room's title and the address and asks; a
  non-interactive one fails. (§3.5.1 would let the server pick the default
  room, which may be large or public.)
- **The title** defaults to the base name of the command (`make`), not the
  command line, which can hold secrets (`mysql -pS3cret`). `--title` sets it.
- **The token never comes from the command line.** `pipe` refuses `--token`:
  the child, or any local user, could read it from the parent's arguments
  (`ps auxww`, `/proc/$PPID/cmdline`) and the child's output goes to the room.
  The error names the alternatives: the stored account, `--token-stdin`, or
  `$APRON_TOKEN` (which is removed from the child's environment).
  `--token-stdin` cannot be combined with `--interactive`.
- **The child gets file descriptors 0, 1, and 2 only.** Go opens files with
  close-on-exec, and `pipe` passes no `ExtraFiles`, so the WebSocket,
  `token.lock`, `debug.log`, and the PTY master are not inherited. A test
  lists the open descriptors from inside the child.
- A child that runs as the same user can still read `account.json` from the
  disk. That cannot be prevented for the user's own command, and it is not
  a path by which a server or a room member gets anything.
- **A write's errors** (slice M4.2a1, `docs/briefs/M4.2a1.md`) hold no path
  or query of the `write_url`. The server's reason is kept apart from the
  error's own text, and is dropped when it holds the URL's path (but `/`),
  its query, or a part of the path or a value of the query of 8 characters or
  more, as written or unescaped, in the text as sent or in any of the forms
  `internal/sanitize` gives it: that removes escape sequences and controls,
  so a secret split by one would be whole again on the screen.
- **`write_url`** (decision D3) must be on the server's origin, over `https`
  (or `http` when the server address is loopback), and the `PUT` follows no
  redirects. Otherwise a hostile server could aim the upload of local output
  at a host on the user's network. The spec does not promise the same origin
  (N23), so a server with a separate upload host needs to be allowed by the
  user, per server, in `config.toml`:

  ```toml
  [server."wss://chat.example/ws"]
  write_origins = ["https://uploads.chat.example"]
  ```

  The same rule and list apply to `/upload` and `send` (D§8.7, D§8.12):
  they publish local files. `write_origins` is M5's, for all three (the
  user, 2026-12-30); until then `/upload` writes to the server's origin only.
  Entries are full `https` origins, compared exactly after normalization.
  `--write-origin <origin>` adds one for a single run. A refusal happens
  before the command starts; it names the offered origin and these lines, and
  deletes the empty embed message (D§8.12; for `/upload` and `send`, what is
  left of the message follows N106).
- **Standard input** of the child is `/dev/null`. With `--interactive` the
  user's terminal is attached, and the start-up line says that typed input
  that the program echoes is published too.
- **The code-block fallback** (no `embed:terminal`) uses a fence that is
  longer than the longest run of backticks in the output, so the output cannot
  close the fence.
- `write_url` is a credential: never logged, never printed, never in an error
  (D§9.6).

### 9.8 Values that the server controls

S-L6. Each is clamped before use:

| Value | Clamp |
|---|---|
| `server.ping` (§1) | 5 s – 10 min; 0 or less is no `ping` (N41) |
| `retry_after` (§1.1) | 1 s – 1 h |
| `typing` seconds (§4.6) | at most 30 s (`client.MaxTypingTime`) |
| mute expiry (§4.5.3) | display only; at most the range of a timer |
| frame size (§1) | 16 MiB read limit (N13) |
| counts and sizes in memory | D§4.6, D§9.4; the known gaps: D§9.10 |

### 9.9 Other rules from §5

- The address is shown with the `title` wherever a server is picked or signed
  in to (§3.1, §5.3).
- Roles are display only: by themselves they give no permissions (§3.3.4),
  and we use no extension whose rules refer to them.
- A client that asks for a private room checks `private: true` in the
  `room_update.joined` record before it posts there (§4.2.4, §5.3).
- Frames above the read limit close the connection; the client reconnects with
  backoff (§1, §5.6).
- After `denied` the client does not reconnect on its own (§5.6).

### 9.10 A hostile or broken server: known gaps

D§4.6's rule stands: a server must not be able to grow the process
without bound. This table lists the known cases where the code does
not meet it yet and only slows apron-tui down: its own use of CPU,
memory or connections, for that sign-in, which quitting ends. A
hostile-server milestone after M5, M6 (docs/PLAN.md), closes them
(the user, 2026-12-18).
Until then, a review finding of such a cost that only a hostile or
broken server can cause, and that no one has seen in use, gets a row
here, whatever the reviewer called it, and is never dropped as a nit
(pr-ready, step 3).

None of these is ever a row; each is a BACKLOG bug, whatever the
server:

- any security finding, a Security rule (CLAUDE.md; D§9.1–D§9.7)
  broken or not;
- the wrong account, server or room reached;
- the user's data lost or changed: files on disk, posts (unsent ones
  included), read state;
- a crash, running out of memory included, or a stall that only
  killing the process ends;
- a cost an honest server can cause (many rooms, large frames the spec
  allows, a slow Pi).

A row goes back to BACKLOG Bugs when a real server is seen doing it.
A PR that removes a row's cost removes the row; a PR that makes a
listed cost worse updates its Worst case, and its review reports it.

| Limit | Where | Worst case | Fix | Found |
|---|---|---|---|---|
| A record may be as large as the read limit (16 MiB, N13). Message bodies are rendered and wrapped whole (only our own draft is capped); a terminal `output` is kept whole. | `internal/ui` view build | Each view build over one such body costs about 16 times the 1 MiB worst case, more on the Pi. `o` on it (slice M3.10a2: `linksOf`, `layoutLinks`, `internal/ui/links.go`; `render.Links`) renders the text once more on the UI goroutine, or parses the address of every embed with a card (every one but an `append` since slice M4.6a), and keeps each distinct link and its rows while the view is open, laying them all out again at each change of width: about 1.5 million links and 4.5 million rows for a body of short addresses, hundreds of MB by estimate (not measured). Each Apron link among them is also read once at open, its `server` normalized and looked up among the listed servers (slice M3.10a3: `readApron`, `apronLead`, `internal/ui/apronlink.go`; not measured). A draw or a key costs only the rows on screen (`TestLinksWork`), and looks up at most the selected link (`TestApronLinkWork`). File cards (slice M3.12a: `readEmbed`, `embed.card`, `internal/ui/embeds.go`): each time a message is built to be drawn, and each one-line label, copies every embed's title, `url` and `og`, and each card cleans its title and description (up to three times each), its type (twice) and its `url` (once, `sanitize.URL`) whole before it cuts what it draws to 64 or 1 024 cells. So an `upload` whose strings fill the frame is copied and cleaned a few times over: for the pane each time its kept body no longer holds (a new snapshot or width, a name or title in it that changed), for the `v` view at open and when its or the quoted message's snapshot (or deletion), or the quoted author's name, changes, once for each `y`, and twice for each `o` (`linksOf` builds the message, then `addressed` reads its embeds again: the `url` of one with an address is cleaned three times); not per draw or scroll key (`TestCardWorkBounds`, `TestCardViewWorkBounds`). While the `v` view is open on a message with files (slice M3.12e1: `filesToView`, `internal/ui/viewpicture.go`), the `og.image` URL of each of the first ten, and of open ones past them, is parsed again (`Session.HasPreview`) for its hint at each draw, and on a picture once more for its first line: linear in those URLs, so in the frame, not measured. `client`'s `hasLiveEmbed` copies each embed's title, `url` and `og` too (`proto.ReadEmbed`), up to the first live one: of the new snapshot and the one before it when a later snapshot is applied, and in `client.Edited` when a message with a later snapshot is built to be drawn. Linear in the frame, not measured. Image previews (slice M3.12c2: `filesOf`, `countedFiles`, `internal/ui/previews.go`): each snapshot's embeds are read a second time for the files that have a preview, and a list of them is kept while the message is held: 0.13 s and 13 MiB for 80 000 files (measured on the Mac). The files past the first ten are walked again when a preview opens or closes, not per draw or scroll key (`TestPreviewWorkBounds`); a folded message whose fold cuts a card is rendered twice, once more for its hint, when its kept body no longer holds. Terminal links (slice M3.10l: `Options.Addresses`, `paneBody.addrs`): a kept body also keeps each address it draws, whatever `terminal_links` says, in place of only its text: a 1 MiB body of 95 325 short addresses keeps 17 MiB in place of 10 (measured on the Mac), so by that rate one at the read limit keeps about 110 MiB more, for as long as it is kept. | A display cap on a message's body text (cut, with a marker, as for other long server strings), with a golden; and a cap on the links listed. | Code and spec reviews of the read-limit PR, 2026-12-15; the `o` view: those of slices M3.10a2 and M3.10a3, 2026-12-23; the file cards: those of slice M3.12a, 2026-12-26 |
| The server panel builds and fits every row of its page on each draw: the description (no cap) and every capability name. | `panelRows`, `internal/ui` | A 16 MiB description rebuilds about 8M rows per key while the panel is open; about 2M capability names are sanitized, sorted and wrapped per key: many seconds per key on the Pi. | Cache the fitted description rows and the capabilities' text by frame and width, or build only the visible rows; a test of the work per draw (rows built, names sanitized), not time. | M2.4e3 spec review (P1), 2026-12-13 |
| One message can keep 1 000 reaction sets (`Limits.ReactionSets`) of 256 distinct emojis each (N37); `Reactions()` builds and sorts the totals on each view build. | `internal/store/reactions.go` | Up to 256 000 totals per view build of that message, from about 2–3 MB of records; and, on each message row, your own set (at most 256 emojis) copied and hashed once more per view build (M3.6a2). Each view build also looks up every shown reactor twice, once for each emoji of theirs: for the kept names (`namesOf`) and for the newest ID of their account (`newestOf`, fix `fix/shared-names-count`), up to 512 000 map lookups for that message. While the reaction picker's `:` search is open on it, each change of the query (a key, a Backspace, a paste) also reads every total and cleans whole, up to four times, each key gemoji's table lacks (`showsText`, the text to match, `oddKey`), on the UI goroutine (`reactSearch`, `internal/ui/react.go`, M3.6a3): typing stalls until the picker closes. Each draw while searching calls `emojiMarked` for up to 8 rows, and each call strips U+FE0F from the row's raw key and from every key of your set (up to 256). | A cap on distinct emojis per message (§4.7 lets servers limit them too), or totals cached until the message's sets change; a test of the work in counted steps. | Reviews of fix-reactions-many-emojis-stall, 2026-12-16 |
| A server command's name in the `/` popup has no length cap (the hint and description are cut at 200 characters); each draw sanitizes the name of every kept row (up to 200), not only the 8 shown. `Enter` on a name too long for the draft's limit inserts nothing and says `the input is full; not inserted`. | `internal/ui` completion | Each key sanitizes up to a whole 256 KiB frame. | The user decides the rule first: a name over a limit (200 characters, say) is not listed, or is a `[≈]` row that inserts nothing; or the name column's text is built once per answer, as the hint is. A long-name case in `TestCompletionServerCap`, and a line in N149. | M3.1c4 spec review, 2026-12-17 |
| A listed room's title (rooms not joined, and a room's threads not joined, M3.7a3, docs/briefs/M3.7a3.md) has no length cap; the switcher builds every listed name (`listedName`, `offeredThreadNames`: sanitize and lower-case of the whole title) and, with a query, its clusters, on each key and each draw. | `offered`, `internal/ui` | A listing whose titles fill a frame up to the read limit (16 MiB, N13) is sanitized whole on every key while the switcher is open: seconds per key on the Pi. Two listings are kept per server, the rooms' and one room's threads (M3.7a3), and a copy of each title cut to 4 096 bytes for `#room_id` (M3.10d), with those of up to 500 rooms of earlier lists: up to 32 MiB per server on each key, about twice the time; the title of the threads' room is cleaned once more for them all, not once per thread. | Cap the title kept per listed room, or build the names once per answer; a test of the work in bytes (C10 bounds rooms, not bytes). | M3.1d5 spec review, 2026-12-18 |
| The answer that lists the rooms or threads not joined is split into its entries before they are counted or skipped: the rooms, the users, and each listed room's `members` (its `user_id`s decoded one by one, N35), however small an entry is. | `parseUnder`, `countMembers`, `internal/client/notjoined.go`, and `askedAnswer`, `internal/client/members.go`, on the session's loop | One answer up to the read limit (16 MiB, N13) whose one room has about 8M members of one digit each: about 0.6 s on the Mac, longer on the Pi, and about 0.9 GB of memory for that time, once per answer asked for (each opening of the switcher asks). The answer for the people of a room not joined (slice M4.4a5; asked for when such a room is named) is split the same way, its room's `members` twice, with a map entry for each distinct ID sent, though at most 10 000 people are kept (not measured). | Read the entries one at a time with a decoder, keeping none; bound the entries read. | fix-not-joined-member-count reviews, 2026-12-26 |
| A room's description has no length cap; `client.Room.Description` keeps it whole and decoded for every joined and listed room, beside the store's record, and `roomOf` decodes it again each time it runs (B4's and B12's texts read only a 160-byte prefix, B5). | `roomOf`, `internal/client`; `room.desc`, `internal/ui`; `droppedPred`, `internal/client` | About twice the bytes of the descriptions held (each up to the read limit, 16 MiB, N13), and their decode at each `roomOf`: a constant factor, no unbounded growth. With `droppedMore` (an account past the room limit and 64), `droppedPred` decodes the whole record of a held room that is not joined and not listed, for the room and its parent, at each live message (`why`) and at each turn's `sendScope`, past the decode cache `sendScope` keeps (found by fix/joined-rooms-cap's second code review): read the parent from a cached decode. | Keep only a `changePrefix` prefix and a length or hash for `/topic`'s "already" check, or read the description from the store's record when `/topic` runs; a test of the bytes kept. | M3.2a3 spec review, 2026-12-19 |
| Past the room limit (`Limits.Rooms`, 5 000), each new room drops one room by sorting every room that is not joined, tracked or in view by last use; joined rooms with no row (§4.6) are droppable too, and each pass first counts every room (the rows that cannot go and the rooms with no row). | `evictRooms` and `lru`, `internal/store/limits.go`, run by the loop after each frame | Messages each from a new room id, or `room_update` frames each joining a new room id past the limit, sort about 5 000 room ids per frame after a full count of them: 100 000 such frames take minutes on the Pi, while the relay fills and the session waits; it ends when the frames stop. | Drop the least recently used room without a full sort (a heap or a list ordered by use); a test of the work per frame in counted steps. | Second code review of fix-ui-rooms-learned-cap, 2026-12-19 |
| Every `status` notification with `mute` that is kept sets `mutesChanged`, even one that changes nothing (a repeat mute of a muted room, an unmute of a room not muted, a toggle of the pause); while any room is muted, the next turn then walks every store room and reads each one's parent from its record. | `statusNotice` and `sendBare`, `internal/client/bell.go` | A stream of about 40-byte notifications costs one walk of up to 5 000 rooms (`Limits.Rooms`) each: on the Pi, a turn's CPU per notification while the stream lasts; it ends when the notifications stop. | Set `mutesChanged` only when the mutes change, or walk only the rooms whose mute changed and their threads; a test of the work per notification in counted steps. | Code and spec reviews of fix-client-status-timers-growth, 2026-12-19 (the BACKLOG entry this fix closed named it) |
| The people index (D§4.3, D§4.6) cleans each person's kept name whole, twice (`sanitize.Ident`, and the collision key), and a kept name is up to 4 096 bytes (32 MiB of kept users a server, D§4.6), while a member who is not kept is cleaned by the name recorded in the member list, which has no cap but the records' budget; its 200 000-member bound counts the members taken, not the store's walk: `store.Members` walks a room's memberships, those with `joined: false` included, and builds and sorts its whole member list before the cut. The senders pass (slice M3.3a1) counts each sender it reads, and a message from a new sender in a room with no complete list, or one that changes the recorded name of a sender with no kept name (N86), rebuilds the index, at most once a second. For the `@` popup (slice M3.3a2) a rebuild also takes `sanitize.Key` of each person's and sender's `user_id` (the look-alike count), and each sender's and past-cap member's name (kept, recorded for a sender with none, N86; in `extra`), with one more collision key, of the whole kept name, for each such user the index holds no person for, at each build; a name or a `user_id` (which has no length cap) that holds `;`, `<` or `&` is cleaned whole twice more, for its collision key as a banner shows it (slice M4.5a, `bannerKeys`); the popup cleans each `user_id` and name of the room in view once more, whole, on the UI goroutine, when the room in view or the index published changes (a change of the `@` word's text cleans nothing). The member list of the room named (slice M4.4a4, `docs/briefs/M4.4a4.md`; the open list of slice M4.4a3 names one, and its draws are a row of their own below) cleans each new or changed name whole twice more (`sanitize.NameKey`, `sanitize.Name`), and once more as the index holds it under each of the account's IDs, takes `sanitize.Key` of each new `user_id`, which has no length cap, whole, and cleans it once more to see whether that changes it (`sanitize.IdentUnchanged`), and copies the names into each event; the name of a member who is not kept has no cap here either. | `buildPeople`, `internal/client/people.go`, run by the loop at most once a second after a frame that changes a held room's record or a kept name; `buildMembers`, `memberName`, `wrote` and `markAndSort`, `internal/client/members.go`, run by the loop at most once a second after a change, and at each `ShowMembers` | 50 000 people with 1 KiB names cost about 1.7 s per rebuild on the Mac (spec review's benchmark, without the store's walk, from before the kept users had a byte limit), several times that on the Pi; kept names are now at most 32 MiB together, about two thirds of that (up to twice the time where every name holds a `;`, `<` or `&`, by arithmetic, not measured), and the recorded names of members who are not kept (names of 1 MiB, say, whose users were trimmed) come on top, up to the records' 128 MiB (D§4.6); the senders and past-cap members who are no person add one cleaning of a whole name each, up to about 150 000 more per rebuild within the visit bound (not measured), the recorded names of senders with no kept name among them (up to 4 096 bytes of each, N86, within the records' 128 MiB); a server that changes one member, or one sender's recorded name, a second keeps the loop busy that long each second. The status bar's typing part (slice M3.9b1) cleans the kept names of the one or two typists it names, a few times each, on the UI goroutine, at each index published, each change of who types and each change of the pane's authors, not at each draw (once more for a typist the index holds only as a sender); so a server that alternates typing on and off in the open room has them cleaned at each change, up to each frame drawn, not once a second. With the `@` popup open on such a room, each index published cleans the room's names again on the UI goroutine (on the order of a second on the Mac, not measured), so the input lags once a second. Message text (slice M3.3a3) cleans the name of each distinct user a message mentions once per render, three times (`sanitize.Ident`, and the collision key twice; once more for a user the index holds only as a sender), takes `sanitize.Key` of each distinct unlisted `@id` token once per render (the look-alike check), reads up to 1 024 of the IDs it lists, and copies its text as runes with an offset table (about 12 bytes per byte); each index published renders every message in view whose text holds an `@` (or, in markdown, an `&`) again: a few messages that mention such users, or a long text of distinct `@id` tokens, repeat the popup's cost on the UI goroutine once a second. With a room named, each build of its member list also walks, sorts and decodes the room's whole list (up to 10 000 members, `Limits.Members`, or up to 200 000 senders for those who wrote), and a server that changes all its names each second has each cleaned those times more, on the loop (not measured); an unchanged name or ID is not cleaned again. Its sort looks both IDs up in a map at each comparison and hashes them whole: 10 000 members with IDs of 1 KiB make some 130 000 comparisons, which hash about 260 MB, at each build, so up to once a second, whatever changed (by arithmetic, not measured). | Clean a capped prefix of each name (about 4 × `MaxIdentWidth` bytes, as `changePrefix` does), or keep the ident and key by (`user_id`, name) across rebuilds; count the store's walk against the bound; a test in counted bytes. For the member list: cut a name that is not kept with `keptName`, take an ID's key from a bounded prefix, and sort the entries with their keys beside them, without a lookup by ID. | spec and code reviews, slice M3.2a5 (2026-12-19); message text: the M3.3a3 reviews (2026-12-20); the member list: the code and spec reviews of slice M4.4a4, 2027-01-01 |
| A trim of the kept users for bytes can be started with far fewer bytes received than the 3.2 MiB between the limit and what a trim leaves: a name counts once for each of the up to 64 earlier `user_id`s linked to its account (N87), though they share one copy, and a new `user_id` once for each link. | `capUsers`, `setAs`, `renamed`, `internal/client/users.go`, on the session's loop | With the kept users at the limit, new 4 KiB names for about 12 accounts of 64 earlier IDs each, about 50 KiB, start a full pass: a walk of the store's members and messages and a sort of up to 50 000 IDs (by arithmetic, not measured), about as often as the limit on the number of users lets short new users start one; it ends when the frames stop. One account of 64 earlier IDs that takes a `user_id` of 520 KiB counts past the limit alone, so other users go early and show by their recorded name: first those who are not held (D§4.6), then the held ones too, by oldest change, all but your current `user_id`. The sort looks both IDs up in a map or two at each comparison and hashes them whole, and a `user_id` has no length limit: with about 45 000 IDs of 650 bytes, one pass hashes on the order of 1 to 2 GB (by arithmetic, not measured). | Count a string that is shared once; or trim at most once a second; a test of the passes per byte received, with linked IDs. | Code and spec reviews of fix-kept-users-byte-cap, 2026-12-26 |
| The store's per-room sender index (`senderSet`, slice M3.3a1) is counted in the store's byte budget (`s.bytes`) only for its names (N86), not for the rest, and a room's set keeps its peak capacity (Go maps do not shrink) while any message of the room stays; a hostile server that fills many joined rooms with messages from distinct senders could hold memory past the budget. | `internal/store/senders.go`, the store | a set holds one map entry and one sorted-slice entry per distinct sender, so a few dozen bytes each; bounded only by the messages and rooms the store keeps, so it adds to the budget's real size without being checked against it. | Account a fixed cost per distinct sender in `s.bytes`, or rebuild a set that falls well below its peak. | the re-check, slice M3.3a1 (2026-12-19) |
| An unterminated control string (a `U+009D` or `ESC ]` with no BEL or ST after it) is scanned to the end of the text each time one starts, so `sanitize.Block` and `sanitize.EscapeRanges` (M3.3a3 adds two passes for each scanned text run of a message: the mention scan's and the URL split's; markdown adds one more over its whole source, before it parses: the marker pass, over a reference view of the source (`controlView`: no longer than the source, as a reference is at least four bytes and reads as at most two), and the source is at most `MaxMarkdownBytes` with its line ends normalized (twice that with `Options.Placeholders`, which keeps each `\r\n`), so no worse than one more linear pass on a text without such strings, the scan for sequences (`escapeSpans`), on a source that holds a control reference, linear steps over it whatever the backslashes and unterminated strings in it (`TestMarkdownEscapeSpansLinearWork`): it finds each control string's end with cursors that only move on, over the view and, once a string's terminator is a backslash-escaped reference, over one more view with those references unread, and a string cut at a line end is settled when the scan reaches its reference; a source without one is `sanitize.EscapeRanges`, quadratic as here; each sequence becomes a marker of at most 10 bytes, so goldmark parses at most ten times `MaxMarkdownBytes`, 80 KiB, a loose bound: copies of one sequence share a marker, so a text of lone ESCs parses seven times, 56 KiB) are quadratic in a text of repeated ones. | `stringLen`, `internal/sanitize/escape.go`; in markdown, `escapeSpans` (`internal/render/escapes.go`) only on a source without control references | About 1 s each for 120 KB of repeated `\u009d\n` on the Mac, several times that on the Pi, in each view build of such a message. | Remember the offset from which no terminator exists and stop rescanning. | Re-check of slice M3.3a3, 2026-12-20. |
| A thread's full name (`#room › thread`) cuts the room's part by cells only (`threadUnder`), while `sanitize.Ident` also cuts the whole at 2 048 bytes. Not a cost in CPU or memory: a row by the user's decision, 2026-12-21. | `threadUnder`, `internal/ui/rooms.go` | A room title of about 2 000 bytes or more in few cells (Hangul clusters of many leading jamo, say) can push part or all of the thread's title out of the name: the thread then reads as its room in the header, the switcher and `/leave`'s question, and in `/thread`'s texts. The text stays sanitized and within 64 cells; what is sent goes to the right room. | Cut the room's part by bytes too, leaving room for the thread's; a case of such a title in `TestFullNameKeepsThread`. | Re-check of slice M3.7a1, 2026-12-21; older than the slice |
| `addOwners` takes `sanitize.Key` of the whole `user_id` of each user whose names are told apart (fix `fix/name-is-another-id`, N86), and a `user_id` has no length cap. | `addOwners`, `internal/ui/rooms.go`, on the UI goroutine: for each author and quoted author once per pane build (`ownNames`), each reactor once per draw of the `v` view and, while it shows a picture, once per update, though none is drawn (`reactorOwners`; slice M3.12e1), a wheel event, click or drag over a picture that moves among them (slice M3.12e2), and each member of the rooms named after their people (`namePeople`); `bannerPeople`, `internal/ui/banner.go` (slice M4.5a), takes the same keys, of each ID without `;`, `<` and `&`, for every member of all such rooms of the server, at most once per banner, and only for one of such a room or of a thread under it | One ID of 4 MiB costs about 45 ms per pane build on the Mac, one near the read limit (16 MiB, N13) about four times that, several times more on the Pi; the same again for each such user, and on each draw while the `v` view shows one as a reactor, or each update while it shows that message's picture: over one that moves, each event of the wheel or a drag, dozens a second in a trackpad's swing (slice M3.12e2), so the picture lags behind it. | Take the key from a bounded prefix of the ID (`sanitize.Ident` shows 64 cells of it), or keep each user's key between builds; a test of the bytes cleaned per build, not time. | Second code review of `fix/name-is-another-id`, 2026-12-22 |
| The member list on screen (slice M4.4a3, `docs/briefs/M4.4a3.md`) cleans the whole name and the whole `user_id` of each person it shows on every draw, and cuts them to 64 cells only then. A `user_id` has no length cap, nor has the name of a member who is not kept. While it shows the server's refusal of an ask, it cleans the whole message too, which has no cap but the read limit (16 MiB, N13), before the cut at 200 characters. Roles and statuses are bounded (N203). A person's menu (slice M4.4a2, `docs/briefs/M4.4a2.md`) cleans its person's whole name and `user_id` once more on every draw, for its title, and a copy or a mention reads the whole `user_id`. | `rosterLine`, and `membersFailure` by `membersLayout`, `internal/ui/members.go`, on the UI goroutine: each draw while the list is open, and for the message also each key, tap, wheel event, status bar hint and update while the list is open (slice M4.4a6, which keeps the cursor's row after each); `memberTitle` by `overlayMemberMenu`, each draw with the menu open, and `copyMemberID` and `mentionMember`, once for each key or tap, `internal/ui/membermenu.go` | A page of some 20 people with IDs of several hundred KiB each cleans megabytes of text for each key, each event of any server and each second of a countdown; one message near 16 MiB is cleaned several times for each key, tap and wheel event, and at least once for each event of any server and each timer. With a person's menu open each draw cleans one more person, the menu's, and each copy or mention scans that one ID a few times. The input lags until the list is closed (not measured). It opens only by `/members`. | Keep each shown person's cleaned name and ID, and the reason's text, while the told list is the same, or clean a bounded prefix; a test of the bytes cleaned per draw, not time. | code and spec reviews of slice M4.4a3, 2027-01-01 |
| Each change of a room's title or of the set of rooms draws again every message on screen, and those the layout reads above it, whose text holds a `#` (in markdown also an `&`), and compares the titles of all the server's rooms, once for each room list (slice M3.10b, `docs/briefs/M3.10b.md`, B15), with the up to 1 500 learned rooms not joined worked out again with them (M3.10d, `docs/briefs/M3.10d.md`; an answer to an ask and a new title in `updated`, M3.10e, do the same); nothing limits how often, while the people index is published at most once a second. The short labels of Apron links (slice M3.10f, `docs/briefs/M3.10f.md`, B10, B13) add to it: each change of a room's title, parent, privacy or people's name, of the set of rooms, or of a server's title, on any listed server, draws again, in the pane in view whatever its server, every message on screen or above it that the layout reads whose text or quote has an Apron link; and it compares the rooms of all listed servers and names all the rooms of each server a link leads to again. | `noteTitles` (`titleGen`), `internal/ui/roomtitles.go`; `noteLabels`, `labelRooms`, `internal/ui/apronlabel.go`; on the UI goroutine | A server that keeps renaming a room: each `room_update`, about 100 bytes, costs a render of those messages (up to about 20 ms each on the Mac for hostile markdown of `render.MaxMarkdownBytes`) and steps linear in the rooms (`Limits.Rooms`, 5 000, and the up to 1 500 learned ones), so typing lags while the stream lasts; it ends when the updates stop. With the labels, a server not in view costs the same renders of another server's messages with Apron links, and steps linear in the rooms and titles of every listed server, for each such update (M3.10f). Measured on this Mac for one `labelRooms` with 5 000 threads: titles of one-letter words 244 ms; one-letter Cyrillic words 430 ms; 8-letter words 225 ms. That work is once per change, linear in the rooms. The rest is not measured. | Work the titles out at most once a second, as the people index, the last change kept for the second's end; a test of the renders per burst of renames, not time. | Second code review of slice M3.10b, 2026-12-23; the labels: the code and spec reviews of slice M3.10f, 2026-12-23 |
| An ID that an account changed from stays linked to that account's newest one when another account has it and only posts: no `user` notification, live join or sign-in named it (N94). Not a cost in CPU or memory: a row by the user's decision, 2026-12-23. | `keptUsers.exists`, `internal/client/users.go` | The pane counts the two accounts as one person: with the same name, both show as plain `Ada`, against spec 3.3.1, until the server names the ID or apron-tui is started again. It needs a server that gives a `user_id` to a second account; aprond never does. | None yet: a message under the old ID can also be the first account's own, delivered just after the change. To end the link at a message, tell the two apart, as by a `log_id` well past the change's. | Second code review of `fix/shared-names-count`, 2026-12-23 |
| Images nested in each other's alt text: `inlines` copies the spans of what is inside at each level, so drawing them costs the square of the depth. A text beside a link reads the link's label by drawing it (`label`, fix `fix/image-label-mention`), so a link with such a label and a text on both sides is drawn three times. | `inline`, `inlines`, `label`, `internal/render/markdown.go` | One message of 8 KiB (`MaxMarkdownBytes`) with three such links of 450 nested images each: about 45 ms and 280 MiB allocated, not kept, each time it is drawn on the Mac (15 ms and 100 MiB before that fix), several times longer on the Pi. | Append to one list of spans instead of copying at each level, or keep each link's label once read; a test that twice the depth allocates about twice the bytes. | fix-image-label-mention code review, 2026-12-26 |
| A picture is decoded until its time is up, and one is decoded at a time in the whole program (slice M3.12b, `docs/briefs/M3.12b.md`, B6, B7); the wait for that has no limit. A session fetches one preview at a time, in the order asked (slice M3.12c1, `docs/briefs/M3.12c1.md`, B4), so at most one picture of each server waits, with the bytes it fetched, and one more while a server's old session, just signed out, stops decoding. The UI has at most one ask at each server (slice M3.12c2, `docs/briefs/M3.12c2.md`, B6), for the topmost open preview in view, so none waits in the session's order but behind one just cancelled: the previews that wait in the UI are only those in view, bounded by the screen's rows. With `auto_pictures = "download"` or `"show"` (slice M4.3a, `docs/briefs/M4.3a.md`, B5, B7, B11; `off` by default) that ask is also made with no key, for the topmost picture in view, at the server's own address or at one it lists (slice M4.3a2, `docs/briefs/M4.3a2.md`, B1), while a joined room counts as being read. | `Fetcher.Fetch`, `slot`, `internal/preview/preview.go`; `Session.FetchPreview`, `Session.FetchPicture`, `Session.FetchByItself`, `internal/client/previews.go`; `loadByItself`, `internal/ui/autopictures.go` | A small progressive JPEG of very many passes over 25 million pixels keeps one core busy for the 30 s (by its design, not measured), then says `too large`; a message with several, opened by the user, takes 30 s for each. With `auto_pictures = "download"` or `"show"` no key is needed: anyone who can post in a joined room can have each such picture in view decoded, one after another, and a server can repeat it for one message with a new `og.image.url` in each snapshot, which is a new picture. It lasts while the room is read. Only the 200 MiB of body bytes until quit bounds it, which small files hardly touch, and an answer without a body (a 404) counts nothing, so requests, one at a time for each server, are not bounded by it. They go to the server's own address and to every one it lists: each picture at a listed name costs one DNS lookup and at most eight connections to addresses that name gives, and one whose lookup or connection fails, or that is on your own network, adds nothing to the 200 MiB either. A picture you ask for at the same server cancels the one that loads by itself; at another server it waits for its decode, up to the 30 s. A picture that decodes in time is then made small in the same turn, outside the 30 s, or copied at its own size for the `v` view (`Session.FetchPicture`, slice M3.12e1: up to 96 MiB, kept while it is shown): one more pass over its pixels, at most 25 million (`preview.MaxPixels`), stopped by a cancel; not measured on the Pi (M7). A preview of an honest server waits for at most one of each other server (`TestPreviewsOfAnotherServerNotBehindAll`); one of the same server waits for the one that runs, as the UI asks one at a time. Each one waiting holds up to 32 MiB: a body of up to 20 MiB, in the array that grew with it. | A shorter time for a decode, above all of a picture nobody asked for; a limit on how many load by themselves. | M3.12b code review, 2026-12-26; loading by themselves: the code and spec reviews of slice M4.3a, 2026-12-30; listed addresses: the code review of slice M4.3a2, 2026-12-31 |
| While the `v` view is open, on the text or on a picture, each draw asks the session again whether each counted file of its message that the room does not keep at its own size may be fetched, which parses the file's whole `og.image.url`; each update asks once more for the picture the view loads or could not load. That URL has no length cap but the read limit (16 MiB, N13). | `viewForms`, `filesToView` and `checkViewPicture`, `internal/ui/viewpicture.go`; `serverHasPreview`, `internal/ui/previews.go`; `Check`, `internal/safeget/safeget.go`, on the UI goroutine | A message whose pictures have URLs of 5 MiB each, three of them: about 15 MiB parsed for each time the hint is worked out, about 21 ms on the Mac (measured for the same three URLs in slice M4.3a, not in the view) and several times longer on the Pi, so keys lag until the view is closed. The view opens only by a key. | Take the files `filesOf` has read for the snapshot, which a `server` frame has read again, with a test that a draw of the open view asks no session about a URL. | M4.3a2 code review, 2026-12-31 (there before that slice) |
| A server's list of media addresses (`ext.media.origins`, slice M3.12d, `docs/briefs/M3.12d.md`, B1, B10) has no cap on its entries but the read limit (16 MiB, N13): each is parsed, and each well-formed one kept until the next `server` frame, `http` ones of other hosts, which never count, too. And each `server` frame of a server with `ext:media`, one that changes nothing too, makes the UI read again the files of the messages on screen. With `auto_pictures = "download"` (slice M4.3a) or `"show"` (slice M4.3b, `docs/briefs/M4.3b.md`) it reads again those of every message of the room in view with a picture that is known (loading, ready, held back, failed or put away), on screen or not. Since slice M4.3a2 (`docs/briefs/M4.3a2.md`, B10) the files of one message are read again too, with no `server` frame, each time the `v` view lets its picture go (`Tab` or `Shift+Tab` to another, `p`, `q`, `Esc`, `v`, or what it shows going) and each time a picture that loads by itself is cancelled for one you asked for. With `"show"` they are read again also, with no key, for each picture opened by itself that was dropped from memory and, back in view, can't be fetched again (the 200 MiB have come, or its address left the list): the pictures of one message one after another, each time with the pane laid out again. | `NewOrigins`, `internal/safeget`, on the session's loop, kept in `previewQueue.media`, `internal/client/previews.go`; `mediaFrame`, `internal/ui/previews.go`, and `sweepAuto`, `readFilesAgain` and `lookAtCards`, `internal/ui/autopictures.go`, on the UI goroutine | One frame of about 1 050 000 short entries: about 0.5 s of that session's loop and about 100 MiB held until its next frame, several times longer on the Pi; each such frame repeats the work. With a message of 10 000 files in view, about 25 ms of the UI for each small repeated frame, against 0.15 ms without `ext:media` (both on the Mac). With `auto_pictures = "download"` or `"show"`, each such frame reads the embeds of each message whose pictures you scrolled past in that room, thousands after a long scroll (not measured), so keys lag while the frames last. A key that lets a picture of the `v` view go, or cancels one that loads by itself, checks the address of every finished file of that picture's message once more: 10 000 for a message of 10 000 files (counted; about 25 ms on the Mac by the figure above, not timed), once per key, and twice for a `Tab` that does both in one message. With `"show"`, such a message whose ten pictures were all shown and dropped has them checked once for each of the ten, up to ten times in one update where all ten are in view: about 250 ms on the Mac by the same figure, not timed, and longer on the Pi. | Count only the first N entries (it changes B1, so the user decides) and keep none that can't count, with a test of the entries kept; read the files again, and look at the known pictures, only where the list changed; read a message's files once for all its dropped pictures in view. | M3.12d code and spec reviews, 2026-12-27; the known pictures: slice M4.3a's code review, 2026-12-30; the keys: the re-check of slice M4.3a2, 2026-12-31; the dropped pictures: slice M4.3b's second code review, 2026-12-31 |
| The limits that a server sets on uploads (`ext.media.upload`, slices M4.2a1, M4.2a2 and M4.2a4, `docs/briefs/M4.2a2.md`, `docs/briefs/M4.2a4.md`) have no cap on their patterns but the read limit (16 MiB, N13), and are read at each `server` frame of a server with `ext:media`, also when no file is sent. | `Server.UploadLimits`, `internal/proto/upload.go`; `applyServer`, `internal/client/loop.go`, on the session's loop; again in `serverFrame`, `internal/ui/events.go`, on the UI goroutine (slice M4.2a4) | One frame of about 1 280 000 short patterns: about 0.5 s of that session's loop, about 470 MiB allocated on the way and about 70 MiB held until its next frame (measured on the Mac), several times longer on the Pi; each such frame repeats the work. Since slice M4.2a4 the UI reads the same frame a second time (by reading, not measured): the same allocations again, a second copy held for that server until its next frame, and keys and drawing stall for the time it takes. | Hand the limits the session has read to the UI with the frame (a change of `internal/client`), so that they are read and held once; count only the first N patterns (what a pattern past them means is the user's to decide), with a test of the patterns kept; or read the limits only when a file is sent. | M4.2a2 second code review, 2026-12-29; the UI: the spec review of slice M4.2a4, 2026-12-29 |
| The pieces of an enlarged picture kept out of sight are bounded by their cells, one screen of them, not by their number (slice M3.12e2, `docs/briefs/M3.12e2.md`, B12), and Bubble Tea compares the images of each frame with those of the last pairwise. | `letPiecesGo`, `internal/ui/picturesize.go`; `layoutImages`, `image_render.go` of `charm.land/bubbletea/v2`, for each frame drawn | A picture one cell wide and very tall, such as 1 by 25 million pixels, which has to be made for it: about four pieces a column of the screen are kept, once about as many screens as it has columns were paged through. 400 pieces at 100 by 30 cells cost 0.8 ms a frame, 1 170 at 300 by 80 6.6 ms (measured on the Mac), several times longer on the Pi. It ends with a move to another size, `p` or closing the view. | Bound their number too, with a test of the images listed. | M3.12e2 reviews, 2026-12-28 |
| The write of a file has no limit on its whole time, only 2 minutes without a byte taken (slice M4.2a1, `docs/briefs/M4.2a1.md`, B15), and nothing limits how many run at once (slice M4.2a2, `docs/briefs/M4.2a2.md`, B11): spec 4.8.3 gives the answer to the `PUT` no time. | `safeget.Put`, `internal/safeget/put.go`; `startUpload`, `startWaiting` and `startWrite`, `internal/client/upload.go`; `Relay`, `internal/client/relay.go`; `outTick`, `internal/ui/outbox.go`; `readUploads` and `holdUploadRows`, `internal/ui/uploadrow.go` | A server that takes a few bytes within each 2 minutes holds, for each file the user sent, a few goroutines, one open file and one connection, until the sign-out or the quit. Each such write is also listed in every `OutboxChanged`, with the `embed_id` the server gave, which has no cap but the read limit (16 MiB, N13; a `message_id` over 16 digits is dropped): the string is held once, until the write has ended and its end is told, but counts in full in each event. While the UI takes no events (an editor run from the Preferences), about five waiting events with one such write each, or one with five, reach the 64 MiB after which `Relay` takes no more; the session then waits with its next event, and so stops reading its connection until the UI is back, as past 64 MiB of any events (by reading, not measured). Since slice M4.2a6 (`docs/briefs/M4.2a6.md`, B11) such a write also costs the UI work once a second while the room it was sent to is in view: a redraw, one lock of the session's outbox for each write, scrolled up a layout of the rows around the view, and, when its number changes, the pane's list of rows built again; no message is rendered again for a new number alone. It lasts until the sign-out, the quit or the room is left. The server cannot multiply it: each write needs a file that the user sent. Since slice M4.2b2 (`docs/briefs/M4.2b2.md`, B5, B6) one message can carry 10 files: from its result on it holds 10 open files and is listed as 10 writes, the waiting ones too, each with its `embed_id`, and a minute after the result such a server holds up to 10 connections for it. Since slice M4.2b3 (`docs/briefs/M4.2b3.md`, B1) such a message has up to 10 rows on screen for as long as the writes are held, the waiting files' too. While any of its files is written or waits there is the redraw once a second; the session is asked, with its lock, only for the files that run, so once for the message in the first minute and up to 10 times after it, and the pane's list is built again when the words of any of the rows change. | A limit on the whole write, by the file's size (until then the user can end one: the cancel of slice M4.2a3). For the `embed_id`: a cap on its length, a longer one read as none. | M4.2a2 spec review and second code review, 2026-12-29; M4.2b2 spec review, 2026-12-31; M4.2b3 spec review, 2026-12-31 |
| Every embed of a message that is not an `append` is a card (slice M4.6a, `docs/briefs/M4.6a.md`), and a message has as many as its record holds (up to the read limit, 16 MiB, N13). Each body build reads every embed and cleans its strings whole, and parses its `url` for the host and `o: link`, as it did for each file's before; `o` and the message menu read the addresses again. The fold hides cards but builds them all. | `embedRows`, `embed.otherCard`, `addressed`, `internal/ui/embeds.go` and `links.go`, on the UI goroutine: once per snapshot and width for the pane, and each `o` view | One record of about 500 000 small embeds makes about as many card rows per body build and width, then a cost per draw of the held rows: seconds on the Pi (not measured), not kept once the message goes. A `url` of many MiB is parsed once per build. | Read the first N embeds of a message and say how many are left out; the user decides N and the words. | M4.6a |

---

## 10. Libraries

Versions are the latest on proxy.golang.org on 2026-12-01. The Charm v2 stack
uses the `charm.land` import paths. Bubble Tea v1 is in maintenance and is not
used.

| Purpose | Module | Version |
|---|---|---|
| WebSocket | `github.com/coder/websocket` | v1.8.15 |
| TUI runtime | `charm.land/bubbletea/v2` | v2.2.0 |
| Widgets (textarea, viewport, help, key, list) | `charm.land/bubbles/v2` | v2.2.2 |
| Styling and layout | `charm.land/lipgloss/v2` | v2.1.1 |
| CommonMark parser | `github.com/yuin/goldmark` | v1.8.7 |
| VT emulator | `github.com/charmbracelet/x/vt` | v0.1.1 |
| UI tests | `github.com/charmbracelet/x/exp/teatest/v2` (no `charm.land` path) | v2.0.0-20261201154430-9873cb51a918 (pseudo-version; no tags) |
| Golden files for UI tests | `github.com/charmbracelet/x/exp/golden` | v0.0.0-20251109135125-8916d276318f (pseudo-version; teatest's own) |
| Kitty keyboard flag names | `github.com/charmbracelet/x/ansi` | v0.12.0 (Bubble Tea's own) |
| Input decoder for terminal recordings | `github.com/charmbracelet/ultraviolet` | v0.0.0-20261008173134-6b8d4baf91b4 (Bubble Tea's own; pseudo-version) |
| Keychain (optional) | `github.com/zalando/go-keyring` | v0.2.8 |
| Config file (TOML) | `github.com/BurntSushi/toml` | v1.6.0 |
| NFC, NFKC, case folding | `golang.org/x/text` | v0.44.0 |
| WebP decoding (M3.12b) | `golang.org/x/image/webp` | v0.49.0 |
| IDNA for URL hosts (D§9.3) | `golang.org/x/net/idna` | v0.63.0 |
| Pseudo-terminal for `pipe` (M5) | `github.com/creack/pty` | v1.1.24 |

Go: the version in `go.mod`. `glamour` requires Go 1.26 and `x/vt` 1.24.2.

Library defaults that the design overrides, each with a test:

| Library | Default | What we do |
|---|---|---|
| `coder/websocket` | Follows HTTP redirects on dial | Our `HTTPClient` refuses them (D§5.2) |
| `coder/websocket` | 32 KiB read limit | 16 MiB (N13) |
| `bubbles` textarea | Removes control characters only | Explicit `sanitize` calls (D§9.1) |
| `x/vt` | 10 000 lines of scrollback; 4 MiB parser buffer; uncapped count parameters; OSC 10–12 set colors; replies block without a reader | D§9.4 |

### 10.1 Markdown: goldmark with our own renderer, not Glamour

Checked in the source of `charm.land/glamour/v2@v2.1.0`:

| Requirement | Glamour v2.1.0 | goldmark + own renderer |
|---|---|---|
| Soft break = hard break (§3.5.2) | Only through `WithPreservedNewLines()`, which changes paragraph flow as a whole (`ansi/paragraph.go`) | The renderer writes a line break for `SoftLineBreak()` |
| No raw HTML (§3.5.2) | No option. HTML nodes go through a tag stripper and `html.UnescapeString` (`ansi/elements.go`, `ansi/context.go`) | The HTML block and inline parsers are left out of the parser (`parser.WithBlockParsers`, `parser.WithInlineParsers`) |
| No control characters reach the terminal | Text tokens pass `html.UnescapeString` and are written as is, so `&#27;[2J` in a message becomes a live escape sequence | Every leaf goes through `sanitize` |
| Links | Can write OSC 8 hyperlinks that hide the URL | Always `text <url>`, through `sanitize.URL`; an OSC 8 link of ours only on the address shown (D§9.3; slice M3.10l, `docs/briefs/M3.10l.md`) |
| Dependencies | chroma, bluemonday, an SVG rasterizer, `x/image`, image protocols | goldmark only |
| Width, grouping, gutter, reply quotes, mention highlights | Its own margins and wrapping | Ours, with Lip Gloss |

The renderer covers: paragraphs, emphasis, strong, code spans, fenced and
indented code (no highlighting), block quotes, lists, headings (as bold),
thematic breaks, links, autolinks, images as `[image: alt] <url>`, and GFM
tables and strikethrough through goldmark's extensions. Bare URLs become
links (GFM linkify, with patterns that also take non-ASCII hosts), so they
are drawn as `sanitize.URL` gives them.

goldmark parses some hostile shapes in time that grows with the square of
their size (measured on goldmark v1.8.7: 256 KiB of `*a_` repeated takes over
a minute, `[a](` 19 s, `>` 15 s; 8 KiB about 20 ms). Markdown over 8 KiB is
therefore shown as plain text, as written (`render.MaxMarkdownBytes`), and so
is markdown whose tables could have more than 16 384 cells (goldmark pads
every row to the header's columns: 8 KiB made 4 million cells and 470 MB;
N75).
Parsing each block on its own would keep long messages formatted
(docs/BACKLOG.md).

### 10.2 VT emulator: `charmbracelet/x/vt`, not `hinshun/vt10x`

Checked in the source of both modules, against §4.8.6 and `terminal.json`:

| Need | `x/vt` v0.1.1 | `vt10x` (last commit 2022-03, no tags) |
|---|---|---|
| OSC hooks | `RegisterOscHandler` per number; title only through an optional callback; no OSC 52 handler | Title handling is built in; no hook API |
| 80×40 virtual screen | `NewEmulator(80, 40)` | yes |
| Cell access | `CellAt(x, y)`: grapheme content, `Style.Fg`/`Bg` (`nil` = default), attributes, link | rune per cell |
| Scrollback | `Scrollback()`, `SetScrollbackSize`, `ScrollbackCellAt` | none |
| Alternate screen (fixture level `terminal`) | yes, `IsAltScreen()` | yes |
| Wide and combining characters (fixture) | grapheme clusters and widths | no width handling found |
| Parser | The `x/ansi` parser that Bubble Tea v2 uses | its own |
| Maintenance | Active, same organization as the TUI stack | none since 2022 |

Costs of `x/vt`, each handled in `vtembed` (D§9.4):

- It is v0.x, so the API can change. Only `vtembed` imports it.
- Replies to queries are written to an `io.Pipe`. Without a reader, a device
  query in the output blocks `Write` forever. `vtembed` drains the pipe.
- Each emulator allocates about 5 MB at creation, of which 4 MiB is a parser
  buffer that cannot be configured from outside. `vtembed` keeps two alive.
- A count parameter is executed as a loop, and its value is not capped: the
  parser collects digits into an `int` and masks it to 31 bits, so one
  14-byte REP can run for about 45 s. Raw 8-bit C1 introducers start
  sequences too. The pre-filter bounds every parameter and is driven by the
  same parser, so both forms are covered.
- Its defaults for foreground and background are white and black. `vtembed`
  maps `nil` colors to the terminal's defaults.

If a `MUST` or `SHOULD` fixture fails in `x/vt`, the fix belongs upstream or
in the pre-filter; the fixtures decide, not this table.

---

## 11. Testing

| Layer | What | How |
|---|---|---|
| `proto` | Frame decode and encode; string ids; unknown keys kept out of the way; `jsonrpc` ignored; error codes; reply matching; id-less errors | Table tests. Every example frame in PROTOCOL.md decodes. |
| `store` | Replay rule, tombstone tie, numeric ordering, moves, reactions before their message, reaction order, memberships and member lists, embedded `reply_to` snapshots, transient notices; segments, the display rule, `Trim`, page validation in both directions; the three display modes | The 19 shared replay fixtures in `protocol/tests/fixtures/wire/replay/`, each variant with and without `"jsonrpc"`, compared with the projection that the fixture README defines. `tests/fixtures/history.json` for bounds, including `floor-advances-with-old-message-id-retained`. Property tests: any order and any duplication of a record set gives the same state; after any sequence of applies, page loads, and trims, I1 holds. |
| `client` | Lifecycle, ping, backoff, `denied`/`retry_after`, the outbox state machine, the recovery algorithm, `server` frame changes, identity changes | `fakeserver`: an in-process server over a real WebSocket (`httptest`), driven by a script of `expect request` / `send frame` / `reply` / `disconnect` steps, with a fake clock. Scenarios: every row of D§6.6; overtaken floor; `history_log_id: null`; cap exceeded and gap loaded; failure and retry; timeout; server without `history`; server without `rooms`; a redirect on dial. The shared session fixtures (`wire/session/`) run except for the deviations of D§6.8, each skip with its reason. |
| `addr` | Address normalization (fuzzed: a key normalizes to itself); loopback test; the label hides the query | Unit tests |
| `auth` | Origin for `resource`; PKCE vectors (RFC 7636 appendix B); URL building re-encodes the server's query and overrides ours; `state` mismatch; `iss` mismatch; `access_denied`; pasted URL parsing with wrapped lines, paste markers, all three line endings, an `https` scheme, and a query-only paste; cancel; the listener's 400/404; file modes and ownership; newest token wins; two processes signing in at once against a rotating fakeserver; ephemeral sessions write nothing | Unit tests, and `conform_client.py` below |
| `sanitize` | Every class in D§9.1; idempotence; the confusables key; `sanitize.URL` | Table tests and a fuzz test: output never holds a control character, ESC, or a bidi control. A hostile-width corpus. |
| `render` | Soft break, no HTML, entity-encoded ESC, links, code, lists, width, gutter on every line, reply quote vs block quote | Golden files |
| `vtembed` | `protocol/tests/fixtures/terminal.json`: every case written **whole** and **one byte at a time**, both screens compared with `expected.screen` (rows without trailing spaces, NFC) and `expected.cells`; the limits of D§9.4 | `MUST` and `SHOULD` cases must pass. `terminal`-level cases are expected to pass; a failure is listed with its reason, not hidden. Extra tests: OSC 52 does nothing; OSC 10–12 change nothing; a device query does not block; `\n` handling under hostile mode changes. The pre-filter's differential fuzz test against a reference `ansi.Parser`, and the screen-equality test (D§9.4). Benchmarks: work per input byte and heap per emulator stay under fixed bounds. |
| `ui` | Every mode of D§8.2; empty and welcome; loading; live room; unread and mentions in the sidebar; pending and failed rows; gap row; local notices; reconnecting with a reason; the sizes of D§8.1; ASCII and `NO_COLOR` profiles; terminal embed box | `teatest` with a fake `client`, golden output at fixed sizes (120×40, 80×24, 60×20, 40×15). The binding table test (D§8.3). Paste and line-ending tests (`\r`, `\n`, `\r\n`; a burst that ends in a line break) with and without bracketed paste. Mouse events: tap, wheel, toggle. One hostile-data test: every field of every event, **and every path into the input**, set to escape sequences and bidi controls; the frame holds only our own SGR sequences. |
| Sign-in conformance | `protocol/tests/conformance/conform_client.py`, per `protocol/DEVELOPMENT.md` | `uv run protocol/tests/conformance/conform_client.py --adapter "go run ./cmd/apron-conform-adapter"`. The adapter speaks the driver's JSON lines (`reset`, `connect`, `sign_in`, `redirect`, ...) and drives the real `apron-tui` binary with config and state directories of its own: `connect` runs `tail` with the stored account (with none stored, it holds a bare connection that sends no `auth`, only pings when the server frame asks for them, for the welcome screen of D§7.1; a `login` still running gets a moment to store its account first), `sign_in` runs `login --no-browser`, and the link that `login` prints is reported as `open_url`. A redirect is loaded in `login`'s loopback listener, or with `--paste` pasted on its stdin; `done` is sent before the handover, since the driver counts what the client sends after it (N58). It declares schemes `guest`, `external`, `webauthn`, and an `rp_id` (`--rp-id`, default `localhost`): apron-tui runs no ceremony for any RP ID (D§1), so `webauthn.A1.rp-id` checks that it uses the passkey page (N58). Expected, in both redirect modes: every `token.*`, `external.*`, `webauthn.*`, and `core.shape.schema` check passes, except `external.A1.iss`, which skips (it applies to clients that redeem at a token endpoint; ours redeem on the connection); `email.*` skips; `external.A2.webview` is MANUAL (the link opens in the user's own browser). After a drop, `tail` reconnects by itself (D§5.5), and so does the held connection, as the welcome screen would: with `tail` when an account is stored by then. `go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter` runs both modes and fails on any other result: a PASS count other than 13, any other SKIP, MANUAL, WARN, or FAIL, a `token.A1.per-server` without the note that the session on A resumed with A's token, or the note that the client did not reconnect by itself. The `Conformance` workflow runs it on every PR that touches sign-in (the paths of docs/CONFORMANCE.md). The developer's guide, with each test and what to do on a failure, is docs/CONFORMANCE.md. |
| Integration | The real server in `../apron-server-go`, started with a memory store | `go test -tags integration ./...`. Skips when the checkout is missing. Covers guest sign-in, send, edit, delete, react, history paging, kill-and-reconnect recovery, a terminal embed written with `pipe` and read back. |
| Sign-in in a browser | The passkey paths of `login` with the real server of `../apron-server-go` and its passkey page, in headless Chrome with a virtual authenticator per tab: a new account, a sign-in, and both additions of N59 | `go test -count=1 -v -tags browser -run TestBrowser ./cmd/apron-tui`. A missing Chrome (`$CHROME` names one elsewhere) or checkout fails the run. CI runs it where it runs the conformance tests. |
| Whole tree | `make check` (`go vet` and every test with `-race` among its checks), the import-graph test of D§2 | Every milestone |

---

## 12. Milestones

Delivery is incremental: each milestone below ships as several small PRs
(M0.1, M0.2, …), listed with what the user can try after each, and the
status of every criterion below, in `docs/PLAN.md`. The criteria here are split across those PRs
by the code each one adds; every increment PR gets the spec review, race
tests, and NOTES.md update described below. The primary target is a
Raspberry Pi 5 (linux/arm64): the time budgets in M4 are re-measured there and
re-set in the M4 PR if needed; CI checks only work bounds, not wall-clock time.

Each ends with green tests (`go test ./...`, `make check`),
a spec review, a commit, a note of what to try by hand in rex, and new
NOTES.md entries. The finding IDs in brackets say which review finding a
criterion closes.

### M0: `proto`, `store`, `sanitize`

- Every PROTOCOL.md example decodes. Unknown keys and methods are ignored.
- All 19 replay fixtures pass, in both envelope forms. The replay property
  test passes.
- `history.json` passes, including `floor-advances-with-old-message-id-retained`:
  message 700 is **shown** with `F` = 850. A test moves an old message into a
  room whose tip starts later and finds it shown [P-M1].
- The segment property test holds I1 through applies, page loads, merges, and
  trims [P-M1, S-M9].
- `store.ValidatePage` table, by direction [P-m2, V-P-2]:
  - forward `{after: 101, before: 500}`: a one-record page with
    `last_log_id == 101` is valid; `more: true` with `last_log_id` 500 or 600
    is invalid; `more: true` with `last_log_id` 100 is invalid;
  - backward `{before: 500}`: **`more: true` with `last_log_id == 500` is
    valid** (the newest page of a busy room); `last_log_id` 501 is invalid;
  - either: one bound without the other, `first_log_id > last_log_id`, and
    `more: true` without bounds are invalid.
- Display modes [V-P-1]: a room without a segment shows every delivered
  message homed in it, in `message_id` order; a snapshot that arrived only
  inside a `reply_to` is not a row. A room in failed mode with tip `[50, 100]`
  shows a delivered message at 130 and the failure row at 100; without a tip
  it shows every delivered message under the failure row.
- `store` accounts bytes per server, and eviction follows the order of D§4.6;
  I1 holds afterwards [S-M9, V-S-6]. The session holds the kept users to
  theirs.
- Reaction totals are ordered by least `log_id` seen, whatever the arrival
  order [P-n3].
- A room record without `log_id` replaces; with `history` it is logged [N2].
- Sanitizer table and fuzz tests run clean: no control character, ESC, or
  bidirectional control (overrides, isolates, marks) in any output [decision
  6]. `Ident` removes default-ignorables, and an empty result falls back to
  the `user_id`. Cyrillic "Аlice", "Alice" + U+3164, and "Al​ice" have
  the same collision key as "Alice" [S-M2]. The `user_id`s `аlice` (Cyrillic)
  and `alice` have one key and are both marked look-alikes; an ID with a
  zero-width character is not equal to its `Ident` form [V-S-3]. A removed escape sequence in a
  `Block` leaves `␛` [S-M3]. Combining marks are capped; a leading one gets
  U+25CC [S-L8].
- `sanitize.URL`: userinfo is refused; a Cyrillic host comes out as punycode;
  the returned string is the only one the API exposes [S-M4].
- No Charm import outside `ui`, `render`, `vtembed`, `notify`.

### M1: `auth`, `client` lifecycle, `persist`, `config`, `login`, `logout`, live `tail`, `keys`, conformance adapter

- `login` works with the passkey page through a **pasted redirect URL** (the
  normal path) and through the loopback redirect; with `--guest`; with
  `--token`; with `--register` [P-m6]. `conform_client.py` passes as listed in
  D§11.
- An addition to an account noted `passkey` runs a passkey sign-in on the
  same connection first, then registers (two links); its token is stored at
  once. Without the note, a `reauthenticate` refusal brings the passkey
  sign-in and one more registration, with the unused-passkey warning; a
  refusal right after a passkey sign-in on the same connection ends the
  run; one after a redial brings the passkey sign-in on the new connection
  (at most three in all). A passkey sign-in as another user, or a redial
  that finds another user's account stored, changes nothing; one that
  cannot start goes on to the registration; a cancel quits (N59:
  `TestN59_*`).
- The sign-in text matches its golden file, and says that the `127.0.0.1`
  page is expected to fail [UX-2, decisions]. The paste parser accepts a URL
  with inserted line breaks, spaces, and paste markers, and names the fault of
  a wrong port, a missing `state`, and a stale `state` [UX-2]. It accepts
  `\r`, `\n`, and `\r\n` as the end; an `https://127.0.0.1:…` form; a paste
  without scheme; and a query-only paste `code=…&state=…`. It refuses a
  present host, port, or path that differs [V-UX-2]. The text has the iPhone
  line.
- `Ctrl+C`, `Ctrl+D`, and `Esc` at the waiting prompt cancel the sign-in: the
  stand-alone command exits 1; run from a UI model, the function returns and
  the process lives (unit test on the `login` function with a fake terminal)
  [V-UX-1]. After a stale paste, `Enter` starts a new attempt with a new
  `state`.
- With `webauthn` and `guest` both offered and no flag, an interactive
  `login` asks which; non-interactive takes the passkey [V-UX-11].
- `client_id` is `io.github.laraande.apron-tui` in the page URL and in the
  finish [decision 11].
- The listener answers 404 to another path and 400 to a wrong `state`, and
  still completes afterwards; a taken `--callback-port` aborts [S-L1]. A
  redirect with a foreign `iss` redeems nothing [S-L2]. The finish connection
  sends no `auth` before it (fakeserver asserts the frame order) [S-L3]. A
  server query with `$(…)` and backticks arrives percent-encoded in the URL
  [S-L4]. A page host that differs from the server host prints the warning; a
  `url` with userinfo is rejected [S-M4].
- `login` adds the server to `servers.toml`; `logout` removes it and prints
  the local-only text [UX-1, decision 10].
- Account files are 0600 in a 0700 directory; a file with another owner, mode,
  or a symlink is refused [S-L5]. Two processes that sign in at once against a
  fakeserver that rotates the token and rejects a replaced one both end signed
  in, with the newest token stored [S-M5]. An ephemeral session whose
  result carries the token it sent does not warn of a new token (N11, N49).
  `tail --token X` and
  `APRON_TOKEN=X tail` leave the stored account byte-identical; `--save`
  changes it [S-M5, decision 5]. `login` over an account of another user asks
  [S-M5].
- A 302 on dial fails the dial, and no `auth` frame reaches either host
  [S-M6]. `127.0.0.1.nip.io` and `localhost.evil` are not loopback [S-L12].
- A guest account without a token signs in again with `scheme: "guest"` on
  the next connection, and the identity change is reported [P-M5, D1]. When
  the server no longer offers `guest`, no `auth` is sent and the state is
  `SignedOut` with the reason [V-P-9].
- A `room_list` without a reply for 30 s closes the connection and the
  backoff runs [V-P-9].
- A `config.toml` that is group-writable, or owned by another user, is
  refused with its path; a symlink to a file of the user's own is accepted
  [V-S-7]. On Linux, `PR_GET_DUMPABLE` is 0 after start in every command
  [S-L5].
- No file under `cmd/` or of `signin` writes to stdout or stderr except
  through `out`; `tail` and `login` against a fakeserver whose title, labels,
  welcome, room titles, and errors hold escape sequences print none of them:
  only our own (`login`'s prompt and bracketed paste, and `render`'s SGR in
  the welcome, D§7.2) [V-S-5].
- `server.ping: 0.01` gives pings 5 s apart; `retry_after: 0` waits 1 s
  [S-L6].
- `--debug` log test: no token, code, verifier, `write_url`, full `url`,
  `token=` in a link, `ext` value, or non-ASCII byte in the file; it rotates
  at the size limit [S-M7]. An error from a failed GET or PUT holds no path or
  query of the URL [S-M7].
- A request without a reply for 30 s (fake clock): a read fails; a write's
  late result still resolves [P-m3].
- `tail` prints live messages in the format of D§8.12, and `--json` [UX-27].
  Proven on the demo server as a guest, then on the user's server with a
  passkey.
- `apron-tui keys` prints key, paste, mouse, and focus events, and which byte
  Return sends [UX-3, V-UX-3].
- `apron-tui keys --record` saves what a terminal sends for the recording
  script; CI replays every recording through Bubble Tea's decoder and fails
  when a required key does not arrive (docs/TERMINALS.md) [UX-3].
- **By hand in rex:** `login` from the phone and from the macOS app, pasting
  the redirect URL, on iOS Safari in particular; whether OSC 52 from the
  phone app reaches the clipboard (if not, `--qr` moves into M2). `keys`:
  which of Alt, Shift+Enter, F1, PgUp, and bracketed paste arrive; whether
  Return on the phone keyboard is `\r` or `\n`; whether a composed word
  arrives in one burst with its Return; whether the phone keyboard
  capitalizes by itself; whether focus events arrive when the phone app goes
  to the background and when the Mac window loses focus; whether a swipe
  arrives as wheel events.

### M2: recovery, `tail --resume`, `render`, the UI shell

Recovery is built and proven headless first, then the shell on top.

- **[P-B1]** fakeserver: room A is `live` with `C` = 100. Drop the
  connection. Post 110 and 120. Reconnect; deliver 130 live **before** the
  `room_list` result. Expect a `history` request with `after: 101`; expect
  110, 120, and 130 each shown once; expect the persisted checkpoint never
  above 100 before the recovery completed.
- **[P-B2]** fakeserver, no recovery running: (1) a move snapshot into a
  thread that is not joined makes the message leave its room at once; (2) a
  `room_update.updated` for a new thread installs at once, and the thread is
  in the switcher the next time it opens in that room (its own ask, M3.7a3,
  docs/briefs/M3.7a3.md); (3) a `~server` notice for a room that is not
  joined is shown; (4) after 20 000 such records no buffer holds anything.
- Every row of D§6.6 has a fakeserver scenario. The session fixtures run,
  minus the deviations of D§6.8 [P-m1]. The identity, listing, and checkpoint
  assertions of `reconnect-history` run as a fakeserver scenario with our
  frame order [V-P-10].
- **[V-P-2]** A room with 500 changes and no checkpoint: the newest page
  comes back with `more: true` and `last_log_id == H`; the room becomes
  `live`, not `failed`.
- **[V-P-1]** On a fakeserver without `history`, three live messages are in
  the pane, and still there after a reconnect, above the "no history" row. A
  room whose first recovery fails shows the live messages that follow, under
  the failure row; `Enter` on it recovers it.
- **[V-P-3]** `history` appears in a later `server` frame while a joined
  thread was never opened: the thread stays `direct`, and after 20 000 live
  records for it no buffer holds anything. The same after an identity change.
- **[V-P-4]** 10 001 live records during a recovery restart it with
  `before` at or above the greatest dropped `log_id`; the fourth overflow
  makes the room `failed`, and no request follows on its own.
- **[V-P-7]** A `room_update.updated` rename of a `live` room sends no
  `history` request.
- More than 20 pages behind (in view) and more than 5 (other room): the room
  shows its newest page, the earlier messages stay on screen, a gap row sits
  between them, and Enter on it loads until the segments merge [decision 3,
  UX-8]. Reached from above, the gap sends `history` with `after` (forward)
  and the new rows appear above the gap row; scrolled into from below, it
  sends `before` only, except at the memory limit, where it loads forward as
  from above (N152) [V-UX-5]. A message above the gap whose delete lies in
  the gap is a tombstone after the forward load; the gap row carries `may be
  out of date` [V-P-5]. Opening a room that recovered with the 5-page cap
  sends no request by itself.
- A room with unread messages opens with the divider in view. At the bottom
  of a room with a gap between `R` and the newest message, `R` does not move
  and no `activity` with `read_message_id` is sent; after the gap is loaded,
  or after `/read`, it moves [V-UX-5].
- A `history` timeout and an error make the room `failed` with the retry
  notice; `Enter` recovers from the unchanged `C` [P-m3, UX-10]. An oversized
  page halves the limit; at 10 the room fails and no further request goes out on
  its own [P-m8].
- A `server` frame after `auth` that adds `rooms` and `history` leads to a
  listing and a recovery; one that removes `history` keeps the pane and stops
  requests [P-M3].
- A `user` frame that changes `you.user_id` leads to a new `room_list`, the
  old identity's rooms going, checkpoints written under the new `user_id`, and
  a failed outbox [P-M4, P-M2].
- A `user` frame with `new: {}` and `old` naming me ends the session signed
  out, without a reconnect, and `tail --resume` forgets my positions (M2.1d1);
  one naming another user removes that user's messages from the panes and
  shows one row such as "3 messages from a removed account" in their place
  (M2.2e) [N71, N74].
- `room_update.left` during a recovery stops it and drops the buffer [P-m9].
- Outbox (fake clock): a message queued offline is sent after a 10-minute
  outage; one written 30 s before the reconnect is retried with the same
  `id`; one written 90 s before is `failed` and is not sent; a retry sends it
  with the same `id`; after an identity change nothing is sent [decision 4,
  P-M2, UX-5]. The pending row shows each state and goes when the result
  arrives. A failed send keeps its text. A frame over 256 KiB is not sent
  [P-m8]. Two messages sent in a row: the second is written only after the first
  has its result; with the first `failed`, the second waits, and a retry on
  either sends them in the original order [V-UX-7]. A write that waits 6 s shows
  `no reply` in the status bar [V-UX-12].
- `tail --resume` across a restart prints each message once.
- `conform_client.py` `token.shape.latest` passes without the note "the
  client did not reconnect by itself": `tail` reconnects after the drop
  (D§11, sign-in conformance; update that row then).
- Works on a fakeserver without `history` and one without `rooms`.
- Markdown golden tests pass, including the gutter and the reply marker
  [S-M3].
- The shell: sidebar, pane, input, status bar, at the four sizes of D§8.1
  [UX-7]. First run shows the welcome screen; Enter on a signed-out server
  runs the sign-in and returns with the draft intact [UX-1]. Golden tests for
  the modes that exist in M2 (input, selection, switcher, help, view, confirm)
  and the `Esc` rule [UX-4]. The binding table test passes [UX-3, decision 9].
  `Ctrl+K` switches among joined rooms. Loading rows and `…` counts show
  before the first page [UX-19]. The reconnect status shows the reason [UX-23].
  The server panel and log (D§8.13) list a server restart (close code
  1012) and a dropped connection as different lines, with their times;
  a hostile-data test covers every line of the log, and an address with a
  query is shown without it. The panel's top shows the server's
  `description` (spec 3.1) as CommonMark through `internal/render`, with no
  raw HTML; a new `server` frame without it clears it.
- The sign-in screen shows `server.welcome` (spec 3.1, 3.5.2) as CommonMark
  through `internal/render`, with no raw HTML (D§7.2).
- A paste of three lines sends nothing, with and without bracketed paste; 21
  lines ask [UX-9]. Without bracketed paste, the burst `hello\r` sends
  `hello`, and so do `hello\n` with `return_key = "lf"` and `hello\r\n`
  (once); `a\nb\n` inserts two lines and sends nothing. A draft and a sent
  text hold `\n` only [V-UX-3].
- Unread `●` from the local cursor, and the bell on mentions and private
  rooms, work in M2 [UX-25]. With no focus events and recent input, the room
  in view becomes read; after a FocusOut, or after 5 minutes without input
  (fake clock), it does not, the bell rings for it, and no
  `read_message_id` is sent, until a key is pressed [UX-6, V-UX-6].
- Mouse [D2]: a tap on a message row enters selection mode on it; a tap on a
  sidebar row switches rooms; wheel scrolls; `/mouse` turns capture off and
  on, and the hint follows.
- In-UI sign-in that is cancelled returns to the UI with the draft and the
  outbox intact [V-UX-1]. An unreachable address on the welcome screen shows
  the reason and keeps the text [V-UX-11].
- A guest without a token reconnects on its own; the status bar shows `guest
  (new identity)` (but D§8.1 on a picture) and each room gets the one-line
  notice [D1].
- `Alt+k` in the input acts as `Esc`, `k`; `Ctrl+C` with the switcher open
  asks to quit [V-UX-8, V-UX-14].
- Hostile-data UI test passes, including the input paths that exist [S-M11].
- Every error the server sends reaches the user (D§4.6, D§8.5): a
  `client` fakeserver test sends errors without `id` (one followed by a
  close) and gets a `Notice` for each but `denied`; a `ui` test with the
  fake client logs a `Notice` as `server error: <message>`, sanitized,
  and shows it as the server's reason (N93), with a message that
  imitates a client notice (`now signed in as @x`); an error reply
  with a code the client does not know, to a `message` post, fails its
  row with the server's message (D§5.4); an id-less `denied` is the
  signed-out reason in the status bar.
- **By hand in rex:** a 60-column split; kill the network for two minutes and
  for a day; sign in from inside the UI and cancel it; type on the phone
  keyboard; swipe to scroll and tap to select on the phone; put the phone app
  in the background and check that the room is not marked read.

### M3: commands, completion, mentions, replies, edit, delete, reactions, threads, read cursors, typing

- Each row of D§8.6–D§8.9 works on apron-server-go and falls back on a
  fakeserver without the capability.
- A completed `@user` and a fully typed `@user_id` of a member are in
  `body.mentions` and highlighted in the input, unless it lies in an escape
  sequence drawn as `␛` (N202); a typed look-alike that is not a member, and
  `@&ops`, are not [decision 8, UX-24, P-n4].
- In a message, `@mallory` is shown as `@mallory` when Mallory's name is
  "Alice" and another Alice exists [S-M1].
- An edit sends every client field back and **no `ext`** (session fixtures
  `message-saves`, `ext-without-capability`) [P-m7]. `server.ext.settings` is
  ignored without `ext:settings` [P-m7].
- An edit queued offline is not sent when the message changed meanwhile; a
  queued reaction is applied to the current set [P-M2]. An edit whose result
  was lost in a disconnect, and that the server applied: after recovery the
  entry is done, no request is sent, and no failure is shown [V-P-6].
- Completion of a user whose ID holds a zero-width character inserts nothing
  and says why; two look-alike IDs are both marked in the popup, the member
  list, and in message text [V-S-3].
- In the reaction picker, `:100` searches and picks no recent emoji. With
  `command`, `/help` shows the server's answer and the local `/keys` line
  [V-UX-10, V-UX-13].
- The `o` view draws a URL from column 0 with no frame, and warns on
  `https://e.example/$(id)`; a copy of more than 100 KiB is refused
  [V-S-7, V-UX-9].
- Thread prefill, edit load, and completion with bidi controls in the source
  put none into the input; sent text holds none [S-M11, decision 6]. The view
  overlay shows `⟨U+202E⟩` [decision 6].
- `y` copies the drawn text, not the link reference definitions; a multi-line
  copy asks [S-M10]. `o` lists the same string that it copies [S-M4]. An Apron
  link with a repeated `server` uses the first; one with `token` offers no
  join [S-L9].
- Unread and mention counts survive a reconnect and a restart; the read cursor
  syncs through `activity`; other users' cursors and my own typing echo are
  ignored [P-n6, N14].
- Reply, edit, thread title, reaction picker, and completion popup: golden
  tests per mode [UX-4, UX-16]. Popup navigation keys [UX-13]. `up_edits_last`
  [decision 1]. Long messages fold [UX-N-e].
- The UI's session saves each room's checkpoint `C` and each thread's position
  `T` in `state.json`, beside the read cursor (N101; D§6.2). After a restart
  it still opens each room at its newest page, never resuming from `C`
  (D§6.2). A thread not open is marked changed when its `latest_log_id`, from
  a listing, history or a live record (D§6.4), is past `T` (thread messages
  cause no `updated`, spec 4.2.3) [P-m5].
- With `rooms`, the switcher lists rooms not joined (`room_list
  {filter:"not_joined"}`, and with `parent_room_id` for a room's
  threads), and Enter opens one to read (spec 4.3; slice M3.10i,
  docs/briefs/M3.10i.md): nothing is joined, `/refresh` reads it again, and
  `/join` joins the room in view (`room_join`). A message or reaction
  asks y/N, and on `y` joins first (slices M3.10k1 and M3.10k3,
  docs/briefs/M3.10k3.md; D§5.4); so do an edit, a deletion and a new
  thread (slice M3.10k2, docs/briefs/M3.10k2.md). Moves, mark-read, the
  commands that act on the room and the server's own commands are refused;
  `/join`, `/help`, `/status`, `/read all` and those that need no room, such
  as `/create` and `/nick`, work.
  The list may be partial, so `/join #id` still reaches a room missing from it.
  Without `rooms`, the sidebar's rooms only (D§8.4, spec 4.2.1).
- With `rooms`, room management (spec 4.2.2, 4.2.4): `room_set` creates a
  top-level or private room, and renames or describes one, sending only the
  changed field (`""` clears). A room asked for as private is used only when
  its `joined` record has `private: true`; otherwise the UI says so and does
  not use it, and an `unsupported` answer is shown, not retried. `room_join
  {user_id}` adds someone and `room_leave {user_id}` removes someone; both are
  optional on a server, so `unsupported` is shown. With `edit`, a message moves
  to another room the user can see: a save with the new `room_id` that resends
  `body` and `reply_to` from the latest snapshot and sends no `ext` (spec 4.4)
  [P-m7].
- With `status`, the UI reports idle (spec 4.5.3, D§8.9, N107; built in
  slice M3.9a, docs/briefs/M3.9a.md): `status {idle: <seconds since the last
  input>}` once `idle_after` passes without input, not on a loss of focus
  alone, and `idle: false` at the next input. A new connection starts
  attended; one that opens while nobody attends sends the idle report at
  once. A report refused with `retry_after` is followed by the state after
  the wait; another error changes nothing. Without `status`, nothing is sent.
- A key copies a link to the room or to a message in its `https` form (spec
  A.4). Its `server` is the address without its query, which may carry a secret
  (D§8.13; N125), and it never holds a `token`; a followed link without a query
  finds the listed server that has one (D§9.3). `/log` opens the server panel
  (D§8.15) (D§8.13). A `#room_id` in message text (spec A.3, informative) of a
  room or thread in the sidebar, or of one not joined that a list or an ask has
  named (D§3), shows its sanitized title (D§4.3); any other shows as written,
  and only A.3's grammar makes one (`tag#ops` is not). (Built in slices M3.10b,
  `docs/briefs/M3.10b.md`, M3.10d, the rooms not joined,
  `docs/briefs/M3.10d.md`, and M3.10e, the ask and the rename,
  `docs/briefs/M3.10e.md`.)
- With `title_unread = true`, the window title shows the unread count
  (D§8.1, UX-N-f).
- An `upload` shows its card: `uploading…` without `url`, then title and
  the `og.video`/`og.audio` type (never `og.image`'s); no fetch of the file.
  `o` lists its `url`.
- `p` draws the preview of an `upload` under its card and closes it (D§8.10),
  with graphics or half-blocks, never outside the pane or over a dialog. There
  is no fetch before you ask for the picture, by `p`, `v` or a row of the
  message menu (slice M4.1e3, `docs/briefs/M4.1e3.md`), and a closed preview
  fetches none by itself; with `auto_pictures = "download"` (slice M4.3a,
  `docs/briefs/M4.3a.md`; D§8.10), pictures in view are fetched with no key,
  at most 5 MiB each and none once 200 MiB have come, and `p` draws them at
  once; one at a listed address on your own network is not contacted and
  says `your network` (slice M4.3a2, `docs/briefs/M4.3a2.md`); with
  `"show"` (slice M4.3b, `docs/briefs/M4.3b.md`; D§8.10) they are also drawn
  with no key, `p` closes them, and a closed one stays closed. By the rules
  of D§9.5, an origin that is neither the server's own nor one it lists
  (`ext:media`), a redirect and plain `http` (but from a loopback server) are
  refused, and no credentials are sent. A
  decompression bomb stays within the budget, and no byte of the fetched file
  reaches the terminal.
- The session fixtures that D§6.8 skips until M3 run unskipped.
- **By hand in rex:** whether OSC 52 copies from `y` and `o` (decision 7);
  `Esc` delay.

### M4: embeds, `vtembed`, `livetext`, notifications, member list and status

- `terminal.json`: all `MUST` and `SHOULD` cases pass whole and byte by byte,
  **with the pre-filter in place**.
- **[S-H1, V-S-1]** `ESC[2147483646b`, `\x9b99999999b` (8-bit CSI), and a
  parameter of 10 000 digits each finish in under 10 ms, and reach the
  emulator as 3200. 1 MiB of `ESC[65535b` ends within the 2 s budget, as the
  card, and no chunk takes longer than 100 ms. A raw `0x9D` string of 1 MiB
  is cut at 8 KiB and still ends at its `0x9C`. `ESC[5` then CAN, then text:
  the text is printed. The differential fuzz test and the pass-through test
  of D§9.4 pass. 12 000 colored lines leave one emulator
  under 16 MiB of heap. A 1 MiB OSC 8 URL is cut at 8 KiB. A fuzz run finds
  no input above the fixed bound of work per byte. Forty finished terminal
  embeds in one room stay under the 16 MiB grid budget. An embed past its 2 s
  budget shows the card and the UI stays responsive (a key press is handled
  within 100 ms during the test).
- **[V-S-2]** Scrolling a "too complex" embed out of view and back renders
  nothing again; a queued render is cancelled when its embed leaves the view.
- OSC 0–2, 52, and 10–12 in output change nothing outside or inside the embed
  [S-L11].
- A live terminal embed updates in place and expands with `Enter`; the
  expanded view pans and follows [UX-17]. An `append` embed grows and ends in
  the body; past 256 KiB its end is cut and marked; however fast it grows, it
  is redrawn at most four times a second, and past the 8 KiB drawn as markdown
  an update wraps only the new lines [S-M9].
- The row under a growing text says what it waits for, in each state of D§8.10;
  the pane follows it only at the bottom; its message does not fold while it
  grows (M4.6c).
- `v`, `y` and `o` work on a growing text, and `o` never lists its `url`; a
  text that this run saw growing has no `(edited)` when it ends; one-line
  places say `[still writing]` (M4.6d).
- Unknown kinds show their `og` or the fallback card; a web address shows its
  host, whatever the title says.
- `/upload` (D§8.7): asks before sending, default no; sends the base name,
  never the path; refuses a directory, a FIFO (without hanging), and
  `/dev/zero`; refuses `account.json` reached directly, through a symlink,
  through `..`, through a symlinked parent of the state directory, and
  through a hard link; a file swapped after the question is not what is
  sent; a symlink's target is named in the question; a missing file names
  the host;
  without `embed:upload`, nothing is sent and no `command` goes out. Against
  the fakeserver: progress on the row; a `413` with a reason gives the
  failure row with the sanitized reason and no URL; the N105 type and N106
  delete are pinned by their tests; a `write_url` on another origin is
  refused as in M5 [D3]; a dropped WebSocket during the `PUT` does not stop
  it; a file that grows while read fails; `d` on the progress row cancels
  the write, and the status bar says how it ended, with no failure row
  (slice M4.2a3, N109); a snapshot with the file's `url` takes a failure row
  away (slice M4.2a8); a message left with no text and no file is deleted
  once, keeping `reply_to`, under which the failure row stays, and no save is
  sent for one with a caption; a result
  without `write_url` gives a failure row, no save that adds an `upload`, and
  a retry that posts the file as a new message (slice M4.2a9; changed from
  one save that adds a new `upload` by the user's decision of 2026-12-29: N18,
  N108); an entry failed by an expired retry says `may have been sent` and is
  retried with the same `id`; a `PUT` still running across a reconnect
  without `history` settles from its answer, with no retry meanwhile.
  Memory stays flat for a 1 GiB
  sparse file (streamed). By hand: a screenshot sent from the Pi shows in
  the web client.
  A HEIC photo goes as a JPEG without its location, date or camera, made by
  the machine's own tool within the limits of D§4.6, or a question says why
  not and offers the file as it is (slice M4.2b4, D§8.7,
  `docs/briefs/M4.2b4.md`).
- No fetch goes to an origin that D§9.5 does not allow, or over `http` (test
  with a recording transport).
- Bell and banner (OSC 9/777/99) follow `dnd` and mutes. 1 000 mentions in a
  minute ring at most six times per room, and send at most five banners in any
  10 s whatever the number of rooms, with no sums (slice M4.5c,
  `docs/briefs/M4.5c.md`); what a recovery brought is one banner for its room,
  with counts; a banner's text holds no `<`, `&`, or `;` [S-L7]. In tmux the
  sequences are wrapped without a setting; `/notify test` [UX-22].
- `/members` shows members with status; `Ctrl+U` only deletes, to the start of
  the line (M4.1d1, `docs/briefs/M4.1d1.md`) [decision 9].
- `tail` (and later `pipe`) sends `status {idle: 0}` after sign-in, when the
  server has `status` (D§8.9).
- The memory limits of D§4.6 hold under a fakeserver that sends 100 000
  messages, 5 000 reaction sets on one message, and 100 000 members [S-M9].
  With 50 000 users of 64 KiB `ext` each, 10 000 rooms, and messages of
  900 KiB, the process heap stays under a fixed bound derived from the byte
  budgets [V-S-6].
- With `rooms`, the view that `/topic` opens shows the room's `description`
  (spec 4.2) as CommonMark through `internal/render`, with no raw HTML; a
  room record without it clears it.
- An `actions` embed (spec C.3, under consideration) renders as any unknown
  kind does (spec 3.5.2): its `og` if it has one, else the labeled card.
  Its `commands` are never sent (N116).
- The session fixtures that D§6.8 skips until M4 run unskipped.
- **By hand in rex:** which of bell, OSC 9, and OSC 777 reach the macOS app;
  the server's push to a phone with the web client.

### M5: `pipe`

- `apron-tui pipe --room R -- make test` shows live output in the web client
  and in a second apron-tui; the final snapshot carries `output`.
- **[S-H2]** `APRON_TOKEN=secret apron-tui pipe --room R -- env` against the
  fakeserver: the PUT body holds neither `secret` nor any `APRON_` name.
- **[V-S-4]** `pipe --token X` fails before it connects, naming
  `--token-stdin`. A child that lists its open descriptors sees 0, 1, and 2
  only. On Linux the child reports `PR_GET_DUMPABLE` = 1 while the parent
  reports 0 [S-L5].
- **[D3]** A `write_url` on another origin: the command is not started, a
  delete of the embed message is sent, the error names the origin and the
  `write_origins` lines and holds no path or query of the URL. With the
  origin in `write_origins`, or with `--write-origin`, the upload goes
  there.
- Without `--room`, a non-interactive `pipe` fails before it connects; the
  title is `make`, not the command line; a `write_url` that redirects is
  refused; output with a run of five backticks is
  fenced with six; the child's stdin is `/dev/null` [S-M8].
- On a server without `embed:terminal`, the output is posted as a code block
  at the end.
- `write_url` appears in no log, no output, and no error [S-M7].
- A dropped connection before the result: the retry has the same `id`; a
  result without `write_url` leads to delete-and-repost [P-m10, N18].
- Output is copied to the local terminal; `Ctrl+C` reaches the command; the
  exit status is the command's [UX-26].
- `apron-tui send --room R --file a.png --file b.log 'text'` posts one
  message with two uploads that show in the web client; exit 0 and the link.
  Without `--room` it fails before it connects; without `embed:upload` it
  sends nothing and exits 1; a failed `PUT` exits 1 with the reason and no
  URL [S-M7]; the `write_url` origin rule holds, and `--write-origin` allows
  one origin [D3]; with a slow first file, the second file's `PUT` has
  already started; the file checks of `/upload` hold; one of two files
  failing keeps the message with the other; the result's embeds are
  matched by position, and a result with another count fails every file;
  `--file` to a room not joined sends nothing, and on a server without
  `rooms` there is no join check.
- `apron-tui login --qr` prints the sign-in URL as a QR code (D§7.3, UX-2);
  it moves into M2 if the phone check finds OSC 52 does not reach the
  phone.

---

## 13. Decisions

The eleven questions of revision 1's §13 were decided by the owner on
2026-12-01. They are recorded in `docs/reviews/decisions.md`, are binding, and
are built into this document: `Up` (D§8.3), no disk cache (D§4.6), recovery
caps and gap rows (D§6.4), outbox (D§5.4), token store (D§7.6), bidi (D§9.1),
links (D§9.3), mentions (D§8.8, D§4.3), keys (D§8.3), logout (D§7.5),
`client_id` (D§7.3).

One note on the correction in that file: §4.12.3 does say that the sign-in
page "shows the server and the host or scheme of `redirect_uri`". For a
loopback redirect that is `127.0.0.1`, which names no client. As the decision
asks, nothing here relies on it.

The three questions that revision 2 raised were decided on the same day
(D1–D3 in the same file) and are built in as well:

| # | Decision | Where |
|---|---|---|
| D1 | A guest without a token reconnects automatically as a new guest. The status bar shows `guest (new identity)` (but D§8.1 on a picture), and each room gets a one-line notice that earlier messages can no longer be edited. | D§5.2, D§5.7, D§7.2 |
| D2 | Mouse capture is on by default: wheel or swipe scrolls, a tap selects a room or a message. `/mouse` turns capture off and on, and the status-bar hint names it (slice M4.1d1, `docs/briefs/M4.1d1.md`; `Ctrl+Y` did until then). `mouse` in the config sets the default. | D§8.1, D§8.3 |
| D3 | `pipe` writes only to the server's origin, or to an origin in that server's `write_origins`. A refusal names the origin and how to allow it, and deletes the empty embed message (for `/upload` and `send`, added later: what is left follows N106). The key was named `pipe_write_origins` in the decision; renamed on 2026-12-06, before any code, because uploads use it too. | D§9.7, D§8.12 |

**No decision is open.** Things that a hand check may still change, each with
its milestone: whether `--qr` is needed in M2 (M1, OSC 52 on the phone);
`return_key` on the phone (M1); whether a swipe arrives as wheel events (M1,
M2).

---

## Appendix A: Review disposition

One row per finding of `docs/reviews/protocol.md` (P-), `security.md` (S-),
and `ux.md` (UX-), then one row per item of the three verification reports on
revision 2 (V-P-, V-S-, V-UX-). "Where" is a section of this document; the
milestone that tests it is in the note. Where a verification report found a
revision 2 fix incomplete, the original row says so and names the V- row.

### Protocol review

| ID | Finding | Disposition | Where | Note |
|---|---|---|---|---|
| P-B1 | Phase survives a disconnect; `C` passes a gap | fixed | D§5.5, D§6.3, I4 | Phase `pending` on disconnect. M2 fakeserver test. |
| P-B2 | Buffers for rooms without a phase never drain | fixed | D§6.3, D§6.4 | Only `pending`/`recovering` buffer; default is `direct`. M2. |
| P-M1 | Pane filters by `message_id`; retained and moved-in messages hidden | fixed | D§4.4 | Shown by `message_id` or snapshot `log_id` in a segment. M0. |
| P-M2 | Outbox replays stale writes; ignores identity | fixed | D§5.4 | 60 s for every write; intents; per-`user_id`. M2, M3. |
| P-M3 | Later `server` frame not acted on | fixed | D§5.6 | N19 for the server's behavior. M2. |
| P-M4 | `you.user_id` change does not re-list | fixed | D§5.7 | M2. |
| P-M5 | Guest without a token cannot reconnect | fixed | D§5.2, D§5.7, D§7.2, D§7.6 | Scheme stored per address. Decision D1: automatic, marked. M1, M2. |
| P-m1 | Differs from the fixture profile | fixed | D§6.8 | Kept the behavior; named each deviation and the fixtures skipped. N20. |
| P-m2 | Page validation incomplete | fixed | D§6.5 | Revision 2 applied the forward rule to every page; corrected by V-P-2. M0. |
| P-m3 | Timeouts undefined; late write results dropped | fixed | D§5.3, D§6.5 | M1, M2. |
| P-m4 | Reset check almost never fires; uses `head` | fixed | D§6.4 step 1 | Kept as a defensive check on the frame's value; `R` kept. N3 rewritten. |
| P-m5 | Threads have no checkpoint but are compared with one | fixed | D§6.2, D§6.4 | Position `T`, persisted. M3. |
| P-m6 | Passkey sign-in only logs in | fixed | D§7.2 | `register` when only in `signup`; `--register`. M1. |
| P-m7 | `ext` handling | fixed | D§1, D§4.5, D§8.6 | Saves omit `ext`; `ext:settings` checked. M3. |
| P-m8 | `too_large`; endless halving | fixed | D§5.3, D§6.5 | M2. |
| P-m9 | `room_update.left` semantics | fixed | D§6.4 | Forget, rather than keep `C`: the user may have been removed. M2. |
| P-m10 | Does a deduplicated result repeat `write_url`? | fixed | D§8.12 | N18. M5. |
| P-n1 | "Section numbers are the same" | fixed | D§1 | Wording. |
| P-n2 | Reaction key as text | fixed | D§8.5 | Stated as the terminal form of the placeholder. |
| P-n3 | Reaction order | fixed | D§4.4 | Least `log_id` seen. M0. |
| P-n4 | `@&role` | partly | D§4.3, D§8.8 | Shown as a role, never as a user. Not expanded on send: N21. |
| P-n5 | Welcome on every connection | fixed | D§4.6 | Replaces the previous one. |
| P-n6 | Own typing echo | fixed | D§8.9 | M3. |

The review's NOTES.md assessment is applied in `NOTES.md`: N9, N14, N16
closed; N3 rewritten; N6 and N8 narrowed; N2, N5, N13, N15 extended; N18 and
N19 added.

### Security review

| ID | Finding | Disposition | Where | Note |
|---|---|---|---|---|
| S-H1 | `x/vt` CPU and memory exhaustion | fixed | D§9.4, D§10.2 | One suggested fix is not available: the parser's data size cannot be set from outside `x/vt` v0.1.1 (checked in its source), so the pre-filter caps string payloads instead. The revision 2 pre-filter could be bypassed; redesigned under V-S-1. M4 limits. |
| S-H2 | `pipe` child inherits `APRON_TOKEN` | fixed | D§9.7 | M5 test with `env`. |
| S-M1 | Mention chips show the display name | fixed | D§4.3, D§9.2 | Decision 8. M3. |
| S-M2 | Homoglyph and invisible-character names | fixed | D§4.3, D§9.1, D§9.2 | M0. |
| S-M3 | Forged layout; silently removed sequences | fixed | D§8.5, D§9.1, D§9.2 | Gutter, `↪`, `␛`. M0, M2. |
| S-M4 | Shown URL is not the opened URL | fixed | D§9.3, D§7.3 | Decision 7. M0, M1, M3. |
| S-M5 | Token rotation races; ephemeral tokens persisted | fixed | D§7.6 | Decision 5. One account file per address. M1. |
| S-M6 | WebSocket library follows redirects | fixed | D§5.2, D§9.5, D§7.4 | M1. |
| S-M7 | Secrets in errors and the debug log | fixed | D§9.6 | M1, M5. |
| S-M8 | `pipe`: room, title, `write_url`, fence, stdin | fixed | D§9.7 | Decision D3: same origin, or the per-server `write_origins`. M5. |
| S-M9 | Unbounded memory | fixed | D§4.6, D§8.10 | Revision 2 limited counts only; byte budgets added under V-S-6. M0, M4. Known gaps since: D§9.10. |
| S-M10 | `y` copies what is not shown | fixed | D§9.3, D§8.6 | M3. |
| S-M11 | Input bypasses `sanitize.Safe` | fixed | D§2, D§9.1 | Decision 6. M2, M3. |
| S-L1 | Loopback listener edge cases | fixed | D§7.3 | M1. |
| S-L2 | `iss` ignored | fixed | D§7.3 step 8 | Checked when present, though §4.12.1 does not require it. N16 closed. M1. |
| S-L3 | Login reconnect must not send a token | fixed | D§7.3 step 9 | One stated exception: `--register` on an account. M1. |
| S-L4 | Starting the browser | fixed | D§7.3, D§9.3 | M1. |
| S-L5 | File-system hardening | fixed | D§9.6 | Linux: `prctl(PR_SET_DUMPABLE, 0)` in every command; `execve` resets it for `pipe`'s child. Elsewhere `RLIMIT_CORE=0`, except in `pipe`, whose child would inherit it. M1, M5. |
| S-L6 | Clamp server-controlled timers | fixed | D§9.8 | M1. |
| S-L7 | Notification flood; markup | fixed | D§8.11 | M4. |
| S-L8 | Width and grapheme tricks | fixed | D§9.1 | M0. |
| S-L9 | A.4 link parsing | fixed | D§9.3 | M3. |
| S-L10 | Keychain is not stronger on macOS | fixed | D§7.6 | Documented. |
| S-L11 | VT emulator notes | fixed | D§9.4, D§9.2 | M4. |
| S-L12 | Loopback detection | fixed | D§9.5 | M1. |

The review's list "spec §5 items the design omits" is covered by S-M1, S-M2
(§5.3), S-L9 (§5.4), S-H1, S-M9 (§5.6), and S-L3 (§4.12.4).

### UX review

| ID | Finding | Disposition | Where | Note |
|---|---|---|---|---|
| UX-1 | No first run; no sign-in from the TUI | fixed | D§7.1, D§7.2 | Cancel and scheme choice added under V-UX-1, V-UX-11. M1, M2. |
| UX-2 | Pasted-redirect path confuses | partly | D§7.3 | Text, paste parsing, countdown, OSC 52 in M1; iPhone and partial paste under V-UX-2. `--qr` is later (decisions: "possible later"), or M2 if the M1 hand check shows that OSC 52 does not reach the phone. |
| UX-3 | Bindings that do not arrive | fixed | D§8.3 | Decision 9. `keys` in M1; table test in M2. |
| UX-4 | No mode model | fixed | D§8.2 | M2, M3. |
| UX-5 | Pending and failed sends not shown | fixed | D§5.4 | Decision 4. Send order under V-UX-7. M2. |
| UX-6 | Read cursor depends on focus events | fixed | D§4.5 | Focus and recent input together (V-UX-6). M2. |
| UX-7 | Narrow panes and resizing | fixed | D§8.1 | M2. |
| UX-8 | Messages disappear after a long sleep | fixed | D§4.4, D§6.4 | Segments and gap rows. Decision 3. Gap direction and the read cursor under V-UX-5. M2. |
| UX-9 | Multi-line paste must not send | fixed | D§8.3 | Line endings and the trailing-break burst under V-UX-3. M2. |
| UX-10 | Errors and retries have no place | fixed | D§8.5 | Reconnect is `Ctrl+T`, not the suggested `Ctrl+R`, which is input history (UX-12). M2. |
| UX-11 | `?` on an empty input | fixed | D§8.3, D§8.7 | `?` only in selection; `/keys`. `/help` goes to the server, and the client adds a line that points to `/keys` (V-UX-10). |
| UX-12 | `Up` and input history | fixed | D§8.3 | Decision 1. History on `Ctrl+R`: the suggested `Ctrl+Up`/`Alt+Up` do not always arrive. |
| UX-13 | `Ctrl+N`/`Ctrl+P`/`Tab` in popups | fixed | D§8.3 | M3. |
| UX-14 | `Ctrl+U` shadows kill-line | fixed | D§8.3 | Decision 9; since the key review (2026-12-28) `Ctrl+U` only deletes, to the line's start (M4.1d1). M4. |
| UX-15 | Mouse | fixed | D§8.1 | Decision D2: on by default, tap selects, `/mouse` toggles (V-UX-4; `Ctrl+Y` until M4.1d1, `docs/briefs/M4.1d1.md`). M2. |
| UX-16 | Reaction picker | fixed | D§8.6 | M3. |
| UX-17 | Expanded terminal embed | fixed | D§8.10 | M4. |
| UX-18 | Color-only cues; `NO_COLOR` | fixed | D§8.1, D§8.4 | M2. |
| UX-19 | No loading state | fixed | D§4.4, D§4.5, D§8.4, D§8.5 | Decision 2. M2. |
| UX-20 | Several servers | fixed | D§8.4 | M2. |
| UX-21 | Copy and open fail silently | fixed | D§8.6 | Decision 7. M3. |
| UX-22 | Notifications in a multiplexer | fixed | D§8.11 | M4. |
| UX-23 | Reconnect status has no reason | fixed | D§5.1 | M2. |
| UX-24 | No mention feedback in the input | partly | D§8.8 | Highlight: fixed. Role mentions: out of scope (N21). M3. |
| UX-25 | Usability by milestone | fixed | D§12 | Unread, bell, first run, pending rows, paste safety, mode badge moved to M2. |
| UX-26 | `pipe` UX | partly | D§8.12 | Window size is not forwarded: readers render 80×40 (§4.8.6). M5. |
| UX-27 | `tail` line format | fixed | D§8.12 | M1. |
| UX-N-a | Time format, separators, grouping | fixed | D§8.1 | |
| UX-N-b | URL once; wrap without inserted characters | partly | D§8.5, D§8.6, D§9.3 | URL once: yes. In the pane a wrapped URL sits behind the gutter; since slice M3.10l (`docs/briefs/M3.10l.md`) a web address there is a terminal link, so the terminal opens all of it, and the `o` view is the path that keeps the URL clean to select (V-UX-9). |
| UX-N-c | Help lists hidden keys greyed; filter | fixed | D§8.2, D§8.3 | Changed 2026-12-03: hidden keys are left out, not greyed (help lists only what works). M2.2g: the filter and the works mark; hiding by capability with the first key a capability gates (M3.x edit/delete, PLAN M3 item 1). |
| UX-N-d | Typing line with many typists | fixed | D§8.9 | |
| UX-N-e | Fold long messages | fixed | D§8.5 | M3. |
| UX-N-f | Unread count in the window title | fixed | D§8.1 | Opt-in (`title_unread`); the default title stays fixed. |
| UX-N-g | Delete and refused-edit wording | fixed | D§8.6 | |
| UX-N-h | Readable version warning | fixed | D§1 | |

The UX review's recommendations on revision 1's §13 were inputs to the
owner's decisions and are covered by `docs/reviews/decisions.md`.

### Verification of revision 2: protocol (`verify-protocol.md`)

The report verified 22 of 23 dispositions. The rows are its "partly" item and
its new issues, with its numbers.

| ID | Item | Disposition | Where | Note |
|---|---|---|---|---|
| V-P-1 | (Major) A room without a segment shows nothing | fixed | D§4.4, D§6.5, D§6.7 | Three display modes: covered, direct, failed. Direct and failed show every delivered message; failed has a failure row at `C`. The suggested "tip from the first live record" is not used: it would claim coverage (I1) that a failed room does not have. M0, M2. |
| V-P-2 | (Major, and P-m2 "partly") Validation rejects valid newest pages | fixed | D§6.5, D§6.4 | Checks by request direction; the `more: true` rule against `before` is forward only. M0 table, M2 scenario. |
| V-P-3 | "Every room becomes pending" in D§5.6, D§5.7 | fixed | D§5.6, D§5.7, D§6.3 | "Every tracked room". M2. |
| V-P-4 | `H` after a buffer overflow; no restart cap | fixed | D§6.1, D§6.3, D§6.5 | `H := head` at the overflow; three restarts, then `failed`. M2. |
| V-P-5 | Stale or deleted messages above a cap gap | fixed (wording and stated limit) | D§4.4, D§6.4, D§6.6 | The gap row says `messages above may be out of date`; loading forward applies the changes. **Declined:** loading the gap in the background for the room in view. That is the unbounded paging that decision 3 caps. M2. |
| V-P-6 | A successful edit whose result was lost fails with "changed meanwhile" | fixed | D§5.4 | An entry whose intended state already holds is done. M3. |
| V-P-7 | (Nit) A rename starts a recovery | fixed | D§6.4 | Compare `latest_log_id` with `C` after the frame's records applied. M2. |
| V-P-8 | (Nit) "Tracked" must say joined thread | fixed | D§6.3 | With the reason. |
| V-P-9 | (Nit) Guest no longer offered; `room_list` timeout | fixed | D§5.2, D§5.3 | `SignedOut` with a reason; close and reconnect. M1. |
| V-P-10 | (Observation) Skipped fixtures drop identity coverage | fixed | D§6.8 | Assertions ported to fakeserver scenarios. M2. |

### Verification of revision 2: security (`verify-security.md`)

The report verified 22 of 25 dispositions; S-H1, S-M9, and S-L5 were "partly"
and are closed by V-S-1, V-S-6, and the S-L5 row above.

| ID | Item | Disposition | Where | Note |
|---|---|---|---|---|
| V-S-1 | (Medium) The pre-filter can be bypassed: uncapped parameters, 8-bit introducers, desynchronization | fixed, by another construction | D§9.4, D§10.2 | The filter is driven by an `ansi.Parser` and mirrors its states exactly. Every CSI and DCS parameter saturates at 3200 (the cells of the 80×40 screen); strings are cut with their terminator kept; 8-bit introducers pass in place, classified by the tracker; 4 KiB chunks; differential fuzz test. **Not done as asked:** buffering each CSI and re-emitting it with per-command clamps. Holding one number is safer (no replay of aborted sequences, no serializer), at the price of a per-byte bound of about 12 µs instead of 2 µs, which the budget covers. M4. |
| V-S-2 | (Low) Re-render churn | fixed | D§9.4, D§8.10 | In-view only, cancel, cached "too complex". M4. |
| V-S-3 | (Low) Confusable `user_id`s; completion changes an ID | fixed | D§4.3, D§8.8, D§9.1, D§9.2 | Collision key on IDs; `[≈]` marker; completion inserts an ID only when sanitizing leaves it unchanged; one function, `sanitize.Ident`. M0, M3. |
| V-S-4 | (Low) Other secret paths into the `pipe` child | fixed | D§9.7, D§7.2 | `pipe` refuses `--token`; fds 0–2 only, tested; the same-user read of `account.json` is noted as inherent. M5. |
| V-S-5 | (Low) CLI output outside the `Safe` type | fixed | D§2, D§9.1, D§7.3 | Package `out`; the sign-in URL printed as `sanitize.URL` gives it; ASCII-only echo; `notify`'s OSC 52 copy is base64 (D§2). M1. The welcome through `out.Lines`, with only `render`'s own SGR (D§2, D§7.2). |
| V-S-6 | (Low) Byte budgets (completes S-M9) | fixed | D§4.6 | 128 MiB of records per server, with an eviction order; 5 000 room records; 32 MiB of kept users per server. M0, M4. |
| V-S-7 | (Low) Config directory; OSC 52 notes | fixed, one part changed | D§9.6, D§8.6 | Ownership and no group or world write for the config files. **Changed:** symlinks are followed there (dotfiles), with the rule on the target. OSC 52: base64, 100 KiB cap; the `o` view warns on shell characters. M1, M3. |

### Verification of revision 2: UX (`verify-ux.md`)

The report verified 28 of 35 dispositions. V-UX-1 to V-UX-10 are its "short
list of text changes"; the others are the remaining gaps from its table,
journeys, and key-conflict section.

| ID | Item | Disposition | Where | Note |
|---|---|---|---|---|
| V-UX-1 | Cancel for the in-UI sign-in (UX-1) | fixed | D§7.1, D§7.3 | `Ctrl+C`, `Ctrl+D`, `Esc` cancel the sign-in only; a new attempt on `Enter`. M1, M2. |
| V-UX-2 | iOS Safari hides the callback address; `https` upgrade (UX-2) | fixed | D§7.3 | iPhone line in the text; `http` or `https`, no scheme, or query-only accepted when `code` and `state` are there and every present part matches `redirect_uri`. M1. |
| V-UX-3 | Line endings; a burst that ends in a line break; Return as LF (UX-9) | fixed, one part changed | D§8.3 | `\r`, `\n`, `\r\n` are one break. A single trailing break in a burst is Return. **Changed:** no automatic switch to "LF sends" (the client cannot know that a terminal never sends CR); `return_key`, `/set return lf`, and a hint instead. M1 hand check, M2. |
| V-UX-4 | What a tap does; a runtime mouse toggle (UX-15, D2) | fixed | D§8.1, D§8.3 | Decision D2. M2. |
| V-UX-5 | `LoadGap` wording and direction; where a room opens; `R` across a gap (UX-8) | fixed | D§6.4, D§4.5 | `LoadNewer` from above, `LoadOlder` from below; opens at the divider; `R` never crosses unloaded content; `/read` and `m` to cross on purpose. M2. |
| V-UX-6 | Marked read while the phone app is in the background (UX-6) | fixed | D§4.5, D§8.9 | Attended = no FocusOut **and** input within the idle time. M2. |
| V-UX-7 | Outbox order; `R` retries in order (UX-5) | fixed | D§5.4 | One message at a time per room; a failed head holds the queue; `R` retries from the head. M2. |
| V-UX-8 | Unbound `Alt+x` in the input | fixed | D§8.2 | Handled as `Esc`, `x`. M2. |
| V-UX-9 | URLs in the pane are not clickable (N-b) | fixed | D§8.5, D§8.6, D§9.3 | The `o` view draws URLs from column 0, no frame, no capture (M3). Since slice M3.10l (`docs/briefs/M3.10l.md`) a web address in the pane is a terminal link (D§9.3). |
| V-UX-10 | `/help` footer (UX-11) | fixed | D§8.7 | M3. |
| V-UX-11 | Guest when a passkey is also offered; an address that does not answer | fixed | D§7.1, D§7.2 | A scheme choice; named errors. M1, M2. |
| V-UX-12 | `live` over a dead link; `R` on a `sending` row | fixed | D§5.1, D§5.4 | `no reply for 8s`; `R` writes the same frame again. M2. |
| V-UX-13 | Digits after `:` in the reaction picker | fixed | D§8.6 | M3. |
| V-UX-14 | `Ctrl+C` and `Ctrl+K` with an overlay open; selection on pending rows (UX-10) | fixed | D§8.2 | `Ctrl+C` is always quit (the exceptions: D§8.2); `Ctrl+K` closes the switcher; `Up` reaches the bottom row first. M2. |
| V-UX-15 | zellij takes `Ctrl+T`, `Ctrl+N`, `Ctrl+P`, `Ctrl+H`, `Alt+Up`, `Alt+Down` | partly | D§8.3 | Each action has another path; docs/GUIDE.md notes them and zellij's locked mode (2026-12-15). Bindings in the config wait for BACKLOG "Key profiles". |
| V-UX-16 | Hand checks: OSC 52 on the phone and `--qr`; capitalization of `r`/`R`; wheel for a swipe; focus events | fixed | D§12 M1, M2; D§7.3; D§8.6 | Listed in the hand checks, with what each result changes. **Declined for now:** printing the sign-in URL inside a box. It does not help a long-press select a wrapped URL, and OSC 52 or `--qr` is the real path. |
| V-UX-17 | A room recovered with the 5-page cap, then opened | fixed | D§6.4 | It keeps its gap; no top-up. |
| V-UX-D1–D3 | Recommendations on D1–D3 | decided by the owner | D§13 | Built in as decided. |

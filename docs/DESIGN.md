# apron-tui design

Status: draft for review. No code exists yet.

`apron-tui` is a terminal chat client for the Apron chat protocol, written in
Go. It must run well inside a terminal multiplexer (rex), where the shell may be
on a different machine from the browser.

- The spec is `protocol/PROTOCOL.md` (submodule, commit `07a5fc5`, text version
  11). It is normative. A bare "§4.3.5" refers to the spec. A linked "§6.4"
  refers to this document.
- Spec ambiguities and their interim choices are in `NOTES.md` ("N1", "N2", ...).
- Questions about the brief itself, which need the reviewer, are in
  [§13](#13-decisions-for-the-reviewer).

Contents: [1 Protocol target](#1-protocol-target) ·
[2 Packages](#2-package-layout) · [3 Runtime](#3-runtime-architecture) ·
[4 State model](#4-state-model) · [5 Connection](#5-connection-lifecycle) ·
[6 Recovery](#6-reconnect-and-recovery) · [7 Sign-in](#7-sign-in) ·
[8 UX mapping](#8-ux-mapped-to-the-protocol) · [9 Security](#9-security) ·
[10 Libraries](#10-libraries) · [11 Testing](#11-testing) ·
[12 Milestones](#12-milestones) · [13 Decisions](#13-decisions-for-the-reviewer)

---

## 1. Protocol target

Target is protocol v10 (`apron-go/10`), compatible with v11 (the public demo).

| v10 → v11 change (HISTORY.md) | Effect on apron-tui |
|---|---|
| Push interface restructured; `relay` and `badge` retire; webhooks (§4.9) | None. We do not use push. |
| Byte-stream transports skip empty lines (§1) | None. We use WebSocket only. |

`git diff protocol-v10 HEAD -- PROTOCOL.md` in the submodule confirms it: outside
§4.9 the differences are editorial (type listings, wording). Section numbers
are the same in both versions.

So one code path serves both versions. Rules that follow from this:

- `server.apron` outside {10, 11} shows a warning in the status bar, and the
  client continues (§3.1).
- A feature is used only when its capability is in the latest `server` frame
  (§4). Every use has a fallback, listed in [§8](#8-ux-mapped-to-the-protocol).
  A new `server` frame replaces the old one. The UI updates its controls and
  never removes content that it already shows (§3.1).
- Unknown keys, unknown notifications, and unknown capabilities are ignored
  (§1). A top-level `"jsonrpc"` key is ignored too (the wire fixtures test this).

Not in scope: push (§4.9), `email` sign-in (§4.11), local WebAuthn ceremonies
(§4.10; we always use the passkey page), `iframe`/`html` embeds beyond a
fallback card, avatars (§4.8.7), WebRTC (C.1), an on-disk message cache
([§4.6](#46-what-is-stored-and-what-is-transient)).

---

## 2. Package layout

```text
cmd/apron-tui/               main: login, logout, tail, pipe, default UI
cmd/apron-conform-adapter/   adapter for protocol/tests/conformance/conform_client.py (not shipped)
internal/proto/      frame types, envelope codec, request/response matching, dispatch
internal/store/      in-memory record store: replay rule, room coverage, unread (pure, no I/O)
internal/client/     session: dial, server frame, auth, ping, reconnect, recovery, outbox
internal/auth/       token store, address normalization, OAuth/PKCE sign-in flow
internal/persist/    checkpoints and read cursors on disk (XDG state dir)
internal/config/     config file and flags (XDG config dir)
internal/sanitize/   the only producer of screen-safe text
internal/render/     markdown and message rendering to styled lines
internal/livetext/   HTTPS GET of live text, append edits, PUT writer (for pipe)
internal/vtembed/    VT emulator wrapper: bytes in, cell grid out
internal/notify/     bell, OSC 9, OSC 777
internal/ui/         Bubble Tea models only
internal/testutil/fakeserver/   scripted in-process Apron server (tests only)
```

Dependency direction (an arrow means "imports"; nothing imports upward):

```text
cmd ──> ui ──> client ──> proto
 │       │       ├──> store ──> proto
 │       │       ├──> auth ──> proto
 │       │       ├──> persist
 │       │       └──> livetext
 │       ├──> render ──> sanitize
 │       ├──> vtembed ──> sanitize
 │       └──> notify ──> sanitize
 └──> config
```

Rules that tests enforce (an import-graph test in `internal/`):

- `proto`, `store`, `auth`, `persist`, `client`, `livetext` import no Charm
  package and nothing from `ui`, `render`, or `vtembed`.
- `proto` imports only the standard library. It defines a `Transport` interface
  (`ReadFrame`, `WriteFrame`, `Close`). The WebSocket implementation lives in
  `client`, so `proto` tests need no network.
- `ui` never touches a `proto.Conn`. It talks to `client` through commands and
  events ([§3](#3-runtime-architecture)).
- Only `sanitize` can construct the type that the UI is allowed to draw
  ([§9.1](#91-sanitization-pipeline)).

Why the extra packages:

- `store` is separate from `client` because the replay rule and coverage
  arithmetic are the part most likely to lose or duplicate messages. As a pure
  package it runs the shared replay fixtures directly.
- `persist` is separate from `auth` because tokens are credentials, with
  stricter handling, and checkpoints are not.
- `livetext` and `vtembed` are separate so that the terminal fixtures run
  without HTTP, and the HTTP rules (https only, no credentials) are in one place.

---

## 3. Runtime architecture

One `client.Session` per configured server. Each session has:

- a **reader** goroutine: transport → decoded frames → session loop;
- a **writer** goroutine: outgoing frames, in order;
- one **session loop** goroutine that owns all state of that server: the
  `store`, recovery state, pending requests, outbox. No locks. Every state
  change happens here, in frame arrival order (§1 "Clients apply frames in the
  order they arrive").

The UI boundary:

| Direction | Mechanism |
|---|---|
| UI → client | Methods that enqueue a `client.Command` to the session loop: `Send`, `Save`, `React`, `Join`, `Leave`, `LoadOlder`, `SetRead`, `SetTyping`, `Me`, `Status`, `RunCommand`, ... Each returns at once. |
| client → UI | A channel of `client.Event`. A `tea.Cmd` waits on it and returns the event as a `tea.Msg`, then re-arms. |

Events carry **immutable snapshots**, never pointers into live state:
`ConnState`, `ServerInfo`, `RoomList` (sidebar rows with unread counts),
`RoomView{room_id, rev, messages, notices, coverage flags}`, `Members`,
`Typing`, `Notice`, `OpResult{op_id, error}`, `Notify`. The session loop
coalesces `RoomView` events to at most about 30 per second per room.

All strings in events are raw server data. The UI converts each one through
`sanitize` or `render` before it draws it ([§9.1](#91-sanitization-pipeline)).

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

Side effects (unread counts, bell, notifications, "typing stops") fire only
when `Apply` returns `changed`. This is what makes duplicates harmless.

Exceptions to the plain rule, each from the spec:

- A room record without `log_id` (a server without `history`, §4.3.3) always
  replaces. See N2.
- Room **delivery fields** (`latest_log_id`, `history_log_id`, `members`,
  `member_count`) are not part of the record. The latest value always applies,
  and an absent one changes nothing (§4.2). Delivery fields in `history.rooms`
  are ignored (§4.3.3).
- A room's `members` list from `room_list` or `room_update.joined` replaces the
  member list as of that frame's `latest_log_id`. Memberships with a greater
  `log_id` apply on top, whether they arrived before or after (§4.2.2).

The store keeps each record's **raw JSON** next to its decoded fields. A save
(§4.4) must send back every client field, and `body` can hold keys that this
client does not know.

### 4.3 Users

One kept object per `user_id` (§3.3.1), separate from the record store:

- A complete object (`you` in a result, `users` in `room_list`/`room_update`)
  replaces the kept object.
- Any other current object (`user` notification `you`/`new`, `members[]`)
  merges: a present field replaces, an empty value (`""`, `[]`, `{}`) clears,
  an absent field stays. `ext` merges one level down (§4.13).
- Recorded objects (`from`, a membership's `user`, a reaction's `from`,
  `activity.from`) never merge. They are the display fallback only.
- The user's own `status` comes only from `you` (§4.5.2).
- `user` with `old` and `new`: `old.user_id` now stands for `new.user_id`
  (§3.3.3). `new: {}` with `old`: forget that user and remove their messages,
  reaction sets, and memberships.
- If `you.user_id` changes, per-user state is derived again: mutes, statuses,
  command list, read cursors, unread counts.
- Display: `Name (@user_id)` where there is space, and always when two known
  `user_id`s share a name (§3.3.1, §5.3).

### 4.4 Rooms and the message pane

A room's pane shows the stored messages whose winning snapshot has that
`room_id`, in numeric `message_id` order, limited to the room's **coverage**
([§6.1](#61-terms)): messages with `message_id >= lo`, or all of them once the
start of the room's history is reached. Messages below `lo` stay in the store
(the replay rule needs their `log_id`) but are hidden, because the client
cannot know what lies between them.

Derived per message, at render time:

| Shown as | Rule |
|---|---|
| tombstone | `deleted: true`. Reactions hidden (§4.4). |
| "(edited)" | `log_id != message_id`, with the heuristic in N7. |
| reply quote | `reply_to.message_id` looked up in the store. Missing or tombstone: "message unavailable" (§3.5.4). |
| notice style | `from.user_id` starts with `~` (A.1). |
| reactions row | Totals over the stored sets of the message, in first-seen order, compared without U+FE0F (§4.7). |
| mention of me | `body.mentions` contains my `user_id`. Never the text (§3.5.5). |

### 4.5 Read cursors and unread counts

Per room, `R` is my read cursor, a `message_id`:

- `R` only moves forward (§4.6). `R = max(local value, own read_message_id
  from the server)`. The server value arrives as an `activity` frame whose
  `from.user_id` is mine, after the room is listed, if the server keeps cursors
  (§4.6). `server.ext.settings.read_cursors: false` means it does not
  (ext_settings).
- The UI advances `R` to the newest message of a room when the room is visible,
  the pane is scrolled to the bottom, and the terminal has focus. The session
  then sends `activity {room_id, read_message_id}`, at most once a second.
- **Unread** = stored messages homed in the room with `message_id > R`, not
  from me, not tombstones. **Mention count** = those whose `body.mentions`
  holds my `user_id`.
- Counts are **exact** when the coverage reaches the cursor (`lo <= R + 1`, or
  the start of history is reached). Otherwise the sidebar shows the count with
  a `+` (a lower bound). Recovery tries to make it exact
  ([§6.4](#64-the-algorithm) step 7).
- The "new messages" divider sits after message `R`, at the value `R` had when
  the room was opened.

### 4.6 What is stored and what is transient

| State | In memory | On disk | Notes |
|---|---|---|---|
| Records (rooms, messages, reaction sets, memberships) | yes, for the process lifetime, across reconnects | **no** | See below. |
| Kept user objects, mutes, own status | yes | no | Statuses and mutes are dropped at each sign-in (§4.5.4). |
| `~private` and other notices without `message_id` | per-room ring, session only | **never** | Shown, never installed as a snapshot (§3.5.3, A.1). Not in the store, not counted as unread, not a recovery position. |
| Typing indicators | yes, with expiry | no | Cleared on disconnect (§4.6). |
| Per-room checkpoint `C` and read cursor `R` | yes | yes | [§6.2](#62-the-persisted-checkpoint) |
| Token | only while signing in | yes, 0600 | [§7.5](#75-token-store) |
| Drafts, input history | yes | no | |

A notice without `room_id` (A.1) goes to a per-server notice log and to the
status bar, so that it shows even before any room exists.

**No message cache on disk.** A durable cache would have to follow redaction
(§4.4) and retention (§4.3.3) for records that the server rewrote or discarded
while the client was not running. Message text on disk is also a larger
exposure than a token. The checkpoint therefore describes what this client has
*received*, not what it still holds ([§6.2](#62-the-persisted-checkpoint)).

---

## 5. Connection lifecycle

### 5.1 States

```text
Idle ─> Connecting ─> AwaitServer ─> SigningIn ─> Listing ─> Live
              ^                          │           │         │
              └──── Backoff(n s) <───────┴───────────┴─────────┘  (transport lost, timeout)
SignedOut  <── auth `denied`, or an id-less `denied` error (no automatic retry, §1.1)
```

The status bar always shows the state: `connecting`, `signing in`, `syncing`,
`live`, `reconnecting in Ns`, `signed out`, plus the server's `title`.

### 5.2 Connect and sign in

1. **Dial** the address with `coder/websocket`. No `Origin` header (§4.12.4: an
   app sends none). HTTP redirects are refused, so a token cannot reach another
   address (§3.2.1). Read limit 1 MiB (§1 asks for at least 256 KiB; the
   library default is 32 KiB). `ws://` is allowed only for a loopback host, or
   with `--insecure` (§5.1).
2. **`server` frame.** Wait for it (10 s), then store it. The client does not
   send first, though §3.2.2 would allow it: it needs `server.auth` to pick a
   scheme. Notifications that arrive before `auth` (a `~private` welcome, B.1)
   are shown.
3. **Ping.** If `server.ping` is set, send exactly `{"method":"ping"}` at that
   interval, starting now, also before authentication (§1). A later `server`
   frame resets the interval. No frame at all for 2 × interval + 10 s means the
   connection is dead. Without `server.ping`, the client sends WebSocket-level
   pings every 30 s for the same check.
4. **`auth`.** Read the token from the token store (never from memory, see
   [§7.5](#75-token-store)) and send
   `auth {scheme:"token", token, agent:"apron-tui/<ver>"}`. Start buffering live
   records ([§6.3](#63-buffering)). Wait for the result.
   - `you` present: signed in. Save `result.token` at once if present.
   - `denied`: go to `SignedOut`, and tell the user to run `apron-tui login`.
   - `retry_after`: wait `data.retry_after`, then retry.
   - `unsupported` (the server stopped offering `token`): `SignedOut`.
5. **After the result** (a sign-in's notifications come after it, §3.2.2): drop
   kept statuses and mutes (§4.5.4); apply the `user` and `status` frames that
   follow. If nobody attends the terminal, send `status {idle: secs}` now
   (§4.5.3).
6. **List.** With `rooms`: `room_list {filter:"joined", members:true}`. The
   result is a full listing: rooms kept from an earlier connection that are not
   in `joined` are removed from the sidebar. Then recovery starts
   ([§6](#6-reconnect-and-recovery)).

The client waits for the `auth` result before it sends `room_list`. Pipelining
is allowed (§3.2.2) and saves one round trip, but waiting keeps the `denied`
path simple. The `latest_log_id` filter of `room_list` (§4.2.1) is not used: a
server may ignore it, and a full listing is always correct.

### 5.3 Requests and replies

- Every request has a string `id`: 16 random bytes from `crypto/rand`, base32
  (§2.4 "SHOULD be random").
- `proto.Conn` keeps `pending[id] → waiter`. A frame with `id` and `result` or
  `error` resolves the waiter. A reply with an unknown `id` is logged and
  dropped.
- A frame with `method` and no `id` is a notification and goes to dispatch. A
  frame with `error` and no `id` is a connection-level error (§1.1): `denied`
  stops reconnecting, `retry_after` sets the next delay.
- Errors are identified by `code` only. `message` is shown to the user, after
  sanitizing (§1.1).
- The client never assumes order between replies (§1). Where one request must
  apply before another, it waits for the first reply.
- The client uses what the server sends back, not what it sent (§1.1). A sent
  message appears when its broadcast arrives. There is no local echo in the
  store; the input shows a "sending" marker until the result.
- A request without a reply after 30 s is reported as timed out. Its `id` stays
  reserved, so a late reply is dropped quietly.

### 5.4 Retries and deduplication (§1.2)

A retry keeps the same `id`, `method`, and `params`, also across reconnects.
A new operation gets a new `id`.

| Kind of request | Examples | When the connection drops before the reply |
|---|---|---|
| Reads | `history`, `room_list`, `ext:command_list` | Dropped. Recovery sends new ones. |
| Idempotent writes | `reactions` (complete set), `room_join`, `room_leave`, a `message` save with `message_id`, `me`, `status` mute, `room_set` with `room_id` | Kept in the **outbox**. Sent again with the same `id` after the next sign-in. |
| Creating writes | `message` without `message_id`, `command`, `room_set` without `room_id` | Sent again with the same `id` only if the next sign-in happens within 60 s. Otherwise the UI shows "not confirmed" with retry (same `id`) and discard. |
| Notifications | `activity`, `ping` | Dropped. Current typing and read state are sent again. |

Why creating writes are limited: servers SHOULD deduplicate by
`(user_id, id)`, but how long they remember an `id` is implementation-defined
(§1.2), and apron-server-go forgets it on restart. A late blind retry could
post twice. Before a retry of a creating `message`, the room's recovery
([§6](#6-reconnect-and-recovery)) has finished, so the user can see whether the
message already arrived. See N4.

`auth` is never retried from the outbox. It is executed again on each
connection, with a new `id` (§1.2).

### 5.5 Reconnect

- Backoff with full jitter: base 1 s, factor 2, cap 60 s. It resets after 30 s
  in `Live`.
- `retry_after` (in a reply to `auth` or an id-less error) sets a minimum delay
  (§1.1).
- `denied` (as above) stops reconnecting until the user acts (§1.1, §5.6).
- On disconnect: fail read waiters, keep the outbox, clear typing indicators,
  discard recovery buffers, keep the store, coverage, and checkpoints. The UI
  keeps showing what it has.
- A manual "reconnect now" key skips the wait.

---

## 6. Reconnect and recovery

This section implements §4.3.5. It follows the recovery profile of the shared
session fixtures (`protocol/tests/fixtures/wire/README.md`) where that profile
is stricter than the spec.

### 6.1 Terms

All values are `log_id`s, compared as numbers. All are per room.

| Name | Meaning | Source |
|---|---|---|
| `head` | Greatest known `latest_log_id` of the room | room record frames, history results, `log_id` of live records |
| `H` | `head` at the moment a recovery starts. Fixed for that recovery. | §4.3.5 step 2 |
| `F` (floor) | Effective lower bound: `history_log_id`, or `latest_log_id + 1` of the same frame when it is `null`. Never decreases. | §4.3.3 |
| `C` (checkpoint) | Every record of the room's log in `[lo, C]` has been applied to the store. | §4.3.5 |
| `lo` | Lower end of the coverage. Unset: nothing is loaded. | this design |
| `start` | True when `lo` reached `F`: there is no older history to load. | this design |
| `phase` | `direct`, `recovering`, `live`, or `failed` | this design |

**Coverage** is the single interval `[lo, C]`. The invariants:

- **I1.** Every record in the room's log with `lo <= log_id <= C` has been
  passed to `store.Apply`.
- **I2.** `C` advances only (a) when a recovery completes, to `H` and the
  buffered records, or (b) in phase `live`, by a live record of that room.
- **I3.** The persisted checkpoint is never greater than a value that `C` held
  while I1 was true. Lagging behind is always safe. Running ahead loses
  messages.

A "room record frame" is a `room_list` result or a `room_update` that carries
the room's record with delivery fields.

### 6.2 The persisted checkpoint

Location, honoring `$XDG_STATE_HOME` (default `~/.local/state`):

```text
~/.local/state/apron-tui/
  tokens.json                       0600   §7.5
  servers/<key>/state.json          0600   checkpoints and read cursors
  servers/<key>/lock                       advisory lock: one writer
  servers/<key>/tail-<name>.json    0600   checkpoints of a named `tail`
  debug.log                         0600   only with --debug
```

`<key>` is the first 16 hex digits of SHA-256 of the normalized server address
([§7.5](#75-token-store)). The file repeats the address in clear, and a
mismatch discards the file.

```jsonc
{
  "version": 1,
  "address": "wss://chat.example/ws",
  "users": {
    "ada": {                                   // per you.user_id: visibility differs per user
      "rooms": {
        "general": {"checkpoint": "1724803500000", "read": "1724803312050"}
      },
      "active_room": "general"
    }
  }
}
```

- **When it advances:** the session loop marks the file dirty whenever a
  room's `C` or `R` changes under I2. It writes at most every 2 s, on
  disconnect, and on exit. A write is: temp file in the same directory, mode
  0600, `fsync`, `rename`.
- **Single writer:** the UI process takes the advisory lock. A second UI
  process on the same server runs with persistence off, and says so. `tail`
  writes only its own file.
- **What it is used for.** The store is not persisted, so after a restart `C`
  cannot be a checkpoint in the sense of I1. The persisted value, called `C0`,
  is used as:
  1. the resume point of `apron-tui tail --resume` (everything after `C0`,
     paged forward, no cap), where nothing but the position matters;
  2. the fallback for the read cursor when the server keeps none
     ([§6.4](#64-the-algorithm) step 7);
  3. detection of a server whose log restarted (`H < C0`, N3).
- Within one process, across reconnects, `C` is a true checkpoint and recovery
  resumes from `C + 1`.

### 6.3 Buffering

From the moment `auth` is written on a connection, a live record whose room is
not in phase `live` or `direct` goes to that room's buffer instead of the
store (§4.3.5 step 1). Buffers are created by `room_id` on demand, since the
room list is not known yet. Live records are: a `message` with `message_id`, a
`reactions` frame, each entry of `room_update.memberships`, and each room
record in `room_update.updated`.

- A record is buffered under the `room_id` that it carries.
- Notices without `message_id` are never buffered. They are shown at once.
- A buffer holds at most 10 000 records. On overflow, the recovery restarts
  with a new `H`.
- Rooms in phase `direct` apply live records at once and track no checkpoint:
  every room when `history` is absent, and threads that are not open.

### 6.4 The algorithm

`Recover(room)` runs for each joined top-level room after `room_list`, the
active room first, at most four rooms at a time. It also runs after a join
(`room_update.joined`), when a thread is opened, and when a room record frame
reports `latest_log_id > C` for a room in phase `live` (live delivery missed
something).

```text
Recover(room):
  phase := recovering                      -- live records for the room are buffered (6.3)
  H := head                                -- from the room record frame; fixed from here

  1. Reset check.  If a checkpoint exists (C, or C0 after a restart) and H < it:
       the server's log restarted (N3). Forget C, C0, lo, R; clear the room.

  2. Floor check.  If lo is set and F > C + 1:
       history between C and F was discarded (§4.3.5 last paragraph).
       Clear the room; forget C and lo.

  3. Forward fill.  If lo is set and C < H:
       after := max(C + 1, F)
       loop:
         page := history {room_id, after, before: H, limit: 200}
         validate(page)                                  -- 6.5
         F := max(F, bound(page))
         if bound(page) > after:  clear the room; forget C, lo; goto 4
         apply every record of page.rooms/messages/reactions/memberships
         if !page.more: break
         after := page.last_log_id + 1                   -- never from a record (§4.3.2)
         if pages >= 5:  forget lo (records stay in the store); goto 4
       -- coverage is now [lo, H]

  4. Newest page.  If lo is unset:
       if F > H:  lo := F; start := true                 -- nothing retrievable (history_log_id null)
       else:
         page := history {room_id, before: H, limit: 200}
         validate(page); F := max(F, bound(page)); apply every record
         if page.more:  lo := page.first_log_id
         else:          lo := F; start := true           -- also for an empty slice
       -- coverage is now [lo, H]

  5. Apply the buffer, in arrival order.
     C := max(H, greatest buffered log_id)               -- §4.3.5 step 4
     phase := live;  mark the state file dirty

  6. Evict.  Drop the room's messages whose winning snapshot has log_id < F,
     and their reaction sets; lo := max(lo, F).           -- N5

  7. Fill for unread counts.  target := R + 1, or C0 + 1 when no R is known.
     While lo > max(target, F) and !start and fewer than 5 pages: LoadOlder(room).

LoadOlder(room):                            -- also: user scrolls to the top of the pane
  page := history {room_id, before: lo - 1, limit: 200}
  validate(page); F := max(F, bound(page)); apply every record
  if page.more and page.first_log_id > F:  lo := page.first_log_id
  else:                                    lo := F; start := true
```

In phase `live`, each live record of the room is applied at once, and
`C := max(C, record.log_id)` (I2). Live delivery is in ascending `log_id` per
room, each snapshot once per connection (§3.5.3), so the room is complete up to
that record. A move snapshot also advances the `C` of `prev_room_id`, when that
room is `live` (§4.3.1: the record is in both logs).

Step 4 is §4.3.5's "without a checkpoint, load the newest page and older pages
on demand". Step 3 is its "with a checkpoint, page forward from `C + 1` with
`before: H` until `more: false`". The cap of five pages (1000 changes) keeps a
client that was away for days from paging through everything before it shows
the room: past the cap it shows the newest page, and the gap loads when the
user scrolls up. `tail --resume` has no cap.

Threads (`parent_room_id`) run `Recover` when the user opens them (§4.3.5 "a
thread loads when the user opens it"). Until then they are `direct`: live
records apply, and the sidebar marks the thread "changed" when its record's
`latest_log_id` is above the persisted `C0`, without a count.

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
  restarts from the bound (steps 2 and 3). The pane then shows a local divider:
  "earlier messages are no longer kept by the server".
- `history_log_id: null` means that nothing can be read: recovery completes
  without a request, and the room shows live messages only.

**Validation and failure.** A page is invalid when `more` is not a boolean,
`latest_log_id` is not a valid ID, `history_log_id` is neither `null` nor a
valid ID, a record array is present but not an array, or a `more: true` page
has no `last_log_id` beyond the requested `after` (no progress).

| Outcome | Action |
|---|---|
| `retry_after` | Wait the delay, then repeat the same request. Not a failure. |
| Any other error, or an invalid page | Apply the buffer. Leave `C` unchanged. `phase := failed`. Live records still apply, but do not advance `C`. The pane shows "history unavailable: <message>", with a retry key. The next room record frame, retry, or reconnect runs `Recover` again from the unchanged `C`. |
| Disconnect during recovery | Discard the buffer. `C` is unchanged. Pages already applied are harmless (replay rule). The next connection starts again from `C + 1`. |
| The connection closes on a frame above the read limit while a `history` request is pending | As a disconnect. The next request for that room uses half the `limit`, down to 10 (N13). |

### 6.6 Why nothing is lost or duplicated

| Case | Why it is safe |
|---|---|
| A record arrives live and again in a page | `Apply` ignores an equal `log_id`. Side effects fire only on `changed`. |
| A record is committed after `H` was read | Pages stop at `before: H`. The record is above `H`, so live delivery brought it, and it is in the buffer (§1: a result includes every notification sent before it). |
| A page returns an older snapshot after a newer live one | Lower `log_id`: ignored. |
| A redaction rewrites a snapshot at its own `log_id` | Tombstone wins a tie (§2.3). |
| Crash before the state file is written | The persisted value lags (I3). More is fetched again; nothing is skipped. |
| Compacted pages | Positions come from slice bounds, never from records. |
| A message moves between rooms | Page records are not filtered by room. The winning snapshot decides the room. |
| The server discarded history in the gap | The room is cleared and rebuilt from the bound; the user is told. |
| The server's log restarted | Step 1 drops the checkpoint instead of asking for a range that no longer means anything. |

### 6.7 Fallbacks

| Server lacks | Behavior |
|---|---|
| `history` | Session-only scrollback (§4). All rooms are `direct`. No `history` requests, no checkpoint. The store is kept across reconnects, and each room gets a local divider: "reconnected; messages sent meanwhile are not available". |
| `rooms` | One room, or rooms learned from the `room_id` of messages (§3.4). No `room_list`. With `history`: `head` comes from the first live record or a history result. Before any `room_id` is known, the pane is a placeholder that posts without `room_id` (§3.5.1). See N6 for finding the default room. |
| `rooms` but the server omits `log_id` on room records | The record always replaces (N2). |

---

## 7. Sign-in

`apron-tui login <addr>` runs outside the TUI, on a plain terminal, because it
prints a URL and reads stdin.

### 7.1 Choosing a scheme

Offered schemes are `server.auth` plus `server.signup` (§3.2). `server.labels`
and `server.welcome` are shown, sanitized. The address is always shown next to
the `title` (§3.1).

| Order | Condition | Action |
|---|---|---|
| 1 | `--token`, `--token-stdin`, or `$APRON_TOKEN` | `auth {scheme:"token", token}`. Also covers invite tokens (B.3): the result's own `token` replaces the invite. |
| 2 | `--guest`, or `guest` is the only usable scheme | `auth {scheme:"guest", name?}` |
| 3 | `webauthn` offered | Passkey page ([§7.2](#72-passkey-page-and-external-sign-in)). If the begin result has no `external`, fall through. |
| 4 | `external` offered | The same flow with `scheme:"external"` (§4.12). |
| 5 | `guest` offered | As 2. |
| 6 | only `token` | Prompt for a token, without echo. |
| - | otherwise | Explain which schemes the server offers and that this client supports none. |

`--scheme` overrides the order. `--token` on the command line is visible to
other processes (`ps`), so the help text recommends `--token-stdin`.

### 7.2 Passkey page and external sign-in

Per §4.10.1 and §4.12.2. The flow is OAuth 2.1 authorization code with PKCE.

1. Connect, read `server.auth`. Send
   `auth {scheme:"webauthn", action:"login", step:"begin"}` (or
   `{scheme:"external"}`).
2. Take `result.external.url`. Reject it unless it is an absolute `https` URL,
   or `http` on a loopback host (§4.12.1). Ignore `challenge_id` and
   `public_key`: a terminal cannot run the ceremony.
3. Create: `state` (32 random bytes, base64url), `code_verifier` (32 random
   bytes, base64url, 43 characters), `code_challenge = BASE64URL(SHA-256(
   verifier))`.
4. Listen on `127.0.0.1:<random port>` (`--callback-port` fixes the port, for
   an SSH port forward). `redirect_uri = http://127.0.0.1:<port>/callback`.
5. Build the URL: keep the query of `url`, remove any parameter that this
   client sets, then add `response_type=code`, `client_id`, `redirect_uri`,
   `code_challenge`, `code_challenge_method=S256`, `state`, and `resource`
   (§4.12.1, §4.12.2).
   - `client_id` is `apron-tui` (N9).
   - `resource` is the server's origin, worked out from the address that the
     client dialed, never from anything the server sent: `https://host[:port]`,
     or `http://` for a `ws://` loopback address (§4.12.1, §5.2). A `ws://`
     address on another host cannot use this flow (N8).
6. Print the URL and the host it leads to. Try to open a browser only when one
   is plausibly local (`$DISPLAY`/`$WAYLAND_DISPLAY`, or macOS without
   `$SSH_CONNECTION`); `--no-browser` skips it.
7. Wait for the first of:
   - a request on the loopback listener: `GET /callback?code=…&state=…`;
   - a line on stdin that parses as a URL. This is the path under rex: the
     browser is on another machine, the redirect to `127.0.0.1` fails there,
     and the user copies the address bar and pastes it. The pasted URL must
     match `redirect_uri` in scheme, host, port, and path.
   The wait ends after 10 minutes (codes expire within minutes, §4.12.3).
   Pings continue meanwhile.
8. Check the redirect: `state` must equal ours (constant-time compare), before
   the code is used (§4.12.2). `error=access_denied` means the user declined.
   Any other `error` is a failed sign-in. No `auth` is sent in either case.
9. Send `auth {scheme:"webauthn", action:"login", step:"finish", code,
   code_verifier, redirect_uri, client_id}` (for `external`: without `action`
   and `step`). If the connection dropped while the user was in the browser,
   reconnect first: a code finishes on any connection (§4.10.1).
10. Save `result.token`. If the result has `you` but no `token`, say that the
    server gave no token to sign back in with.

The loopback page answers with a fixed "you can close this tab" text and no
server data. The listener accepts one request and closes.

### 7.3 Later connections

`auth {scheme:"token", token, agent:"apron-tui/<ver>"}` ([§5.2](#52-connect-and-sign-in)).
The token goes only to the address it came from (§3.2.1).

### 7.4 Logout

`apron-tui logout <addr>` deletes the stored token and the state directory of
that address. A server-side sign-out is not in the spec (N10).

### 7.5 Token store

- **Key:** the normalized server address (§1): RFC 3986 §6.2.2 (lower-case
  scheme and host, normalized percent-encoding, dot segments removed) and
  §6.2.3 (default port removed, empty path becomes `/`). `wss://Chat.Example:443`
  and `wss://chat.example/` are one server. `wss://chat.example/` and
  `wss://chat.example/ws` are two. Never the `title` (§1, §5.3).
- **File:** `~/.local/state/apron-tui/tokens.json`, mode 0600, directory 0700.
  The client refuses to read it when group or others have access.
- **Keychain:** optional, `token_store = "keyring"` in the config, through
  `go-keyring`. The default is the file: a keychain is often missing or locked
  in a remote shell ([§13](#13-decisions-for-the-reviewer)).
- **Newest wins:** every `AuthResult.token`, from any scheme and any `auth`,
  is written before the client does anything else with the result (§3.2.1).
- **Never cached across connections:** each `auth` reads the token from the
  store, under a file lock. `tail`, `pipe`, and the UI can run at once; if one
  rotates the token, the others must not present the replaced one (§5.2
  explains that a server may treat a replaced token as stolen). See N11.
- One account per server address.

---

## 8. UX mapped to the protocol

Layout: sidebar (left) | message pane | input (bottom) | status bar. `F1`, or
`?` when the input is empty, opens the help overlay. The status bar shows a
short hint. Every key below can be changed in the config; the overlay lists
the bindings in effect.

### 8.1 Sidebar and switching

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| Joined rooms, grouped by server | `room_list {filter:"joined", members:true}`, then `room_update` `joined`/`left`/`updated` (§4.2.1, §4.2.3) | `rooms` | Rooms learned from messages; titled by `room_id` (§3.4) |
| Server heading | `server.title`, with the address host next to it (§3.1) | - | Address only |
| Threads nested under their room | `parent_room_id` (§4.2) | `rooms` | Not shown |
| Private marker | `private: true` (§4.2.4) | `rooms` | None |
| Bold when unread, count for mentions | [§4.5](#45-read-cursors-and-unread-counts); `body.mentions` (§3.5.5) | cursor sync needs `activity` | Cursor kept locally only |
| Muted rooms dimmed | `status` notifications `{room_id?, mute}` (§4.5.3); a room mute covers its threads | `status` | No mutes |
| `Alt+1..9`, `Ctrl+N`/`Ctrl+P` | Local | - | - |
| `Ctrl+K` fuzzy switcher | Joined rooms from the store; plus `room_list {filter:"not_joined"}` and, for the current room, `{parent_room_id, filter:"not_joined"}`, asked when the switcher opens. Enter on a room that is not joined sends `room_join` (§4.2.2). | `rooms` | Joined or known rooms only |

Joining happens only on Enter, never because of a link (A.4, §5.4).

### 8.2 Message pane

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| Author and time, grouped | `from` through the kept user object (§3.3.1); time from `message_id` (§2.1) | - | - |
| Markdown | `body.format: "markdown"` is CommonMark; soft break is a hard break; no raw HTML (§3.5.2). `plain` is shown as written. | - | - |
| Reply quote | `reply_to` (§3.5.4); one line of the target, or "message unavailable" | - | - |
| "(edited)" | [§4.4](#44-rooms-and-the-message-pane), N7 | - | - |
| Tombstone | `deleted: true` (§4.4). Shown also without `edit` (§3.5.3). | - | - |
| Reactions row `👍 2  🎉 1` | Reaction sets (§4.7); a key that is not an emoji shows as its text | `reactions` | Row hidden |
| Notices | `~server`, `~room`, `~private` (A.1) styled as notices; `~private` is transient | - | - |
| "New messages" divider | Read cursor `R` | - | Local cursor |
| `PgUp`/`PgDn`; top of pane loads older | `LoadOlder` ([§6.4](#64-the-algorithm)): `history {room_id, before: lo - 1}` | `history` | "No earlier messages on this server" |

### 8.3 Selection mode

`Esc` enters it ([§13](#13-decisions-for-the-reviewer) on `Up`). Arrow keys or
`j`/`k` move. `Esc` or `i` returns to the input.

| Key | Action | Protocol | Capability | Fallback |
|---|---|---|---|---|
| `r` | Reply | Next `message` carries a bare `reply_to: {message_id}` (§3.5.4) | - | - |
| `e` | Edit own message | `message` with `message_id`, `room_id`, and every client field of the latest snapshot, `body.text` replaced; embeds go back with their `embed_id`; `reply_to` bare (§4.4, §4.8.2) | `edit` | Key hidden |
| `d` | Delete own, after a confirm | `message {message_id, room_id, reply_to?, deleted: true}` (§4.4) | `edit` | Key hidden |
| `+` | React | `reactions {message_id, emojis}` with my complete new set (§4.7) | `reactions` | Key hidden |
| `t` | Start a thread | `room_set {parent_room_id, title}`, title prefilled from the message; then switch to the new room (§4.2.4). N12. | `rooms` | Key hidden |
| `y` | Copy text | Sanitized text to the clipboard through OSC 52, sent by us | - | - |
| `o` | Links and embed URLs | Lists the URLs in full. Enter opens one locally if a browser is local, else copies it. `http`/`https` only. An Apron link (A.4) for this server offers to switch room; it never connects, joins, or sends by itself. | - | - |
| `Enter` | Expand a terminal embed | [§8.7](#87-embeds) | - | - |

Editing is refused while the message has a live `append` or `terminal` embed:
a save that leaves the embed out would end the text (§4.8.5).

### 8.4 Input and commands

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| `Enter` sends | `message {room_id, body:{text, format:"markdown", mentions?}, reply_to?}` (§3.5.1). Confirmed by the result's `message_id`; shown when the broadcast arrives. | - | - |
| Newline | `Alt+Enter`, `Ctrl+J`; `Shift+Enter` where the terminal reports it | - | - |
| `/...` | `command` with the text as typed, slash included, plus `room_id`, `reply_to`, `mentions` as arguments (§4.1) | `command` | Message: "this server has no commands". Never sent as a message. |
| `//...` | A `message` whose text starts with one `/` (§4.1) | - | - |
| Empty text | Not sent (§3.5.1: `invalid_params`) | - | - |
| Command errors | The error's `message`, sanitized (§4.1) | - | - |

Commands handled locally (§4.1 "Clients MAY handle a command themselves"):

| Typed | Request | Capability | Without it |
|---|---|---|---|
| `/join #room` | `room_join {room_id}`; `#room` resolves to a known `room_id`, else a unique title (§4.2.2, A.3) | `rooms` | Sent as `command` if the server has `command` |
| `/leave` | `room_leave {room_id}` | `rooms` | as above |
| `/nick <name>` | `me {name}` (§3.3.2) | - | - |
| `/status <value>` | `me {status}`; only `online`, `""`, and the values in `server.status` are offered (§4.5.1) | `status` | as above |
| `/thread <title>` | `room_set {parent_room_id: current room, title}` (§4.2.4) | `rooms` | as above |
| `/mute [secs]`, `/unmute` | `status {room_id, mute}` (§4.5.3) | `status` | as above |
| `/quit` | Local | - | - |

### 8.5 Completion and mentions

| Trigger | Source | Capability | Fallback |
|---|---|---|---|
| `/` | Local commands plus `ext:command_list` `commands[]` (name, hint, description), asked when the user first types `/` on a connection, kept for one `user_id` (ext_command_list) | `ext:command_list` | Local commands and `/help` |
| `@` | The room's members and kept user objects (§4.2.2, §3.3.1) | member lists need `rooms` | Users seen as `from` in the room |
| `#` | Known rooms | - | - |
| `:` | Embedded emoji shortcode table; inserts the emoji itself | - | - |

Mentions (§3.5.5, A.3):

- Completing `@user` writes `@<user_id>` into the text and adds the `user_id`
  to the draft's mention set.
- On send, `body.mentions` is the set of `user_id`s that are in the draft's
  mention set, or are typed in full as `@<user_id>` of a room member, and whose
  `@<user_id>` token is still in the text (token rule from A.3).
- Nothing else in the text is a mention. Incoming highlights use only
  `body.mentions`.
- On an edit, the same rule runs over the new text, starting from the
  snapshot's `mentions`.
- A known `@user_id` or `#room_id` in incoming text is drawn with the current
  name or title (A.3).

### 8.6 Presence, typing, read state, members

| Feature | Protocol | Capability | Fallback |
|---|---|---|---|
| Send typing | `activity {room_id, typing: 8}` when a draft starts, again every 6 s while it changes; `typing: 0` on send, clear, or room switch (§4.6). Not sent for a draft that starts with a single `/`. | `activity` | Nothing sent |
| Show "alice is typing…" | Incoming `activity` with `typing > 0`: show for that many seconds, or until a message from that user arrives; `0` stops (§4.6) | `activity` | Not shown |
| Read cursor | [§4.5](#45-read-cursors-and-unread-counts) | `activity`, and not `read_cursors: false` | Local only |
| Idle | After 5 minutes without input (configurable): `status {idle: <seconds since last input>}`; on the next input: `status {idle: false}` (§4.5.3). A new connection starts attended, so the report is sent again after a reconnect. `tail` and `pipe` send `status {idle: 0}` after sign-in: nobody attends them. | `status` | Nothing sent |
| Member list (`Ctrl+U`) | Members from `members` plus memberships (§4.2.2); status from kept user objects: `online`, `idle`, `dnd`, `offline`, unknown values as written, `seen` only while `offline` (§4.5.2); roles as badges (§3.3.4); `member_count` when truncated | `rooms`; status needs `status` | Senders seen in the room; no status |

### 8.7 Embeds

| Kind | Rendering | Protocol | Capability | Fallback |
|---|---|---|---|---|
| `upload` | Title, size and type from `og` when present, URL. Pending (no `url`): placeholder. | §4.8.4 | (incoming needs none) | - |
| `append` | `body.text` followed by the text from `GET url`, as one text in the body's format; U+0008 removes the code point before it, U+000C removes all text from `url` before it; no card (§4.8.5). Without `url`: "waiting for writer". When the GET ends or fails, keep what is shown until the closing snapshot. | §4.8.5 | (incoming needs none) | - |
| `terminal` | `output`, or the bytes of `GET url`, through the VT emulator: a boxed region, the last rows that have text, at most 12 rows; `Enter` opens the full 80×40 screen with scrollback (§4.8.6) | §4.8.6 | (incoming needs none) | - |
| other | From `og` (`title`, `description`, `site_name`) if present; else a card with the kind name, `title`, and `url` (§3.5.2). No media is loaded (§4.8.1). | §3.5.2 | - | - |

Live text is fetched only for messages in the visible part of the active
room, at most four streams at a time, and each new response replaces what was
shown (§4.8.5). Fetch rules are in [§9.3](#93-network).

### 8.8 Notifications and status bar

| Feature | Rule |
|---|---|
| Trigger | A **live** creation snapshot (`log_id == message_id`), not from me, in a room that is not in view, that mentions me (`body.mentions`), replies to a message of mine, or is in a `private` room. Also a live edit that adds me to `mentions` (§4.4). Records from recovery never ring one by one; a recovery that found mentions rings once. |
| Suppressed by | My chosen status `dnd` (from `you`, §4.5.1); a global mute; a room mute, except for mentions (the suggested convention of §4.5.3; configurable) |
| Output | Bell by default. OSC 9 and OSC 777 by config (`notify = ["bell", "osc9", "osc777"]`). The text is fixed words plus a sanitized, truncated room title and sender name. |
| Status bar | Connection state ([§5.1](#51-states)), sanitized `server.title`, typing line, version warning, key hint |

### 8.9 `tail` and `pipe`

- `apron-tui tail <addr> [#room]`: signs in with the stored token, lists rooms,
  recovers the chosen rooms, and prints each applied message change as one
  sanitized line. `--resume[=name]` starts from the persisted checkpoint, paged
  forward without a cap; without it, only live messages print. Across a clean
  restart each change prints once; after a crash, some may print again (I3).
- `apron-tui pipe [--room R] -- <cmd>`: sends `message {room_id, body:{text:"",
  embeds:[{kind:"terminal", title:"<cmd>"}]}}`, takes `write_url` from the
  result's `embeds` (§4.8.3), runs the command in an 80×40 pseudo-terminal
  (§4.8.6), and streams its output as the body of one HTTP `PUT`. The end of
  the body ends the text. Needs `embed:terminal`. Without it: collect the
  output, strip control functions, and post it as a fenced code block when the
  command ends (§4.8.6). `write_url` is a credential: never logged, never
  printed.

---

## 9. Security

A terminal executes what it is sent. Every server string is hostile input.

### 9.1 Sanitization pipeline

`sanitize.Safe` is a struct with an unexported field. Only package `sanitize`
can make one. Every drawing helper in `ui` and `render` takes `Safe`, not
`string`, for anything that came from a server. So an unsanitized string does
not compile into a draw call.

Two entry points:

| Function | For | Keeps |
|---|---|---|
| `sanitize.Line(s)` | Names, titles, labels, `user_id`/`room_id`, error messages, status values, file titles, URLs, notification text | No line breaks: `\n`, `\t`, U+2028, U+2029 become one space |
| `sanitize.Block(s)` | Message text, descriptions, `welcome`, code blocks | `\n` and `\t`; U+2028/U+2029 become `\n` |

Both do, in this order:

1. Replace invalid UTF-8 with U+FFFD.
2. Remove complete escape sequences: CSI, OSC, DCS, APC, PM, SOS, and
   two-byte ESC sequences, in their 7-bit and 8-bit forms, so no `[31m`
   residue stays.
3. Remove every remaining C0 control (U+0000–U+001F, except as kept above),
   DEL (U+007F), and every C1 control (U+0080–U+009F).
4. Remove the bidirectional controls: U+202A–U+202E (§3.5.2), and also
   U+2066–U+2069, U+200E, U+200F, U+061C. A terminal cannot isolate the
   direction of a string as §3.5.2 asks, so the client removes what could
   reorder the text around it (N1).
5. Remove U+FEFF.
6. `Line` only: cut to a maximum display width, by grapheme cluster.

Where it is applied:

| Data | Path to the screen |
|---|---|
| Any single-line server string | `sanitize.Line` |
| `plain` message text | `sanitize.Block`, then wrapping |
| `markdown` text, `description`, `welcome` | goldmark parse, then the renderer calls `sanitize.Block` on **every leaf it writes** (text, code, link text, link destination). Sanitizing only the input is not enough: CommonMark turns `&#27;` into ESC after parsing. |
| Raw HTML in markdown | The HTML block and inline parsers are removed from goldmark, so `<b>` is ordinary text (§3.5.2 "disable raw HTML"). |
| Links | Shown as `text <url>`, with the destination visible. The client does not write OSC 8 hyperlinks. |
| Terminal embed bytes | Only into the VT emulator ([§9.2](#92-terminal-embeds)) |
| `append` live text | Decoded, edited (U+0008, U+000C), then treated as message text above |
| Window title | A fixed string. Never server data. |
| Notification text (OSC 9/777) | `sanitize.Line`, with `;` replaced, short |

The store keeps raw data. Sanitizing happens at the draw boundary, because a
save must send back the original fields (§4.4), and the emulator needs the
original bytes.

### 9.2 Terminal embeds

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
  - OSC 0, 1, 2 (titles): handlers replaced by no-ops.
  - OSC 52 (clipboard): the emulator has no handler; a test pins that.
  - OSC 7, 10–12, and device queries: no-ops. The emulator's reply pipe is
    drained and discarded, so a query can neither block the writer nor reach
    anything.
  - OSC 8: the link text is shown as text. The URL is not attached to the
    output and never opened. `o` in selection mode can list it, in full.
  - Bell: ignored.
- Unsupported control functions are ignored and never shown as text (§4.8.6).
- Limits: at most four emulators alive at once (each holds a 4 MiB parser
  buffer). A finished embed is rendered once to a cell grid, and its emulator
  is released. Live input is capped at 8 MiB per response.

### 9.3 Network

| Request | Rules |
|---|---|
| WebSocket | `wss://`. `ws://` only to loopback or with `--insecure`. No redirects. No `Origin`. |
| `GET` live text `url` (§4.8.5) | `https` only (`http` only when the server address itself is loopback). Only when the URL's origin is the server's origin (§4.8.5 "SHOULD NOT connect to live text URLs on other origins", §5.5). No cookies, no `Authorization`, no token, no redirects, no proxy credentials. Read as a stream; UTF-8 decode without BOM, invalid bytes to U+FFFD. |
| `PUT` `write_url` (§4.8.3, `pipe`) | Same scheme rule. No credentials: the URL is the credential. Error status: show the plain-text reason, sanitized. |
| `og` media, avatars, upload contents | Never fetched (§4.8.1, §4.8.7). |
| Sign-in page | Opened in the system browser only; `https` or loopback `http` (§4.12.1, §4.12.2). |
| Apron links (A.4) | Never followed automatically. Connecting to a server that the user has not used needs a confirmation (§5.5). |

### 9.4 Tokens and logs

- Tokens are sent only inside `auth` frames, only to the address they came
  from (§3.2.1). Never in a URL, header, or query. Never printed.
- Files are 0600 in 0700 directories, written by temp file and rename.
- `--debug` writes frames to `debug.log`. Redaction works on the decoded JSON,
  by key, at any depth, before it is written: `token`, `code`,
  `code_verifier`, `credential`, `write_url`, and `state` are replaced by
  `"[redacted]"`; hosted embed `url`s keep only their origin (they are
  unguessable capabilities, §4.8.2). A frame that does not parse is logged as
  its length only. A unit test feeds one frame of each kind and searches the
  log for the secrets.
- The debug log still holds message text. `--debug` says so when it starts.

### 9.5 Other rules from §5

- The address is shown with the `title` wherever a server is picked or signed
  in to (§3.1, §5.3).
- Roles are display only (§3.3.4).
- A client that asks for a private room checks `private: true` in the
  `room_update.joined` record before it posts there (§4.2.4, §5.3).
- Frames above the read limit close the connection; the client reconnects with
  backoff (§1, §5.6).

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
| UI tests | `charm.land/x/exp/teatest/v2` | v2.0.0-20261201154430-9873cb51a918 (pseudo-version; no tags) |
| Keychain (optional) | `github.com/zalando/go-keyring` | v0.2.8 |
| Config file (TOML) | `github.com/BurntSushi/toml` | v1.6.0 |
| NFC for fixture comparison | `golang.org/x/text` | v0.44.0 |
| Pseudo-terminal for `pipe` (M5) | `github.com/creack/pty` | v1.1.24 |

Go 1.27 (installed: 1.27.4). `glamour` requires Go 1.26 and `x/vt` 1.24.2.

### 10.1 Markdown: goldmark with our own renderer, not Glamour

Checked in the source of `charm.land/glamour/v2@v2.1.0`:

| Requirement | Glamour v2.1.0 | goldmark + own renderer |
|---|---|---|
| Soft break = hard break (§3.5.2) | Only through `WithPreservedNewLines()`, which changes paragraph flow as a whole (`ansi/paragraph.go`) | The renderer writes a line break for `SoftLineBreak()` |
| No raw HTML (§3.5.2) | No option. HTML nodes go through a tag stripper and `html.UnescapeString` (`ansi/elements.go`, `ansi/context.go`) | The HTML block and inline parsers are left out of the parser (`parser.WithBlockParsers`, `parser.WithInlineParsers`) |
| No control characters reach the terminal | Text tokens pass `html.UnescapeString` and are written as is, so `&#27;[2J` in a message becomes a live escape sequence | Every leaf goes through `sanitize` |
| Links | Can write OSC 8 hyperlinks that hide the URL | Always `text <url>` |
| Dependencies | chroma, bluemonday, an SVG rasterizer, `x/image`, image protocols | goldmark only |
| Width, grouping, reply quotes, mention chips | Its own margins and wrapping | Ours, with Lip Gloss |

The renderer covers: paragraphs, emphasis, strong, code spans, fenced and
indented code (no highlighting), block quotes, lists, headings (as bold),
thematic breaks, links, autolinks, images as `[image: alt] <url>`, and GFM
tables and strikethrough through goldmark's extensions.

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

Costs of `x/vt`, each handled in `vtembed`:

- It is v0.x, so the API can change. Only `vtembed` imports it.
- Replies to queries are written to an `io.Pipe`. Without a reader, a device
  query in the output blocks `Write` forever. `vtembed` drains the pipe.
- Each emulator allocates a 4 MiB parser buffer. `vtembed` limits live
  emulators ([§9.2](#92-terminal-embeds)).
- Its defaults for foreground and background are white and black. `vtembed`
  maps `nil` colors to the terminal's defaults.

If a `MUST` or `SHOULD` fixture fails in `x/vt`, the fix belongs upstream or
in a pre-filter in `vtembed`; the fixtures decide, not this table.

---

## 11. Testing

| Layer | What | How |
|---|---|---|
| `proto` | Frame decode and encode; string ids; unknown keys kept out of the way; `jsonrpc` ignored; error codes; reply matching; id-less errors | Table tests. Every example frame in PROTOCOL.md decodes. |
| `store` | Replay rule, tombstone tie, numeric ordering, moves, reactions before their message, memberships and member lists, embedded `reply_to` snapshots, transient notices | The 19 shared replay fixtures in `protocol/tests/fixtures/wire/replay/`, each variant with and without `"jsonrpc"`, compared with the projection that the fixture README defines. Plus `tests/fixtures/history.json` for bounds. Property test: any order and any duplication of a record set gives the same state. |
| `client` | Lifecycle, ping, backoff, `denied`/`retry_after`, outbox retries with the same `id`, the recovery algorithm | `fakeserver`: an in-process server over a real WebSocket (`httptest`), driven by a script of `expect request` / `send frame` / `reply` / `disconnect` steps, with a fake clock. Scenarios: every row of [§6.6](#66-why-nothing-is-lost-or-duplicated); overtaken floor; `history_log_id: null`; cap exceeded; failure and retry; server without `history`; server without `rooms`. The shared session fixtures (`wire/session/`) run where our profile matches theirs (list in the test, with reasons for each skip). |
| `auth` | Address normalization; origin for `resource`; PKCE vectors (RFC 7636 appendix B); URL building keeps the server's query and overrides ours; `state` mismatch; `access_denied`; pasted URL parsing; token file modes; newest token wins; concurrent rotation | Unit tests, and `conform_client.py` below |
| `sanitize` | Every class in [§9.1](#91-sanitization-pipeline); idempotence | Table tests and a fuzz test: output never holds a control character, ESC, or a bidi control |
| `render` | Soft break, no HTML, entity-encoded ESC, links, code, lists, width | Golden files |
| `vtembed` | `protocol/tests/fixtures/terminal.json`: every case written **whole** and **one byte at a time**, both screens compared with `expected.screen` (rows without trailing spaces, NFC) and `expected.cells` | `MUST` and `SHOULD` cases must pass. `terminal`-level cases are expected to pass; a failure is listed with its reason, not hidden. Extra tests: OSC 52 does nothing; a device query does not block; `\n` handling under hostile mode changes. |
| `ui` | Key states: empty, connecting, live room, unread and mentions in the sidebar, selection mode, switcher, help overlay, reconnecting, narrow terminal, terminal embed box | `teatest` with a fake `client`, golden output at fixed sizes. One hostile-data test: every field of every event set to escape sequences and bidi controls; the frame holds only our own SGR sequences. |
| Sign-in conformance | `protocol/tests/conformance/conform_client.py`, per `protocol/DEVELOPMENT.md` | `uv run protocol/tests/conformance/conform_client.py --adapter "go run ./cmd/apron-conform-adapter"`. The adapter speaks the driver's JSON lines (`reset`, `connect`, `sign_in`, `redirect`, ...), reports `open_url` instead of opening a browser, and declares schemes `guest`, `external`, `webauthn`. Expected: every `token.*`, `external.*`, `webauthn.*`, and `core.shape.schema` check passes; `email.*` skips. |
| Integration | The real server in `../apron-server-go`, started with a memory store | `go test -tags integration ./...`. Skips when the checkout is missing. Covers guest sign-in, send, edit, delete, react, history paging, kill-and-reconnect recovery, a terminal embed written with `pipe` and read back. |
| Whole tree | `go vet`, `go test -race ./...`, the import-graph test of [§2](#2-package-layout) | Every milestone |

---

## 12. Milestones

Each ends with green tests, a commit, a note of what to try by hand in rex, and
new NOTES.md entries.

| | Scope | Acceptance |
|---|---|---|
| **M0** | `proto`, `store`, `sanitize` | Every PROTOCOL.md example decodes. All 19 replay fixtures pass, both envelope forms. Replay property test passes. Unknown keys and methods are ignored. Sanitizer fuzz test runs clean. No Charm import outside `ui`, `render`, `vtembed`, `notify`. |
| **M1** | `auth`, `client` lifecycle, `persist`, `login`, `logout`, `tail`, conformance adapter | `login` works with the passkey page through the loopback redirect **and** through a pasted redirect URL; with `--guest`; with `--token`. `conform_client.py` passes as listed in [§11](#11-testing). Token file is 0600 and the newest token is kept. `--debug` log holds no secret (test). `tail` prints live messages on the demo server as a guest, then on the user's server with a passkey. `tail --resume` across a restart prints each message once. |
| **M2** | `ui` shell, recovery, `render` | Sidebar, pane, input, status bar. Send a message. Scroll to the top loads older pages. Kill the network: the status bar counts down, the client reconnects, and the pane holds every message sent meanwhile, once (fakeserver scenarios of [§6.6](#66-why-nothing-is-lost-or-duplicated), and the integration test). Works on a fakeserver without `history` and one without `rooms`. Markdown golden tests pass. `F1` overlay lists the bindings. Hostile-data UI test passes. |
| **M3** | Commands, completion, mentions, replies, edit, delete, reactions, threads, unread, read cursors, typing | Each row of [§8.3](#83-selection-mode)–[§8.6](#86-presence-typing-read-state-members) works on apron-server-go and falls back on a fakeserver without the capability. A completed `@user` is in `body.mentions`; a typed look-alike that is not a member is not. An edit sends every client field back (session fixture `message-saves`). Unread and mention counts survive a reconnect and a restart. |
| **M4** | Embeds, `vtembed`, `livetext`, notifications, member list and status | `terminal.json`: all `MUST` and `SHOULD` cases pass whole and byte by byte. A live terminal embed updates in place and expands with `Enter`. An `append` embed grows and ends in the body. Unknown kinds show their `og` or the fallback card. No fetch goes to another origin or over `http` (test with a recording transport). Bell and OSC 9/777 follow `dnd` and mutes. `Ctrl+U` shows members with status. |
| **M5** | `pipe` | `apron-tui pipe --room R -- make test` shows live output in the web client and in a second apron-tui; the final snapshot carries `output`. On a server without `embed:terminal`, the output is posted as a code block at the end. `write_url` appears in no log and no output. |

---

## 13. Decisions for the reviewer

These are choices in this design that the brief did not settle, or settled two
ways. Each has an interim answer.

1. **`Up` in an empty input.** The brief says both "enters selection mode" and
   "edits my last message". Interim: `Up` edits my last message when the server
   has `edit` and I have a message in the loaded part of the room; otherwise it
   enters selection mode. `Esc` always enters selection mode.
2. **No on-disk message cache** ([§4.6](#46-what-is-stored-and-what-is-transient)).
   After a restart the client loads the newest page of each room and fills back
   to the read cursor. The persisted checkpoint is exact only for `tail
   --resume`.
3. **Forward recovery is capped at five pages per room**
   ([§6.4](#64-the-algorithm)). Past that, the room shows its newest page, and
   the unread count carries a `+`.
4. **Creating writes are retried automatically for 60 s only**
   ([§5.4](#54-retries-and-deduplication-12)).
5. **Token store defaults to the 0600 file**; the keychain is opt-in
   ([§7.5](#75-token-store)).
6. **All bidirectional controls are removed**, not only U+202A–U+202E
   ([§9.1](#91-sanitization-pipeline), N1). Mixed-direction text may lose
   explicit marks.
7. **Links are shown as `text <url>`**; the client writes no OSC 8.
8. **A fully typed `@user_id` of a room member counts as a mention**, not only
   a completed one ([§8.5](#85-completion-and-mentions)).
9. **`Ctrl+K` and `Ctrl+U`** follow the brief and so shadow the readline
   meanings (kill to end of line, kill line) in the input.
10. **`client_id` is the plain string `apron-tui`** (N9).

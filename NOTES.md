# Spec notes

Questions about `protocol/PROTOCOL.md` (submodule commit `07a5fc5`, text version
11) found while designing apron-tui. Each entry has the section, the question,
and the interim choice that `docs/DESIGN.md` uses. "Design §" refers to
`docs/DESIGN.md`. An entry is closed by a spec change or an answer from the
spec's authors, not by a guess.

Checked, not a question: v10 and v11 differ on the wire only in push (§4.9) and
in skipping empty lines on byte streams (§1). `git diff protocol-v10 HEAD --
PROTOCOL.md` shows only editorial changes elsewhere.

## Open

### N1. A terminal cannot isolate text direction (§3.5.2, §5.4)

§3.5.2 says clients SHOULD isolate the direction of each user-written string,
and SHOULD ignore U+202A–U+202E. A cell-based terminal UI has no isolation
primitive, and writing U+2068/U+2069 around strings depends on the terminal.
Unbalanced isolates (U+2066–U+2069) or marks (U+200E, U+200F, U+061C) inside a
name could still reorder the rest of a row on a terminal that applies the
bidirectional algorithm.

- Question: what should a client without isolation do with the other
  bidirectional controls?
- Interim: remove all of them (U+202A–U+202E, U+2066–U+2069, U+200E, U+200F,
  U+061C) from every server string. Design §9.1.

### N2. Room records without `log_id` (§2.3, §3.4, §4.3.3)

`log_id` on room records is required only with capability `history`. §2.3 keeps
"the record with the greatest `log_id`", which does not say what to do without
one. The shared fixtures (`tests/fixtures/wire/README.md`) say such a record
always replaces.

- Interim: a room record without `log_id` always replaces the stored one.
  Design §4.2.

### N3. A room whose `latest_log_id` is below the client's checkpoint (§2.1, §4.3.5)

A log is append-only, so a room's `latest_log_id` should never be below a
checkpoint that the client took from the same room. It happens when a server
restarts with an empty store (apron-server-go with `--store memory`), or when
another server takes over an address. §4.3.5 covers a lower bound that moved
past the checkpoint, not a head that moved below it.

- Question: is "head below checkpoint" a defined signal that the log was
  replaced?
- Interim: yes. Drop the checkpoint, the coverage, and the read cursor of that
  room, clear its state, and recover as a new room. Design §6.4 step 1.

### N4. How long a server remembers a request `id` (§1.2)

A retry keeps its `id`, also across reconnects, and servers SHOULD
deduplicate. The memory is implementation-defined, and a server may not
deduplicate at all. A client cannot tell whether a retried `message` creation
will post twice. (apron-server-go deduplicates, but forgets across a restart.)

- Question: can a server advertise that it deduplicates, or for how long?
- Interim: idempotent writes are retried with the same `id` after any
  reconnect. Creating writes (`message` without `message_id`, `command`,
  `room_set` without `room_id`) are retried automatically only within 60 s of
  the disconnect, after the room has recovered. Later, the user decides.
  Design §5.4.

### N5. Eviction when the lower bound advances but the client's next position is still available (§4.3.3, §4.3.5)

§4.3.5 requires clearing a room only when the effective lower bound is past
the next position that the client needs. The shared fixtures' recovery profile
also drops stored messages whose snapshot `log_id` is below a grown bound, in
every case. The spec does not say whether a client may keep showing records
that the server has discarded.

- Interim: follow the fixtures. When the bound grows, drop the room's messages
  whose winning snapshot is below it. Design §6.4 step 6.

### N6. Finding the default room without `rooms` (§3.4, §3.5.1, §4.3)

Without capability `rooms`, a client learns a `room_id` only from a message.
With `history` but no `rooms`, it cannot ask for a room's history until a
message arrives. A `history` request without `room_id` reads "every room whose
deliveries the connection receives", which would reveal the rooms, but servers
may reply `unsupported`.

- Question: is a `history` request without `room_id` the intended way to find
  the default room and its recent messages?
- Interim: on a server with `history` and without `rooms`, send one `history
  {limit}` without `room_id` after sign-in. Use its records and `room_id`s if
  it succeeds. On `unsupported`, wait for the first live message. To be checked
  against apron-go/10 in M2. Design §6.7.

### N7. No way to tell an edit from other later snapshots (§2.2, §4.4, §4.8.3, §4.8.5)

`log_id != message_id` marks every snapshot after the creation. That includes
edits, but also a finished upload, live text that started or ended, a move,
and a redaction. A client that shows "(edited)" for all of them marks every
streamed reply and every attachment as edited.

- Question: should a snapshot say why it exists, or is "(edited)" meant for
  any later snapshot?
- Interim: show "(edited)" when `log_id != message_id`, except when
  (a) the snapshot has `prev_room_id` and the client knows no other change
  (shown as "moved"), (b) the message carries an `upload`, `append`, or
  `terminal` embed, or the client saw an earlier snapshot of it that did. A
  streamed reply loaded from history after it ended will still show "(edited)".
  Design §4.4.

### N8. The server's origin for addresses that are neither `wss://` nor loopback `ws://` (§4.12.1)

The origin is "`https://` plus the host and any port" of the address, and
`http://` for a `ws://` address on a loopback host. A `ws://` address on
another host has no defined origin. It is also not stated whether a default
port written in the address (`wss://chat.example:443/ws`) appears in the
origin.

- Interim: normalize the address first (RFC 3986 §6.2.3 removes a default
  port), so the origin of `wss://chat.example:443/ws` is `https://chat.example`.
  Refuse passkey-page and external sign-in for a `ws://` address that is not
  loopback. Design §7.2.

### N9. `client_id` for a client without a metadata document (§4.12.2, §4.12.3)

Clients add "their own `client_id`, such as their app ID". The spec gives no
form for it when the client has no client ID metadata document, and the
sign-in page shows the host or scheme of `redirect_uri`, which for a loopback
redirect is `127.0.0.1` for every terminal client.

- Question: is any string acceptable, and does the page show it?
- Interim: `client_id` is `apron-tui`. To be checked on apron-go/10's passkey
  page in M1. Design §7.2.

### N10. No request ends a session (§3.2.1)

The spec has no sign-out. Deleting the local token leaves it valid on the
server. apron-server-go has its own `account.sign_out`, which is not in the
spec or in an extension under `protocol/extensions/`.

- Interim: `logout` deletes the local token and local state only, and says
  that the server may still hold the session. Design §7.4.

### N11. Token rotation with several processes of one client (§3.2.1, §5.2)

A server may rotate the token in the result of any `auth`, may reject the
replaced token, and may treat a replaced token that comes back as stolen
(§5.2). §5.2 mentions "a short grace period" for several connections of one
client, without a length. `tail`, `pipe`, and the UI can sign in at the same
time, and a long-running process may reconnect hours later.

- Question: does a client that reads the newest token before each `auth` stay
  inside what servers expect, and does apron-go/10 rotate at all?
- Interim: never keep a token in memory across connections. Read it from the
  store, under a lock, before each `auth`, and write a new one at once.
  Design §7.5.

### N12. A thread has no link to a message (§4.2, §4.4)

A thread is a room with `parent_room_id`. Nothing connects it to the message
it grew from, so "open the thread of this message" has no protocol meaning.
The spec's own example moves a reply into a thread with a save.

- Question: is there a convention for a thread that starts from a message?
- Interim: `t` on a message creates a thread in the message's room, with the
  title prefilled from the message's first line. It does not move or link the
  message. Design §8.3.

### N13. History pages and the 256 KiB frame size (§1, §4.3.2)

Implementations SHOULD accept frames up to 256 KiB. A `history` result is one
frame, and `limit` counts changes, not bytes. The spec does not say that a
server keeps a page under the frame size, or how a client learns that a page
was too large (the WebSocket library closes the connection).

- Interim: read limit 1 MiB. When the connection closes for an oversized frame
  while a `history` request is pending, the next request for that room uses
  half the `limit`, down to 10. Design §6.5.

### N14. The shape of the user's own kept read cursor (§4.6)

Servers that keep `read_message_id` "send it to the connections of the user
after those connections list the room". The frame is not shown.

- Interim: assume an `activity` notification whose `from.user_id` is the
  user's own, with `room_id` and `read_message_id`. Take the greater of it and
  the local cursor. Design §4.5.

### N15. Buffered records at or below H (§4.3.5)

Step 2 says "keep only the buffered records above H". Applying a buffered
record at or below H is harmless under the replay rule, so the reason for the
rule is unclear. It matters only after a room is cleared for a moved bound,
where a buffered record below the bound should not come back.

- Interim: apply the whole buffer, then drop what is below the bound (N5).
  Design §6.4 steps 5 and 6.

### N16. `iss` in the redirect (§4.12.1, §4.12.3)

The page redirects with `iss`. §4.12.1 says clients that redeem on the
connection need not read `issuer`. Whether such a client should compare `iss`
with `external.issuer` or the server's origin is not stated.

- Interim: do not check `iss`. The code is redeemed only on the connection to
  the address that began the sign-in, with `resource` set to that address's
  origin. Design §7.2.

### N17. Where a transient notice sits among messages (§3.5.3, A.1)

A notice without `message_id` has no `log_id` and no time.

- Interim: show it after the newest message that the room showed when it
  arrived, in arrival order, for the session only. A notice without `room_id`
  goes to a per-server notice log and the status bar. Design §4.6.

## Closed

None yet.

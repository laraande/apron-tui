# Protocol review of docs/DESIGN.md

Reviewer angle: protocol completeness and correctness, worked from
`protocol/PROTOCOL.md` (submodule `07a5fc5`, text v11) outward. "§x" is the
spec; "D§x" is `docs/DESIGN.md` (line numbers in parentheses). Every finding
below was checked against the spec text; uncertain ones say so.

## Verdict

**Not ready to implement as written: two blockers in the recovery model.**
The overall design is careful and mostly correct. The replay rule, the
request/response model, sign-in, sanitization, the terminal-embed rules, and
the capability fallbacks track the spec closely. But the buffering and
checkpoint rules (D§6.3–6.4) have two holes. Read literally, one loses
messages silently across a reconnect. The other keeps records for rooms that
have no phase in a buffer forever. Both are small text fixes. After them,
several major gaps remain around mid-connection changes (capabilities,
identity, guests) and outbox retries.

Counts: **2 blockers, 5 major, 10 minor, 6 nits.**

The v10/v11 claim holds: `git diff protocol-v10 HEAD -- PROTOCOL.md` changes
the wire only in §4.9 (push) and in §1 (byte streams skip empty lines). The rest
is editorial, apart from one nit (n1).

---

## Blockers

### B1. A room's phase survives a disconnect, so live records on the new connection move C past the gap

- **Spec:** §4.3.5 step 1 ("When live delivery starts, after authentication
  ... buffer the live records for the room"). The fixture profile
  (`tests/fixtures/wire/README.md`, "Live records after completion") says live
  records move C only "until the room's next recovery starts or fails, **or the
  connection is lost**".
- **Design:** D§6.3 (l.486–488) buffers a live record only when its room "is
  not in phase `live` or `direct`". D§5.5 (l.394–396) and D§6.5 (l.608) list
  what a disconnect discards: buffers, read waiters, and typing. Phases are not
  on that list. D§6.4 (l.559–560) applies a live record at once in phase `live`
  and sets `C := max(C, log_id)`.
- **Failure:** Room A is `live` with C = 100. The connection drops. Messages
  110 and 120 are posted. The client reconnects and sends `auth`. Message 130
  arrives live before the `room_list` result. A is still `live`, so 130 is
  applied and C becomes 130. `room_list` reports `latest_log_id` 130.
  `Recover(A)`: step 3 runs only `if C < H`, and 130 < 130 is false, so no
  request is sent. Messages 110 and 120 are lost for good: C has passed them,
  and the persisted checkpoint follows C.
- **Fix:** On disconnect, set every room that has `history` to a non-applying
  state, such as `pending`, so that its records buffer from the next `auth`.
  Only rooms on a server without `history` stay `direct`. State this as an
  invariant: "C advances from live records only on the connection where the
  room's recovery completed."

### B2. Records for rooms that have no phase are buffered forever

- **Spec:** §4.4 (a move "delivers the snapshot to both rooms", and "Clients
  move the message"). §4.2.3 (`updated` sends the records of new threads "to
  the members of the parent, also if they did not join the thread"). A.1
  (`~server` notices are logged, go to "every user on the server", and refer
  to the default room "whether or not they joined it"). §3.5.3 (clients must
  accept any snapshot at any time).
- **Design:** D§6.3 (l.486–493) buffers by the carried `room_id`, "created
  ... on demand", for any room not in `live`/`direct`. Phases exist only for
  joined rooms (D§6.4 l.502) and threads (l.572). Nothing ever drains a buffer
  for a room that is never recovered.
- **Failures:**
  1. *Stale snapshot.* Ada is in `general` but not in thread T. Bob moves his
     reply into T, which is the spec's own §4.4 example. Ada receives the
     snapshot with `room_id: T`. It goes into T's buffer and stays there. The
     message keeps showing in `general` with its old snapshot. If `general` is
     `live`, later records move C past the move, so no recovery fetches it
     again.
  2. *New threads never appear.* `room_update.updated` for a new thread of a
     joined room is a "live record" (D§6.3 l.491). It is buffered under the
     thread's id and never applied.
  3. *Lost notices.* A `~server` maintenance notice in a default room that the
     user did not join is never shown.
  4. The buffer grows until it overflows at 10 000. "The recovery restarts"
     (l.495) then refers to a room that has no recovery.
- **Fix:** Buffer only for rooms that are in a recovery, or `pending` after B1.
  Apply a record for any other room at once: the replay rule makes this safe,
  and it tracks no C. Give unjoined rooms and threads an explicit phase
  (`direct`). Show unjoined threads from `updated` in the sidebar or the
  switcher. A move out of a `live` room also advances that room's C, which the
  design already says (l.562).

---

## Major

### M1. Pane coverage filters by `message_id`, so retained edits and moved-in messages are invisible

- **Spec:** §4.4 ("Clients move the message, and do not treat it as
  deleted"). §2.3 (keep the greatest snapshot from any source).
  `tests/fixtures/history.json` case `floor-advances-with-old-message-id-retained`
  asserts `retained_message_ids: ["700"]` with F = 850, because the snapshot's
  `log_id` is 875.
- **Design:** D§4.4 (l.230–235) shows messages with `message_id >= lo`. D§6.4
  step 6 (l.546–547) sets `lo := max(lo, F)`. Coverage is an interval of
  `log_id`s, but the filter compares `message_id`s.
- **Failures:**
  1. In the fixture, message 700 stays in the store, but 700 < `lo` = 850 hides
     it. The user never sees a message that the server kept and that was edited
     recently.
  2. While `#general` is live with `lo` = 5000 (the newest page did not reach
     the start), someone moves message 100 from `#random` into `#general`. It
     leaves `#random` and is hidden in `#general`: it disappears from both rooms
     until the user scrolls back past `message_id` 100.
- **Fix:** Show a message when its winning snapshot's `log_id` is in
  `[lo, C]`, or when its `message_id >= lo`. Sort it by `message_id`, and mark
  it with an "earlier message" divider where needed. Count it for unread by the
  same rule.

### M2. The outbox replays stale full-state writes and ignores identity changes

- **Spec:** §1.2 (deduplication is by `(user_id, id)`, and how long a server
  remembers an `id` is implementation-defined). §4.4 ("Saves apply in server
  order, and the later save wins"). §4.7 (`reactions` sets a complete set).
  §4.8.2 (a save that sends an `embed_id` the message no longer has is
  `invalid_params`).
- **Design:** D§5.4 (l.373) calls `reactions`, a `message` save, `me`,
  `status` mute, `room_set` with `room_id`, `room_join`, and `room_leave`
  "idempotent". It keeps them in the outbox with no age limit and resends them
  after the next sign-in, before recovery.
- **Failures:**
  1. The user reacts 👍 offline. Hours later they remove it on their phone. The
     TUI reconnects and resends the old complete set `["👍"]`. The server has
     forgotten the `id` after a restart (N4 notes that apron-server-go
     forgets), so it executes the request and restores the reaction. Edits and
     `room_set` lose newer changes the same way.
  2. A guest reconnects and gets a new identity, as the fixture
     `reconnect-history.json` shows ("A fresh guest identity"). The retry
     within 60 s is deduplicated under a different `user_id`, so the message is
     posted twice, by the new guest.
- **Fix:** Scope the outbox to `you.user_id`, and drop it when the identity
  changes. Put an age limit on every write, such as 60 s. A state-setting write
  older than that goes back to the user, or is rebuilt from the current state
  after recovery. Handle `invalid_params` on a save by reloading the message.

### M3. Capabilities that change in a later `server` frame are not acted on

- **Spec:** §3.1 ("The server MAY send a new `server` frame ... such as after
  a sign-in. Each one fully replaces the previous one"). §3.2.2 (notifications
  that a sign-in causes come after the `auth` result).
- **Design:** D§5.2 step 6 (l.335) checks `rooms` once, right after the `auth`
  result. D§1 (l.43–46) says only that the UI "updates its controls".
- **Failure:** The greeting before `auth` lists `["command"]`. After sign-in
  the server sends a new `server` frame with `["rooms","history",...]`. The
  client has already taken the no-`rooms`/no-`history` path: every room is
  `direct`, there is no `room_list`, and there is no recovery. This is
  uncertain: it depends on whether apron-go/10 sends a different frame after
  `auth`, but the spec allows it.
- **Fix:** Make the session react to each `server` frame. When `rooms` or
  `history` appears, list and recover. When one disappears, switch the rooms to
  the fallback, and keep what is shown (§3.1 MUST NOT remove content).

### M4. A change of `you.user_id` does not re-list rooms or switch checkpoints

- **Spec:** §3.3.3 ("If its `user_id` changes, the connection acts as the new
  identity. It receives the deliveries for the rooms of the new identity.
  Clients derive per-user state again").
- **Design:** D§4.3 (l.223–224) derives mutes, statuses, the command list, read
  cursors, and unread counts again. D§6.2 keys the state file by `user_id`.
- **Failure:** A guest upgrades: `user` arrives with `old` = `guest_1234` and
  `new` = `ada`. The connection now receives Ada's rooms. The sidebar still
  shows the guest's rooms, and Ada's rooms are neither listed nor recovered.
  Checkpoints keep being written under the guest's entry.
- **Fix:** When the identity changes, re-send `room_list`, reset phases (B1),
  load the new user's checkpoint entry, and drop the outbox (M2).

### M5. No reconnect path for a guest without a token

- **Spec:** §3.2.1 (an `auth` result MAY carry `token`, so a guest may get
  none). §3.2.1 also says that clients SHOULD encourage a user whose token is
  the only way back into the account to add another scheme.
- **Design:** D§5.2 step 4 (l.323–330) always sends `scheme: "token"` from the
  store. D§7.1 offers `--guest` only at login. M1 acceptance runs `tail` "on
  the demo server as a guest".
- **Failure:** The demo server signs in a guest without a `token`. There is
  nothing to store, so the next connection, or the next `tail`, cannot sign in.
  This is uncertain: it depends on the demo's behavior, but the spec allows it.
- **Fix:** Store the scheme used per address. Reconnect a token-less guest with
  `scheme: "guest"`, and accept that the identity is new (M2, M4). When a guest
  gets a token, say that it is the only way back in, and offer a passkey
  `register` (see m6).

---

## Minor

**m1. The design claims the fixture profile but differs from it in rebuilds.**
§4.3.5 last paragraph; D§6 intro (l.403–405), D§6.4 step 3 (l.526).
`history.json` `overtaken-checkpoint` expects `rebuild_from: "100"` (page
forward from F). The design instead goes to step 4, the newest page `before:
H`. The design also resumes from C after a failure, where the fixtures
rebuild. Both choices are spec-valid, but the session fixtures
`history-boundaries` and `history-recovery-failure` will fail. Either adopt the
fixture behavior or list these as named deviations in D§6 and D§11.

**m2. Page validation is incomplete.** §4.3.2; D§6.5 (l.599–602). Three gaps:
- The fixture also fails a `more: true` page whose `last_log_id` is not below
  H. Without that check, `after := last_log_id + 1` exceeds `before: H`, and the
  next request has `after > before`.
- "No `last_log_id` beyond the requested `after`" reads as rejecting a valid
  one-record page where `last_log_id == after`. Say "below `after`".
- The design does not check that `first_log_id`/`last_log_id` come as both or
  neither, or that they are valid IDs.

**m3. Timeouts are undefined for reads and drop late write results.** §1.1; D§5.3
(l.362–363). Two gaps:
- After the 30 s timeout, a `history` request is not resolved: the room stays
  `recovering` and buffering until the buffer overflows. Define a timeout as a
  failure (D§6.5).
- A late `message` result is dropped quietly. For `pipe`, that result holds
  `write_url`. Keep the waiter for creating writes, or re-ask with the same `id`
  (but see m10).

**m4. The N3 reset check almost never fires.** §2.1; D§6.4 step 1 (l.513–514),
D§6.1 `head`. Two reasons:
- `log_id`s are epoch milliseconds (`max(now, last+1)`). A server that restarts
  with an empty store issues *larger* IDs, so in practice H < C needs a clock
  that went back.
- `H := head`, and `head` is the "greatest known" value and never decreases. In
  one process it is always ≥ C, so the check can only work on C0 after a
  restart.

The case that does happen, a restarted memory store, is already caught by the
floor check, because `history_log_id` > C + 1. Keep step 1 as defensive code,
but take H from the current frame and not from `head`. Do not drop `R` on it.

**m5. Threads have no checkpoint, but the sidebar compares with one.** D§6.3
(l.497–498: `direct` rooms "track no checkpoint") contradicts D§6.4 (l.574–575:
mark a thread "changed" when `latest_log_id` > persisted C0). C0 is never
written for a thread. Define a thread position T, as the fixture profile does
(`thread-recovery.json`, `live-checkpoint.json` variant 4).

**m6. Passkey sign-in only logs in.** §3.2 (`signup`), §4.10 (`register`),
§4.10.1, §3.2.1 (encourage adding a scheme). D§7.1–7.2 always send
`action: "login"`. If `webauthn` is listed only in `signup`, or the user has
no passkey yet, sign-in fails. There is also no way for a guest or token-only
account to add a passkey (`register` on a signed-in connection). Add
`--register`, and choose `register` when `webauthn` is only in `signup`.

**m7. `ext` handling is underspecified.** §4.13 ("Clients send `ext` only to a
server that advertises capability `ext`, or the capability of the
extension"), §4.4 (MUST resend every client field "except `ext`"). Two gaps:
- D§8.3 `e` (l.783) resends "every client field of the latest snapshot", and
  D§4.2 keeps the raw JSON. Say explicitly that saves omit `ext`, as the
  session fixture `ext-without-capability` expects.
- D§4.5 (l.255) reads `server.ext.settings` without checking that
  `ext:settings` is in `capabilities`, which the project rule requires.

**m8. Size errors.** §1, §1.1 (`too_large`); D§5.3, N13. Two gaps:
- No UX for `too_large` on a `message` or `command` send, such as a big paste.
  Check the size before sending, and show the error.
- The N13 interim halves `limit` down to 10. A single record above 1 MiB then
  causes an endless loop of reconnects. Cap the retries, and mark the room
  failed.

**m9. `room_update.left` has no recovery semantics.** §4.2.3; D§8.1. Define what
happens on `left`: stop a running recovery, drop the room's buffer, and either
keep C for a rejoin (safe: forward fill from C + 1 works) or forget it.

**m10. Unspecified: whether a deduplicated result repeats `write_url`.** §1.2
("The result of a duplicate shows the current state"), §4.8.3. `pipe` retries
a creating `message` with the same `id` after a drop (D§5.4, D§8.9). If the
repeated result has no `write_url`, the embed waits and expires. Add this to
NOTES.md. Interim: if the retried result lacks `write_url`, delete the message
(`edit`) and post again.

---

## Nits

- **n1.** D§1 (l.36–37): "Section numbers are the same in both versions" is
  not quite true. §4.9.2–4.9.4 were renamed (Kinds/Payload/Wake →
  Triggers/Web Push/Webhook). This has no effect on apron-tui, which does not
  use push.
- **n2.** §4.7: an unsupported reaction key is "a placeholder, with the key as
  its hover text". D§8.2 shows the key as text. That is a fair terminal
  equivalent; say so.
- **n3.** §4.7: "keep the order in which they first appeared". "First-seen"
  order (D§4.4) differs by arrival when history pages come back in any order.
  Order by the least `log_id` seen for each emoji.
- **n4.** A.3 `@&role` prefix (new in v10): the mention token rule and the
  rendering in D§8.5 ignore it. Render `@&id` as a role, and never as a user
  chip.
- **n5.** B.1: the server sends its welcome on every connection, and clients
  MAY replace the previous one. The per-server notice log (D§4.6) will collect
  one copy per reconnect.
- **n6.** §4.6: own `typing` echoed from another connection of the same user
  should not show "you are typing".

---

## Checked and correct

These areas were checked against the spec and found correct, so that the
findings above are not read as the whole picture:

- Replay rule, tombstone tie, and numeric comparison (§2.1, §2.3).
- Delivery fields (§4.2) and the member-list baseline (§4.2.2).
- Folded reaction and membership elements (§4.3.4).
- Continuation only from slice bounds (§4.3.2), and `null` `history_log_id`
  (§4.3.3).
- `auth` re-executed with a new `id` (§1.2); id-less `denied`/`retry_after`
  (§1.1); ping (§1).
- `you` vs other current user objects, and own status only from `you`
  (§3.3.1, §4.5.2).
- Bare `reply_to`, and the delete shape (§3.5.4, §4.4).
- `/` vs `//`, and no command fallback without `command` (§4.1).
- PKCE S256, `state` check, `resource` derived from the dialed address,
  `url` scheme check, and the `client_id` echoed on redemption (§4.12).
- Live text: same origin, https, no credentials, decode without BOM, replace
  on reconnect (§4.8.5).
- Terminal: 80×40, LF as CRLF, no outside control functions, and a fresh
  emulator per response (§4.8.6).
- `pipe` fallback without `embed:terminal` (§4.8.6).
- All six items of the §3.6 client checklist.
- `ext:command_list`: capability check, one `user_id`, local commands added,
  `room_id` always sent.
- `ext:settings` `read_cursors: false` (apart from the capability check in
  m7).

---

## NOTES.md assessment

| Note | Genuine ambiguity? | Interim safe? |
|---|---|---|
| **N1** bidi isolation | Yes. §3.5.2 asks for isolation, and a cell terminal has none. | Yes. It goes beyond §3.5.2 (which asks only to ignore U+202A–E) by also stripping U+200E/U+200F/U+061C, which can change how legitimate RTL text displays. That is acceptable and is listed as D§13 #6. |
| **N2** room record without `log_id` | Partly. The spec is silent; `tests/fixtures/wire/README.md` answers "always replaces". | Yes. With `history`, a missing `log_id` breaks §4.3.3's MUST, so log it as a server error. |
| **N3** head below checkpoint | Weak premise: `log_id`s are timestamps (§2.1), so a restarted store produces *higher* IDs. The real signal is the floor (§4.3.5 last paragraph), which the design already handles. | Harmless but almost dead code (m4). Do not forget `R` on it. |
| **N4** dedup lifetime | Yes. §1.2 says it is implementation-defined. | The 60 s limit for creating writes is reasonable. The "idempotent" class is not safe (M2). |
| **N5** eviction when the floor grows | Yes. The spec is silent; the fixtures define it. | Yes, but because the pane filters by `message_id`, the fixture's retained message is hidden (M1). Also drop buffered reaction records below F, as the fixture does. |
| **N6** default room without `rooms` | Mostly answered: §4.3 says servers SHOULD support `history` without `room_id`, and that it reads "every room whose deliveries the connection receives". §3.4 says the room is learned from messages. | Yes. |
| **N7** "(edited)" | Yes. Snapshots carry no reason. | Yes. The heuristic is reasonable. |
| **N8** origin of a non-loopback `ws://` address | Mostly answered: §4.12.1 says the origin "is `https://` plus the host and any port" for any address; only loopback `ws://` gets `http://`. The default-port question is resolved by §1's normalization. | Yes. Refusing is stricter than the spec, which is acceptable. Record that the spec does define the origin. |
| **N9** `client_id` without a metadata document | Answered: §4.12.3 says the server SHOULD accept any `client_id`, and the page shows "the host or scheme of `redirect_uri`" (so 127.0.0.1). | Yes. Close it, or keep it only to confirm apron-go/10's page. |
| **N10** no sign-out | Yes. | Yes. |
| **N11** token rotation with several processes | Yes. §5.2's "short grace period" is informative and has no length. | Yes. Reading under a lock before each `auth` is the best a client can do. |
| **N12** thread from a message | Yes. | Yes. |
| **N13** frame size of history pages | Yes. §1's 256 KiB rule covers requests and notifications, not results. | Mostly. It needs a retry cap for a single oversized record (m8). |
| **N14** shape of the kept read cursor | Answered in practice: §4.6 lists `activity` as the only server frame that carries `read_message_id`, and its example has `from`. | Yes. Also ignore other users' cursors (ext_settings `read_receipts`). |
| **N15** buffered records at or below H | Not really an ambiguity. Dropping them is an optimization that is equivalent under §2.3. | Yes, but evict buffered message and reaction records below F after a rebuild, as the fixture profile says ("keep buffered records at or above F"). |
| **N16** `iss` | Answered: §4.12.1 says clients that redeem on the connection "need not read" `issuer`, so they need not compare `iss` with it. `resource` binding (§4.12.2, §4.12.4) covers mix-up. | Yes. Close it. |
| **N17** where transient notices sit | Yes (UX only). | Yes. |

**Missing NOTES entries:** m10 (whether a deduplicated result repeats
`write_url`). Also whether a `server` frame after sign-in can add `rooms` or
`history` (M3): the spec allows it, so this is a design gap rather than an
ambiguity, but confirm it against apron-go/10.

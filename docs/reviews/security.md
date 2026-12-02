# Security review of docs/DESIGN.md

Reviewer: independent, adversarial read. Inputs: `docs/DESIGN.md`, `NOTES.md`,
`protocol/PROTOCOL.md` (§1, §3.2, §3.5.2, §4.8, §4.10.1, §4.12, §5, A.4),
`protocol/tests/conformance/conform_client.py`, `protocol/tests/fixtures/terminal.json`.
Library claims were checked against module source in the Go module cache
(`x/vt@v0.1.1`, `x/ansi@v0.11.7`, `ultraviolet`, `coder/websocket@v1.8.15`,
`bubbles/v2@v2.2.2`, `go-keyring@v0.2.8`), plus a scratch probe program
outside the repo. "Verified" means I ran or read it; "speculative" means I did not.

## Verdict

The design is security-literate. The sanitizer runs at the draw boundary, a
type stops unsanitized strings from reaching draw calls, raw HTML is off,
entity-decoded ESC is handled, there's no OSC 8 output, the window title is
fixed, `resource` comes from the dialed address, the PKCE/state handling is
right, and live text is fetched from the same origin only. No critical issues.

Two **high** findings should be fixed in the design before M4/M5:

1. The VT emulator can be pinned for minutes and allocates far more memory
   than the design budgets.
2. `pipe` hands the token in the environment to the command whose output it
   publishes.

The mediums are mostly spoofing (names, mentions, message layout, URLs) and
gaps between the design's intent and library defaults.

Counts: **critical 0 · high 2 · medium 11 · low 12**.

---

## High

### H1. Terminal embeds: CPU and memory exhaustion through `x/vt` (verified)

- **Design:** §8.7, §9.2 ("Limits"), §10.2. **Spec:** §4.8.6, §5.6.
- **Attack:** Any room member can write terminal output, either through
  `write_url` or as `output` on servers without `embed:terminal`, which "MAY
  store embeds as they receive them" (§4.8.2).
  - **CPU.** `x/ansi` caps a CSI parameter at 65535 (`parser.MaxParam`).
    `x/vt`'s REP (`CSI n b`) loops `n` times through `handlePrint`
    (`csi_cursor.go:99`). Measured on this machine: 100 × `ESC[65535b` takes
    152 ms, about 1.5 ms per 8-byte sequence.
    - A 1 MiB `output` (the frame read limit) costs about 3 minutes of CPU.
    - An 8 MiB live response (the design's cap) costs about 25 minutes.
    - This repeats for every new emulator: each `output`, each GET, and each
      re-render after release.
  - **Memory.** Each emulator uses about 5 MB at creation (measured). The
    default scrollback is 10,000 lines (`DefaultScrollbackSize`), and
    `uv.Cell` is 112 bytes. Writing 12,000 colored lines reached **100 MB of
    heap for one emulator** (measured).
    - "At most four emulators alive" is therefore about 400 MB, not 16 MB.
    - §9.2 keeps a rendered grid per finished embed for the `Enter` view
      "with scrollback", so a room full of finished terminal embeds grows
      without a bound.
    - OSC 8 stores a URL of any length per cell. A 1 MiB URL was accepted.
- **Mitigation:**
  - Add a `vtembed` pre-filter that clamps the count parameters of REP, ICH,
    DCH, ECH, IL, DL, SU, SD, CUF/CUB/CUU/CUD, and CHT/CBT to the screen size
    (80 or 40) before the parser sees them. Add a fuzz test that bounds the
    work per input byte.
  - `SetScrollbackSize(N)` with a small N (for example 500). Store finished
    grids compactly: runes plus a style index, not `uv.Cell`. Put an LRU over
    the rendered grids with a total byte budget.
  - Cap OSC payload size: `parser.SetDataSize` well below 4 MiB, for example
    8 KiB. That also cuts the per-emulator allocation.
  - Run emulators off the Bubble Tea goroutine, with a per-embed time budget.
    Past the budget, show "output too complex".
  - Update the §9.2/§10.2 numbers, and add these cases to the `vtembed` tests.

### H2. `pipe` leaks the bearer token to the piped command, and so to the room

- **Design:** §7.1 (`$APRON_TOKEN`), §8.9. **Spec:** §3.2.1, §5.2 (a bearer
  token "works for anyone who copies it").
- **Attack:** A user who exports `APRON_TOKEN` (§7.1 lists it as source 1)
  runs `apron-tui pipe -- make test`. The child inherits the environment. Any
  `env`, `printenv`, `set -x`, or a crash dump of the environment, which is
  common in CI scripts and build failures, is streamed into the room as a
  terminal embed. Every member can read it, and the server keeps it.
- **Mitigation:**
  - Before `exec`, remove `APRON_TOKEN` and any other `APRON_*` secret from
    the child's environment.
  - Never put `write_url` or a token in the child's environment or argv.
  - Add a test that runs `pipe -- env` against the fakeserver and searches
    the PUT body for the token.

---

## Medium

### M1. Mention chips render `@user_id` as a display name, which enables impersonation in text

- **Design:** §8.5 last bullet ("A known `@user_id` … is drawn with the
  current name"). **Spec:** A.3, §3.3.1, §5.3.
- **Attack:** Mallory (`user_id` `mallory`) sets the display name "Alice". In
  apron-tui, the text "@mallory approved the deploy" renders as "@Alice
  approved the deploy". The `Name (@user_id)` disambiguation in §4.3 applies
  to authors, not to chips.
- **Mitigation:**
  - Render chips as `@user_id`. Add the name only when no other known user
    shares it under the confusable comparison in M2.
  - Or always render `Name (@id)` inside chips.
  - Do the same for `#room_id` chips, where room titles are free text.

### M2. Name spoofing: homoglyphs, invisible characters, and collision detection

- **Design:** §4.3 ("always when two known `user_id`s share a name"), §9.1
  steps 3–5. **Spec:** §3.3.1, §5.3.
- **Attack:** These names never "share a name" byte for byte, so no
  `(@user_id)` appears:
  - "Аlice" (Cyrillic А);
  - "Alice" followed by U+00A0 or U+3164 (Hangul filler);
  - "Al​ice" (zero-width space);
  - a name built only from tag characters (U+E0000–U+E007F), which renders
    blank.
  
  §9.1 removes bidi controls and U+FEFF, but keeps every other
  default-ignorable code point (U+200B–U+200D, U+2060–U+2064, U+180E,
  U+115F/U+1160/U+3164, U+FFF9–U+FFFB, tag characters, variation selectors on
  ASCII).
- **Mitigation:**
  - In `sanitize.Line`, for identity fields (names, titles, `user_id`,
    `room_id`), remove Unicode `Default_Ignorable_Code_Point`. If nothing
    visible remains, fall back to the `user_id`.
  - Detect collisions on a key: NFKC, case fold, whitespace trim and
    collapse, then the UTS #39 confusable skeleton (`golang.org/x/text` has
    no skeleton, so a small table is needed).
  - Show `(@user_id)` whenever two skeletons match, and always for names that
    start with `~`, `@`, or `#`.

### M3. Message layout can be forged inside a message body

- **Design:** §8.2, §9.1 (`Block` keeps `\n`).
- **Attack:** A body can contain lines that look like the pane's own lines,
  such as `12:04 alice  ship it` or `> bob: I approve`. The markdown block
  quote then looks like a reply quote. On a monochrome or low-color terminal
  this is indistinguishable from real authorship.
- **Related:** §9.1 step 2 silently deletes complete OSC/DCS/APC sequences
  with their payload. Text inside `ESC P … ESC \` is therefore invisible in
  apron-tui but visible in a web client, so two readers see different
  messages.
- **Mitigation:**
  - Draw every continuation line of a message behind a gutter glyph that text
    cannot produce, because the gutter is our own styled column, not content.
  - Render reply quotes with a marker (for example `↪`) and style that a
    markdown block quote never gets.
  - Replace removed escape sequences in message bodies with a visible
    placeholder (for example `␛`) rather than nothing.

### M4. URLs: what is shown is not what is opened

- **Design:** §8.3 `o`, §7.2 step 6 ("Print the URL and the host it leads
  to"), §9.1 (`Line` truncates URLs to a display width).
- **Verified with Go `net/url`:**
  - `https://chаt.example/` (Cyrillic а) has `Hostname()` equal to the
    Unicode look-alike.
  - `https://chat.example@evil.example/x` parses with host `evil.example`.
  - `url.String()` percent-encodes non-ASCII host bytes, but `Hostname()`
    does not.
- **Attack:** A peer posts a link whose shown form, after `sanitize.Line`
  (bidi and controls removed, width-truncated), reads as a trusted host. `o`
  then opens or copies the *raw* string. For sign-in, a hostile server's
  `external.url` uses a look-alike or userinfo host. The printed host "it
  leads to" is the Unicode look-alike.
- **Mitigation:**
  - Parse, reject userinfo, and convert the host with `idna.Lookup.ToASCII`.
  - Show the ASCII host on its own, emphasized, and wrap the full URL (never
    truncate it in the `o` list).
  - Open or copy exactly the string that was shown.
  - For sign-in, warn when the page host differs from the server address
    host.

### M5. Token store: rotation races and accidental overwrites

- **Design:** §7.5, N11. **Spec:** §3.2.1, §5.2 (a replaced token that comes
  back "as a copy" can revoke the family).
- **Problem 1: the lock dies on rename.** §9.4 writes by temp file and
  `rename`. A `flock` on `tokens.json` is lost when `rename` swaps the inode,
  so a second process locks a different file.
- **Problem 2: the lock must span the round trip.** It must cover read →
  `auth` sent → result → write. Otherwise the UI and `tail` both present T1,
  one gets T2, the other's T1 is now a replaced token, and a server with the
  §5.2 policy revokes both. The user sees "signed out everywhere", and the
  server logs a theft.
- **Problem 3: ephemeral tokens get persisted.** "Every `AuthResult.token`
  … is written": `APRON_TOKEN` or `--token` used for a one-off `tail`/`pipe`
  (for example a bot's token) is persisted, and **replaces the user's own
  token** for that address. `login --guest` on a server where the user has an
  account does the same.
- **Mitigation:**
  - Lock a separate `tokens.lock`, held across the auth round trip with a
    timeout.
  - Persist only in `login`, or when the token came from the store.
  - Confirm before replacing a stored token whose `you.user_id` differs.
  - Add a test that runs two processes signing in concurrently against a
    rotating fakeserver.

### M6. WebSocket redirects: the library default contradicts the design (verified)

- **Design:** §5.2 step 1, §9.3. **Spec:** §3.2.1.
- **Problem:** `coder/websocket@v1.8.15` `dial.go:89-101` installs a
  `CheckRedirect` that **follows** redirects and maps `ws`/`wss` to
  `http`/`https`. The default therefore follows a 3xx to another host, or
  from `wss://` down to `ws://`/`http://`, and the client then sends `auth`
  with the token there.
- **Mitigation:**
  - Pass `DialOptions.HTTPClient` with `CheckRedirect` returning an error.
    The library chains to it.
  - Add a fakeserver test: a 302 to another host must fail the dial.
  - State that `--insecure` only allows `ws://` and never sets
    `InsecureSkipVerify`. Consider refusing to send a stored `wss://` token
    over `ws://` even then.

### M7. Secrets in error strings and in the debug log

- **Design:** §8.9 ("`write_url` … never printed"), §9.4.
- **Error strings (verified behavior of `net/http`):** Go's `*url.Error`
  embeds the full URL. `Put "https://chat.example/w/4c7a…": dial tcp …`
  carries `write_url`, and GET errors carry live-text capability URLs. If
  shown in the status bar, printed by `pipe`, or logged, the credential
  leaks.
- **Debug log gaps:**
  - It redacts only embed `url`s. `og.image/video/audio.url` are hosted
    capability URLs too (§4.8.2).
  - Message text can contain A.4 invite or sign-in links with `token=`.
  - Extension (`ext`) payloads can carry secrets under other key names.
  - If frames are logged as raw JSON, C1 characters and bidi controls appear
    unescaped (JSON escapes only C0), so `cat debug.log` is a terminal
    injection.
- **Mitigation:**
  - Unwrap `*url.Error` and replace `.URL` with its origin, in one helper
    used by `livetext`.
  - Redact every `url` key at any depth to its origin.
  - Redact `token=` in A.4 links found in strings.
  - Re-marshal log lines with all non-ASCII escaped.
  - Cap the log's size.

### M8. `pipe`: where the output goes, and what else is published

- **Design:** §8.9, §9.3.
- **Wrong room:** Without `--room`, §3.5.1 lets the server pick the default
  room, so local output can land in a large or public room. §8.9 does not
  say what happens without `--room`.
- **The title is the command line:** `title:"<cmd>"` publishes the full
  command line (`mysql -pS3cret …`, `curl -H 'Authorization: …'`) to every
  member.
- **`write_url` is unconstrained:** §9.3 gives it only "same scheme rule":
  no origin check, and no explicit no-redirect. A hostile server can aim the
  PUT of local output at an `https` host on the user's internal network.
  This is a client-side request forgery; its impact is limited because the
  attacker does not choose the body.
- **The code-fence fallback breaks out:** Output containing a backtick
  fence ends the fence early.
- **Stdin is unspecified:** If the user's terminal is attached to the PTY,
  echoed input is published.
- **Mitigation:**
  - Require `--room`, or print the room title and address and ask (when
    interactive).
  - Default the title to `argv[0]`, with `--title` to override.
  - Require `write_url` to have the server's origin (or ask first), with
    redirects off, as for GET.
  - Use a fence longer than the longest backtick run in the output.
  - Connect the PTY's stdin to `/dev/null` unless `--interactive` is given,
    and say that everything shown is published.

### M9. Unbounded in-memory growth driven by a server or a spammer

- **Design:** §4.6 (records "for the process lifetime"), §8.7 (append text
  has no stated cap), §3. **Spec:** §5.6.
- **Attack:** These all grow without a limit:
  - the store, kept user objects, reaction sets (one per user per message),
    memberships, per-room notice rings, and typing entries;
  - `ext` merges, which the client applies too.
  
  An `append` live text that grows to 8 MiB is re-parsed by goldmark on
  every coalesced update, which is quadratic.
- **Mitigation:**
  - Cap the stored messages per room. Evict below the visible window and
    raise `lo`; the store already supports a hidden region.
  - Cap reactions per message, members per room, the notice ring, and the
    size of a merged `ext`.
  - Cap append display text near the server's message limit (for example
    256 KiB). Past it, show "truncated".
  - Parse only the tail since the last stable block.

### M10. `y` copies something other than what is shown (pastejacking)

- **Design:** §8.3 `y`.
- **Problem 1: hidden text.** For markdown, the stored text contains things
  the renderer never shows: link reference definitions (`[x]: https://…`),
  link titles, and text inside removed escape sequences.
- **Problem 2: newlines.** A multi-line copy pasted into a shell runs line by
  line.
- **Mitigation:**
  - Copy the rendered, sanitized text, or show a preview of exactly what is
    copied when it differs from the display.
  - Warn on multi-line copies.
  - Never include text that was not drawn.

### M11. The text input bypasses the `sanitize.Safe` guarantee

- **Design:** §2 ("Only `sanitize` can construct the type that the UI is
  allowed to draw"), §9.1, §8.3 `e` and `t`, §8.5 completion.
- **Verified in `bubbles/v2@v2.2.2`:** The textarea takes a `string`.
  `SetValue` passes it through `runeutil.Sanitize`, which drops `unicode.IsControl`
  (C0, DEL, C1), but **not** bidi controls or other format characters.
- **Attack:** Several paths put raw server strings into the input:
  - edit loads the server's copy of my own message;
  - `t` prefills a thread title from *another user's* message;
  - completion inserts a server `user_id` or title.
  
  Bidi overrides then reorder the line that I am composing and about to
  send.
- **Mitigation:**
  - Pass these through `sanitize.Block` or `sanitize.Line` before
    `SetValue`/`InsertString`.
  - Narrow the claim in §2: the type covers `render` and `ui` drawing, and
    the input widgets need these explicit calls. Add the input to the
    hostile-data UI test.

---

## Low

### L1. The loopback listener can be disrupted, and its edge cases are unspecified

- **Design:** §7.2 steps 4, 7, 8.
- **Problems:**
  - "Accepts one request and closes": any local user (shared shell hosts) or
    any page in a local browser that hits the port ends the sign-in.
  - `error=access_denied` is acted on without saying whether `state` was
    checked.
  - With `--callback-port`, if the port is already taken (squatted), the
    behavior is undefined. PKCE still protects the code, but a squatter can
    serve a phishing page.
- **Mitigation:**
  - Answer 404 for other paths, and 400 for a wrong or missing `state`, and
    keep listening. Complete only on a request whose `state` matches,
    including `error=`.
  - Abort if the bind fails.
  - Send `Cache-Control: no-store` and `Referrer-Policy: no-referrer` on the
    page.

### L2. `iss` is ignored (N16)

- **Spec:** §4.12.1, §4.12.3; RFC 9207.
- The `resource` binding makes a mix-up unlikely, but the check costs
  nothing.
- **Mitigation:** When `iss` is present, compare it with `external.issuer`,
  or with the server origin when `issuer` is absent. On a mismatch, refuse
  and redeem nothing. (`conform_client.py` tests this only for token-endpoint
  clients.)

### L3. The login reconnect must not sign in with a stored token

- **Design:** §7.2 step 9. **Spec:** §4.12.4 ("on a connection that is signed
  in, an `external` request adds the identity").
- **Attack:** If the reconnect reuses `client.Session`, which sends
  `auth {scheme:"token"}` from the store (§5.2 step 4), the finish *links*
  the new identity to whatever account the stored token belongs to, perhaps
  a guest.
- **Mitigation:** The login connection never sends a token `auth` before the
  finish.

### L4. Starting the browser (partly speculative)

- **Design:** §7.2 step 6, §8.3 `o`.
- **Speculative:** Older `xdg-open` versions passed the URL through `eval`
  for `$BROWSER` (CVE-2017-18266). The server's query is kept "as is" in
  step 5.
- **Mitigation:**
  - Rebuild the query with `url.Values.Encode()`, which percent-encodes
    `$`, backticks, and quotes.
  - Run the browser with `exec.Command` and no shell.
  - If a browser command is ever configurable, pass the URL as an argv
    element, never by string substitution.

### L5. File-system hardening

- **Design:** §6.2, §7.5, §9.4.
- **Problems:**
  - `$XDG_STATE_HOME` may point to a shared directory. `MkdirAll` accepts a
    directory that another user created first.
  - The permission check does not cover ownership or symlinks.
  - `debug.log` is appended without a size cap.
- **Mitigation:**
  - `Lstat` the directory and the files, and require the owner to be the
    current user, mode 0700/0600, and regular files.
  - Open with `O_NOFOLLOW`. Make temp files with `os.CreateTemp` in the same
    directory.
  - Rotate `debug.log`.
  - Optionally set `RLIMIT_CORE=0`, since the token sits in memory during
    sign-in.

### L6. Clamp the timers the server controls

- **Spec:** §1, §1.1, §4.5.3, §4.6.
- **Problem:** `server.ping` (a tiny interval makes a ping flood),
  `retry_after` (0 makes a hot loop; huge stalls), `typing` seconds, and mute
  durations are all used as sent.
- **Mitigation:** Clamp each one, for example ping ≥ 5 s and `retry_after`
  within 1 s–1 h.

### L7. Notifications

- **Design:** §8.8.
- **Problems:**
  - A spammer who mentions me 1,000 times gets 1,000 bells or desktop
    notifications.
  - **Speculative:** Some notification daemons that VTE forwards OSC 777 to
    interpret a markup subset in the body.
- **Mitigation:** Rate-limit (for example one per room per 10 s, then
  coalesce). Escape `<` and `&` in OSC 777/9 text.

### L8. Width and grapheme tricks (speculative)

- **Design:** §9.1 step 6.
- **Problems:**
  - Clusters whose computed width differs from the terminal's (VS16 on text
    characters, long ZWJ sequences, unassigned code points) can shift the
    rest of a row, which affects the sidebar border and the alignment of
    the gutter in M3.
  - Thousands of combining marks ("Zalgo") draw over adjacent rows in many
    terminals.
  - A string that starts with a combining mark attaches it to our own
    delimiter.
- **Mitigation:**
  - Cap combining marks per cluster (for example 4).
  - Prefix U+25CC to a leading combining mark.
  - Pad or cut each row to an exact cell count from our own width table.
  - Add a hostile-width corpus to the UI golden tests.

### L9. A.4 link parsing details

- **Spec:** §5.4, A.4.
- **Problem:** §8.3 does not say:
  - that only the first value of a repeated key is used;
  - that keys are form-decoded;
  - what happens to a link with `token`.
- **Mitigation:** State it. A `token` link from message content is never
  used, and never offered as "join". Show its `server` with the
  "server you have not used" confirmation.

### L10. Keychain on macOS adds little isolation (verified)

- **Design:** §7.5, §13.5.
- `go-keyring@v0.2.8` writes through `/usr/bin/security -i` with the secret
  on stdin, so there's no `ps` exposure (good). The item's ACL trusts
  `security`, so any process running as the user reads it without a prompt.
  That's about the same as the 0600 file.
- **Mitigation:** Document this, so that "keyring" is not sold as stronger.

### L11. Notes on the VT emulator (verified)

- **Design:** §9.2.
- **Behavior:**
  - OSC 10/11/12 *set* the emulator's default colors, not only query them,
    so output can make text invisible (fg = bg).
  - Embed cells can draw a convincing fake message pane or status bar.
  - OSC 0/1/2 store the title internally, and call a callback only if one is
    set.
  - OSC 7 stores `cwd`.
  - Unhandled sequences are logged with `%q` (safe).
- **Mitigation:**
  - Map OSC 10/11 to no-ops as planned (register no-op handlers; the
    defaults are active).
  - Always frame embeds with our own border, and keep their colors inside
    it.
  - Never read `Title`, `IconName`, or `cwd`.

### L12. Loopback detection

- **Design:** §5.2 step 1, §7.2 step 2, §9.3.
- **Problem:** A string test accepts `127.0.0.1.nip.io` or `localhost.evil`.
- **Mitigation:** Treat as loopback only the IP literals in `127.0.0.0/8`
  and `::1` (via `netip`), and the exact names `localhost` and
  `*.localhost`, dialed as loopback.

---

## Checked and found sound

- §9.1 removes U+0080–U+009F, so 8-bit CSI as UTF-8 C1 is covered. Invalid
  bytes become U+FFFD before the escape-sequence step.
- Sanitizing every markdown leaf after parsing catches `&#27;` (§10.1's
  Glamour analysis is correct). The HTML parsers are removed.
- `x/vt@v0.1.1` (verified by probe and source):
  - It has no OSC 52 handler. Title, clipboard, and OSC 7 bytes print
    nothing to cells.
  - DA1/DA2/DSR/CPR/DECXCPR/DECRQM and OSC 10–12 replies go only to the
    internal `io.Pipe`.
  - Without a reader, `Write` **blocks** (verified), so the planned drain
    is required. Close the emulator on release to end the drain goroutine.
  - No DCS/APC/PM/SOS handlers are registered by default, so DECRQSS and
    XTGETTCAP go unanswered.
  - Nothing resizes the emulator from the byte stream (no XTWINOPS, no
    DECCOLM).
- PKCE S256, 32-byte `state` with a constant-time compare, client-set query
  parameters overriding the server's, `resource` from the dialed address,
  `https`/loopback-only `external.url`, and no `auth` after an error all
  match §4.12 and the `conform_client.py` hostile cases (`wrong-state`,
  `url-scheme`, `own-client-id`, `resource` with a foreign issuer,
  `declined`).
- The pasted redirect must match `redirect_uri` and `state`. A pasted
  attacker URL fails the `state` check. A code that lands on a foreign
  listener on the browser machine is useless without the verifier.
- Live text: same-origin, https only, no credentials, no redirects, and no
  `og` media fetched (§4.8.1, §4.8.5, §5.5).

## Product-owner rules: coverage

| Rule | Status |
|---|---|
| Sanitize every server string (C0/C1, ESC, bidi U+202A–202E) | **Covered** for draw paths (§9.1). Gaps: input-widget paths (M11), default-ignorables (M2), the debug log viewed later (M7). |
| Terminal embeds only via the VT emulator into cells | **Covered** (§9.2). Resource limits are wrong (H1). |
| Ignore OSC 0–2 and 52; never auto-open OSC 8 | **Covered**, and verified in `x/vt`. |
| Tokens never logged, never in URLs; 0600 files or keychain | **Mostly**: token keys are redacted. The keychain is weaker than implied (L10). The `pipe` env leak (H2) is the real path. |
| Tokens keyed by normalized address, never title | **Covered** (§7.5). Rotation and overwrite issues (M5). |
| `--debug` redacts tokens, codes, `code_verifier` | **Covered** for those keys. Capability URLs, links, and the encoding are not (M7). |
| Embed/live fetch https only, no credentials | **Covered** for GET. `write_url` has no origin or redirect rule (M8). The WebSocket redirect default must be overridden (M6). |
| Passkey: state, PKCE S256, loopback plus paste | **Covered**. Hardening in L1–L4. |
| `pipe` streams via `write_url` | **Partly**: destination room, title, env, and stdin are unspecified (H2, M8). |

## Spec §5 items the design omits or under-specifies

- §5.3 name disambiguation against look-alikes (M2), and chips (M1).
- §5.4 link parsing: first value wins, form-encoded (L9).
- §5.6 client-side resource limits beyond the frame size (H1, M9).
- §4.12.4 a signed-in connection adds an identity: affects the login
  reconnect (L3).

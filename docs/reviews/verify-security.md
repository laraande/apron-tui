# Verification of the security dispositions in docs/DESIGN.md

Reviewer: independent verifier. Inputs: `docs/reviews/security.md`, the revised
`docs/DESIGN.md` (Appendix A, D§2, D§4.3, D§4.6, D§5.2, D§7, D§8, D§9, D§10.2,
D§12), `docs/reviews/decisions.md`, `NOTES.md`, and `protocol/PROTOCOL.md` §5.
Library claims were checked in `github.com/charmbracelet/x/vt@v0.1.1` and
`github.com/charmbracelet/x/ansi@v0.11.7` (module cache, downloaded from a
scratch module in `/tmp`). Three small probe programs ran against `x/vt`
v0.1.1 outside the repo. "Measured" means a probe ran on this machine.

## Verdict

**Ready for M0.** M0 covers `proto`, `store`, and `sanitize`. Its parts of
the security design (D§9.1 classes, `Ident`, the confusables key, and
`sanitize.URL`) are concrete and testable.

**D§9.4 needs fixes before M4.** The pre-filter is the right design, and the
`SetDataSize` claim is correct. But the pre-filter as written can be bypassed,
and D§10.2 repeats a wrong bound. One 14-byte sequence can pin a worker for
about 45 s, and the 2 s budget cannot interrupt it (new issue V1). A few
low-severity gaps follow.

Counts: 25 findings plus the §5 list. **Verified 22 · partly 3 (S-H1, S-M9,
S-L5) · not fixed 0 · disagree 0.** The §5 list is verified, with the S-M9
caveat. **New issues: 1 medium, 6 low.**

## Finding by finding

| ID | Result | Reason |
|---|---|---|
| S-H1 | **partly** | The `SetDataSize` claim is true: `parser` is unexported, and `NewEmulator` hard-codes 4 MiB with no option or accessor (`emulator.go:57,99-101`). Scrollback 500, two emulators, a 16 MiB grid LRU, and a worker with a budget all bound memory (measured below). The CPU pre-filter is under-specified; see V1. |
| S-H2 | verified | D§9.7 removes `APRON_*` from the child's env and keeps the token and `write_url` out of its env and argv. The M5 `pipe -- env` test is concrete. Residual paths: V4. |
| S-M1 | verified | D§4.3 and D§9.2 show `@user_id` as written. The name is added only when it is unique under the collision key (decision 8). Residual for confusable *IDs*: V3. |
| S-M2 | verified | `sanitize.Ident` removes `Default_Ignorable_Code_Point`. The collision key is NFKC, case fold, trim and collapse, then the UTS #39 skeleton. An empty name falls back to `user_id`. Names starting with `~`, `@`, or `#` always get `(@id)`. |
| S-M3 | verified | Our own gutter is on every line (D§8.5). Reply quotes get `↪` and markdown block quotes get `│`. Local rows are marked. `Block` leaves `␛` where a sequence was removed, and the `v` view shows placeholders. |
| S-M4 | verified | `sanitize.URL` rejects userinfo, converts the host with `idna.Lookup.ToASCII`, and re-serializes. The shown string is the opened or copied string, never cut in `o`. The ASCII host gets its own line. Sign-in warns on a host mismatch. |
| S-M5 | verified | A separate `token.lock` is held across read → `auth` → result → save, with a 30 s wait. Ephemeral sessions are not persisted unless `--save` (decision 5). Replacing a different `user_id` asks first. One file per address. |
| S-M6 | verified | Our own `HTTPClient.CheckRedirect` refuses redirects. `--insecure` allows cleartext only. `ws://` and `wss://` are separate keys, so a `wss` token never goes over `ws`. |
| S-M7 | verified | One helper rewrites `*url.Error` to the origin. Redaction runs by key at any depth. Every `url` is cut to its origin, A.4 `token=` is redacted, and `ext` is replaced by its key names. Lines are ASCII-escaped. The log rotates at 10 MiB. |
| S-M8 | verified | `--room` is required, or an interactive prompt asks. The title is the command's base name. `write_url` must be on the server's origin with no redirects (D3 interim; `--write-origin` adds one origin). The fence is longer than any backtick run. Stdin is `/dev/null`. |
| S-M9 | **partly** | D§4.6 caps counts, not bytes. 50 000 kept users × a 64 KiB `ext` each is about 3.2 GiB. 5 000 messages per room are bounded only by the server's message size. The number of rooms per server is unbounded. See V6. Append text (256 KiB, tail-only re-parse) is fixed. |
| S-M10 | verified | `y` copies the text as drawn, never undrawn text such as reference definitions, titles, or removed payloads. A multi-line copy asks first. |
| S-M11 | verified | The claim in D§2 is narrowed. D§9.1 lists each path into an input with its `sanitize` call. Outgoing text has bidi controls removed (decision 6). One inconsistency: V3. |
| S-L1 | verified | A wrong or missing `state` gets 400 and the listener keeps going. Other paths get 404. `error` is honored only with our `state`. A failed bind aborts. `no-store` and `no-referrer` are set. |
| S-L2 | verified | `iss`, when present, is compared with the issuer or server origin. A mismatch redeems nothing. |
| S-L3 | verified | Finishing uses a bare connection, never a `client.Session`. The only exception is `--register`, which §4.10.1 requires. |
| S-L4 | verified | The sign-in query is re-encoded with `url.Values.Encode()`. Browsers start through `exec.Command` with the URL as one argument and no shell. |
| S-L5 | **partly** | `Lstat` ownership and mode checks, `O_NOFOLLOW`, `CreateTemp`, and log rotation are fixed. The reason for declining `RLIMIT_CORE=0` holds only for `pipe`: `login`, `tail`, and the UI have no child to protect. On Linux, `prctl(PR_SET_DUMPABLE, 0)` blocks core dumps and same-UID `ptrace`/`/proc/pid/mem`, and `execve` resets it, so `pipe`'s child is unaffected. The config directory is not under the ownership rule (V7). |
| S-L6 | verified | D§9.8: ping 5 s–10 min, `retry_after` 1 s–1 h, typing ≤ 30 s, mute expiry for display only. |
| S-L7 | verified | One notification per room per 10 s, coalesced, and one bell per second overall. `;`, `<`, and `&` are removed. The sanitized text cannot end the OSC early. |
| S-L8 | verified | Four combining marks per cluster, U+25CC before a leading mark, and exact cell padding from our own width table. |
| S-L9 | verified | Keys are form-decoded and the first value wins. A `token` link from content is never used. An unknown `server` asks first and is never opened as a page. |
| S-L10 | verified | The help text says the keychain is not stronger. The keychain is opt-in. |
| S-L11 | verified | No-op handlers for OSC 0–2, 4, 7, 10–12, 104, 110–112. `Title`, `IconName`, and `cwd` are never read. The border is ours. Checked: `x/vt` registers only 0, 1, 2, 7, 8, 10–12, and 110–112 by default (`handlers.go:303`), so the list covers every default handler that has a side effect. |
| S-L12 | verified | Loopback is decided with `netip` on IP literals, plus exact `localhost` and `*.localhost`, which the client dials to loopback itself. |
| §5 list | verified | §5.3 → S-M1/S-M2. §5.4 → S-L9. §5.6 → S-H1/S-M9 (both partly, above). §4.12.4 → S-L3. |

### S-H1 measurements (`x/vt` v0.1.1, 80×40)

| Input | Result |
|---|---|
| New emulator | 4.78 MiB heap (the 4 MiB parser buffer is allocated eagerly by `SetDataSize`). |
| 12 000 colored lines, `SetScrollbackSize(500)` | 6.43 MiB (the review measured 100 MB at the default 10 000 lines). |
| 4 MiB of distinct 8 000-byte OSC 8 links | 8.9 MiB. Link strings are shared between cells, so memory follows the input size. |
| `ESC[65535b` | 1.43 ms (about 21.9 ns per repeat). |
| `ESC[99999999b` (one 11-byte sequence) | **2.16 s.** The parameter is **not** capped at 65 535. |
| `0x9B 65535 b` (8-bit CSI) × 1000 | 1.42 s, the same as the 7-bit form. Raw C1 introducers are live. |
| `U+009B` encoded in UTF-8 × 1000 | 0.2 ms. It is printed, not executed. |
| `ESC[99999999` with ECH `X`, CHT `I`, CBT `Z` | 123–154 ms each. ICH, IL, DL, DCH, SU, SD, cursor moves, CUP, and DECSTBM stay under 0.1 ms: the emulator clamps those itself. The clamp list in D§9.4 covers every handler that loops on its count. |
| Clamped worst cases, per byte | REP 80: 0.35 µs. **`ESC[2J`: 1.95 µs** (each one pushes the screen into scrollback). `ESC[3J`: 1.38 µs. Others: under 0.4 µs. |

So with the clamps, the work per byte is bounded at about 2 µs. A 1 MiB
`output` made of `ESC[2J` uses the whole 2 s budget, which is acceptable,
because it only hurts that embed.

## New issues

### V1 (medium, fix in D§9.4 and D§10.2 before M4): the pre-filter as specified can be bypassed

- **Wrong bound.** D§10.2 says "count parameters up to 65 535". `x/ansi`
  v0.11.7 accumulates digits in an `int` with no cap (`parser.go:310`). It
  then masks the value to 31 bits (`ParamMask`). REP with `2147483646` is
  about 2.1 × 10⁹ prints, or **about 45 s for one 14-byte sequence**
  (extrapolated from the measured 2.16 s per 10⁸). The time budget is
  checked between `Write` calls, so it cannot stop this. The pre-filter is
  the only bound, not a second line of defence.
- **8-bit introducers.** The parser enters CSI, OSC, DCS, APC, PM, and SOS
  on raw `0x9B`, `0x9D`, `0x90`, `0x9F`, `0x9E`, and `0x98` "from anywhere"
  (`transition_table.go:95-110`). It does this only when the byte is not
  inside a UTF-8 sequence. `GET url` delivers raw bytes, so a filter that
  matches only `ESC [` is bypassed (measured above).
- **Desynchronization.** A hand-written "stateless-per-sequence scanner"
  that disagrees with `x/ansi` on any of these lets a sequence through
  unclamped:
  - the UTF-8 collect state;
  - CAN/SUB aborts;
  - ESC inside strings;
  - which C0 bytes execute inside a CSI;
  - colon sub-parameters;
  - leading zeros;
  - more than 32 parameters.
- **Required in the text:**
  - Track state with an `x/ansi` `Parser` instance of the same version. Its
    API is public, and `SetDataSize(8192)` is reachable there.
  - Buffer each CSI until its final byte. Saturate digit accumulation, and
    re-emit the sequence with the counts clamped.
  - When a string is cut at 8 KiB, still pass its terminator (ST, BEL,
    `0x9C`, CAN/SUB).
  - Treat 7-bit and 8-bit introducers alike.
  - Add a differential fuzz test. After every byte, the filter's state must
    equal a reference `x/ansi` parser's state. For inputs whose counts fit
    the screen, the screen with the filter must equal the screen without it.
  - Feed the emulator in chunks of at most 4 KiB, so the budget is checked
    at least every ~8 ms.
- Add `ESC[2147483646b`, `\x9b99999999b`, and a 10 000-digit parameter to the
  M4 S-H1 tests.

### V2 (low): re-render churn

- Each LRU eviction re-renders a terminal embed, and so does each scroll back
  into view. With V1 fixed, each render can still cost the full 2 s.
- **Fix:**
  - Cache the "too complex" result for each `embed_id` and content version.
  - Render only embeds that are in view.
  - Cancel queued renders for embeds that leave the view.

### V3 (low): confusable `user_id`s, and completion that changes an ID

- Decision 8 relies on `@user_id` being unforgeable. But A.3 and §5.3 let
  users *choose* IDs. `аlice` (Cyrillic) and `alice` are distinct byte
  strings that look the same in a chip. The collision key in D§4.3 compares
  names with names, and names with IDs, but not IDs with IDs.
- Completion runs the inserted `user_id` through `sanitize.Ident` (D§9.1).
  D§8.8 says `sanitize.Line`, which is inconsistent. If the server ID
  contains default-ignorables (`ali​ce`), `Ident` turns it into
  `alice`. The `@alice` token then matches a *different* room member, and
  the mention goes to the wrong person.
- **Fix:**
  - Apply the collision key to IDs too, and mark chips that collide.
  - Insert an ID only when it equals its sanitized form. Otherwise refuse
    it, with a notice.
  - Pick one function for completion in D§8.8 and D§9.1.

### V4 (low): other secret paths into the `pipe` child

- `pipe --token X -- cmd` puts the token in the parent's argv. A child that
  runs `ps auxww` or reads `/proc/$PPID/cmdline` posts it into the room.
  Other local users can see it too.
- **Fix:**
  - Make `pipe` refuse `--token`. Allow `--token-stdin`, `$APRON_TOKEN`
    (stripped), or the store.
  - Say in D§9.7 that the child gets only fds 0–2. Go's `os/exec` and
    `creack/pty` open everything with `O_CLOEXEC`: the WebSocket, `token.lock`,
    `debug.log`, and the PTY master. Add a test that lists `/proc/self/fd` in
    the child.
- The same-UID child can still read `account.json`. That is inherent and
  acceptable for the user's own command. Note it.

### V5 (low): CLI output is outside the `Safe` type

- `login` (also when run through `tea.Exec` from the UI), `tail`, `pipe`,
  and `logout` print `title`, `labels`, `welcome`, room titles, and server
  errors from `cmd`. D§2 enforces `Safe` only for `render` and `ui`.
- **Fix:**
  - Route all `cmd` output through one printer that takes `Safe`.
  - In D§7.3, state that the printed and copied sign-in URL is the
    `sanitize.URL` serialization.
- In the raw-mode paste prompt, echo only printable ASCII.

### V6 (low): byte budgets for the store (completes S-M9)

- Add a total byte budget for records and kept users (for example 256 MiB)
  that drives eviction.
- Cap the rooms kept per server.

### V7 (low): config and OSC 52 notes

- `~/.config/apron-tui` (`config.toml` and `servers.toml`) is not under the
  `Lstat` ownership and mode rule. Apply the rule there too, or at least
  refuse group- or world-writable files.
- **OSC 52, the client's own copy (decision 7): no problem found.** Every
  payload is server text that was already sanitized, or the `sanitize.URL`
  string. It is written only on `y`, on `o` followed by Enter, or during a
  sign-in that the user started. Base64 encoding means the payload cannot end
  the sequence.
  - State the encoding and a size cap (for example 100 KiB) in `notify`.
  - Note for the user: Go's URL serialization keeps `$()` and backticks
    unescaped in the path, query, and fragment (verified). A copied
    `https://e.example/$(id)` pasted into a shell runs the substitution. This
    is the usual risk of pasting a URL, not specific to this client. The
    `o` view could warn on shell-active characters.
- **Other new surface: no problem found.**
  - **Mode stack:** every confirm is local and user-initiated.
  - **Mouse capture:** it never opens links, and `v` turns it off.
  - **In-UI sign-in:** it uses the bare `login` code, so S-L3 holds.
  - **New flags:** `--insecure` allows cleartext only. `--write-origin` and
    `--callback-port` are fixed by the user. `notify_passthrough` wraps text
    that has no ESC.

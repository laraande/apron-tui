# apron-tui plan

What is done, what is being built now, and what comes next, measured against
`docs/DESIGN.md` §12. The documents divide the work like this:

- `docs/DESIGN.md` §12 says what "done" means: the acceptance criteria.
- This file says who does it, when, and the status of each criterion.
- `NOTES.md` holds the spec questions. `docs/BACKLOG.md` holds the work
  outside the milestones: bugs, requests, and what comes after M7.
- `CLAUDE.md` holds the rules for doing the work.

**Keeping it current.** Before an increment that is built in slices starts,
its agreed slice list goes into "Now". Each slice PR updates its own row and
the "Design coverage" lines of the criteria it closes. When the last slice
merges, the increment moves to "Done", its slice table under a
`### <increment>: ...` heading there with its cells as they were, and the
next one is sliced; no merged PR can do that for itself, so the next slice's
start does (slice-brief, step 4). A session
that starts a slice sets its status to `in progress (<branch>)` first, so
other sessions and agents can see that it is taken; the same commit sets
every merged slice's row still `in review` to `done` (a merged PR cannot
set its own row; `python3 -I -B .claude/scripts/maintain.py plan` lists
such rows, finished increments not moved yet, and coverage lines a merged
slice left open, and `/maintain` shows them). A criterion
that moves to another slice is moved, never dropped, and "Changes" records it.

Criterion tags: `(M2.2c)` = planned for that slice; `#31` = closed by that PR;
"done (reconstructed)" = the PR did not record it, and the named tests show
it; "open" = no evidence yet.

## How increments are built

Each slice is one PR. A slice may start with an interactive mockup that
can be shared for feedback; code starts once the mockup is agreed. A
mockup is an HTML page in `docs/mockups/`; the Pages
workflow (`.github/workflows/pages.yml`) publishes it on GitHub Pages and
comments a preview link on the pull request, so reviewers open it in a
browser. The site (https://laraande.github.io/apron-tui/) opens on the
project journal, built by `tools/pages-index` from GitHub's pull requests
and workflow runs and the notes in `docs/journal`; its plan page is built
from this file: keep the tables' shape (a test reads them), put the slice
table of the increment being built under `## Now: <increment>` (and a done
increment's under its `### <increment>: ...` heading in Done), name a
mockup `m<increment><slice>-<words>.html` so it is linked from its row (a
sub-slice with a row of its own, `**d4**`, takes its own mockups,
`m2.2d4-...`), and write the increment of work that was not in the plan in
parentheses, `(fix)` or `(M1.3e follow-up)`. Every mockup, merged work's
included, is listed at `/mockups/`; `index.html` there is that list, and
the Pages workflow refuses a mockup by that name. Hand checks in every
slice: rex (macOS app) (and Ghostty through M2.3; after M5 again, BACKLOG
"Ghostty compatibility");
Terminal.app and the phone once, at the end of each increment. LXTerminal
on the Pi was checked for the slices that change what is drawn until
M2.3; the user deferred it indefinitely on 2026-12-15 (BACKLOG
"LXTerminal compatibility").

### Slice status

A slice's Status starts with its state (`done`, `in review`, `in
progress`, `next`, `planned`, `open` or `deferred`), then `; ` and any
detail (`in progress (<branch>)` keeps its note): the Pages journal
shows the state alone, and a slice in parts (a1, a2) keeps the parts'
states in the detail. The detail is short: the brief's path and the
criteria the slice closes by id (`in review; brief
docs/briefs/M2.4d.md; closes [UX-23], item 29, item 30`, the path in a
code span), and at most a few words more (its mockup, a part's PR, a
check still open), with what was built in the brief and what was
checked in the PR. The plan page shows the detail as a list, one line
per `; ` part, with the brief linked. The pages-index tests fail on a
Status that starts otherwise, or that runs past 200 characters.

### Two lanes

Slices are built in two lanes side by side, with at most one slice in
progress in each, and no third lane (the user, 2026-12-30, after the trial
below). The next slice of a lane starts once the one before it there is
merged. This order, not the tables', is the build order:

- **Files:** M4.2a2, M4.2a4, M4.2a6, M4.2a7, M4.2a3, M4.2a8, M4.2a9, M4.2b1,
  M4.2b4, M4.2b2, M4.2b3, M4.2b5.
  Then, in the same lane (the user, 2026-12-31), **Notifications**:
  M4.5a, M4.5b, M4.5c. Then, in the same lane (the user, 2027-01-01),
  **Append embeds**: M4.6a, M4.6b, M4.6c, M4.6d.
- **Members and release:** M4.1c, M4.1d1, M4.1d2, M4.2a5.
  Then, in the same lane, **Pictures:** M4.3a, M4.3a2, M4.3b.
  Then, in the same lane (the user, 2026-12-31), **Member list**, the lane's
  next work: M4.4a1, M4.4a4, M4.4a5, M4.4a3, M4.4a6, M4.4a2, M4.4a8,
  M4.4a7, M4.4b1, M4.4b2, M4.4c.
  Then **First release**: the release workflow with the first release
  candidate, and on in the order that "Next" gives at "The first release".
  The candidate waits for notifications too, in the other lane.

M4.3a needs nothing from M4.2b and is built beside it. M4.3b is never in
progress at the same time as the part of M4.2b that puts several files on
screen, or as M4.2b while it is one slice: both change the rows in the
message pane. A slice that is split puts its new part in its lane too, right
after the first, unless the user deals it to the other one. A session works
in one lane only, and bugs still come before the next slice of either
(MAINTAINING.md, "Scheduling").

When a lane starts its last slice, its session asks the user what follows it
there, so that the lane doesn't stand empty.

The trial, 2026-12-29 to 30: 15 slices in 31.5 hours (those merged above, and
M4.1e4, M4.1e3, M4.1b and M4.2a1 in the first two lanes), against the 14
before them unless it says otherwise.

- Slices merged per 10 hours with the user around: 6.1, against 3.6 for the
  43 slices of 2026-12-18 to 24, a longer and steadier time than the days
  just before (4.9, then 2.9).
- Draft to merge, long breaks left out: a median of 132 minutes, against 174.
- Tokens per slice: a median of 53 million, against 51.
- Conflicts: 8 of 15 pull requests, against 4 of 14, all solved by hand. In 7
  the other lane was a cause, always in this file, and once in code that is
  not a test.
- The second lane stood empty twice, for 9.4 hours in all by the evening of
  2026-12-30: each time its last slice was merged and the next was not dealt.

The checks and the build runs also got faster in those days, so the lanes
are not the only cause.

The site's front page draws the lanes from the lists above; a test reads
them. A lane's list starts `- **<name>:**` and ends at a blank line or the
next list item. It names each slice by its full id, once, and work that is not
sliced yet in bold; once sliced, the ids follow the bold name. An id
mentioned for any other reason goes in parentheses, which the page leaves
out. A slice whose row is `done` is done. For any other, GitHub's pull
requests go before its row: a slice is being built while one that is open,
and not from a fork, has its id at the end of its title (or the id of a part
of it that has no row), and a row still `in review` whose pull requests are
all merged is done.

M4.4's rows are under a "Planned" heading, with their Status kept there, while
M4.6's are under "Now": the site's plan page shows one increment's slices, and
its tech tree says that M4.6 is built first, since neither knows the lanes:
this section holds.

## Increments

Each increment is one PR (or several, when split), leaves `main` working,
and adds something the user can run or check.

| Inc | Scope | What the user can try | Status |
|---|---|---|---|
| **M0.1** | `internal/proto`: envelope codec, string ids, unknown keys/methods ignored, request/response matcher, dispatch | CI; every PROTOCOL.md example and `protocol/tests/fixtures/wire` decodes | done |
| **M0.2** | `internal/sanitize` (Line, Block, Ident, URL) + fuzz targets | `go test -run='^$' -fuzz='^FuzzLine$' -fuzztime=30s ./internal/sanitize` (one target at a time) | done |
| **M0.3** | `internal/store`: replay rule, page validation (N24), coverage segments (I1), `Trim` | CI; `history.json` + replay fixtures pass; `go test -run='^$' -fuzz='^FuzzApplyHistory$' -fuzztime=30s ./internal/store` | done |
| **M0.4** | `internal/store`: display modes (direct, loading, covered, failed) and local rows | CI; display-mode tests from DESIGN §12 M0 | done |
| **M0.5** | `internal/store`: byte accounting and eviction (DESIGN §4.6) | CI; I1 holds after eviction | done |
| **M1.1** | `internal/testutil/fakeserver`; `config` (`servers.toml`); client connect → `server` frame → `guest` auth → ping; live `apron-tui tail --guest <addr> [#room]`; `--debug` log with redaction | **`tail` on the public demo as a guest** | done |
| **M1.2** | `internal/auth` token store (file 0600, lock); token auth; `--token` / `--token-stdin` / `--save`; `logout` | `tail` on the demo with a token from `/invite-device`; `logout` | done |
| **M1.3** | Passkey `login` (paste-first + loopback, `--register`), conformance adapter, `apron-tui keys` | **`login` on apron-go/10 with your passkey from the phone/Mac**, then `tail`; `keys` on phone and Mac | done |
| **M2.1** | Headless reconnect with backoff + per-room recovery + persisted checkpoint (I2–I4, B1/B2); `tail --resume` | With a token: drop wifi / restart `tail --resume`; no lost or doubled messages | done |
| **M2.2** | `internal/render` (markdown, goldens) + TUI read-only: welcome screen, sidebar, message pane, unread marks — sliced | Run `apron-tui` in rex and watch rooms | done |
| **M2.3** | Input + send + outbox states (pending/failed/retry), paste handling, in-UI sign-in, and asking before an insecure connection (N79) — sliced | Chat for real | done |
| **M2.4** | History paging, gap rows, read cursors, reconnect states in the status bar, the server panel and log (DESIGN §8.13), view overlay (with who reacted, agreed on the M2.2d mockup), mouse (D2; with taps on reactions, the reply quote, and the newer row, DESIGN §8.1; the `(edited)` tap waits for the earlier versions in docs/BACKLOG.md), authors shown from the kept user object (spec 3.3.1, NOTES N86), the server's notice log for room-less notices (N89), a pane scrolled back stays where it is past the memory limits, the middle dropped as a gap (N92 target) — sliced | Scroll back; drop the connection; tap on the phone | done |
| **M2.5** | Tooling, alongside the M2 review and the first M3 PRs (it holds neither back): the docs describe how work is done now (`docs/PROCESS.md`); the parked slice-build chain's machinery removed; the gaps it left closed; a thin workflow from a brief to an open PR (`docs/TOOLING.md`, "Now") — sliced | One real backlog bug goes from its fix brief to an open PR in a single run | done |
| **M3.1** | After the M2 review (done, #361). One PR per slice, checkpoints first: checkpoints (saved, not resumed); commands and completion; rooms not joined, `/join` and `/leave` — sliced | Each feature as it lands | done |
| **M3.2** | Room management: `/create`, `/create-private`, `/rename`, `/topic`, `/invite`, `/remove` (DESIGN §8.15) — sliced | `/create` a room and rename it | done |
| **M3.3** | Mentions: `@` completion and `body.mentions` — sliced | Mention someone; their client counts it | done |
| **M3.4** | Replies: `r`, the reply bar, long messages folded — sliced | Reply to a message | done |
| **M3.5** | Edit and delete, moving a message — sliced | Edit and delete your message | done |
| **M3.6** | Reactions: the `+` picker — sliced | React to a message | done |
| **M3.7** | Threads: `t`, `/thread` — sliced | Start a thread and post in it | done |
| **M3.8** | Read cursor sync through `activity` — sliced | Read on the web; the count clears here | done |
| **M3.9** | Presence: idle status and typing — sliced | Others see you idle and typing | done |
| **M3.10** | Copy and links: `y`, the `o` view, `L`, `/log` — sliced | Copy a message link | done |
| **M3.11** | The window title's unread count — sliced | `apron-tui (3)` in the tab | done |
| **M3.12** | File cards and image previews: `p` draws the server's preview under the card — sliced; built after M3.10, but for M3.12a and b, which come before M3.10l, and c1 to c3, built beside M3.10l and before M3.10m (the user, 2026-12-26) | See a shared picture in the message pane | done |
| **M4.1** | Editing the input: word keys, `Home` and `End`; lines broken between words, `Up` and `Down` by the rows on screen; undo, and the text in your editor — sliced | Fix a word in the middle of a long message without retyping it | done |
| **M4.2** | Sending files: `/upload`, then a picture dropped or pasted into the terminal — sliced | Drop a screenshot on the terminal, type a caption, press `Enter` | done |
| **M4.3** | Pictures without a key: shared pictures downloaded, or shown in the room, by themselves; a setting, off by default — sliced | Turn it on, and a picture a friend shares shows in the room by itself | done |
| **M4.4** | The member list, with status and roles, and a room's topic: `/topic` shows it, and so does joining — sliced | `/members` shows who is in the room and who is around | in progress |
| **M4.5** | Notifications on the desktop: a banner that says who wrote, where and why, while you are away from apron-tui; a setting, off by default — sliced | Turn it on, go to another app, and a mention shows as a banner | done |
| **M4.6** | Text that grows while it is written, such as a bot's answer (append embeds), and a card for every other embed that is not a file, `actions` among them — sliced | A bot's answer grows in the room as it is written | in progress |
| **M4.x** | VT pre-filter + terminal embeds — sliced | Each feature as it lands | next |
| **M5** | `pipe`; `send`; `login --qr`; the server panel's row for the server's section of `config.toml` (DESIGN §8.13, moved from M2.4e3), with `write_origins`, its first key, for `pipe`, `send` and `/upload` (the last moved from M4.2a3, the user, 2026-12-30; a server reached by `ws://` from another machine takes no file, also with an `https` origin listed) | Stream a command into a room; post a message or a file from a script | next |
| **M6** | Hostile server: a load mode for the test server that runs against the real binary (16 MiB records, many room ids, capabilities switched on and off, long command names), and every DESIGN §9.10 row closed (see Next) — sliced | Point `apron-tui` at the load server; keys stay quick and memory stays inside the DESIGN §4.6 budgets | next |
| **M7** | Pi performance and compatibility: M5's owed Pi checks moved here, and the time budgets measured on the Pi 5 in rex, driven by M6's load mode (see Next) — sliced | Run the load scenarios on the Pi; each budget's number is in its PR | next |

After M7: the items in `docs/BACKLOG.md`, then distribution (Homebrew, apt).

## Done

### M0: `proto`, `store`, `sanitize`

| PR | Inc | What landed | §12 criteria closed |
|---|---|---|---|
| #5 | M0.1 | `internal/proto`: envelope codec (`encoding/json/v2`), string ids, request/response matcher, dispatch; the import-rule archtest | M0 "Every PROTOCOL.md example decodes…"; "No Charm import outside…" |
| #6 | M0.2 | `internal/sanitize` (`Line`, `Block`, `Ident`, `URL`) with fuzz targets | Sanitizer table and fuzz [decision 6, S-M2, V-S-3, S-M3, S-L8] (look-alike marking → M3); `sanitize.URL` [S-M4] |
| #7 | M0.3 | `internal/store`: replay rule, embedded `reply_to`, reaction totals, `ValidatePage` by direction, floor F, coverage segments, `Trim` | Replay fixtures + property; `history.json` (retained part); segment property [P-M1, S-M9]; `ValidatePage` [P-m2, V-P-2]; reaction order [P-n3]; room record without `log_id` [N2] |
| #8 | M0.4 | Display modes (direct, loading, covered, failed) and local rows | Display modes [V-P-1]; message 700 shown, moved message shown [P-M1] |
| #10 | M0.5 | Byte accounting per server and eviction (DESIGN §4.6) | Byte accounting and eviction, I1 after [S-M9, V-S-6] |

### M1: sign-in, `tail`, `logout`, `login`, `keys`

| PR | Inc | What landed | §12 criteria closed |
|---|---|---|---|
| #11 | M1.1a | Address normalization, `config`, `out`, debug log with redaction, `persist` file rules, Linux hardening | [V-S-7]; [S-L5] dumpable and file rules; [S-L12]; [S-M7] debug log (GET/PUT error part → M4); [V-S-5] "only through `out`" |
| #12 | M1.1b | `internal/client`: connect, guest sign-in, ping; `fakeserver` | Dial rules, redirect refused [S-M6, S-L12]; ping and `retry_after` clamps [S-L6]; no guest offered → no `auth` [V-P-9]; `room_list` timeout closes [V-P-9]; fakeserver without `rooms` |
| #13 | M1.1c | `apron-tui tail --guest` | [UX-27] line format and `--json`; [V-S-5] `tail` half; [V-S-7] checked on every `tail` |
| #14 | M1.2a | Account and token store, token sign-in | [S-L5] files; [S-M5] concurrent rotation; ephemeral writes nothing; [P-M5, D1] guest signs in again; [V-P-9] token half |
| #15 | M1.2b | `tail` with tokens and a stored account; `logout` | [S-M5, decision 5] `--token` leaves the store byte-identical, `--save` changes it; [UX-1, decision 10] `logout` half |
| #18 | M1.3a | OAuth/PKCE pieces: paste parser, listener, attempt URL | [UX-2, V-UX-2] parser; [S-L1]; [S-L2]; [S-L4]; [S-M4] URL half; [decision 11] URL half |
| #19 | M1.3b1 | Building blocks for passkey `login` | none (parts only) |
| #20 | M1.3b2 | `apron-tui login` with a passkey | [S-L3]; [S-M4] host warning; [S-M5] asks before replacing; [S-M7] for `login`; [UX-1] `login` adds the server; [UX-2] sign-in text; [V-UX-1]; [V-UX-2]; [V-S-5] `login` half |
| #21 | M1.3c | `login --guest`, `--token`, `--register`, the scheme question; MIT license | [P-m6] login schemes; [V-UX-11] stand-alone; [P-M5, D1] `login` part |
| #22 | M1.3d | Sign-in conformance adapter | "`conform_client.py` passes as listed in D§11" |
| #23 | M1.3e | `apron-tui keys` | [UX-3, V-UX-3] `keys` prints events and the Return byte; Mac by-hand items |
| #24 | (M1.3e follow-up) | `keys --record`, recordings replayed in CI, `docs/TERMINALS.md` | [UX-3] `--record` criterion (added to §12 here) |
| #25 | (fix) | `login --register` signs in with a passkey first (N59); no false "new token" | N59 criterion (`TestN59_*`); N11/N49 ephemeral no warning (`TestN49_EphemeralSameTokenNoWarning`) |

### M2.1: reconnect, recovery, `tail --resume`

| PR | Slice | What landed | §12 criteria closed |
|---|---|---|---|
| #28 | (fix, ahead of M2.1) | Close code and error in `tail` and the debug log | none |
| #29 | M2.1a | Reconnect with backoff | Conformance `token.shape.latest` without the note; [V-P-9] backoff after the room-list timeout; [V-P-1] no-history part across a reconnect |
| #31 | M2.1b | Per-room recovery in one process | [P-B1]; [P-B2]; §6.6 rows and session fixtures minus §6.8 [P-m1]; `reconnect-history` [V-P-10]; [V-P-1] client part; [V-P-2]; [V-P-7]; [P-m3] history timeout/error; [P-m9] |
| #33 | M2.1c | `tail --resume`, persisted checkpoints | "`tail --resume` across a restart prints each message once"; [P-B1] checkpoint part |
| #34 | M2.1d2 | Recovery limits: buffer overflow, page halving, page cap, eviction | [V-P-4]; [P-m8] page halving; I2c page cap (gap row → M2.4) |
| #35 | M2.1d1 | Later `server` frames, identity changes, account removal, history without `rooms` | [P-M3]; [V-P-3]; [P-M4] (failed outbox → M2.3); [N71] own account (other account → M2.2e); "works without `rooms`", history case |

### M2.2: the read-only UI

Done 2026-12-08 (the user's decision), with every slice merged except h4
(writing `config.toml` from the screen), which is deferred to
docs/BACKLOG.md ("Change settings on the Preferences screen (the user
decides)"). The hand checks still owed from M2.2 wait for M5 (Next).

| PR | Slice | What landed | §12 criteria closed |
|---|---|---|---|
| #40 | M2.2a | `internal/render`: markdown and message bodies as styled lines, gutter, reply marker, links as `text <url>`, `NO_COLOR` and ASCII mode | Markdown goldens with gutter and reply marker [S-M3] |
| #47 | M2.2b | The shell and welcome screen: the four layouts and "terminal too small", status bar, mode stack, badge and the `Esc` rule, binding table | [UX-7] layout (the growing input → M2.3); [UX-1] welcome shown (Enter runs the sign-in → M2.3); [UX-4] mode stack and `Esc` rule; [UX-3, decision 9] binding table test, and the table against the recording script (`i` assumed); by hand: a 60-column split |
| #51 | (M2.2b follow-up) | Servers named as the web client does | none |
| #55 | M2.2g | The help overlay: only the keys that work, grouped, with a filter | [UX-4] help golden; [UX-N-c] filter and the works mark, hidden keys left out rather than greyed (hiding by server capability → M3.x edit/delete); [UX-11] `?` only in selection (`/keys` → M3.x commands) |
| #56 | (fix) | One width table for the layout and the renderer, before the sidebar shows room names | `FuzzShellView` measures every row as the renderer does, in both modes |
| #57 | M2.2c | Sidebar and switcher | `Ctrl+K` switches among joined rooms; [UX-19] `…` counts; [V-UX-14] `Ctrl+C` quits and `Ctrl+K` closes the switcher (the outbox question and `Up` reaching pending rows → M2.3); [UX-4] switcher golden; works without `rooms` (UI) |
| #60 | M2.2d2 | The message pane | [S-M11] hostile data in what the UI draws (input paths → M2.3) |
| #61 | M2.2d1 | The watched room's view (`Session.Watch`, `RoomView`) and the parts of a message row | none of its own |
| #62 | (fix) | An untitled private room is named after its people (N85) | none |
| #64 | (fix, M2.2d) | The pane loads a thread when it opens it | none |
| #66 | M2.2d3 | Selection mode in the message pane | [UX-4] selection golden |
| #67 | M2.2d4 | The sidebar cursor | none (a new feature) |
| #68 | M2.2e | The pane's state rows; the server's warnings; server errors that reply to no request (N93) | [V-P-1] pane part and `R`; [UX-19] loading rows; [P-m3, UX-10] retry notice and `R`; [N71, N74] other account; [D1] UI part; works without `history` (UI); the memory-limit row also for a room trimmed while the pane is at the bottom; version and token warnings in the UI; server errors without a request shown, not dropped |
| #70 | M2.2f1 | Unread marks, the attended rule, and the new messages divider | [UX-25] unread `●` from the local cursor; [UX-6, V-UX-6] focus and idle rule (no `read_message_id` sent until M3.x); [V-UX-5] divider in view; by hand: phone app in the background does not mark read |
| #71 | (fix, M2.2f1) | A room joined while running counts as unread | none |
| #72 | M2.2f2 | The bell, with `notify` and `notify_about` in config.toml | The bell of [UX-25] (mentions, replies, private rooms) and of [UX-6, V-UX-6], with the rate rule (the full UI test of 1 000 mentions stays in M4's [S-L7]) and `notify = []`; a live edit that mentions you rings (N99); `notify_about`; honoring pause, `dnd` and mutes (part of M4's [S-L7]) |
| #73 | M2.2f3 | `state.json` and the last run's room, with the divider where you read to | The last run's room (`active_room`, DESIGN §8.4), recovered first; the saved `R` placing the divider after a restart (not the counts, N96) |
| #80 | M2.2f4 | Unread in the terminal's program status (OSC 7501) | none (a new feature) |
| #88 | M2.2h1 | Read-only Preferences overlay | none (a new feature) |
| #90 | M2.2h2 | Reload and edit config.toml from Preferences | none (a new feature) |
| #94 | (fix, M2.2g) | The help filter is labelled while it is typed | none |
| #96 | M2.2h3 | Pause notifications and mute rooms | The setting side of the mutes of M4's [S-L7] |
| #97 | M2.2h6 | A starter config.toml, and `apron-tui config init` | none (a new feature) |
| #100 | M2.2h5 | Your status | none (a new feature) |

Hand checks in every slice were in rex (macOS app) and Ghostty. Still
owed, moved to M5 (Next) on 2026-12-15 (the user), the LXTerminal part
then deferred indefinitely (BACKLOG "LXTerminal compatibility"): LXTerminal
on the Pi for slices a, b and d, which the slice list planned (#40 lists it as
planned, #60 says "Not done: the Pi", #66 leaves it unticked; #47 has no
record), with the Pi timing of view builds #60 owes and the width-table
stand-ins #56 left unchecked there; and Terminal.app and the phone,
planned once at the end of M2.2, not done.

The agreed slice list (agreed 2026-12-03), kept as it stood when M2.2 was
done. Every slice had an interactive mockup except the width-table fix:
`docs/mockups/m2.2a-render.html`, `m2.2b-shell`, `m2.2c-sidebar`,
`m2.2d-pane` (d1–d3), `m2.2d4-sidebar-cursor`, `m2.2e-pane-states`,
`m2.2f-unread` (f1–f3), `m2.2f4-program-status`, `m2.2g-help`, and
`m2.2h1-preferences`, `m2.2h2-reload`, `m2.2h3-mute`, `m2.2h5-status`,
`m2.2h6-config`.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** render | `internal/render`: markdown → styled lines, gutter, reply marker, links as `text <url>`, `NO_COLOR` and ASCII mode | Markdown goldens with gutter and reply marker [S-M3] | done | #40 |
| **b** welcome + shell | `apron-tui` with no command opens the UI; welcome screen on first run; the four layouts of D§8.1 and "terminal too small"; status bar; mode stack, badge and the `Esc` rule; binding table | [UX-7] layout (the growing input → M2.3); [UX-1] welcome shown (Enter runs the sign-in → M2.3); [UX-4] mode stack and `Esc` rule; [UX-3, decision 9] binding table test, and the table against the recording script; by hand: a 60-column split | done | #47, #51 |
| **g** help | The help overlay, done before c: `?` in selection mode and `F1` open it; it lists only the keys that work now, grouped by where they work, with a filter (`/`); each binding-table entry gets a "works" mark, set by the slice that wires it up, and keys the server does not support are hidden; later slices add their keys to it | [UX-4] help golden; [UX-N-c] filter and the works mark, with hidden keys left out rather than greyed (DESIGN §8.3, changed 2026-12-03; hiding by server capability → M3.x edit/delete, the first gated key); [UX-11] `?` only in selection (`/keys` → M3.x commands) | done | #55 |
| **(fix)** width table | Before c puts room names in the sidebar (from docs/BACKLOG.md): the layout measures with the renderer's width table, and without Unicode mode 2027 the view draws same-width stand-ins for the clusters a terminal measures by code point (DESIGN §9.1) | `FuzzShellView` measures every row as the renderer does, in both modes | done | #56 |
| **c** sidebar + switcher | Rooms grouped by server, threads nested, `🔒`, numbers 1–9, `Ctrl+N`/`Ctrl+P`, `Ctrl+K` among joined rooms, `…` counts; rooms learned from messages without `rooms`. Agreed on the mockup (2026-12-04): rooms alphabetical, threads indented with `↳`, the switcher a box near the top, numbers on the first nine rows, `Esc` closes the switcher at once, the empty switcher starts on the previous room | `Ctrl+K` switches among joined rooms; [UX-19] `…` counts; [V-UX-14] `Ctrl+C` quits and `Ctrl+K` closes the switcher (asks when the outbox is not empty, and `Up` reaching pending rows → M2.3); [UX-4] switcher golden; works without `rooms` (UI) | done | #57 |
| **d** message pane | Author and time grouped, day separators, markdown, reply quote, `(edited)`, tombstone, reactions row, notices; selection mode for scrolling; `render.Body` cached per message snapshot and width (up to ~20 ms each for hostile 8 KiB markdown); `body.format` mapped to `Markdown` (N76). Agreed on the mockup (2026-12-04): the header is the name then the time; a group lasts while each message is within 5 minutes of its first; the day separator a rule with the day in the middle; `▶` on every line of the selected message (without color, the mark in reverse video); `(edited)` at the end of the text; notices with their own `~server`/`~room`/`~private` header; `↓ N newer messages · G` on the pane's last row; who reacted in the view overlay (M2.4); the pane records what each row holds, for M2.4's taps. In three PRs, merged in order: **d1** what the pane draws with (`Session.Watch` and the `RoomView` of DESIGN §3, the reply target in the store, `client.Edited` for N7, render's parts of a row); **d2** the pane; **d3** selection mode | [S-M11] hostile data in what the UI draws (d2; input paths → M2.3); [UX-4] selection golden (d3); d1 closes none of its own | done | #61, #60, #66 |
| **d4** sidebar cursor | Added 2026-12-04 from hand-check feedback (the current room's bar looked like a cursor, so the arrow keys seemed to move it). From selection mode, `Left` or `h` moves a `▶` cursor into the sidebar, starting on the current room, in a `ROOMS` mode; `Up`/`Down` or `k`/`j` move it without switching (passing rooms must not mark them read, DESIGN §4.5, or open threads, N91); `Enter` switches and puts you in the input of the new room, as chat clients do (chosen on the mockup, 2026-12-04); `1`–`9` still jump, the same way; `Right` or `l` goes back to the messages without switching; `Esc` goes back to typing; the reverse-video bar stays on the current room. Under 60 columns, with no sidebar, `Left` opens the switcher. Selection mode's hint gains `← rooms`; help lists the keys. Agreed on the mockup (2026-12-04): the cursor is `▶` (ASCII `*`) in place of the row's number, the row tinted; the selected message's `▶` dims while the cursor is in the sidebar; the pane stays on the current room; a dim `↑ N more` / `↓ N more` row where rooms are cut off; the sidebar scrolls only as far as the cursor needs. DESIGN §8.2, §8.3, §8.4, §8.6. After d3. | none of its own (a new feature, not in §12) | done | #67 |
| **e** pane state rows | `loading…`, no-history row, the start row (`··· start of the history the server keeps ···`) and the older row (`··· earlier messages · scroll up to load ···`; its loading is M2.4) above the oldest message, as DESIGN §4 lists them (left out by d2, found by hand), failure row and `R`, "3 messages from a removed account", guest new identity in the status bar and a notice per room; a row for a server that is not connected and why (N79); the server's warnings: another protocol version (spec 3.1, DESIGN §1, as `tail` prints it) and a token that could not be saved (`Warning`, DESIGN §7.6); a server error that replies to no request (spec 1.1), shown as `server error: <message>` where N93 places it (DESIGN §4.6): a `client` fakeserver test that it is reported (also when a close follows) and a `ui` test that it is shown. Agreed on the mockup (2026-12-04): rows centered `··· text ···` from column 0, outside the gutter, the failure and removed-account rows in the warning color, a long row broken at its `·`; `loading…` in the middle of the pane; a failure shows both the row and a notice with the server's reason above the input, `R` on either; a removed account's messages become one row per run, without the name; a message about a server (not connected, another version, a token not saved) is a notice in the room in view; local notices have an `apron-tui` header; `R` only on a selected row that offers it, and selection stops on those rows and on notices; the older row reads `earlier messages not loaded` until M2.4; a top row for a server without history; the memory-limit row on a server without history, the older row on one with it. One PR (the user, 2026-12-04) | [V-P-1] pane part and `R`; [UX-19] loading rows; [P-m3, UX-10] retry notice and `R`; [N71, N74] other account; [D1] UI part; works without `history` (UI); the memory-limit row also for a room trimmed while the pane is at the bottom (M2.2d2 spec review); version and token warnings in the UI (found in the M2.2b spec review); server errors without a request shown, not dropped (from outside feedback, 2026-12-04) | done | #68 |
| **f** unread | Restoring the last run's current room (`active_room` in `state.json`, DESIGN §8.4; moved from c, 2026-12-04); local cursor, `●` and bold, mention counts, the "new messages" divider, bell on mentions and private rooms, focus and idle rule; decide whether a room made current without a key press (the first row at start, until a room is chosen, or after the current room is left) counts as in view for marking read (found in the M2.2d4 spec review). Agreed on the mockup (2026-12-04): the mark at the row's end (`●`, `(2)`, `(1+)`, `…`), a heavy red divider with `new messages` at the right, `away`/`idle` in the status bar with `away_after` and `idle_after` in config.toml, a room made current without a key not read until input, and, as the web client does, a room read only when its newest message is drawn, what it holds at start counting as read (N96, N97). Four PRs, merged in order, **f1** the read cursor, the attended rule, the sidebar and header marks, the divider and where a room opens (#70, with the mockup); **f2** the bell, and `notify = []` to turn it off; **f3** `state.json` (single writer, `state.lock`) and the last run's room; **f4** Rex's Program Status Protocol (OSC 7501: `done` with a fixed-words message while mentions or private messages are unread, cleared when read, on exit, and at the next start; only where the terminal answers the query), added 2026-12-04 at the user's request, a new feature not in §12, with its own mockup. Decided 2026-12-05, after a test in Rex 1.0.1: `done` rather than `blocked` (Rex drops `blocked` at the next prompt, and nothing is blocked); the message holds counts only, never names; its own record `id`; sent only when the counts change, at most once a second; `status` becomes the default output and the bell opt-in (`notify = ["status"]`; `["status", "bell"]` for both), because a bell by default annoys | [UX-25]; [UX-6, V-UX-6]; [V-UX-5] divider in view; by hand: phone app in the background does not mark read. f1 closes [UX-25] unread `●` from the local cursor (the bell: f2), [UX-6, V-UX-6] (the bell rings for the room in view while not attended: f2; no `read_message_id` is sent until M3.x), [V-UX-5] divider in view, and the by-hand check; f2 closes the bell of [UX-25] (mentions, replies, private rooms) and of [UX-6, V-UX-6] (the room on screen rings while not attended), with the rate rule (its 1 000-mention test stays in M4 [S-L7]) and `notify = []`; a live edit that mentions you in a read message rings and counts as unread until drawn (N99, the user's decision); added 2026-12-05 at the user's request, after the web client's Preferences: `notify_about` (mentions, replies, private, joined, as its "Notify me about"), and honoring the pause, `dnd` and room mutes the server sends (part of M4's [S-L7] "follow dnd and mutes"; setting them waits for slice h) ; f3 closes the last run's room (`active_room`, DESIGN §8.4), recovered first, and the saved `R` placing the divider after a restart (not the counts, N96); checkpoints are saved with M3 (the user's decision, 2026-12-05); f4 closes no §12 criterion (a new feature): the record counts what the bell rings for under `notify_about`, replies included, and Bubble Tea's own OSC 7501 support writes it and reads the terminal's answer | done; f1 done (#70, #71); f2 done (#72); f3 done (#73); f4 done (#80) | #70, #71, #72, #73, #80 |
| **h** preferences | A preferences screen in the UI, as the web client's Preferences dialog (added 2026-12-05 at the user's request; a new feature not in §12). Split agreed 2026-12-06 into slices, each its own PR: **h1** a read-only Preferences overlay, as help (`F2` anywhere, `,` in selection and rooms; `Esc` closes; scrolls): each `config.toml` setting (`notify`, `notify_about`, `away_after`, `idle_after`, `ascii`) with the value in effect, where it comes from (default, `config.toml`, locale, `NO_COLOR`), what it does and its values; `To change: edit <path>, then restart apron-tui`; when the file was read, and a notice when it has changed since; whether the status record is on (or why not); and, read-only, what the server has set (`dnd`, notifications paused and until when, muted rooms), marked as set in another client. Mockup first. **h2** reload and edit, agreed 2026-12-06 (moved here from docs/BACKLOG.md): in Preferences, `r` reads `config.toml` again and applies it, and `e` opens it in `$VISUAL`, else `$EDITOR`, else `vi` (run as `sh -c '<editor> "$1"'`, on the file itself) and applies it when the editor exits with status 0. All five settings apply at once (`notify`: the bell, and the status record cleared or asked for again; `notify_about`: the counts again; `away_after`, `idle_after`: measured again from the last key or focus change; `ascii`: drawn again); `servers.toml`, the locale and `NO_COLOR` still need a restart. A file that does not load (parse, or ownership V-S-7) keeps every setting and says why; the overlay stays open and marks the rows that changed; a file changed since it was read is noted, and `r` applies it (never on opening). The program still never writes `config.toml`. Agreed on the mockup (2026-12-06), with: unknown keys named as a possible typo (not an error: the file has no version, DESIGN §7.7), "e edits it again" after a file that does not load, a hint for an editor that returns at once (`code -w`), and the sessions' events held while the editor has the terminal; starting on the defaults when the file does not load at the start goes to docs/BACKLOG.md. **h3** pause notifications and mute rooms from the terminal (§4.5.3 `status` `mute`: the server's, never `config.toml`), planned 2026-12-06: in Preferences, `p` pauses notifications on every connected server that has `status`, with the web client's Pause menu (for 1 hour, for 8 hours, until 9:00, until I resume), and offers *Resume all* while one is paused; a server that connects later is sent nothing. In the sidebar cursor, `m` mutes the room or thread under it, with the web client's Mute menu (for 1, 2 or 8 hours, until I unmute), or unmutes it. Muted rows get the sidebar's muted mark (the DESIGN §8.4 sidebar table's "Muted" row, which no earlier slice built). The screen changes only when the server's `status` comes back (§4.5.3: clients apply the `status` they receive); a `{}` without it changes nothing on screen and goes to the debug log (a new NOTES row); `retry_after`, `denied` and other errors say that nothing changed; a server that is not live is sent nothing, with a notice (no queue: the outbox is M2.3; changed 2026-12-08: these writes never join the outbox, DESIGN §5.4). `/mute` and `/unmute` stay with M3's commands. Mockup first. Agreed on the mockup (2026-12-06): the muted mark `🔕` before the name, as `🔒` (ASCII `[m]`), the row dim; a numbered menu for how long (a digit, or `j`/`k` and `Enter`); unmuting with `m` in the sidebar, Preferences listing what is muted; and `paused` in the status bar while a pause is on (with every server that has mutes paused, the earliest end; with some, how many). Closes the setting side of the mutes of M4's [S-L7] (f2 took the honoring side). Built (2026-12-06) with the user's answers to three points the mockup left open: under 60 columns (no sidebar) rooms are muted with M3's `/mute`; a result stays in the status bar 10 s or until the next key; a connection that ends before the answer says so, with no timer of its own; a request with no answer ends after 30 s (the user's choice on #96). New NOTES row N110. **h4** changing settings on the screen and writing `config.toml`, keeping comments and unknown keys: deferred by the user; DESIGN §7.1 says the program never rewrites it, and a write can lose a hand edit made meanwhile, so it is decided after h2 is in use. **h5** your status, planned 2026-12-06 to follow h3 (the user's choice): the web client's status picker in Preferences, `me {status}` (§4.5.1): Online, Do not disturb, Invisible, None, offering only what `server.status` lists, sent to every server that lists the choice. Unlike a pause, `dnd` shows to others. Mockup first. Planned 2026-12-06 (mockup `docs/mockups/m2.2h5-status.html`, branch `m2/prefs-status`). Moved out of Preferences on the mockup's first version (the user's choice, 2026-12-06): your status is the server's and public, and can differ by server, while Preferences is this client's, so it is set on the server's heading in the sidebar: with the sidebar cursor on a heading, `s` opens a numbered menu, as h3's (a digit, or `j`/`k` and `Enter`; `Esc` sends nothing), for that server only, offering what it takes (Online and None always, Do not disturb and Invisible when its `server.status` lists them, §4.5.1). Only the `you` that comes back (in `me`'s result, or a later `user` notification) changes the screen (§4.5.2), so a value the server stored instead is shown as it is (aprond stores None for one it does not take); errors, a server that is not live, a connection that ends before the answer, and no answer in 30 s say that nothing changed, as in h3, with one request at a time per server. Under 60 columns (no sidebar) it waits for M3's `/status`, as h3's `/mute`. No §12 criterion (a new feature). Agreed on the mockup's second version (2026-12-06): the heading is a cursor stop (`k` from the server's first room; `Enter` and the digits do nothing there); your status after the host, `chat.example · dnd`, the host cut first (Online shows nothing, None `no status`); each choice in the menu with what others see; only the `you` that comes back changes the screen; and a read-only `status` row in Preferences' server section, with `dnd` in the status bar beside h3's `paused`. A value of `server.status` other than `dnd` and `invisible` is not offered (new NOTES row N111); a status message in your own words goes to docs/BACKLOG.md. Built (2026-12-06) with the user's answers on the code: the digits on a heading do nothing, as the mockup says, and a long host is cut from the left, as hosts are (N78). A late answer still changes the screen unless a newer one came first; another account or a server frame without `status` drops the status; a `me` result without `status` keeps it (new NOTES row N112). **h6** a starter `config.toml`, proposed by the user and planned 2026-12-06 to come before h5 (the user's choice): in Preferences, `e` with no `config.toml` first creates one (`O_EXCL`, mode 0600, the config directory 0700 when missing), then opens it in the editor as h2 does. It lists every setting commented out, each with its default and a line on what it does, in the overlay's sections, built from the same settings table as the Preferences overlay, so the two cannot drift apart. Commented out, so every source still says `default` and the locale's choice of `ascii` is not pinned. `apron-tui config init` writes the same file and refuses one that is there; README.md gets a section for it. DESIGN §7.1 changes to: the program may create `config.toml`, and never rewrites it. Mockup first. Agreed on the mockup (2026-12-06): a comment block per setting, in the overlay's sections; `# ascii = true` with the locale's rule; `config init` refuses a file that is there with status 1 and points at `F2`; comments wrapped at 64 columns; a header that links to a new README.md Settings section, and names the build that wrote the file in a comment (no format version, DESIGN §7.7). Later, in docs/BACKLOG.md: a `#:schema` line for editors and `config init --print` (the user's calls). | — | done; h1 done (#88); h2 done (#90); h3 done (#96); h6 done (#97); h5 done (#100); h4 deferred | #88, #90, #96, #97, #100 |

Not in M2.2: joining a room that is not joined from the switcher (M3.x,
commands); the `v` view overlay, gaps and mouse (M2.4); input,
paste, confirm and sign-in (M2.3).

**Changes:** the first proposal had five slices; the message pane was split
into d (message rows) and e (state rows) on 2026-12-03. The removed-account row [N71, N74], which DESIGN and NOTES had given to M2.2d, moved with the state rows to M2.2e. Slice g (help) was added on 2026-12-03 and moved forward from M2.4, so that every key added from then on shows in the help; it is done before c, and has a letter of its own so the other letters stay. Slice d came to about 1,380 lines of non-test code and was split into d1, d2, and d3 on 2026-12-04 (one row, so its mockup stays linked).

### M2.3: input, send, outbox, paste, sign-in

Done 2026-12-10, when #149 (slice f) merged. The hand checks still owed
from M2.3 wait for M5 (Next).

| PR | Slice | What landed | §12 criteria closed |
|---|---|---|---|
| #114 | (M2.3 fix) | The WebSocket pinger: stopping it never ends a ping write (before b1) | none |
| #115 | M2.3b1 | The outbox for message posts in `internal/client` | [decision 4, P-M2, UX-5, P-m8, V-UX-7, V-UX-12] client part (item 16) |
| #116 | M2.3a | Input and send: a draft per room, the growing input, `/set return`, `Alt+<key>` | [UX-7] growing input; [UX-4] input golden; [V-UX-8]; [V-UX-3] typed line endings; [S-M11] input paths |
| #117 | M2.3c | Paste, and the confirm mode | [UX-9]; [V-UX-3] bursts; [UX-4] confirm golden; [S-M11] paste path |
| #118 | M2.3b2 | Outbox rows with `R`, `x`, `e`; `Ctrl+C` asks with unsent messages | item 16 rows; item 13 failed outbox; [V-UX-14] the question and `Up`; item 30 unknown code on a post |
| #123 | M2.3q | Confirm questions in the status bar | none of its own ([UX-4] confirm golden updated) |
| #126 | M2.3d1 | A sign-in the UI can run: the stopping key reader | [V-UX-1] cancel returns, the process lives |
| #129 | M2.3d2 | Sign in from inside the UI, and N79 there | [UX-1] Enter runs the sign-in; [V-UX-1] draft and outbox kept; [V-UX-11]; [S-M11] address path; N79 in the UI |
| #137 | (M2.3d2 follow-up) | Sign-in screens keep hostile server text off the screen | none |
| #139 | (fix) | `Ctrl+C` is in the keys log, not always its last event | none |
| #142 | M2.3e | Input history: the `Ctrl+R` popup, `Alt+Up`/`Alt+Down` | none of its own (UX-12, decision 1) |
| #145 | (M2.3d2 follow-up) | The sign-in review decisions of 2026-12-09 | none |
| #149 | M2.3f | `/add-server`: sign in to a new server while the UI runs | none of its own |

The agreed slice list, kept as it stood when M2.3 was done:

Agreed 2026-12-08, built in the order b1, a, c, b2, d, e; f agreed on
2026-12-09, after d2, to come after e. Each slice is one PR, except
b, which is two (b1 the outbox in `internal/client`, b2 its rows in the
UI), in one row as M2.2d was. b1 comes first so that slice a
sends through the outbox from the start, with no direct write to replace
later (moved from a, c, b, d after the spec review of this list); b2
comes after c, whose confirm it reuses. Slices a and b2 start with an
interactive mockup; c, d and e decide at their start. Slice e (input
history) was added after the code review of this list found it promised
to M2.3 by DESIGN §8.3 and the binding tests, with no slice. Before b1: a fix
of its own for the WebSocket pinger (`fix/wsping`: with the server's ping
at 0, a later server frame cancels a ping being written; found in #109's
review). Hand checks in every slice that draws: rex (macOS app) and
Ghostty; a, b2, c, d and e also in LXTerminal on the Pi. Slice a checks
typing on the phone keyboard; Terminal.app and the whole M2.3 UI on the
phone are checked at the end of M2.3.

Decided with the list: the draft is per room, in memory only (DESIGN
§8.2, §4.6); `/set return cr|lf` is built in a, the one local command
before M3's commands, because the line-ending hint names it and a phone
user cannot edit a file mid-session; the pause, mute and status writes of
M2.2h3 and h5 stay outside the outbox, as every `status` and `me
{status}` write does (DESIGN §5.4 now says so); a `retry_after` reply to a
post waits and resends, and the third in a row fails it (NOTES N113).

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** input + send | Typing, and `Enter` to send: a draft per room; the input grows with its text to a third of the pane; Return and `Ctrl+J` as keys, `\r\n` one press; `return_key` and `/set return cr\|lf`; the `Return made a new line?` hint; the `^H` notice (DESIGN §8.3; moved to BACKLOG "Key profiles" on 2026-12-08, as bindings cannot be changed yet); `Alt+<key>` without a binding as `Esc`, then the key. The input's editing keys (DESIGN §8.3: `Left`, `Right`, `Ctrl+U` deleting the line while the input holds text). A line that starts with one `/` is not sent (commands are M3); `//` sends a message. A send goes through b1's outbox; until b2 draws its rows, a message shows when its broadcast arrives, `2 unsent` in the status bar counts what waits, and a failed send is a local notice that holds its text; `Ctrl+C` with unsent messages says so in the status bar and quits on a second `Ctrl+C` (b2 makes it the confirm question). A send carries no `mentions` until M3 | [UX-7] the growing input; [UX-4] input golden; [V-UX-8] `Alt+k`; [V-UX-3] typed line endings, and drafts and sent text hold `\n` only; [S-M11] the input paths; by hand: the phone keyboard | done; the mockup's 7 decisions agreed (`docs/mockups/m2.3a-input.html`); NOTES N116 | #116 |
| **c** paste | Bracketed paste only inserts; without it, a burst is judged by where its line breaks are; more than 20 lines ask `paste as a code block? y/N` (DESIGN's `send as` changed by the mockup's decision 2A). Builds the confirm mode (DESIGN §8.2), which b reuses | [UX-9]; [V-UX-3] bursts (`hello\r`, `hello\n` with `lf`, `hello\r\n` once, `a\nb\n`); [UX-4] confirm golden; [S-M11] the paste path | done; the mockup's 3 decisions agreed (`docs/mockups/m2.3c-paste.html`); the burst found per read by an input tap (agreed 2026-12-08) | #117 |
| **b** outbox | DESIGN §5.4 for `message` sends; other writes join it with the M3 and M4 slices that add them. **b1** `internal/client`, on a fake clock, before a: queued, sending, unconfirmed, failed; the 60 s rule; the same `id` across reconnects; one room's queue in order; the 256 KiB limit; `no reply` after 6 s, and the 30 s `no reply yet` state that holds the queue; a `retry_after` reply waits, then resends with the same `id` and params, the third in a row failing it (agreed in M2.1; NOTES N113); a post without `room_id` (the placeholder pane without `rooms`) in a queue of its own; the session fixtures' `send` cases, skipped until now (DESIGN §6.8). **b2** the UI, after c: pending and failed rows with `R`, `x` and `e` (`y` copy comes with M3's `y`, item 16 in M3.x); `Up` reaches pending rows first; `Ctrl+C` asks while the outbox is not empty | [decision 4, P-M2, UX-5, P-m8, V-UX-7, V-UX-12] (item 16); failed outbox on an identity change (item 13); [V-UX-14] the question with unsent messages, and `Up` to pending rows (item 27); an unknown error code in reply to a post fails its row (item 30) | done; b1; b2 on the mockup `docs/mockups/m2.3b2-outbox.html` (its 5 decisions agreed); `Confirmed.Held` added to b1's outbox | b1 #115, b2 #118 |
| **q** questions in the status bar | A follow-up to b2 and c (agreed 2026-12-09, option A): a confirm question is in the status bar, in place of its left part, `quit and drop 2 unsent, 1 may still post? y/N` and `paste 21 lines as a code block? y/N`, with `y yes · n no` on the right; no row over the input, so the pane does not move. When the bar is narrow the keys go first, then the question's long part, then the badge | none of its own ([UX-4] confirm golden updated) | done | #123 |
| **d** sign-in | Sign-in from inside the UI (DESIGN §7.1): `tea.Exec`, and a stdin reader that `login` stops and joins when the sign-in ends; Enter on the welcome screen or on a `signed out` row; cancelling keeps the draft and the outbox; the N79 question before an insecure connection, in the UI. The sign-in uses a `Bare` connection, never a `Session`'s [S-L3], which settles NOTES N53's "adopt the finish connection" as no (N53 updated when d2 lands). Split into **d1** (no UI: the reader that stops, and the sign-in as a function that returns who signed in, that it was cancelled, or why it failed) and **d2** (the UI). Decided at the start (2026-12-09): no mockup; d2 shows a one-line header (`Signing in to <addr> · Ctrl+C cancels`) over `login`'s text, and the UI comes back at once with the outcome: a `signed in` notice, the reason under the welcome screen's field (the typed address kept) or in the status bar, or `sign-in cancelled`; a successful sign-in starts a new session for the server while the UI runs (adding it, or replacing a signed-out one), and that server's failed sends stay failed until `R`; the N79 question is a status-bar question, asked before the sign-in for a `ws://` address of another machine typed on the welcome screen, and at start for each such server listed, one at a time, every run (a no leaves it `not connected`). d2 also carries what `login` prints beside the outcome into the UI (from d1's review): the "only way back" notice (§3.2.1, N55), the guest's, a token not stored, and the `servers.toml` warning, which the outcome does not hold yet (decided at d2's start, 2026-12-09: both, the status bar's `signed in` notice says how many there are and each is an `apron-tui` notice in the pane, in the room in view or held until a room comes; after a failure on the welcome screen, under the field after the reason); and it stops the reader when the last question ends, so a key typed while the account is stored reaches the UI | **d1**: the stopping reader of DESIGN §7.1, and the half of [V-UX-1] where cancelling returns from the sign-in and the process lives (`TestLoginCancelKeys`, `TestSignInStopEndsReader`, `TestKeyReaderFileAndDevNull`). **d2**: [UX-1] Enter runs the sign-in and keeps the draft; the rest of [V-UX-1] (draft and outbox kept); [V-UX-11]; [S-M11] the address path; N79 in the UI; by hand: sign in and cancel | done | d1 #126, d2 #129 |
| **e** input history | `Ctrl+R` opens a search popup over the messages sent in this run, as a shell's (DESIGN §8.3, UX-12); `Alt+Up`/`Alt+Down` where they arrive; the history in memory only (DESIGN §4.6) | none of its own (DESIGN §8.3, UX-12, decision 1): the `Ctrl+R` popup and `Alt+Up`/`Alt+Down` walk of DESIGN §8.3's binding; UX-12; decision 1 (`Up` in an empty input stays selection mode, `TestHistoryUpStillSelects`); a new setting, `input_history_mib`; by hand: `Ctrl+R`, and whether `Alt+Up`/`Alt+Down` arrive, in rex (macOS app), Ghostty and LXTerminal on the Pi | done; brief `docs/briefs/M2.3e.md` (B1–B16), no mockup | #142 |
| **f** add a server | Sign in to a new server while the UI runs (found after d2 and agreed by the user, 2026-12-09: the welcome screen, the only place to type an address, shows only while no server is listed). A client-side command takes the address and runs d2's sign-in with an origin of its own, not the welcome screen's (whose outcome, failure and N79 no go under its field): the N79 question first for a `ws://` address of another machine; on success the server joins the sidebar and its session starts; a failure, a no, or a cancel says why in the status bar, and the room's draft is as it was. An address already listed is that server's, not a second row (decided at the slice's start: sign in again if it is signed out, else say it is listed). The command's name is open: `/login` may clash with a server's command in the shared `/` namespace (NOTES N116), so `/signin` or `/add-server` may be safer; decided at the slice's start. N116's interim answer (only `/set return cr\|lf` run locally, `TestN116_OnlySetReturnIsLocal`) changes to name the new command, with its test and Tracker row. The command is listed in the help (`TestHelpListsWorkingBindings`) | none of its own (builds on d2's [UX-1], [V-UX-11], N79 in the UI) | done; brief `docs/briefs/M2.3f.md`, no mockup; the command is `/add-server <address>`; N116 (`TestN116_SetReturnAndAddServerAreLocal`) | #149 |

### M2.4: paging, gaps, reconnect states, server panel, view, mouse

Done 2026-12-14, when #296 (slice g) merged. Its phone checks wait for
M5 (Next).

The owed hand checks (2026-12-14, against a local aprond;
a runner check's report is the runner's comment on its PR, not on
Pages, as a merged PR's run needs `HC=`):

- #155: the note on exit, one line under a clean prompt, exit status 0.
- #162: a restart's `saved` lines, and a `divider` line per room opened.
- #170: `tail --token-stdin --save` kept `"passkey": true`.
- #187: the runner's two checks passed (load ahead, the start row).
- #225: the runner's three checks passed (#archive opens on its newest
  page, `g` and `b` reach the start row, nothing about memory on the
  way).
- #260: the runner's check passed (no `F3 log` hint without a notice).
- #286: the runner's check passed (two guests named Sam).
- #296, on the Mac in rex: the wheel moves one message per step, from
  the input to the newest first; a click selects, and a second click is
  `Enter` (which does nothing on a message yet); scrolling loads ahead.
  Capture off (`Ctrl+Y`): the notice shows, the wheel comes as arrow
  keys (the selection moves), and a drag selects nothing in rex, though
  it does in Ghostty, in the pane and in the view (`v`): rex's open
  macOS bug "Mouse drag text selection does not work", not apron-tui's.
- #157: through a proxy cut, with another room in view, 250 and then
  1,200 messages mentioning the user (under the 5-page cap) showed
  `(250)` and `(1200)`, no `+`; 1,600 (past the cap) showed `(1200+)`,
  the lower bound #157 keeps for a capped gap.
- #187: in a narrow pane, scrolling through a capped room's gap from
  above and from below loaded it ahead from that side.
- #172 (the gap row's text and its loads), #187 (a failed page asked
  again only by `Enter` or a move onto it), #206 (C23, `m` on a gap
  row) and #296 (a click onto a row not loaded): not reached by hand,
  as on a local server load ahead fills a gap before its row comes into
  view; covered by tests and goldens (`TestPagingRowsGolden`,
  `TestAheadAfterFailure`, `TestN65_LoadAheadNeverRetriesFailedRow`,
  `TestN120_HeldBehindGap`, `TestMarkReadOnRows`, `TestMouseTapGap`).
- #254: a server restart logged the server's error, `connection lost`,
  the next try, and `live · reconnected after 6s`.
- #269: after a restart with another `--description` (markdown and a
  `<b>` tag), the panel showed it, the markdown styled, the tag as text.

With other users scripted over the WebSocket (a scratch script, not in
the repository):

- #218: an older message of an unopened thread edited while running
  gave no `●`, and opening it showed no `new messages` rule; a thread
  made from two older messages of a room had no `●`, nor after a
  restart.
- #162's `counted` line with `"edit":true` for such an edit: superseded
  by #218, which stopped counting it; no line, as intended now.
- #286: a rename showed on the user's earlier messages at once.
- #293 and #296: a click on a message's reactions opened the view at
  who reacted; with seven people on five emoji the line wrapped only at
  `, ` and read right.
- #232: the user's own post made elsewhere while apron-tui was closed,
  then another's: the divider fell below the user's message.

Terminal.app (macOS, 79×24), against the same server: paging and load
ahead to the start row, `●` and the divider, the view with who reacted,
the server panel and log (`S`, `F3`), the mouse (wheel, clicks, a click
on reactions; with capture off a drag selects), and a server restart
(`reconnecting`, then `reconnected 18:16 (…)` cut to fit, and the log's
lines): all as in rex.

The connection down overnight (#244, item 29), in rex: the proxy cut at
18:18 on 2026-12-14 with the Mac kept awake; at 06:26 the next morning
the countdown still ran (`reconnecting in 8s`); with the proxy back,
`Ctrl+T` connected at once, `reconnected 06:26` showed for a minute,
then `live`. No reason in brackets: a refused connection has no close
code.

| PR | Slice | What landed | §12 criteria closed |
|---|---|---|---|
| #155 | (M2.4 fix) | The UI says on exit when its state could not be saved | none |
| #157 | M2.4a1 | History paging in `internal/client` after a recovery | item 9: the requests from above and below a gap, the tombstone, a capped room sends nothing |
| #162 | (M2.4 debugging aid) | A read-state log, to trace unread counts | none |
| #170 | (fix) | `tail --save` keeps the passkey note for the same user | none |
| #172 | M2.4a2 | The gap and older rows load | item 9: the gap row and `Enter`; [UX-4] the gap row golden |
| #187 | M2.4a3 | Load ahead while scrolling | item 9: the lazy load ahead; [V-UX-5] the side a move lands on |
| #195 | M2.4h | A room switch keeps the mode | none in §12 (asked by the user) |
| #206 | M2.4b | The read cursor held at gaps; `/read` and `/read all` | item 10: `R` at a gap [V-UX-5] |
| #218 | (fix) | An unopened thread's unread count starts at its watermark | none |
| #225 | M2.4c | Memory limits and history loss | N92's target; the two deferred §4.4 gaps |
| #232 | (fix) | The divider after your own newest message past the saved cursor | none |
| #237 | M2.4d (pre-d1) | `view.go` and the status bar split into named steps | none |
| #241 | M2.4d (pre-d2) | One wording for a server's wait and text | none |
| #244 | M2.4d | Reconnect states in the status bar, `/reconnect` | item 21 [UX-23]; item 30 id-less `denied`; item 29 two minutes down |
| #250 | (fix) | Messages from while the app was closed count as unread | none |
| #254 | M2.4e1 | The server panel and log | item 21: the panel and log |
| #260 | M2.4e2 | Notices without a room and server errors in the log | N89; N93 |
| #269 | M2.4e3 | The panel's description, account, capabilities and files | item 21: the `description` |
| #286 | M2.4f1 | Authors from the kept user object | N86 |
| #293 | M2.4f2 | The view overlay, `v` on a selected message | item 21 [UX-4] view golden |
| #296 | M2.4g | Mouse | item 24 [D2] |

The agreed slice list, kept as it stood when M2.4 was done:

Agreed 2026-12-10, built in the order a1, a2, h, b, c, d, e, f, g (h
added 2026-12-11, before b), each slice one PR (a in three, a1 the
paging in `internal/client`, a2 its rows in the UI and a3 the lazy load
ahead, in one row as M2.3b was; e may split into e1, the log in
`internal/client`, and e2, the overlay, decided at its start). Slices e
and g start with an interactive mockup (e agreed 2026-12-04; g settles the
taps DESIGN §8.1 leaves to the M2.4 mockup); a2, h and d decide at their
start (h with no mockup proposed), f follows the M2.2d mockup. Every key a slice adds is in the help
(`TestHelpListsWorkingBindings`). Hand checks in every slice that draws:
rex (macOS app); Ghostty waits until after M5 (BACKLOG "Ghostty
compatibility", 2026-12-11).

Decided with the list: b builds `/read` and `/read all` as local
commands, as `/add-server` was, and so do d `/reconnect` and g `/mouse`
(DESIGN §8.7 lists them as local; N116 names each as it lands); the two DESIGN §4.4
gaps deferred from M0.4 (a failed room whose server drops `history`
loses its failure row; a room not tracked that kept segments gets no
reconnect row) go to c, their fixes chosen at its start. #149's
follow-ups are in docs/BACKLOG.md ("Follow-ups from `/add-server`
(#149)").

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** paging | **a1** `internal/client`, no UI: `LoadOlder`, `LoadNewer`, `LoadGap(room, gap, side)` (DESIGN §6.4); from above a gap sends `after`, from below `before` only; once `history` is gone, gap and older rows are `not available` and send nothing. **a2** the UI: the gap row with `may be out of date`, `Enter` or scrolling into it loads, the new rows on the side it was loaded from; scrolling to the top loads older (the older row no longer reads `earlier messages not loaded`); a page loading and a page that failed, and a server's wait. **a3** the lazy load ahead, split off from a2 at its size stop as a2b (2026-12-10; renamed a3 at its brief, as the brief checker takes one digit after the letter): a move that leaves the older or a gap row within one pane height asks for a page, kept up after each page; after a failure only `Enter` or moving onto the row asks again; also settles which side a gap row loads from when a key lands the selection on it (the M2.4a2 spec review: V-UX-5): `j`, Down, `G` and the selection placed when selection mode starts from above; `k`, Up, `b`, `g`, Space and PgDn from below | item 9 [decision 3, UX-8, V-UX-5, V-P-5]. **a1**: the requests (forward from above a gap, backward from below), the tombstone after a forward load, a capped room sends nothing when opened. **a2**: the gap row and Enter; [UX-4] the gap row golden. **a3**: the lazy load ahead, kept up while the row is within one pane height (DESIGN §6.4 "repeats while the user stays at the row"), and the side of a gap row a move lands on [V-UX-5] | done; a1: brief `docs/briefs/M2.4a1.md`; a2: brief `docs/briefs/M2.4a2.md`; a3: brief `docs/briefs/M2.4a3.md`; closes item 9 [decision 3, UX-8, V-UX-5, V-P-5] | a1 #157, a2 #172, a3 #187 |
| **h** a switch keeps the mode | Asked by the user 2026-12-11: looking for a message, a room picked from the sidebar cursor opens in the input, so `b`, `k` and the other selection keys are typed into the draft. Today the cursor's `Enter` and `1`–`9`, and the switcher opened over the cursor (or by `Left` under 60 columns), go to the input (DESIGN §8.4, the M2.2d4 mockup's decision 5, `cursorGo`); a switch made in selection (`1`–`9`, `Ctrl+K`'s `Enter`) already stays in selection but selects the bottom row. From now on a switch keeps the mode it came from: the cursor sits over selection, so a room picked from it opens in selection, and so does every switch made in selection, on the first unread message (under the divider) or, with none, the newest; a switch from the input (`Ctrl+K`, `Alt+1`–`9` while typing) stays in the input, as today. DESIGN §8.2's mode table and §8.4's cursor and switcher paragraphs (decision 5 replaced), the code comments citing decision 5, and the help say so; goldens and a hand-check scenario. Settled at its start: the newest when a pending or notice row is below it (`Up` in an empty input picks the bottom row); `Ctrl+N`/`Ctrl+P` (they keep the cursor open today); the switches made for you (`/add-server` of a listed server, the sign-in follow B8) and the welcome screen and sign-in rows; whether a room opened in selection is read as the input's is (DESIGN §4.5, attended) | none in §12 (a change the user asked for, 2026-12-11) | done; brief `docs/briefs/M2.4h.md`; closes none in §12 (asked by the user) | #195 |
| **b** read cursor at gaps | `R` does not move past a gap and no `read_message_id` is sent; `m` on a gap, failure or older row marks read past it (DESIGN §4.5); `/read` and `/read all` as local commands | item 10 [V-UX-5] | done; brief `docs/briefs/M2.4b.md`; closes the R-at-gap part of item 10 [V-UX-5] | #206 |
| **c** memory limits and history loss | N92's target: a pane scrolled back stays where it is on a server with `history`, the middle dropped as a gap that loads again (a trim in the middle that keeps I1 and C); the two DESIGN §4.4 gaps above, each with a DESIGN sentence and tests; from the M2.4a2 spec review: the gap row's `not available` once `history` is gone (it reads `not loaded: … · messages above may be out of date` and sends nothing until then), and the older row of a tracked room at the memory limit, which reads `scroll up to load` while the client drops the ask (DESIGN §4.6's `memory limit reached` row) | N92 (interim → target); the two deferred §4.4 gaps | done; brief `docs/briefs/M2.4c.md`; closes N92's target and the two deferred §4.4 gaps | #225 |
| **d** reconnect states | Two refactor PRs first, from the 2026-12-10 repo health review (docs/health/2026-12-10-m2.4.md), after c with no slice branch open on `internal/ui`. **pre-d1** (health #4), no behavior change: `ui/view.go` split into `ui/line.go` (glyphs, styles, `seg`, `line`), `ui/sidebar.go` and `ui/statusbar.go`; `(*Shell).status` split into three steps (what stands on the left, the hints of the mode on top, fitting the parts into the width); `ui/status.go` (the OSC 7501 record) renamed `ui/record.go`; the goldens unchanged byte for byte. **pre-d2** (health #6), one wording for a server's wait and text: `waitText` dropped, and status and mute errors say a `retry_after` wait as `untilWords` does (`errText` a `Shell` method from now plus the wait): `try again in 5s`, `in 2m 00s`, `at 14:52`, where they said `in 5 s`, `in 2 min`, `in 15 min` (agreed 2026-12-10); one function in `ui/servertext.go` cuts a server's message, sanitized first, at 200 characters (199 and `…`) for a failed post, a failed page and now status and mute errors; their goldens and a hand-check scenario. Then d itself: the status bar of DESIGN §5.1: `reconnecting in 12s · <title> · <reason> · Ctrl+T now`, `reconnected 14:02 (1012 service restart)` for a minute; `/reconnect` beside `Ctrl+T`; the reason of a signed out or disconnected server, an id-less `denied` among them; the long cases of `(*Shell).roomEvent` (`RoomsListed`, `SignedIn`, `StateChanged`) a method each, as d adds to `StateChanged` (health review 2026-12-10, #5; docs/BACKLOG.md "Named steps in four long functions") | item 21 [UX-23]; item 30 (id-less `denied`); item 29 by hand: network down for two minutes and a day | done; brief `docs/briefs/M2.4d.md`; closes item 21 [UX-23], item 30 (id-less `denied`), item 29 by hand (two minutes; a day, run 2026-12-15, the M2.4 Done note) | #244 |
| **e** server panel and log | DESIGN §8.13: one overlay per server, its top (with the server's `description`, added 2026-12-11) and the server log (local times, connection events, a restart told from a drop). Decided at the start and on the mockup `docs/mockups/m2.4e-server-panel.html` (2026-12-13): `S` (selection mode, the sidebar) and `F3` (anywhere) open it, `Tab` and `Shift+Tab` move between servers, one scrolled page that opens at the log's end; room-less notices and N93's errors go to the log and the status bar, never to a room; warnings and why a room's recovery failed are logged as well. In three PRs: **e1** the log and the panel: the ring of 500 per server, the connection events, warnings and recovery failures, the overlay with a short top (address without its query, title, protocol, state, when it last went live); **e2** room-less notices and N93's errors to the log and the status bar (for a minute; the welcome only on the first connection), replacing N89's and N93's interim placement; **e3** the rest of the top (`description` through `internal/render`, the account, capabilities, files) and the log lines for a capability change and a guest's new identity; the server's section of `config.toml` moved to M5, which adds its first key, `write_origins` (the user, 2026-12-13, at e3's start) | **e1**: item 21 (the panel and log: 1012 and a drop as different lines with their times, a hostile-data test over every line, an address shown without its query). **e2**: N89; N93. **e3**: item 21 (the panel's top shows the `description` as CommonMark through `internal/render`, with no raw HTML; a new `server` frame without it clears it) | done; closes e1's and e3's parts of item 21, N89, N93; e1: brief `docs/briefs/M2.4e1.md`; e2: brief `docs/briefs/M2.4e2.md`; e3: brief `docs/briefs/M2.4e3.md` | #254, #260, #269 |
| **f** view overlay | `v`: the message as drawn, removed characters as placeholders (`⟨U+202E⟩`, decision 6), who reacted (M2.2d mockup); authors from the kept user object, the room view carrying users (spec 3.3.1). Decided at the start (the user, 2026-12-13), no mockup: in two PRs: **f1** `internal/client` keeps a user object of `user_id` and name for every user (DESIGN §4.3: complete objects replace, other current ones merge, recorded ones never; a live joining membership gives the name; a name cleared shows the `user_id`; up to 50,000, DESIGN §4.6's order, your own kept), the room view carries the names of the users its rows show (authors, quoted authors, reactors), and the pane shows authors and quotes from them, the recorded `from` as the fallback; **f2** the `v` overlay: no frame, from column 0; an escape sequence shows as `⟨ESC⟩` and the rest of it as text, other removed characters as `⟨U+202E⟩`; who reacted under the message. Decided at f2's brief (the user, 2026-12-14): drawn by `render` as in the pane, with no gutter; a first line of the author and the day separator's day words with the time, dim; placeholders for every character removed from the body (an entity too; `\r\n` a line end, a lone `\r` `⟨U+000D⟩`), in reverse video, ASCII `<U+202E>`; who reacted after a blank line, `🎉 bob, sam · 👀 carol`, reactors named as authors, `+3 more` (N37), wrapped at `, ` and ` · `; `v` on a message, notice or tombstone, not an unsent or state row; follows the latest snapshot with its scroll kept, the last copy kept once the message leaves the view; `j`/`k`, `Space`/`b`, `g`/`G` scroll, `Esc`, `q`, `v` close, other keys nothing but `Ctrl+C`, `Ctrl+L`, `Ctrl+T`; it covers the screen above the status bar (`VIEW`, `q close`) | **f1**: N86. **f2**: item 21 [UX-4] view golden | done; f1 (#286): brief `docs/briefs/M2.4f1.md`; f2 (#293): brief `docs/briefs/M2.4f2.md`; closes N86 (f1), item 21 [UX-4] view golden (f2) | #286, #293 |
| **g** mouse | DESIGN §8.1 and D2: capture on by default (`mouse` in `config.toml`, in Preferences and reloaded), wheel and swipe scroll (`k`/`j` in selection mode, wherever the pointer is); taps on sidebar rooms (the mode kept) and headings (the cursor, a second tap its `Enter`; nothing with no room listed), on pane rows (selected as the user's move; a second tap is `Enter`; a gap row loads from the side the selection was on) and the input; taps on a message's reactions (`v` at the blank line above who reacted), reply quote (`quoted message not loaded` when the pane lacks it) and the newer row; nothing on the welcome screen or under a question, overlay or menu, and on a loading or room-less pane nothing on the pane (the sidebar and the input still take taps); `Ctrl+Y` and `/mouse` toggle it for the session with a notice, the hint follows on the longest hint; the view overlay and the server panel turn capture off. Mockup `docs/mockups/m2.4g-mouse.html`. The `(edited)` tap waits for the earlier versions (docs/BACKLOG.md; DESIGN §8.1 "once they exist") | item 24 [D2]; item 29 by hand: swipe and tap on the phone | done; brief `docs/briefs/M2.4g.md`; closes item 24 [D2]; owed (Next): item 29 by hand, swipe and tap on the phone | #296 |

### M2.5: tooling

Agreed 2026-12-14, after the chain review of that day (pull request
#305), built in the order a, b, c, d, e. It ran beside
the M2 review and the first M3 PRs and held neither back. This is a tooling
milestone, not a UI increment: each row is a tooling PR, worked from
its Now entry in `docs/TOOLING.md` with the `tools-session` skill. A
row has no brief, no mockup and no §12 criteria, and gets pr-ready's
Tooling row. Inside this milestone tooling PRs are the planned work
(`docs/TOOLING.md`, rule 4).

Done when row d's acceptance run passed (#310): one real backlog bug
went from its fix brief to an open PR in a single run. The optional
row e merged as #318 on 2026-12-15. The workflow's trial over the
first three M3 slices passed, so the workflow stays: runs 1 and 3 ran
through (#362, #368), and run 2 stopped on the planner's commit, not
the workflow's tooling (#366), so the result holds however it counts.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** docs reflect reality | `docs/PROCESS.md` is the one current description of how work is built and merged with agents; the chain's design is archived under `docs/chain/`; every citation in the guides, skills and scripts in use points to where the text now is; this milestone and the two rule changes in `docs/TOOLING.md` | none (tooling) | done | #306 |
| **b** remove the chain-only machinery | About 13,000 lines that nothing ran: the slice-build workflow script; `audit_run.py`, `check_validation.py`, `result_check.py`, `gates.py`, `approve.py`, `status.py`, `run_data.py` and `runlog.py` under .claude/chain/; the `approve-gate` hook and `make approve`; the `validator` agent; the `chain-retro` and `chain-sweep` skills; and their tests. The two helpers that `maintain.py`, `nits.py` and `proposals.py` imported from `runlog.py` (`clean`, `parse_time`) are now .claude/chain/printsafe.py. The push gate lost the checks it ran only in a chain session (`APRON_CHAIN=1`), which loaded `result_check.py`. `tools/roi` and `make roi` read only the retros in the maintainer's local state (the `-runs` folder, a required flag), which stay | none (tooling) | done | #307 |
| **c** close the gaps | `/maintain`'s script reads both backlogs and drops its list of nit patterns and chain proposals; the protected-path check becomes a hook that is always on for builder agents, in place of the planner's diff check; `make nits` goes; `nits.py`'s refusal of `adopted` on a pattern a ledger row names is fixed, or moot once `make nits` goes; a merged slice's PLAN row is set to `done` by the next slice's start, with a check that finds one left `in review` | none (tooling) | done | #308 |
| **d** the thin workflow | A small workflow from a brief to an open PR. Its three rules: a run never ends for a question (it finishes what does not depend on the answer and lists the open questions at the end); it never checks an agent by parsing its text or commands (a step passes when `make check`, the tests or the hand check pass); a change to the workflow needs a run that failed because of it. Acceptance: one real backlog bug goes from its fix brief to an open PR in a single run | none (tooling) | done | #310 |
| **e** the scripts in use move out of .claude/chain/ | Optional, decided after d: `rebase.py`, `fix_lane.py`, `fold.py`, `worktree.py`, `backlog_merge.py`, `maintain.py` and what is left of `nits.py` and `proposals.py`, with `printsafe.py`, get a folder named for what they do, with the Makefile, the skills and the merge driver's path following | none (tooling) | done | #318 |

### M3.1: checkpoints, commands, joining rooms

Agreed 2026-12-16 (the user), after the M2 review (done, #361), as
one increment with rows a to o; on 2026-12-18 rows e to o became the
increments M3.2 to M3.11 (the user), so M3.1
holds a to d. Item numbers are those of "Design coverage", M3. Each slice
is one PR, in the table's order; a chore of docs/BACKLOG.md named in a
row's scope is its own PR, merged before that slice starts. The
workflow's trial (M2.5) ran on a, b1 and b2, and passed.
Row b was split in three on 2026-12-16 (the user); b2's command log
became b4 the same day. Row c was split in three on 2026-12-17 (the
user): c1 the popup and `/`, c2 `#` and `:`, c3 the server's commands.
At its brief c2 was split in two (the user, 2026-12-17): c2 `#` rooms,
c3 `:` emoji; the server's commands, c3 in the mockup, became c4.
Row d was split in three on 2026-12-17 (the user): d1 the client's
writes and listing, d2 `/join` and `/leave`, d3 the switcher's group.
At its brief d2 was split in two (the user, 2026-12-18): d2 `/leave`,
d3 `/join`; the switcher's group became d4. At its brief d3 was
split in two (the user, 2026-12-18): d3 `/join`, d4 opening the joined
room; the switcher's group became d5.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** checkpoints | The session saves each room's `C` and each thread's `T` in `state.json` through `client.Saved` (`SetCheckpoint`), beside the read cursor; after a restart a room still opens at its newest page, never at `C` (DESIGN §6.2); a joined thread not open gets the sidebar's "changed" `◦` (DESIGN §8.4) when its newest known position (the `latest_log_id` of a listing, a join or an `updated`, or a live record not your own) is past `T` (DESIGN §6.4). The design review's D-m3: reporting `C` no longer seeds, `New` refuses `Positions` with `PageCap`, and a test pins that the UI never resumes from a known position. No mockup | item 13 [P-m5] | done | #362 |
| **b1** command table | The health review's refactor #1 (BACKLOG "Refactors at the start of three M3 slices"): the binding table is the one list of commands, each row with the `run` of its command, and the line's first word is looked up there. Also fixes the Bugs entry "A command draft with a line break runs as its words joined": a local command with a line break inside is refused, the draft kept. No mockup | none of its own | done | #366 |
| **b2** server commands | After b1, and the chore "The outbox takes every write" (design decision 3). A line that starts with one `/` goes as a `command` (DESIGN §8.7) in its room's message queue, with a row while it waits; then a dim echo of it in the room, a refusal on the echo's line; "this server has no commands" without it; the server's answer shows as notices in its room; `/set` lines other than `/set return` go to the server; line breaks kept in a `command` (a new NOTES entry); `/upload` and `/notify` kept back until M4; `/help` from the server with the local `/keys` line, `/keys`, `/quit`, and the help lists the commands. No mockup | item 7 (`/help`, `/keys`) [V-UX-13]; item 1 (the `/...`, `//` and fallback rows of DESIGN §8.7); item 19 (`commands.json`, `request-errors.json`'s command) | done | #368 |
| **b3** local commands | `/nick` as `me {name}` through the outbox (the first write that sets state), `/status` and `/mute`, `/unmute` on the existing one-shot paths (the current server only); without `status` they go as a `command`. No mockup | item 1 (the local rows of DESIGN §8.7: `/nick`, `/status`, `/mute`) | done; brief `docs/briefs/M3.1b3.md`; closes item 1's local rows (`/nick`, `/status`, `/mute`, `/unmute`) | #370 |
| **b4** command log | One server-log entry per command that ended, naming its room and how it ended, with the `~private` notice that came while it was written under it (N145's new interim answer). No mockup | none of its own | done; brief `docs/briefs/M3.1b4.md`; closes no criterion of its own | #371 |
| **c1** popup and `/` | The completion popup above the input and its keys (DESIGN §8.2, §8.3, §8.8), with `/` and the commands that run here (the help's rows). Mockup first, `docs/mockups/m3.1c-completion.html`, for c1–c4 | item 12 (the completion popup golden, popup keys) [UX-4, UX-13]; item 20 (`Esc` delay) | done; brief `docs/briefs/M3.1c1.md`; closes item 12's popup golden and keys and item 20's `Esc` delay (by hand) | #372 |
| **c2** `#` rooms | After c1. `#` lists the joined rooms and threads of the current server, in sidebar order, matched on the start of the ID or the name shown, case ignored, at most 200; an ID that can't be typed is marked `[≈]` and inserts nothing; nothing it inserts holds a bidi control | item 9 (completion) [S-M11, decision 6] | done; brief `docs/briefs/M3.1c2.md`; closes item 9's completion part | #373 |
| **c3** `:` emoji | After c2. `:` lists the built-in gemoji names (MIT, with its notice); a choice inserts the emoji as the table has it, not through `sanitize.Ident`, which would change a joined emoji (the user, 2026-12-17), with a test that no entry holds a control, escape or bidi character | none of its own | done; brief `docs/briefs/M3.1c3.md`; closes no criterion of its own | #375 |
| **c4** server commands | After c1. `ext:command_list` in the `/` popup: asked at the first `/` on a connection, kept for one `user_id`, its wait and its failure shown; the local commands without it (DESIGN §8.8) | none of its own | done; brief `docs/briefs/M3.1c4.md`; closes no criterion of its own | #376 |
| **d1** join, leave and rooms not joined | `internal/client`, no UI: the session's `room_join` and `room_leave` writes through the outbox, and the listing of rooms not joined (`room_list {filter:"not_joined", members:true}`) as a snapshot of its own, with member counts, at most 500 rooms (DESIGN §3, §5.4, §8.4, spec 4.2.1, 4.2.2). Mockup `docs/mockups/m3.1d-rooms-not-joined.html` (agreed 2026-12-17) | item 19 (`membership.json`'s join and leave) | done; brief `docs/briefs/M3.1d1.md`; closes item 19's join and leave, `membership.json`'s `users` state left out (N150) | #384 |
| **d2** `/leave` | `/leave` (DESIGN §8.7) leaves the room or thread in view through the outbox, with a question before leaving a private one; the paths `/join` shares: without `rooms` sent as a `command`, or a notice; signed out; offline, queued | item 14 (leaving, with commands) | done; brief `docs/briefs/M3.1d2.md`; closes item 14's leaving (with commands) | #394 |
| **d3** `/join` | After d2. `/join #room` (DESIGN §8.7): a room looked up by ID, then title, among the joined rooms, then the last listing of the rooms not joined, asking for the listing once when not found; the join queued through the outbox, with its texts; join entries get no row (BACKLOG). Split at its brief (the user, 2026-12-18): opening the joined room is d4 | item 14 (joining with `/join`) | done; brief `docs/briefs/M3.1d3.md`; closes item 14's joining with `/join` (opening the joined room is d4) | #399 |
| **d4** open once joined | After d3. A room `/join` joined opens once its `room_update joined` comes, unless the user edited the draft or moved first; after an overlay, popup or question closes; the newest `/join` opens; the connection ending ends the wait | item 14 (the joined room opening) | done; brief `docs/briefs/M3.1d4.md`; closes item 14's joined room opening | #407 |
| **d5** switcher group | After d4. With `rooms`, the switcher lists the rooms not joined as a group under the joined ones, each with its member count, and `Enter` joins and opens one (DESIGN §8.4). The sidebar's heading for them stays in docs/BACKLOG.md; threads not joined go to j | item 14 (the switcher's rooms not joined) | done; brief `docs/briefs/M3.1d5.md`; closes item 14's switcher group (item 14 done with d5) | #412 |

**Changes:** 2026-12-16, row b split into b1 (the command table and
the line-break bug), b2 (server commands) and b3 (local commands); its
criteria went to b2 and b3 (the user).
2026-12-16, b2's command log moved to a new row b4, for b2's size;
b2 keeps its criteria (the user).

### M3.2: room management

Agreed 2026-12-18 (the user), at the increment's start: four slices,
one PR each, in the table's order; a5 split from a4 on 2026-12-19, so
five now. a1 holds the client's writes and draws nothing; a2 to a5 add
the commands (a5 the lookup by name for a4's), named as DESIGN §8.15
says:
the familiar chat words, chosen on the mockup
`docs/mockups/m3.2-room-management.html` (2026-12-18). The user expects
to revisit the names, so each slice keeps a command's name in one place
(the command table, the help, README and the goldens), and the client's
writes never depend on it. The mockup's decisions hold for a2 to a5.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** client writes | `internal/client`, no UI: `room_set` creating a room (top-level, private, or a thread for M3.7a1) and changing a room's title or description, sending only the fields given (`""` clears), and `room_join` and `room_leave` with a `user_id`, to add or remove someone, as outbox writes with their end events: a change checks the room's record and sends nothing when it holds, an add or remove is never checked against the members held (spec 4.2.2, 4.2.4; DESIGN §5.4). The session fixture `rooms.json` runs, and `request-errors.json`'s createRoom. Mockup `docs/mockups/m3.2-room-management.html` (agreed 2026-12-18), for a1 to a4 | item 19 (`rooms.json`, `request-errors.json`'s createRoom) | done; brief `docs/briefs/M3.2a1.md`; closes item 19 (`rooms.json`, createRoom) | #419 |
| **a2** `/create` | After a1. `/create <title>` and `/create-private <title>` on the server in view (DESIGN §8.15), local with `rooms` and sent as a `command` without it (N116); one leading `#` dropped; the new room opens through d4's follow; the private-room check (N124); `unsupported` shown, not retried | item 15 (creating a room, the private-room check; N124) | done; brief `docs/briefs/M3.2a2.md`; closes item 15 (creating a room, the private-room check; N124) | #433 |
| **a3** `/rename`, `/topic` | After a2. `/rename <title>` and `/topic [text]` on the room or thread in view, sending only the changed field; the value it has already sends nothing; `/topic` with no text clears and says what it held (DESIGN §8.15); local with `rooms`, a `command` without (N116) | item 15 (renaming and describing a room) | done; brief `docs/briefs/M3.2a3.md`; closes item 15 (renaming and describing a room) | #440 |
| **a4** `/invite`, `/remove` | After a3. `/invite @user` and `/remove @user` by `user_id` (one leading `@` dropped, a valid ID sent as typed) as `room_join` and `room_leave` with `user_id`; no question before `/remove`; `/remove` of yourself points at `/leave`; `unsupported` in words of its own, not retried (N126); local with `rooms`, a `command` without (N116); the lookup by name is a5's (split agreed 2026-12-19) | item 15 (adding and removing people; N126) | done; brief `docs/briefs/M3.2a4.md`; closes item 15 (adding and removing people by user_id; N126) | #451 |
| **a5** lookup by name | After a4. DESIGN §8.15's lookup of a person for `/invite` and `/remove`: `user_id` exactly, then the name the client keeps, case ignored, among the members of the current server's rooms it holds, through a bounded people index in the client; two matches name the IDs; the kept name in the texts | item 15 (the lookup of a person by name) | done; brief `docs/briefs/M3.2a5.md`; closes item 15 (the lookup of a person by name) | #457 |

### M3.3: mentions

Agreed 2026-12-19 (the user), at the increment's start: three slices,
one PR each, in the table's order. a1 sends mentions and highlights
them in the input, a2 adds the `@` popup, a3 shows mentions in
messages. Mockup `docs/mockups/m3.3-mentions.html`, style A chosen
(2026-12-19): a mention cyan, one of you yellow reverse video; its
decisions hold for a1 to a3.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** send | `body.mentions` of a message or a server command: the room's members whose `@user_id` (spec A.3, exact) is in the text; in a public thread its parent's members too; without a complete member list, the users memberships name plus those seen as `from` in the room, never a leaver or `~`; a message never carries a non-member or a look-alike that is not a member, a server command carries every token (N167); never `@&role` (N21) or an `@` inside a URL. The tokens that will be sent are highlighted in the input | item 2 [decision 8, UX-24, P-n4]; item 19 (`membership.json`'s members) | done; brief `docs/briefs/M3.3a1.md`; closes item 2 and item 19's `membership.json` members [decision 8, UX-24, P-n4] | #465 |
| **a2** `@` popup | After a1. The room's members, not you, each `@user_id` and name: the ID typed in full, then IDs, then names that start with the text; a look-alike ID marked `[≈]`, `looks like @…`; an ID that can't be typed inserts nothing and says why | item 6 (the popup) [V-S-3] | done; brief `docs/briefs/M3.3a2.md`; closes item 6's popup part [V-S-3] | #472 |
| **a3** in messages | After a2. `@user_id` shown as written, `(Name)` only when the name is unique and not the ID; look-alike IDs marked `[≈]`; `@&role` dim purple italic; mentions styled from `body.mentions` alone, yours yellow reverse | item 3 [S-M1]; item 6 (message text), with M0's "both marked look-alikes"; the member list's mark: M4; item 19 (`users.json`) | done; brief `docs/briefs/M3.3a3.md`; closes item 3 [S-M1], item 6's message-text part [V-S-3] and item 19's `users.json` (one entry left out, N150/N87) | #480 |

### M3.4: replies

Agreed 2026-12-20 (the user), at the increment's start: two slices,
one PR each, in the table's order. a1 opens with refactor #4 of the
M2 health review (docs/health/2026-12-15-m2.md) and adds `r` and the
reply bar, a2 folds long messages. One mockup, in a1's PR, for both:
`docs/mockups/m3.4-replies.html`.
Decisions agreed with the slice list (2026-12-20): the reply bar is a
dim row above the input, with the `REPLY → alice` badge in the status
bar; a reply stays with its room's draft across a switch; a target
deleted meanwhile turns the bar to `message unavailable` and Enter
still sends; `r` works on any message with a `message_id` but a
tombstone (`can't reply to a deleted message`), and does nothing on a
pending row, a local notice or a state row; a reply's pending row
shows its quote; a fold counts drawn lines at the pane's width; Enter
folds and unfolds, the state kept for the run, not saved; your own
messages fold too, and the `v` view shows the whole message; the mark
is `… 42 more lines · Enter`, dim (ASCII `...`). Item 12's picker
golden [UX-16] stays with M3.6a2, UX-13 was M3.1c1's, decision 1 is
M3.5a's.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** reply | First commit: refactor #4 (`(*paneData).build` in named steps, a reply target parsed once, cached by `log_id` beside the message). `r` in selection mode makes the room's draft a reply (DESIGN §8.2): badge `REPLY → alice`, a dim reply bar `↪ reply to alice: “first line” (Esc cancels)` above the input; Enter sends the post with a bare `reply_to` (spec 3.5.4), a `/command` carries `reply_to` as an argument (DESIGN §8.7); `Esc` drops the reply and keeps the text; `r` in the help; the pending row shows the quote; `e` on an unsent reply brings it back. Mockup first | item 12 (the reply golden) [UX-4] | done; brief `docs/briefs/M3.4a1.md`; closes item 12's reply golden [UX-4] | #482 |
| **a2** folding | After a1. A message over 30 drawn lines folds to 10 with `… 42 more lines · Enter` (DESIGN §8.5); Enter in selection mode or a second tap folds and unfolds | item 12 (folding) [UX-N-e] | done; brief `docs/briefs/M3.4a2.md`; closes item 12's folding part [UX-N-e] | #488 |

### M3.5: edit and delete

Agreed 2026-12-20 (the user), at the increment's start: four slices,
one PR each, in the table's order. a1 builds the save write in the
client (edit, delete and move are one write, as `message-saves.json`
drives them), a2 to a4 the keys. No mockup: the EDIT mode is DESIGN
§8.2's, `d`'s confirm one line, `M`'s picker the switcher.
Decisions agreed with the slice list (2026-12-20): `e` on someone
else's message says `can't edit someone else's message`, on a
tombstone `can't edit a deleted message`, on a server without `edit`
`this server doesn't allow editing`; on an unsent row it edits and
resends as now, on a notice or state row it does nothing. The edit
bar is a dim row above the input, `✎ editing your message (Esc
cancels)`, with the `EDIT` badge; the draft and its reply are set
aside and come back after Esc or Enter; the edit stays with its
room's draft across a switch. Enter with the text unchanged leaves
the mode and sends nothing; with no text it is refused, `empty —
press d to delete`. A pending save keeps the server's text, with a
dim `saving…` row under the message (no optimistic text); a failure
reads `failed: changed meanwhile — e edit again · x discard`. `d` is
for your own messages (`can't delete someone else's message`), works
while an embed is live, any key but `y` cancels, and `deleting…`
shows until the tombstone. `up_edits_last`: `Up` in an empty input
edits your newest loaded message in the room, else selection mode as
now. `M` works on any message but a tombstone, a pending row or a
notice (the server decides who may move what, and its refusal is
shown); the picker lists joined rooms and their threads, never the
current room; no confirm; `moved to #ops`. The help's `e` splits:
"Edit unsent message" always, "Edit your message" only when the
focused room's server lists `edit` (hidden before its server frame);
`d` and `M` the same.
**Changes:** 2026-12-20 (the user, at a1's brief): item 4's
`ext:settings` half moved to M3.8a (now a2), where the client first reads
`server.ext.settings`. 2026-12-22 (the user, in fix-edit-empty-hint):
Enter with no text says `empty — d in SELECT mode deletes it`, since `d`
in the EDIT mode types a `d`.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** saves | The outbox's save write (DESIGN §5.4): edit, delete and move, an intent holding the fields it sets and its base `log_id`; step 1 holds, step 2 `changed meanwhile`; built from the latest snapshot, every client field but `ext`, embeds by `embed_id`, a bare `reply_to` (spec 4.4, 4.13); never `ext`; it fails as a post does (`Unavailable` and `NoEdit` are new causes). No UI | item 4 (an edit sends no `ext`; `ext:settings`: M3.8a2) [P-m7]; item 5 (edit) [P-M2, V-P-6]; item 19 (`message-saves.json`, `ext-merge.json`, `ext-without-capability.json`, `request-errors.json`'s editMessage) | done; brief `docs/briefs/M3.5a1.md`; closes item 4 (`ext`), item 5 (edit), item 19 (3 fixtures and `request-errors.json`'s editMessage) | #494 |
| **a2** edit | After a1. `e` and the EDIT mode: the text loaded with no bidi control, Enter saves, Esc brings the draft back; refused while an embed is live (DESIGN §8.6); the `saving…` and failure rows (`changed meanwhile`, `e` editing again on the current text), the refusals' words; keys hidden in the help without a capability, `e` the first | item 1 (hidden by capability; `d`'s row a3's, `M`'s a4's) [UX-N-c]; item 9 (edit load); item 12 (the edit golden) | done; brief `docs/briefs/M3.5a2.md`; closes item 1's `e` row (hidden by capability) [UX-N-c], item 9 (edit load), item 12 (the edit golden) | #504 |
| **a3** delete | After a2. `d` with its confirm `Delete this message? y/N`, hidden without `edit`; `up_edits_last` in `config.toml` and README | item 12 (`up_edits_last`) [decision 1]; item 1's `d` row | done; brief `docs/briefs/M3.5a3.md`; closes item 12 (`up_edits_last`) [decision 1], item 1's `d` row | #519 |
| **a4** move | After a3. `M` in selection mode opens the switcher as a picker, `Move to…`; a save with the new `room_id`; hidden without `edit` | item 15 (moving a message); item 1's `M` row | done; brief `docs/briefs/M3.5a4.md`; closes item 15 (moving a message), item 1's `M` row | #526 |

### M3.6: reactions

Before a, in their own refactor PRs after M3.5a4: the outbox's step in
named steps, a write's end in its write, and the outbox in four files,
so `reactions` is one new write type: done (#532, #533).

Before a2, in its own refactor PR (the user, 2026-12-21, at a2's
brief): one box for overlays and popups (BACKLOG, the 2026-12-20
health review's #4). a2 was split at its brief: the `:` search is a3.

Agreed 2026-12-20 (the user), at the increment's start: two slices
(three since a2's split, below), one PR each, in the table's order.
a1 builds the reaction write in the client, with no UI; a2 the `+`
picker, a3 its `:` search. One mockup, in a2's PR:
`docs/mockups/m3.6-reactions.html`.
Decisions agreed with the slice list (2026-12-20): `+` in selection
mode on any message, your own too, not on a tombstone, notice, unsent
post or state row (`can't react to a deleted message`, `this server
doesn't allow reactions`); a popup above the input, drawn as the
completion popup, with recent emojis on `1`–`5` (first 👍 ❤️ 😂 🎉 👀,
a pick moves to the front; one list for the run, every server, not
saved) and a `:` search, prefix matches then substring, at most 8,
each emoji with its shortcode; shortcodes are gemoji's (MIT), an
embedded data file; the message's own reactions match first, keys
such as `:partyparrot:` as text, and no other key can be typed; your
own marked `[👍]`, chosen again to remove; the picker closes on a
choice; a dim `adding 👍…` or `removing 👍…` row (`(offline)` while
queued), the reactions row changed only by the server's record; a
failure as a save's; no skin tones (BACKLOG); a tap on the reactions
row still opens the `v` view.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** reaction write | The outbox's reaction write (DESIGN §5.4): an intent of adds and removes, applied to my set when written (spec 4.7, the complete set); step 1 holds; my set cut at the emoji cap, or counted and not kept, fails (N37); a tombstone fails `changed meanwhile` (N171); the set sent counts until its record arrives (N178); never written without `reactions`. No UI | item 5 (reaction) [P-M2]; item 19 (`reactions.json`) | done; brief `docs/briefs/M3.6a1.md`; closes item 5 (reaction), item 19 (`reactions.json`) | #535 |
| **a2** `+` picker | After a1 and the box refactor. `+` opens the picker (DESIGN §8.6), drawn with the one box: recent emojis on `1`–`5`, kept in memory for the run; your own marked; the adding and removing rows, the failures' words; `+` hidden in the help and the selection hint without `reactions`. The `:` search is a3. Mockup `docs/mockups/m3.6-reactions.html` | item 12 (the picker golden) [UX-16] | done; brief `docs/briefs/M3.6a2.md`; closes item 12's picker golden [UX-16] | #534 |
| **a3** `:` search | After a2. `:` in the picker searches gemoji's names (M3.1c3's table), prefix matches then substring, at most 8; an emoji whose whole name was typed first, then the message's own reactions, keys as text, odd ones in quotes (a bare `:` lists them); digits after `:` search, so `:100` picks no recent; a `no match` row; a short pane shows fewer rows, then refuses `:` | item 7 (`:100`) [V-UX-10] | done; brief `docs/briefs/M3.6a3.md`; closes item 7 (`:100`) [V-UX-10] | #549 |

### M3.7: threads

Agreed 2026-12-21 (the user), at the increment's start: M3.7a split
into slices, one PR each, in the table's order. a1 is `/thread`, a2 the
`t` key, a4 the thread's link to its message (added at a2's brief,
2026-12-21), a3 the switcher's threads not joined. No mockup.
Decisions agreed with the slice list (2026-12-21): with a thread in
view, a new one goes in the same parent room, never a thread of a
thread; it is private when the room or thread in view is private, or
any room above it that you have joined, asked for and checked as
`/create-private` does (N124), and a private
thread in a public room has no command yet (BACKLOG, "Private
threads"); `/thread` with no title gives its synopsis, and a leading
`#` stays; `t` puts the title in the input, as `e` does, badge
`THREAD`, a dim bar `↳ new thread in #general (Esc cancels)`,
prefilled with the message's first line as drawn, cut at a whole word
within 64 columns; `t` works on anyone's message but not a deleted
one; nothing is posted in the thread, and in a2 nothing links it to the
message (N12): the web client opens it with the input replying to the
message, so that the first post is the link, which a4 does too; the
switcher lists only the threads of the room in view (of its parent,
with a thread in view), first under `not joined`; `/join <name>` finds
a thread not joined by its ID only.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** `/thread` | First commit: a command's row says what it falls back on (BACKLOG, "Refactors at the start of three M3 slices", 2026-12-20 #3). `/thread <title>` makes a thread and opens it (DESIGN §8.7), from a thread beside it, private where the room or thread in view, or any room above it that you have joined, is, with N124's check; the session fixtures' `loadRoom` and `loadOlder`; by hand, M3.1a's `◦` (M3.1a B7) | item 19 (`thread-recovery.json`, `live-checkpoint.json`'s thread variant) | done; brief `docs/briefs/M3.7a1.md`; closes item 19's two thread fixtures | #556 |
| **a2** `t` | After a1. `t` on a message of the room (not a tombstone) opens a one-line thread title in the input (DESIGN §8.2, §8.6): badge `THREAD`, a dim bar, the title prefilled from the message's first line with no bidi control, the draft and its reply set aside; Enter makes the thread as `/thread` does, Esc cancels; `t` in the help only with `rooms`; nothing links the thread to the message (N12) | item 12 (the thread title golden) [UX-4]; item 9 (thread prefill) [S-M11] | done; brief `docs/briefs/M3.7a2.md`; closes item 12's thread title golden [UX-4] and item 9's thread prefill [S-M11] | #562 |
| **a4** thread's link | After a2. A thread made by `t` opens with the input replying to the message it started from (`reply_to` across rooms, spec 3.5.4), as the web client's does, so its first post is the link; the link waits in the thread when it does not open by itself, and stays through apron-tui's own commands; none in a thread that came back public when asked for as private; a tap on the quote of a message in another room says which room (going there: docs/BACKLOG.md); N12's interim answer changes | none of its own | done; brief `docs/briefs/M3.7a4.md` | #566 |
| **a3** switcher's threads | After a4. `Ctrl+K` lists the threads not joined of the room in view, from a thread the topmost room's (`room_list {parent_room_id, filter:"not_joined", members:true}`, DESIGN §8.4), first under `not joined`, above every server's rooms, with their member counts and state rows of their own, and Enter joins one; `/join` does not look among them; moved from M3.1d, 2026-12-17 | item 14 (a room's threads) | done; brief `docs/briefs/M3.7a3.md`; closes item 14's room's threads | #568 |

### M3.8: read cursor sync

Agreed 2026-12-22 (the user), at the increment's start: M3.8a split into
two slices, one PR each, in the table's order. a1 takes the cursor the
server sends, a2 sends yours. No mockup, and no setting: aprond sends
your cursor to every member of the room, which the spec allows, and the
guide says so (a2).
Decisions agreed with the slice list (2026-12-22). a1: counting starts
at the later of the saved cursor and the server's; in the room in view
the count clears and the divider stays; a mention that an edit added to
a message already read (N99) stays until it is drawn here; the `◦` of a
thread not opened clears when your cursor reaches its newest change.
a2: only what you read here is sent (a view, `/read`, `/read all`, `m`), never
a position the client assumed; the first at once, then at most one per room
per second; what was read offline goes after the reconnect, and what a quit
left unsent at the next start, only where the server reports an older cursor;
`/read all` syncs a thread not opened only up to a message held here, and not
at all with none; in a room whose history failed to load, `/read` and `m` are
sent, but no read by drawing until it recovers (N122); the return from the
editor sends nothing (N107, whose idle half is M3.9a's); `/read` stays local
(N116).
Both: `reads.log` has a line for each cursor received, sent, and held
back or dropped, with the reason (DESIGN §4.5 lists the few without a
line); other users' cursors are not logged there.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** cursor received | Your own `read_message_id` from an `activity` notification moves `R` forward and is saved (DESIGN §4.5, spec 4.6); counting starts at the later of the saved cursor and the server's, in rooms and threads: a cursor that comes before the room's first recovery ends starts the count, a later one only moves `R` forward and is saved, also past the newest message; a live message rings all the same; in the room in view the count clears and the divider stays; a mention an edit added to a read message stays until drawn here; a thread's `◦` clears when the cursor reaches its newest change; other users' ignored, and one under an earlier user_id of the account; counts survive a reconnect and a restart; `reads.log` lines | item 11 (the cursor received) [P-n6 (cursors), N14] | done; brief `docs/briefs/M3.8a1.md`; closes item 11 (the cursor received) [P-n6 (cursors), N14] | #570 |
| **a2** cursor sent | After a1. `activity {room_id, read_message_id}` for what you read here (a view, `/read`, `/read all`, `m`), on a live connection, with `activity` and unless `server.ext.settings.read_cursors` is false, which is read only with `ext:settings` (moved from M3.5a1), and not while `invisible` (N185); the first at once, then at most one per room per second, 20 per second in all; a failed room's reads by viewing held (N122); again after a reconnect or a restart only where the server is behind; a quit does not wait; `/read` stays local and the editor's return sends nothing (N116, N107); the guide's privacy note; `reads.log` lines | item 11 (the cursor sent); item 4 (`ext:settings` ignored without it) [P-m7] | done; brief `docs/briefs/M3.8a2.md`; closes item 11 (the cursor sent) [P-n6 (cursors), N14], item 4 (`ext:settings`) [P-m7] | #574 |

### M3.9: presence: idle and typing

Agreed 2026-12-22 (the user), at the increment's start: two slices, one
PR each, in the table's order: a tells the server when you are idle, b
sends and shows typing. a has no mockup, b starts with one. b was split
on 2026-12-22, once its mockup was agreed: b1 shows, b2 sends.
Decisions agreed with the slice list (2026-12-22), for a: only
`idle_after` without input reports idle, not the loss of focus alone,
but a new connection that starts with nobody attending is reported at
once (spec 4.5.3); reported while your status is `invisible` too;
no new idle report is sent while the editor of the Preferences is open
(one owed from before still goes), and its return counts as input, and
so for a sign-in from inside the UI; a report refused with `retry_after`
is sent after the wait, as things are then; nothing new on screen, and
no setting: the guide says it.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** idle status | First commit: refactor #3 (`fitStatus` as a list of parts). With `status`: `status {idle: <seconds since the last input>}` after `idle_after` without input (losing focus alone is not reported), `idle: false` at the next; at once on a new connection that starts unattended; after a `retry_after`, the state as it is then, and after another error or no answer only the next change; no new report while an editor or a sign-in holds the terminal, whose return counts as input, sends `idle: false` only where the server was told idle, and reads nothing (N107); also while `invisible`; `tail` sends none yet; the guide says that others see it. No mockup | item 16 [N107]; item 19 (`status.json`'s idle cases) | done; brief `docs/briefs/M3.9a.md`; closes item 16 [N107], item 19 (`status.json`'s idle cases) | #578 |
| **b1** who is typing | After a, and after the hand-check runner has a step that makes a user type (its own PR). `activity`'s `typing` from others in the room or thread in view, never your own echo, as the last part of the status bar's left side, in the room the rest and the key hint leave, as the agreed mockup draws it; a name another user has too is shown as the ID, as is an empty one and one that starts with `~`, `@` or `#`; kept: 50 a room, 1 000 a connection | item 1 (the "Show typing" row of DESIGN §8.9); [P-n6] (typing echo); [UX-N-d]; item 19 (`core-session.json`'s typing) | done; brief `docs/briefs/M3.9b1.md`; closes item 1 (the "Show typing" row of DESIGN §8.9), [P-n6], [UX-N-d], item 19 (`core-session.json`'s typing) | #581 |
| **b2** your own typing | After b1. Typing sent for a new message or a reply (spec 4.6): a start when the draft's text changes, again at a change 12 s or more later (6 s until `docs/briefs/fix-typing-send-limit.md`), and a stop as soon as it is no longer a message draft of that room (sent, cleared, made a command, set aside, another room); not for a command, an edit, a thread's title or a search, nor while your status is `invisible` (N191); a change that cannot be sent is dropped; nothing on quitting; always sent, no setting (the mockup's 7 and 8) | item 1 (the "Send typing" row of DESIGN §8.9) | done; brief `docs/briefs/M3.9b2.md`; closes item 1 (the "Send typing" row of DESIGN §8.9) | #587 |

### M3.10: copy and links

Agreed 2026-12-22 (the user), at the increment's start: M3.10a split
into three slices, one PR each, in the table's order: a1 copies a
message, a2 lists its links, a3 follows Apron links. No mockups. b is
one slice (the user, 2026-12-23). M3.12 waits until b is
merged (the user, 2026-12-22, after a1). Right after b comes c (the
user, 2026-12-22; its row agreed 2026-12-23), and then, before M3.12,
"Show the title of a `#room_id` you have not joined, and follow it" (a
request of docs/BACKLOG.md until slice e) and "Show an Apron link in a
message as a short label" (one until slice f; the user, 2026-12-23): d
and e are the first, f the second, built in that order (the rows agreed
by the user, 2026-12-23). e is a slice of its own because it asks the
server: a thread not joined is in no list until `Ctrl+K` in its room, so
d alone leaves most of them a bare ID. After M3.12a and then l comes
m, the quote of the message a link leads to (the user, 2026-12-23; l put
between them 2026-12-26). M3.12c was to follow m; it is built beside l and
before m instead (the user, 2026-12-26).
Before M3.12 come two more requests, "Show a room's title before its ID"
(g) and "Read a room before joining", from links too (h to k; the user,
2026-12-24), both out of docs/BACKLOG.md, built in that order. Tried on
2026-12-24:
aprond (`b9ca7aa`) and the public demo answer `history` for a room and a
thread not joined, and reading joins nothing. aprond delivers nothing live
there, takes a post or a reaction without joining its author, and answers
`Unknown room` for a private room and an unknown one alike.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** copy | `y` in selection mode copies the message's text as drawn (DESIGN §8.6, §9.3), whole, its lines not wrapped, without the marks around code, a table as one line per row, and asks before more than one line; on an unsent row (from M2.3b2), a sent row, a command's row and an edit's save row it copies the text as typed; the 100 KiB limit | item 8 (the copy limit, for `y`) [V-S-7]; item 10 (`y` copies drawn text) [S-M10]; item 20 (OSC 52 from `y`, by hand) | done; brief `docs/briefs/M3.10a1.md`; closes item 8 (`y`'s limit) [V-S-7], item 10 (`y`) [S-M10], item 20 (`y`) | #588 |
| **a2** links view | After a1. `o` opens the view of a message's links: a URL from column 0, the shell-characters warning, the 100 KiB limit, what it lists is what it copies; a local browser is started when there is one (DESIGN §9.3); a shared file's `url` is listed too (spec 4.8.4), and Apron links are only copied until a3 | item 8 (the `o` view) [V-S-7, V-UX-9]; item 10 (`o` lists what it copies) [S-M4]; item 20 (OSC 52 from `o`, by hand); item 21 (`o` lists an upload's `url`) | done; brief `docs/briefs/M3.10a2.md`; closes item 8 (the `o` view) [V-S-7, V-UX-9], item 10 (`o`) [S-M4], item 20 (`o`), item 21 (`url`) | #591 |
| **a3** Apron links | After a2. Apron links in the `o` view (spec A.4): each says where it leads; the first `server`; `Enter` switches to a room you are in, on any listed server, and selects a message it names; otherwise it copies and says why; a link never joins, connects or signs in, and one with `token` is only copied | item 10 (Apron links) [S-L9] | done; brief `docs/briefs/M3.10a3.md`; closes item 10 (Apron links) [S-L9] | #597 |
| **b** links | `L` copies a message link in selection mode, and a room link (on a heading a server link) in the sidebar cursor, without the address's query (spec A.4, N125); a followed link without a query finds the listed server that has one; `/log` opens the server panel, never a local `/server` (DESIGN §8.15); `#room_id` in text shows the title of a room in the sidebar (spec A.3). No mockup | item 17 | done; brief `docs/briefs/M3.10b.md`; closes item 17 | #601 |
| **c** `$BROWSER` | After b. In the `o` view, `Enter` on a web link runs `$BROWSER` when it is set, in place of the local browser, and still copies. The value is one command split at spaces (no quotes or `%s`), the URL its last argument, with no shell and no terminal; a run that fails within 15 s is said in the status bar. Suspicious, non-web and Apron links never reach it, and the sign-in does not use it. No mockup | none of its own; extends S-L4 (DESIGN §9.3) | done; brief `docs/briefs/M3.10c.md`; closes no §12 item | #608 |
| **d** known rooms | After c. `#room_id` in text shows the title of a room or thread not joined, once a list the client asked for has named it (spec 4.2.1, A.3); titles learned are kept, at most 500 from earlier lists, until sign-out, another account or a server without rooms. The `o` view lists each `#room_id` drawn as a room, joined or not, with the Apron link to it as its address, and `Enter` acts as on that link (DESIGN §9.3): it goes to a room you are in, else copies and says why, never joining. `/join <id>` takes a known room or thread by its ID before the titles of rooms not joined. Nothing new is asked of the server. No mockup | none of its own; extends item 17 | done; brief `docs/briefs/M3.10d.md` | #612 |
| **e** ask for unknown ones | After d. For a `#room_id` on screen that no list has named, the client asks the server about that one room (`room_list` with `room_id`, spec 4.2.1), without a key press and never joining: each ID once per connection, at most 8 per message, 4 at a time and 64 per connection; as written until the answer, and after a failure, with nothing said; it stops until the next connection when the server says to slow down, refuses the ask as unsupported or denied, or ignores the filter. A known thread not joined that is renamed shows its new title, from `updated` (spec 4.2.3; N197; the user, 2026-12-23). No mockup | none of its own; extends item 17 | done; brief `docs/briefs/M3.10e.md`. About 620 added non-test lines with comments, past the brief's 500, the rename kept in this slice (the user, 2026-12-23) | #618 |
| **f** short label | After e, on a mockup first. An Apron link to a room or thread in the sidebar, or to a message there, is drawn as `↗ Message in #ops` or `↗ #ops`, with the server's name when it is not the message's own; a link's own text stays before it, `text <↗ #ops>`. Every other link stays as written, and `y`, `v`, `o`, code and `tail` keep the address (an exception to DESIGN §9.3). The mockup, `docs/mockups/m3.10f-link-labels.html`, is agreed: each name cut at 24 cells, `link:` in ASCII mode, a thread after its room, the room ID where two labels look alike and the address where they still do, the server's host where two share a name, the label in the reply quote and the reply bar too (the user, 2026-12-23) | none of its own; extends item 10 [S-L9] | done; brief `docs/briefs/M3.10f.md` | #623 |
| **g** titles first | After f, on a mockup first (`docs/mockups/m3.10g-titles-first.html`). The title of a known room is the prominent part and its ID the light one: in a message `#Friday deploy`, without the ID and underlined without color; in the `o` view `#` and the title, `not joined`, then the ID, with `not joined` shown at 44 columns, also on an Apron link's line, which names the server only when it is not the message's own. Where a title can't stand for one room (DESIGN §4.3) the ID is drawn as today; `y` copies the ID as written. The mockup is agreed: in the `o` view a title is cut at 24 cells and the ID left out where it does not fit, and the server is named only when it is not the message's own (the user, 2026-12-24) | none of its own; extends item 17 | done; brief `docs/briefs/M3.10g.md`; closes no §12 item | #629 |
| **h** read without joining | After g. `internal/client`, no UI: a room or thread not joined is read through its history (spec 4.3) when asked, the newest page and older ones, with no `room_join`, nothing counted or saved for it until it is joined; read again after a reconnect; a refusal is reported; joining it later leaves no silent gap: what was sent between the read and the join is fetched, never counted as held. No mockup | none of its own; extends item 14 | done; brief `docs/briefs/M3.10h.md`; closes no §12 item; older pages (B13) kept in this PR, agreed by the user 2026-12-24 at about 600 code lines; 645 after review fixes | #631 |
| **i** open to read | After h. `Enter` in the switcher on a room or thread not joined opens it to read in place of joining it (changes item 14 and DESIGN §8.4, §12). A fixed line above the input, `not joined: new messages don't show · /join`; `/join` with no name joins the room in view; `R` reads it again, with no polling; a dim row in the sidebar while it is open, without a number, a thread's under its room when that is listed, else at the end of its server's rooms. Nothing marks it read or sends typing. Everything that changes the room or its messages is refused, the draft kept, until k. It is not opened again after a restart, a sign-out or as another account. One PR, `R` on a message built last: past 700 non-test lines it becomes i2 (the user, 2026-12-24). The look is agreed on g's mockup: the row dim and in italics (the user, 2026-12-24) | item 14 (the switcher opens to read) | done; brief `docs/briefs/M3.10i.md`; closes item 14 (Enter in the switcher opens to read, `R` reads again, `/join` joins the room in view; no write without joining, which is k's) | #640 |
| **j1** links open to read | After i. `Enter` in the `o` view on an Apron link or a `#room_id` to a known room or thread not joined, on a listed server that is live and has rooms, opens it to read and selects the message a link names when it is held, else says that it is not loaded once a read completed. An `Enter` that opens copies nothing. From a room open to read, a second one takes its place; a link to the room already open reads it again. It never joins; a link with `token` is still only copied (DESIGN §9.3), and until j2 so is one to a room not known. Split from j2 by the user, 2026-12-24. No mockup | none of its own; extends item 10 [S-L9] | done; brief `docs/briefs/M3.10j1.md`; closes no §12 item (extends item 10: `Enter` on an Apron link to a known room not joined opens it to read) | #645 |
| **j2** links to unknown rooms | After j1. `Enter` there on a room not known asks the server about that one ID first (`room_list` with `room_id`): the view stays, with `asking about` and the ID, and the room opens to read at the answer; any other key cancels. A refusal, no answer and a server's wait are shown in the view, and nothing is copied; a server's wait also holds back the next asks of that server. An ID over 4 096 bytes is not asked about. It never joins. No mockup | none of its own; extends item 10 [S-L9] | done; brief `docs/briefs/M3.10j2.md`; closes no §12 item (extends item 10: `Enter` on an Apron link to a room not known asks about it and opens it to read) | #648 |
| **k1** posting joins | After j2. A post, a reply or a reaction in a room only read joins it at its turn, without a question, then goes, as the web client does (a post without joining is not delivered back to its author, spec 4.2.2); a refused join sends nothing: the post stays as a failed row, a reaction's refusal is said in the status bar. The empty input says `posting joins`. Not connected, all three are refused, the draft kept. Split from k by the user, 2026-12-25. No mockup | none of its own; extends item 14 | done; brief `docs/briefs/M3.10k1.md`; closes no §12 item (extends item 14: a post or a reaction in a room open to read joins it first) | #651 |
| **k3** ask before joining | After k1, before k2. A message, a reply or a reaction in a room only read asks in the status bar before anything is queued: `posting joins #ops, and its members see it: join and send? y/N`. `y` joins and sends; any other key, `Enter` included, sends nothing and keeps the draft. Always, with no setting; `/join` and `R` on a failed row don't ask, nor does a second message while the first one's join runs. Reverses k1's "without a question" (the user, 2026-12-26). No mockup | none of its own; extends item 14 | done; brief `docs/briefs/M3.10k3.md`; closes no §12 item (extends item 14: a post or a reaction that joins a room open to read asks first) | #656 |
| **k2** changes join first | After k3. In a room only read, editing and deleting your own messages and starting a thread from a message (`e`, `d`, `t`) ask k3's question, and `y` joins the room as a post does (k1), then the change goes; a deletion has one question for both. So deleting an old message of yours there joins the room, which its members see. A refused join leaves an edit or a deletion as a failed row, as a message; a thread is not made, and the status bar says why. Every command that acts on the room stays refused until you join, `/rename`, `/topic`, `/thread`, `/mute` and the server's own among them, as do moving and marking read (the user, 2026-12-26). No mockup | none of its own; extends item 14 | done; brief `docs/briefs/M3.10k2.md`; closes no §12 item (extends item 14: an edit, a deletion or a new thread in a room open to read asks, joins it, then goes) | #662 |
| **l** terminal links | After M3.12a (the user, 2026-12-26). A web address in a message is written as a terminal link (OSC 8), so that a ⌘-click in rex on the Mac or a tap on iOS opens all of it, also where it wraps. Only on an `http` or `https` address that apron-tui can open, and only where the visible text is exactly that address: this changes the security rule of DESIGN §8.5, §9.1 and §9.3 (the user, 2026-12-26). `terminal_links` in `config.toml`, on by default, turns it off. Terminal.app and Ghostty are tried by hand in this slice, the result in docs/TERMINALS.md; a bad one goes to the user before the merge. Also in the `o` view; two addresses drawn side by side, one with other text against it that could read as part of it, and one over 2,048 bytes have none; `o` still lists them. The help has a note on it. No mockup | none of its own; changes UX-N-b and V-UX-9 (DESIGN's findings tables) | done; brief `docs/briefs/M3.10l.md`; closes no §12 item (changes UX-N-b and V-UX-9: apron-tui writes an OSC 8 link on a web address it can open, where the text shown is that address) | #680 |
| **m** link quotes | After l, on a mockup first (`docs/mockups/m3.10m-link-quotes.html`). Under a message, a quote of each message it links to, for the first three, a message linked twice quoted once: two dim rows, `#ops · Bob · Sat Dec 19 13:31`, then the first line of the text (a message without text: its embeds' labels, such as `[upload: error-rates.png]`). `↗` (ASCII `^`) stands in the gutter column and the second row has no gutter mark, so that a message's text can't fake one; a display name is drawn from column 0 and may start with `↗`, so one that would read as a quote's or a reply's first row (`↗`, `↪`, `^` or `>` and a space, or `^` or `>` alone) is followed by its ID. In the quote's first row so is a name or a title that holds the row's ` · `, and an author's name over 24 cells, which the row cuts. Only where the link has a short label (f) and the client holds the message; nothing is asked of the server. It follows an edit, goes with a delete or a sign-out, and has no quote of its own. Its rows don't count towards the 30 lines that fold a message, and stay visible when it is folded. Not in a reply's quote, the `v` view, `y` or `tail`; no key and no click of its own. The names and the text are sanitized, and docs/GUIDE.md describes it. Brief and code only once l is merged, since both change the message pane. The mockup is agreed (the user, 2026-12-26) | none of its own; extends item 10 [S-L9] | done; brief `docs/briefs/M3.10m.md`; closes no §12 item (extends item 10: a message that links to another has a quote of it) | #687 |

The visible decisions of l, agreed by the user on 2026-12-26; the server
panel's description, which 2 does not name, has no links either:

1. **Which addresses.** Those that `Enter` in the `o` view may open in a
   browser. In `text <url>` only the address is the link, never the text.
   None on a `[suspicious link]`, on another scheme (`file:`, `mailto:`),
   or on any address on the Apron links' host: those can carry a token,
   and `o` follows them in apron-tui.
2. **Where.** The message pane, threads included, and the addresses in the
   `o` view, which wrap too. Not in the `v` view, code, a reply quote,
   `tail` or the sign-in; terminal embeds stay as they are (DESIGN §9.4).
3. **An address not wholly on screen has no link:** scrolled partly out of
   the pane, folded, or partly covered. Its last rows alone could read as
   another site's address. Once all of it shows, it is a link. Nor has one
   with other text against it that could read as part of it, as
   `<https://good.example>.evil.example`, or one right beside another.
4. **Look.** Unchanged. A terminal may underline a link under the pointer.
5. **Clicks and taps.** In rex on the Mac a plain click still selects the
   message, and a ⌘-click opens the address. On iOS a tap on an address
   opens it and no longer selects the message; a tap beside it still does.
   The help and docs/GUIDE.md, which says that a tap never opens a link,
   say so.
6. **The setting.** `terminal_links = true` or `false`, shown in the
   Preferences and applied by `r` there. The links do not depend on
   `mouse`, on color or on ASCII mode, and no terminal is detected: one
   that does not know OSC 8 should ignore it.

### M3.11: window title

Agreed 2026-12-16 as a row of M3.1 and made an increment of its own on
2026-12-18 (the user), built after M3.10: one slice. Its item is of "Design
coverage", M3.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** window title | `apron-tui (3)` with `title_unread = true` (DESIGN §8.1), counting what the terminal's unread record counts: what the bell rings for under `notify_about` (mentions, replies to you and private messages by default). Built in parallel with M3.12c2, an agreed exception for this slice alone (the user, 2026-12-27). No mockup | item 18 | done; brief `docs/briefs/M3.11a.md`; closes item 18 | #699 |

### M3.12: image previews

Pulled forward from docs/BACKLOG.md on 2026-12-22 (the user), and built
after M3.10 (the user, later that day), but for M3.12a and b, which come
before M3.10l, and c1 to c3, built beside M3.10l and before M3.10m (the user,
2026-12-26). The file card it hangs from was M4's, and moved here the same
day (the user); its hint `o: link` names the `o` view that M3.10a2 builds.
Agreed with it: kitty graphics where the terminal has them, half-blocks
elsewhere (sixel or iTerm2 images where Bubble Tea finds them); loaded with
`p`, never by itself (an "always show" setting may come later); at most 40
columns and 12 rows; a message with several opens them together, at most the
first ten files that have a preview, the cards after them keeping only
`o: link` (the user, 2026-12-26; M3.12c2); one stays open until
closed, or until its file or message goes (M3.12c2); a failure is one line,
and `p` tries again; only `og.image` on
the server's origin is fetched (M3.12d adds the addresses that the server
lists, the user, 2026-12-27), which loosens D§9.5, also where it names the
file itself (the user, 2026-12-26: aprond makes no thumbnails); a file without
one is never fetched; WebP is read too (`golang.org/x/image/webp`, a new
dependency), and a GIF's first frame (the user, 2026-12-26). "Save an
attachment to disk" stays undecided. A test program showed on 2026-12-22, in
rex on the Mac, that Bubble Tea v2.3.0's `View.Images` scrolls and clips a
picture in a pane. That version did not pick kitty in rex by itself; 2.4.1
does, also over ssh (tried 2026-12-28 on one machine, not yet from another:
row c3). Mockup: `docs/mockups/m3.12-image-previews.html`.

A picture over the whole screen, a request of docs/BACKLOG.md until its
rows here, was split in two (the user, 2026-12-27): e1 shows it, e2 makes it
larger and moves over it. Both come before c3. M3.12a, b and c started
before M3.10's last slice.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** the file card | The `upload` row of D§8.10 in place of the label `upload: <title>`: title, the type of `og.video` or `og.audio`, the hint `o: link`, `uploading…` without a `url` that `o` lists, `og.description` in a second row. The `v` view draws it without the hint; one-line places keep the label. Nothing fetched, and other embeds keep their label. No mockup of its own (the previews' step 8). Brief `docs/briefs/M3.12a.md` | item 21 (the card) | done | #672 |
| **b** fetch and decode | `og.image` fetched under D§9.5's rules, also where it names the shared file itself, as aprond's does: the server's own origin only, `http` only from a loopback server, one GET with no credentials, proxy or redirect. Within 20 MiB, 25 million pixels, 30 s and 320 MiB of memory for a decode (the last from the code review; interim, docs/BACKLOG.md), its header checked before the decode, one decode at a time, then decoded (PNG, WebP, a GIF's first frame, and JPEG, turned upright as its EXIF orientation says); fixed words for a failure; fuzz tests and a decompression bomb. Two packages that nothing calls yet: c connects them to the client. Built in parallel with a, an agreed exception (the user, 2026-12-26). Nothing on screen yet. Turning upright is in: 487 non-test lines without comments and blank lines (614 with them), against the brief's 500; 596 (769) with the reviews' fixes (it stays: the user, 2026-12-26) | item 21 (fetch and decode) | done | #679 |
| **c1** shrink, queue, keep | c split into three (the user, 2026-12-26), built in this order. Nothing on screen yet. A decoded picture is made small enough to keep before the next one is decoded; the client fetches one preview at a time for each server's session, in the order asked, and stops when the caller cancels or the session ends; the pictures kept have one memory limit for all servers, those longest out of view dropped first (D§4.6). Connects b's packages to the client | item 21 (its limits) | done; brief `docs/briefs/M3.12c1.md`; closes item 21 (its limits) | #686 |
| **c2** draw it | After c1, and built once M3.10m is merged. `p` opens and closes a message's previews, the first ten files that have one; each is fetched only while its card is on screen; the hint beside `o: link`; loading and failure lines; a picture smaller than the box keeps its natural size; clipped by the pane and by what lies over it; a dropped one fetched again when back in view, its rows kept; kitty graphics also in rex where `$TERM_PROGRAM` names it, sixel or iTerm2 images where Bubble Tea finds them, half-blocks elsewhere, none in ASCII mode or without colors. One slice of about 550 lines (the user, 2026-12-27); built, it adds about 1 120 non-test lines, comments and blank ones counted; the user kept it one PR (2026-12-27). Before it a tooling PR: the hand-check runner shares a real picture and can start the client with half-blocks | item 21 (the drawing) | done; brief `docs/briefs/M3.12c2.md`; closes item 21 (the drawing) | #694 |
| **d** pictures from the server's media addresses | After c2, before c3 (the user, 2026-12-27). Where the server lists `ext:media`, a preview is also fetched from an address in its `ext.media.origins`, under the same rules and limits as from its own: no credentials, no redirect; a loopback address only from a loopback server; nothing from a `ws://` server elsewhere. The list is that of the newest `server` frame; a picture drawn before its address left the list stays until closed, others close. The upload limits of `ext:media` are not part of it. No mockup: nothing new on screen | none of its own; widens item 21's rule on where a preview may come from | done; brief `docs/briefs/M3.12d.md`; closes no §12 item of its own (widens item 21) | #700 |
| **e1** the picture over the screen | After d, before c3 (the user, 2026-12-27). `v` on a message whose previews are open shows its first picture over everything above the status bar, else the text as today; `p` in the view switches between the two, `Tab` and `Shift+Tab` go round the message's pictures, and closing leaves the room's previews as they were. The picture is whole, never enlarged, under one line: who, when, the file's name, which of how many. It is fetched again by the previews' rules, and one copy at its own size, at most 96 MiB (25 million pixels), is kept while it is in view; so `v` alone still fetches nothing. Loading and failure lines; `Enter` tries a failed one again. When its message or file goes, or at a sign-out, the view goes to the text. With half-blocks the same, `coarse`; only text without colors or in ASCII mode. The mockup, `docs/mockups/m3.12-picture-view.html`, is agreed (the user, 2026-12-27) | none of its own; extends item 21 | done; brief `docs/briefs/M3.12e1.md`; closes no §12 item of its own (extends item 21) | #705 |
| **e2** its size, and moving over it | After e1. `Enter` goes on to the full width, then to actual size, then back, a step that would look about the same left out. Where the picture is larger than the screen, the keys that scroll, with `h`, `l`, Left and Right, and the wheel move over it, and the top line says how far. The mouse is apron-tui's only while there is something to move over, and the room drops what is left of a swing after such a view closes. A resize, and `p` to the text and back, keep the size and the place. On a picture a narrow status bar gives up the guest mark, the server's name and `live` for the hint that names its keys. One PR (the user, 2026-12-28). The same mockup | none of its own; extends item 21 | done; brief `docs/briefs/M3.12e2.md`; closes no §12 item of its own (extends item 21) | #710 |
| **c3** taps | After c2, and after e2. A tap on a card's `p` hint acts as `p`: on the hint's own cells only, at the first tap, and only when the cell holds the same words of the same message at the release; nothing new on screen. Kitty graphics in rex over ssh, once planned here, need nothing of ours: Bubble Tea 2.4.1 finds rex by the name it answers with. Tried 2026-12-28 over an ssh login on one machine, not yet from another; dropped from the slice (the user, 2026-12-28) | item 21 (the rest) | done; brief `docs/briefs/M3.12c3.md`; closes item 21 (the rest) | #725 |

### M4.1: editing the input

Agreed 2026-12-28 (the user): editing and attaching are designed together,
since both change the input. Mockup: `docs/mockups/m4.1-input.html`, whose
decisions are agreed (the user, 2026-12-28). The room switcher moves to
`Ctrl+O`, so that `Ctrl+K` can delete to the end of the line. The key review
later that day changed some of its keys: `docs/KEYS.md` is the agreed list,
and holds where the two differ.

From the repo health review of 2026-12-28 (`docs/health/2026-12-28-m3.md`,
all six accepted by the user that day), refactors that change nothing on
screen:

- before M4.1a, a small pull request of its own: a map of `internal/ui`
  (its `doc.go`), the client's brought up to date, and a test that both name
  every file (#6; done, #735);
- M4.1a1's first commit: an unsent row's keys written once (#2). In the same
  slice, the menu, the switcher and the completion popup take the switcher's
  key from the binding table;
- M4.1e1's first commits: one list of what the selected row offers (#1), then
  what gives way in the status bar, as data, each piece under cognitive
  complexity 40 (#4);
- M4.1b's first commit: the draft as a type of its own (#3).

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** the keys | The key review, agreed 2026-12-28 on `docs/mockups/m4.1a-keys.html`, the list in `docs/KEYS.md` (BACKLOG "Review every key", which d2 closes); split in two that day, before the build (the user). The keys that need no new screen: `Ctrl+O` opens the room switcher everywhere (`Ctrl+K` still does too, and from d1 only with no text after the cursor); `n` and `Alt+A` go to the next unread room, but not to a muted one without a mention; `Alt+Up` and `Alt+Down` to the previous and next room; `Down` on the newest message goes back to the input; `c` copies, `d` also drops an unsent message; `Ctrl+/` is help, `/prefs` the Preferences; the badges say `WRITE` and `MESSAGES`, and the hints and the help name the new keys (`Esc messages`, `i write`, `d discard`); `x` still drops an unsent message, and `Alt+Up` and `Alt+Down` no longer step through what you sent. The new keys of all the slices are checked here, in rex on the Mac and the phone and in Terminal.app, and get their steps in `keys --record`. With that check go BACKLOG "Phone checks of `apron-tui keys`", which this slice closes, and "Record the terminals again" for rex and Terminal.app, which stays open for Ghostty | none of its own | done; brief `docs/briefs/M4.1a1.md`; closes no §12 item of its own | #738 |
| **a2** the `/` list | Right after a1. `/` on a message or in the room list lists the commands, and runs one while the draft stays in the input. The same mockup. A command that takes words gets them in the line, then `Enter`; most that take none run with one `Enter` from the list, in an empty input's list too (not `/leave` and `/quit`) | none of its own | done; brief `docs/briefs/M4.1a2.md`; closes no §12 item of its own | #742 |
| **e1** what a row offers | Right after a2. The message menu, split in three before the build (the user, 2026-12-29), so that a key goes only once what replaces it is merged. First the two refactors above, which change nothing on screen: one list of what the selected row offers, read by the keys and the hints, and what gives way in the status bar, as data. Then two small additions: `c` in the room list copies a room's or server's link (`L` still does too until e3), and `/refresh` reads a room open to read again (`R` still does too until e3). | none of its own | done; brief `docs/briefs/M4.1e1.md`; closes no §12 item of its own | #744 |
| **e2** the message menu | Right after e1. `Enter` on a message or a notice, or a second tap on it, opens a menu of what can be done with it, at the message, the likeliest action first, each with its letter if it has one, with a row for reading a room open to read again. What can never be done to the message is left out; what is refused only for now stays, and says why when chosen (the user, 2026-12-29). A tap on a row chooses it. The hints name `Enter`. Every old letter still works. The rows that are no message are e4's: the slice was split for its size before the build (the user, 2026-12-29). The same mockup | none of its own | done; brief `docs/briefs/M4.1e2.md`; closes no §12 item of its own | #746 |
| **e4** the menu on the other rows | Right after e2, before e3. `Enter` on a gap or an older row opens the menu, `Load them` first, then `Mark read past them`; on a failed row, and on a `history unavailable` row or its notice, it tries again at once, but opens the menu where `R` would send as another account, that action first; on the other unsent rows, one that waits for the message above among them, and on a row just sent or a command's line, it opens the menu too (the user, 2026-12-29). A retry sends nothing when a reconnect has just signed you in as another account and the screen does not know yet (the user, 2026-12-29). The hints and the rows' own words name `Enter`. Every old letter still works. The same mockup | none of its own | done; brief `docs/briefs/M4.1e4.md`; closes no §12 item of its own | #751 |
| **e3** the letters that go | Right after e4. `v` and the menu show a message's picture without `p` first, and the menu there also has `Read as plain text`, which downloads nothing (the user, 2026-12-29). Then `L`, `M`, `R`, `x`, `S`, and `m` on a message go (`L` and `S` in the room list too), since the menu, `Enter`, `d`, `F3`, `/log`, `/read`, `/refresh` and `c` do their work. The same mockup | none of its own | done; brief `docs/briefs/M4.1e3.md`; closes no §12 item of its own | #759 |
| **b** keys | Move by a word, to the start and end of the line typed (`Ctrl+A`, `Ctrl+E`) and of the row on screen (`Home`, `End`); delete a word (`Ctrl+W`, `Alt+Backspace`) and the character after the cursor. `Alt` with one of these keys edits instead of acting as `Esc`, then the key. Takes the basics out of BACKLOG "Key profiles" | none of its own | done; brief `docs/briefs/M4.1b.md`; closes no §12 item of its own | #754 |
| **c** rows | The input breaks lines between words, `Up` and `Down` move by the rows on screen, and a click or tap places the cursor. Holds BACKLOG "Wrap the input at word breaks" and "A tap in the input puts the cursor at the tapped column", with their tests | none of its own | done; brief `docs/briefs/M4.1c.md`; closes no §12 item of its own | #767 |
| **d1** undo and the delete keys | Right after c. Undo and the editor were split in two before the build, for their size (the user, 2026-12-30): this slice and d2. `Ctrl+Z` takes back typing, a deletion or a paste (`Ctrl+/`, the same key as `Ctrl+_` in older terminals, is help). `Ctrl+K` deletes to the end of the line when text follows the cursor, and opens the switcher otherwise; `Ctrl+U` deletes to its start, and `Ctrl+Y` puts back what was deleted, so the mouse is `/mouse` alone from here, and the welcome screen, which has no commands, leaves the mouse to the terminal (the user, 2026-12-30). The last slice that moves keys | none of its own | done; brief `docs/briefs/M4.1d1.md`; closes no §12 item of its own | #772 |
| **d2** the editor | Right after d1, before M4.2a5. `Ctrl+X` then `Ctrl+E` opens the input's text (a draft, a reply, an edit, a title, the command line) in `$VISUAL`, `$EDITOR` or `vi`, and saving puts it back without sending; `Ctrl+G` does it too, where it arrives (zellij, and Chrome on a Mac, take it). Closes BACKLOG "Review every key" | none of its own | done; brief `docs/briefs/M4.1d2.md`; closes no §12 item of its own | #776 |

### M4.2: sending files

Agreed with M4.1 on 2026-12-28 (the user), on the same mockup,
`docs/mockups/m4.1-input.html`.

The design of `/upload` (D§8.7) says that a path a terminal pastes after a
drag and drop cannot be sent when apron-tui runs on another machine. That no
longer holds in rex, whose Mac, iOS and Windows apps copy a dropped or pasted
file to the terminal's host and type its path there. M4.2 corrects D§8.7, and
changes two more of its rules: an attached file is sent without the question,
since its name and size are in view (the mockup's decision 6), and a message
may hold several files (decision 7). `/upload` with a typed path still asks.
Trying a failed upload again always posts the file as a new message, also
where its caption stayed in the first one (the user, 2026-12-29): D§8.7's
saves that add an `upload` to the same message are not built.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a1** the file and the write | `/upload`, split in three before the build (the user, 2026-12-29). What it needs below the screen, by tests alone: a file opened once and checked (an ordinary one, never one of apron-tui's own), its type, the server's size and type limits, the write URLs in a message's result, and the one `PUT`, to the server's own origin, whose errors hold no URL path or query. `/upload` still says that it comes with M4 | item 7 (the write), [S-M7] for the PUT | done; brief `docs/briefs/M4.2a1.md` | #757 |
| **a2** the message with a file | Right after a1. `/upload` on top of a1 was split in three before the build, for its size (the user, 2026-12-29): this slice, a4 and a5. In the session, by tests alone: a message that carries an open file, sent through the outbox; the file kept open while the post is in the outbox; the server's `embed:upload` and limits looked at again before it goes; the write once its result gives the address, which goes on when the connection drops and stops when the session ends; how much is sent, and how it ended. `/upload` still says that it comes with M4 | item 6a (the message and its write, below the screen) | done; brief `docs/briefs/M4.2a2.md` | #763 |
| **a4** `/upload` on screen | Right after a2. The command, the question, the waiting message's row, and `/quit` asking while an upload runs; a file over the server's limits is refused before the question. A failed upload is said in the status bar until a7; the upload's row (a6 and a7) was split from this slice before the build, for its size (the user, 2026-12-29). Corrects D§8.7 on dropped files | item 6a (the command and the question, but what a3, a6 and a7 have) | done; brief `docs/briefs/M4.2a4.md` | #766 |
| **a6** the upload's row, while it is sent | Right after a4. The upload's row was split in two before the build, for its size (the user, 2026-12-30): this slice and a7. A row of its own under the message, at the room's bottom where the message is not loaded: how much is sent, shown after a second, then gone (the user, 2026-12-29). The selection passes it, scrolled up it moves nothing, and it is no news. A failed upload is still said in the status bar only | item 6a (the progress) | done; brief `docs/briefs/M4.2a6.md` | #770 |
| **a7** the upload's row, after a failure | Right after a6, before a3. The row says the reason, in red, until `d` (the user, 2026-12-29); the status bar says it only when the red row is not on screen, and counts it in `1 failed` until `d` (the user, 2026-12-30) | item 6a (a failure's row, but what a3 has) | done; brief `docs/briefs/M4.2a7.md` | #778 |
| **a5** `Tab` completes the path | After a4, in the other lane. `Tab` in `/upload`'s path lists the files and folders whose names start with what is typed, and fills in the only one; a chosen folder goes on inside, a chosen file gets a space for the caption, and nothing is sent. Listing a folder can hang, so it runs apart from the screen, within bounds | none of its own | done; brief `docs/briefs/M4.2a5.md`; closes no §12 item of its own | #782 |
| **a3** cancelling an upload | Right after a7. What goes wrong was split in three before the build, for its size (the user, 2026-12-30): this slice, a8 and a9. The progress row can be selected, as the red one can; `d`, or `Cancel upload` in its menu, stops the write without asking, and the status bar says how that ended, with no red row. The message stays as the server leaves it until a8 | item 6a (the cancel) | done; brief `docs/briefs/M4.2a3.md` | #784 |
| **a8** the server's word, and cleanup | Right after a3. A red row whose file came after all goes, and the bar says `shot.png was sent after all`; there is no row that waits for the server and none for an unknown outcome. A message left with no text and no file is deleted by itself, once the server has dropped the file or where the write never started, and stays where the server doesn't allow deleting; for one with a caption nothing is sent, as the server takes the file's card away (the user, 2026-12-30) | item 6a (the outcome and what is left) | done; brief `docs/briefs/M4.2a8.md` | #790 |
| **a9** trying again | Right after a8, before M4.2b. `Try again` in the red row's menu opens the file again from the same path and asks as `/upload` does, or, after no answer, `shot.png may already be sent; send it again? y/N`; at the `y` the red row goes and the file is posted as a new message without the caption, only to the room it was sent to (the user, 2026-12-29 and 30) | the rest of item 6a | done; brief `docs/briefs/M4.2a9.md`; closes the rest of item 6a | #792 |
| **b1** attach one file by drop or paste | M4.2b, split in four (the user, 2026-12-30), and b3 in two later. A paste that is only the path of an existing file, starting with `/` or `~/`, attaches it to the draft, shown above the text: a PNG, JPEG, GIF or WebP by its name and its first bytes, not behind a symlink, at once; any other file after `attach report.pdf (2.1 MB)? y/N`, whose no puts the path in as text. `Enter` sends it with the text as the caption and asks only before a join. `Backspace` at the start of the text takes it off, `Ctrl+Z` right after the paste puts the path in its place. A paste of several paths goes in as text until b5 (what rex types for a dropped file is recorded in the brief) | extends item 6a | done; brief `docs/briefs/M4.2b1.md` | #793 |
| **b4** HEIC photos as JPEG | Right after b1. A HEIC photo attaches as a picture does and is sent as a JPEG, the right way up and without its location, date and other details, made by a tool the machine already has (`sips` on a Mac, `heif-dec` or `heif-convert` on Linux and in WSL), for `/upload` and `Try again` too. apron-tui holds and ships no HEVC code. Without a tool, or when it fails, a question says why and offers to send the file as it is (the user, 2026-12-30 and 31) | extends item 6a | done; brief `docs/briefs/M4.2b4.md` | #801 |
| **b2** a message with several files | After b4. In the session, below the screen: one message with at most 10 files, a write for each, and the server's word and the cleanup for a message with several (the user, 2026-12-30). The files go up one after another, and all that still wait start after a minute (the user, 2026-12-31) | extends item 6a | done; brief `docs/briefs/M4.2b2.md` | #807 |
| **b3** a row for each file | After b2. Putting several files on screen was split in two before the build, for its size (the user, 2026-12-31): this slice and b5. A message with several files shows each on a row of its own: while it is written, while it waits its turn, so that `d` can cancel it too (the user, 2026-12-31), and in red after a failure, with its own `Try again`; its unsent message lists them all, and names the first one the server's limits refuse. By tests alone, since nothing sends several yet | extends item 6a | done; brief `docs/briefs/M4.2b3.md` | #811 |
| **b5** attach several files | Right after b3. A paste of several paths attaches them all, and a second paste adds to them, at most 10 in one message. Where one can't be sent nothing attaches and the paste goes in as text. Files that are no pictures are asked about in one question that names them (as many as fit, then a count: the user, 2027-01-01), HEIC photos that can't be converted in one of their own. With more than three the last three show, under a line with the number of the others and the size of all, and `Enter` asks first. No warning that a server may not take them all, and nothing is remembered of what one refused. `e` on such an unsent message attaches the files that are still there and puts the path of a missing one in the text (the user, 2026-12-30 and 31). A line that looks like a path no longer keeps the next file from attaching (the user, 2027-01-01) | extends item 6a | done; brief `docs/briefs/M4.2b5.md` | #816 |

### M4.3: pictures without a key

What was decided is under "Next", at M4.3. "Two lanes" says when each is built.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** `download` | `auto_pictures` with `off` and `download`, and its row in the Preferences; which pictures in view are downloaded by themselves, and in what order; the limits. `show` is not accepted yet. The mockup `docs/mockups/m4.3-pictures.html`, decisions 1 to 5. The rule for your own network is M4.3a2, by the brief's size stop; until it is built only a picture at the chat server's own address loads by itself | changes M3's item 21 (the preview on `p`): with the setting on, a picture is fetched before you ask | done; brief `docs/briefs/M4.3a.md`; closes item 21's change for the server's own address (its checklist, but for M4.3a2's items) | #796 |
| **a2** your own network | Right after a and before b, a slice of its own, split off by a's brief's size stop (agreed, the user, 2026-12-30). Pictures at the other addresses that a server lists load by themselves too, but for those on your own network, which are not contacted, wait for `p` and say `your network` on the card: decision 8, and B1 to B11 of `docs/briefs/M4.3a2.md`. It takes the sentence `For now only pictures at the chat server's own address.` out of the setting's text again (the user, 2026-12-30), and the guides say what loads | the rest of item 21's change under `download` | done; brief `docs/briefs/M4.3a2.md`; closes item 21's change for listed addresses | #799 |
| **b** `show` | After a, never beside the part of M4.2b that puts several files on screen. Pictures that open by themselves, the ones you closed, and the rows kept free. The same mockup, decisions 6 and 7 | changes M3's item 21: a picture opens without `p` | done; brief `docs/briefs/M4.3b.md`; closes item 21's change for pictures that open without `p` | #803 |

### M4.5: notifications

What was decided is under "Next", at M4.5. "Two lanes" says when each is built.
The mockup for all of them is `docs/mockups/m4.5-notifications.html`.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** the banner | `"desktop"` in `notify`, off by default, and its row in the Preferences: the sequence that the terminal takes (`"osc9"` and `"osc777"` force one), what the banner says, and only while the terminal is not attended. A pause, `dnd` and mutes silence it. At most one for a room in 10 s and one a second in all, as the bell but with a limit of its own; what comes in between, also from another room in the same second, is dropped until c. The event of the session gets the sender, and whether it is a join's first load. By hand, owed: Rex on the Mac, also connected to Rex on another machine, and with another tab in front. Decisions 1 to 4 | item 8, but for the sums, the test and tmux [S-L7]; item 14's `status.json/mute`; item 15 on the Mac (by hand) | done; brief `docs/briefs/M4.5a.md`; two checks by hand went to b | #826 |
| **b** the test, tmux and the phone | After a. `/notify test` sends what `notify` has on, a banner and the bell, 5 s after `Enter`, counts down, and says what it sent, until the first key, paste, click or wheel that sees it; with nothing to send it says so at once. In tmux the banner is wrapped without a setting (`allow-passthrough all`); the guide says how a phone is told, by the server's push through the web client. By hand, owed before the first release: (1) C19: `"osc9"`, `"osc777"` and the bell alone in Rex on the Mac, by `/notify test`; (2) C20: `"desktop"` with the Mac connected to Rex on another machine, once the user has one; (3) C22: tmux in Rex on the Mac. The check on the phone (C21) is dropped (the user, 2027-01-01). Decisions 6 and 7 | item 8's test and tmux [UX-22]; item 15 on the phone, and what a left of it on the Mac (by hand) | done; brief `docs/briefs/M4.5b.md`; three checks by hand owed | #835 |
| **c** many at once | After b. While you are away each message sends a banner of its own, and grouping them is left to the system, as most chat clients do: no sums and no shared banner (the user, 2027-01-01, in place of decision 5). For a flood, at most five banners in any 10 s over all rooms; what comes past that is dropped. They take the place of one for a room in 10 s and one a second. What a recovery brought is one banner for its room, with counts, for which the event gets them. 1 000 mentions in a minute under test, for the banner and, in the UI, for the bell | the rest of item 8 [S-L7] | done; brief `docs/briefs/M4.5c.md`; closes the rest of item 8 [S-L7] | #837 |

### Other work

| PR | What landed |
|---|---|
| #1 | DESIGN revision 3 and the PR-based workflow |
| #2 | NOTES.md Tracker |
| #3 | CI (Linux, macOS), staticcheck, govulncheck, CodeQL, Go 1.27.4 |
| #4 | Increment plan, testing standard, Pi 5 target |
| #9 | CLAUDE.md: UI work in small slices |
| #16 | `docs/BACKLOG.md` |
| #17 | `README.md` user guide |
| #26 | Conventional Commits |
| #27 | An older build refuses newer files instead of deleting them (DESIGN §7.7) |
| #30 | Connection state readable in the debug log |
| #32 | One debug log per server, with a run id |
| #36 | CLAUDE.md: commit layout, hand check, re-checks, worktrees, PR summary |
| #37 | `docs/PLAN.md`: done history, design coverage, the M2.2 slices |
| #38 | CI: pull requests tested on Linux amd64 and arm64, macOS after merge |
| #39 | CI: a newer run on `main` cancels the older one |
| #41 | Mockup previews on GitHub Pages; actionlint in CI |
| #42 | The Pages site's index of the plan; `tools/` standard library only |
| #43 | The project journal on the Pages site |
| #44 | CI: macOS tests nightly instead of on each push to `main` |
| #45 | The Pages site's list of every mockup, at `/mockups/` |
| #46 | A link to the repository on the Pages site's journal, plan and mockups list |
| #48 | Pages: a description edit no longer drops a waiting preview build |
| #49 | The mockups open pull requests propose, on the Pages site's `/mockups/` |
| #50 | Open previews on the Pages site link the pull request, its mockups and its preview |
| #58 | Breadcrumbs on the Pages site's pages, and a bar on each mockup's site copy linking the site and the mockups list |
| #361 | The M2 review, agreed 2026-12-05, done 2026-12-16: the 2026-12-15 repo health review, the design review (`docs/reviews/design-m2.md`), the refactors #324, #325, #328, #331 and #332, the code review's fixes (#340 to #357), and design decision 1 (#361); its chore "The outbox takes every write" merged as #365 |

## Now: M4.6, text that grows, and cards

What was decided is under "Next", at M4.6. "Two lanes" says when each is built.
The mockup for all of them is `docs/mockups/m4.6-append-embeds.html`.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** cards for other embeds | Its first commit makes an item's rows once (`docs/health/2026-12-28-m3.md`, #5), with a test that bounds the items laid out in a room with 5 000 messages. Then every embed that is neither a file nor an `append` gets a card in place of its label: web pages, `actions`, unknown kinds, and terminals until they are built. `o` lists its address. Nothing is fetched and no command of a server is sent. Decision 2. As built: a card has the title, then the kind's name, the host and `o: link`, and a dim description; `terminal` and `actions` show no host | item 6, item 13 | in review; brief `docs/briefs/M4.6a.md`; closes item 6, item 13 | #842 |
| **b** fetching live text | After a. `internal/livetext` *(planned)*, and nothing new shows: one streaming GET, from the server's own origin only, over `https` (or loopback), without credentials or redirects; decoded as the spec says, backspace and form feed applied, at most 256 KiB kept of 16 MiB read; errors that hold no address. Fuzz tests, and a test against a local aprond | item 7 (the GET of live text), M1's item 16 (a failed GET) [S-M7]; item 11, the limits of one live text | planned | |
| **c** the text grows | After b. The text in the message pane as it comes: the row under it, the view that follows only at the bottom, no fold while it grows, the cut, a stream that breaks, and the finished message in its place. At most four streams, for messages in view only. Decisions 3 to 6 | item 5, its `append` half [UX-17, S-M9]; item 5a; item 11, the limit on all live text | planned | |
| **d** the rest of the message | After c. `v`, `y` and `o` use the text shown so far; no `(edited)` on a text that this run saw being written (N7); `[still writing]` in the one-line places. Decisions 7 and 8 | item 5b | planned | |

## Planned: M4.4, the member list and the topic

What was decided is under "Next", at M4.4. "Two lanes" says when each is built.
The mockup for all of them is `docs/mockups/m4.4-members.html`.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **M4.4a1** what the list is made of | In the session and the store, nothing new shows, except that the `+N more` of a room named after its people now follows joins, leaves and removals: the client keeps the status, roles and `seen` of other people, and both numbers of a list that the server cut follow later joins and leaves. Its first commit moves the members block of `(*Store).applyDelivery` to `applyMembers`, with no change in what it does. The list was split in two before the build, for its size (the user, 2026-12-31): this slice and a3; the brief's size limit then moved the list itself and its request to a4 | item 14, its status, `seen` and roles | done; brief `docs/briefs/M4.4a1.md`; closes item 14's status, `seen` and roles | #813 |
| **M4.4a4** the list, below the screen | After a1, before a5. The list of one room is made for the screen, in order, marked and kept up to date, nothing new shown: the people of a joined room, and elsewhere those who wrote. Split in two before the build, for its size (the user, 2027-01-01): this slice and a5. From a1's brief, `docs/briefs/M4.4a1.md`, it has B11 to B14 and B18; of B19 what is not about an ask; the telling half of B5 (statuses are told only while the frame lists `status`); and C12 to C15, C20, and C22 to C24 and C26 without the ask | none of its own; builds the list of item 9 | done; brief `docs/briefs/M4.4a4.md`; closes no criterion | #818 |
| **M4.4a5** the people of a room not joined | After a4, before a3. The people of a room you have not joined are asked for, once, and told as a list that stays as it came, but for a removed account and a new `user_id`, which the entry takes, and its two marks, which stay current (the user, 2027-01-01); a failed ask is told as its reason with those who wrote, and nothing is asked again by itself; nothing new shown. From a1's brief it has B15 to B17, the rest of B19, the rows of its tables about the ask, C16 to C19, C21, the rest of C22 to C24 and C26, and the limit on the people of an answer in DESIGN 4.6 (C27). Its code is in commit 0721f360d, on the local branch `m4/member-list-list`, which stays until this slice has merged | item 9, asking for the people of a room not joined | done; brief `docs/briefs/M4.4a5.md`; closes item 9's asking | #824 |
| **M4.4a3** the list on screen | Right after a5, before a6. `/members` opens the people of the room in view, to read and scroll with keys: by status, then by name; one row for a person, with roles, status and when they were last seen; look-alike IDs marked; `200 of 3214` where the server cut the list; those who wrote in the room where it sends none, and, under the reason, where asking for the people of a room you have not joined failed (the user, 2026-12-31), where `r` asks again. Split in two before the build, for its size (the user, 2027-01-01): this slice and a6. Built whole, about 710 lines without tests, past the brief's stop at 650, after which B12 to B16 were to be a slice of their own: B16 names the room to the session, so B1 to B11 alone would show no list (the user, 2027-01-01). Decisions 1 (its order), 2 and 7 | item 9 (`/members`); M3's item 6 (the member list's look-alike mark) [V-S-3] | done; brief `docs/briefs/M4.4a3.md`; closes item 9's `/members` on screen and M3's item 6 for the member list | #830 |
| **M4.4a6** the cursor in the list | Right after a3, before a2. A cursor on a person that stays with them, on the same row of the screen where there is room, when the list changes; a tap selects a person, the wheel scrolls, and a tap on `× close` closes the list. Decision 1 (the cursor goes with the person) and the mockup's rule on `× close`. Until the cursor is moved it stays on the first person, with the list at its top (the user, 2027-01-01). Known gap: another person whose account gets a new `user_id` counts as gone. The mouse is built here too: after the cursor, with its tests, 277 lines were added without tests, under the brief's stop at 350, and the whole is under its 550 | extends item 9 | done; brief `docs/briefs/M4.4a6.md`; closes no criterion of its own, and extends item 9's `/members` | #838 |
| **M4.4a2** using the list: the menu | After a6, before a8. `Enter` on a person, or a second tap, opens a menu: mention in your message (not for you, a system identity, or, where the list is not a joined room's own, someone not known to be in the room) and copy the ID; `c` in the list copies the ID. Split in two before the build, for its size (the user, 2027-01-01): this slice and a7. The brief's size stop fired (480 lines added without tests once the menu was built), so removing is M4.4a8. Decision 4 | extends item 9 | done; brief `docs/briefs/M4.4a2.md`; closes no criterion of its own, and extends item 9's `/members` | #845 |
| **M4.4a8** removing from the menu | Right after a2, before a7. The menu's `Remove from #ops`, which asks first; the brief's B18 to B22, split off at its size stop (the user, 2027-01-01) | extends item 9 | in progress (m4/member-list-remove) | |
| **M4.4a7** finding a person | Right after a8, before b1. `/` finds a person in the list by name or ID; where the top line is drawn (under 60 columns, from 8 rows) a tap on the room's name in it opens the list. Whether the cursor stays on the person found when the search is cleared is asked at its start. Decisions 3 and 5 | extends item 9 | planned | |
| **M4.4b1** `/topic` | After a7. `/topic` alone shows the room's topic, all of it, in a view of its own; `/topic -delete` clears it, which `/topic` alone did until then (a breaking change); `/topic <text>` sets it, as before | item 12 (the room's description) | planned | |
| **M4.4b2** the topic on joining | After b1. When you join from this apron-tui, a line under the messages says so, with the number of people and at most three rows of the topic. Decision 6 | extends item 12 | planned | |
| **M4.4c** `tail` says you are idle | After b2. `tail` sends `status {idle: 0}` once signed in, where the server has `status` (D§8.9), so that a `tail` left running does not show you as online. Found without a slice while M4.6 was planned (the user, 2027-01-01) | item 10 | planned | |

## Next

- **M4.6**, text that grows, is in "Now" above; M4.1, M4.2, M4.3 and M4.5 are
  done. The order of the slices is in "Two lanes", which builds the member list
  beside M4.6. The card of an upload is M3.12a.
- **The first release**, 0.1.0, comes once all of M4 is done. Release
  candidates, `v0.1.0-rc.1` and on, start before that: once the member list
  and notifications are merged (the user, 2026-12-31). docs/BACKLOG.md, "Before
  the first release", has the entries. The name is decided: it stays
  `apron-tui`, and the OAuth `client_id` stays `io.github.laraande.apron-tui`
  (the user, 2026-12-31). The order, where 2, 3 and 4 are a pull request each,
  and 6 has two, the formula's and then the README's:
  1. the member list and the topic (M4.4), and notifications in the other
     lane (M4.5);
  2. the release workflow, with the third-party notices, then the tag
     `v0.1.0-rc.1`, a GitHub pre-release. A later candidate is tagged when the
     user wants one;
  3. the line that says a newer version is out; it never announces a
     candidate;
  4. our glyphs with `RUNEWIDTH_EASTASIAN`;
  5. the rest of M4: append embeds (M4.6), in the other lane right after
     notifications, then terminal embeds;
  6. the tag `v0.1.0`, the Homebrew formula, an install on the Mac and the
     Pi, and the README, which says how to install it once that works. Before
     the tag, the user says whether the repository moves to an organization
     first (`docs/tooling/parked/other/a-merge-queue-in-an-organization.md`).
- **M4.3** Pictures without a key (the user, 2026-12-29). Today a picture is
  fetched only once you have opened it, with a key, a tap or the menu, as
  agreed on 2026-12-22 (`docs/mockups/m3.12-image-previews.html`). That stays
  the default. A setting, in `config.toml` and shown in the Preferences,
  lets pictures be downloaded by themselves, so that `p` shows them at once,
  or shown in the room by themselves. "Two lanes" says when it is
  built (the user, 2026-12-30). Decided: only pictures in view are fetched,
  never a whole history, and one at a time for a server, as today. The mockup,
  `docs/mockups/m4.3-pictures.html`, has eight more decisions, agreed
  2026-12-29 (the user), and the smaller rules that go with them:
  - one setting, `auto_pictures`: `off`, `download` or `show`;
  - in every room you joined, on all servers; a room only open to read keeps
    the key;
  - at most 5 MiB for a picture that loads by itself, and 200 MiB for all of
    them until you quit; one you ask for keeps its 20 MiB;
  - `v` downloads a picture larger than the room keeps again, as today;
  - a picture you ask for goes at once: the one loading by itself stops, and
    starts again after it;
  - one that you closed stays closed until you open it or quit;
  - its rows are kept free from the start where the server states its size;
  - an address that leads to your own network waits for your key, except the
    chat server's own.

  Two slices, agreed the same day: **a** `download`, with the setting, its
  row in the Preferences, the order, the limits and the rule for your own
  network; then **b** `show`, with pictures that open by themselves, the ones
  you closed, and the rows kept free. The
  rule for your own network became a slice of its own, **a2**, by the size
  stop of a's brief.

  The setting says its cost: with no key pressed, whoever runs a picture's
  address sees your IP address and about when you read the message; your
  computer contacts any address the server lists, but for one on your own
  network, which waits for your key; and anyone who can post in the room can
  make it fetch and decode a file. Only the addresses of D§9.5 are contacted,
  as today, and the memory limits hold (D§4.6). What says that nothing is
  fetched before a key changes with it: D§8.10, D§9.5, D§12's criterion on it,
  and the guide.
- **M4.4** The member list and the topic. A part of M4.x until its slices were
  agreed (the user, 2026-12-31), and built before the rest of it. The mockup,
  `docs/mockups/m4.4-members.html`, has seven decisions, agreed the same day,
  and the smaller rules that go with them:
  - who is here first (online, idle, do not disturb), then those with
    no status or an unknown one, then who is offline; by name in each;
  - one row for a person; under 60 columns the list takes the whole screen;
  - `/` finds a person, and the letters stay keys;
  - `Enter` on a person opens a menu: mention, copy the ID, remove;
  - `/members` opens the list, and so does a tap on the room's name in the
    top line, where that is drawn; no key does;
  - the topic shows in the room when you join it, and only when you join from
    this apron-tui: not when someone adds you or you join elsewhere;
  - everyone the client holds is listed, at most 10 000 people (D§4.6).

  The list shows people only. A room's topic, its `description`, was to stand
  above them; it gets its own command instead: `/topic` alone shows it, where
  until then it clears it, and `/topic -delete` clears it, as in irssi. Four
  slices, agreed the same day: **a1**, **a2**,
  **b1** and **b2**, above. a1 takes the split of `(*Store).applyDelivery`
  (`docs/backlog/any-time/named-steps-in-four-long-functions.md`). Its brief
  came out at about 1 100 lines, so what shows went to **a3** (the user,
  2026-12-31), and the brief's own size limit then moved the list and its
  request, which a3 draws, to **a4**. a4 was split before its build, for its
  size: it keeps the list, and the request went on to **a5** (the user,
  2027-01-01). a3 was split the same day, for its size: the cursor, the taps
  and the wheel went on to **a6**. a2 was split the same day too, for its size:
  the menu stays in it, and the search and the tap on the room's name went on
  to **a7**; at its brief's size stop, removing from the menu went on to
  **a8**. They are built in the order a1, a4, a5, a3, a6, a2, a8, a7, b1, b2.
  **c**, `tail`'s idle status, was added after them on 2027-01-01 (the user).
- **M4.5** Notifications on the desktop. A part of M4.x until its slices were
  agreed (the user, 2027-01-01). The mockup,
  `docs/mockups/m4.5-notifications.html`, has seven decisions, agreed the same
  day, and the smaller rules that go with them:
  - one word in `notify`, `"desktop"`: apron-tui picks the sequence for the
    terminal, and sends nothing to one it doesn't know; `"osc9"` and
    `"osc777"` stay, to force one;
  - off until you turn it on;
  - it says who, where and why, never the text of the message;
  - only while you are away from apron-tui, also for a room that is not open;
  - the first at once, then a sum after 10 s, and a shared banner past three
    in 10 s: replaced the same day, before it was built, by a banner for each
    message and at most five in any 10 s (the user, 2027-01-01);
  - the phone is left to the server's push through the web client: Rex on the
    iPhone has no notifications (looked up 2027-01-01);
  - `/notify test` sends after 5 s, so that you can switch away, and tmux
    needs no setting of ours: `notify_passthrough` goes.

  Three slices, agreed the same day, built in the order **a**, **b**, **c**,
  above.
- **M4.6** Text that grows while it is written (append embeds), and cards for
  the other embeds. A part of M4.x until its slices were agreed (the user,
  2027-01-01). The mockup, `docs/mockups/m4.6-append-embeds.html`, has eight
  decisions, agreed the same day:
  - a mockup first, for the words on screen;
  - a card as a file's: title, what it is, the description in a dim second
    row; a web page shows the host of its address; `actions` has no buttons;
  - the text is fetched by itself, with no setting: it is a message's text,
    from the server you are connected to;
  - one dim row under it: `waiting for text…`, `still writing…`, `connection
    lost, trying again…`, or `the text shows here when it is finished`;
  - a long text does not fold while it grows, and stays open afterwards if you
    watched it;
  - the view follows the text only at the bottom;
  - no `(edited)` on a text that this run saw being written; loaded later from
    the history it still says so (N7);
  - `[still writing]` in place of `[append]` in the one-line places; `tail`
    keeps its labels.

  Two rules of DESIGN changed with them: past 256 KiB the end is cut, not the
  start, since the server keeps the first part (spec 4.8.5); and markdown is
  parsed whole on each redraw, since it is drawn up to 8 KiB only, with at most
  four redraws a second. Four slices, built in the order **a**, **b**, **c**,
  **d**, above.
- **M4.x** VT pre-filter and terminal embeds, built after M4.6 (the user,
  2026-12-31; "The first release", above), dealt to the lanes as "Two lanes"
  says. Until then a terminal embed is a card (M4.6a).
- **M5** `pipe`, `send` and `login --qr`.
  With it, the phone hand checks owed from M2.2, M2.3 and M2.4, moved
  here from the M2 review on 2026-12-14 (the user): the whole UI on the
  phone (rex app); the phone boxes left open in #88, #90, #94, #96, #97
  and #100 (M2.2), typing on the phone keyboard (M2.3), and #172, #195,
  #250, #254, #260 and #293 (M2.4); swipe and tap (#296, item 29).
  Also the Terminal.app hand checks owed from M2.2 and M2.3, moved here
  from the M2 review on 2026-12-15 (the user): Terminal.app over the
  whole M2.2 and M2.3 UI. The Pi checks moved here with them went on to
  M7 (the user, 2026-12-18). The LXTerminal
  checks of M2.2 slices a, b and d (#40, #47, #60, #56) and M2.3 slices
  a, c, b2, d and e (#116, #117, #118, #129, #142) are deferred
  indefinitely (the user, 2026-12-15; BACKLOG "LXTerminal
  compatibility").
  And M3's by-hand boxes still open in their pull requests, some perhaps done
  and not ticked (the user, 2026-12-28). A pull request is listed once, under
  one kind of check; all its open boxes go with it, whatever they need, but
  for the Pi's: the phone ones in #370, #372, #373, #375, #465, #472, #480,
  #482, #488, #534, #549, #556, #562, #581, #588, #591, #597, #601, #623,
  #629, #640, #645, #648, #651, #656, #662, #672, #680, #687 and #725, and in
  the fixes #489, #553 and #650; the demo server ones in #612, #618 and #700;
  the web client ones in #570, #574 and #578; those on the Mac or a local
  server in #362, #368, #433, #451, #519, #699 and #705; #608's second device;
  and Terminal.app over the whole M3 UI, #680's links with it. With the phone,
  `login` on iOS Safari too (M1, item 21 of "Design coverage"). The copy
  checks in #588 and #591, with #601's of `L`, close item 20 of "Design
  coverage", M3.
- **M6** Hostile server, agreed 2026-12-18 (the user), first after M5,
  since its load mode drives M7's measurements. A load mode for the test
  server that runs against the built binary: records up to the 16 MiB
  read limit, many room ids, capabilities switched on and off, long
  command names. Where it lives (a dev command, or a test that starts
  the binary) is decided when M6 is sliced: `fakeserver` works only
  inside a test today. M6 closes every row of DESIGN §9.10, and the load
  mode reproduces, as checks, the two bugs that only a hostile server
  caused ("On a server without `rooms`, the UI's room list grows without
  bound" and "Status notifications and `rooms` toggles grow client state
  without bound", fixed in #444 and #453). **Done when** §9.10 has no rows
  left, each closed row with a test that counts the work (rows built,
  names sanitized, bytes), not time, and the load mode runs each §9.10
  case against the built binary.
- **M7** Pi performance and compatibility, agreed 2026-12-18 (the user),
  on the Pi 5 (`linux/arm64`, Raspberry Pi OS) in rex, driven by M6's
  load mode. It takes the Pi hand checks owed from M2.2 and M2.3 (moved
  to M5 on 2026-12-15, then here): the timing of view builds and a busy
  room resized still instant (#60), `g` in a large room quick (#66), and
  `login --guest` with stdin `/dev/null` (#126); from M3, a link opened
  with `$BROWSER` from the Pi (#608); and the 16 MiB read limit of N13
  (`BenchmarkLargePage`; 8 MiB if a 16 MiB page is slow there), not measured
  when it was set. It measures two costs that were Bugs entries, closed
  2026-12-26 (the user) because they were small on a Mac: a room's first
  unread count at start (29 µs for 5,000 messages) and the `#` popup's rows,
  worked out several times per key press (about 2 ms more with 1,000 rooms,
  20 ms with 10,000). And it runs the decode benchmark of image previews
  (`BenchmarkDecode`, M3.12b, #679): its times against the 30 s, its memory
  against the 320 MiB of DESIGN §4.6; and `BenchmarkShrink` (M3.12c1), the
  time to make a picture of 25 million pixels small, which the 30 s do not
  count.
  Pi compatibility work waits for M5 or later (the user, 2026-12-26): no
  earlier slice waits for a check on the Pi. **Done when** each owed Pi
  check passed or has a BACKLOG entry, and each time budget's number on the
  Pi is in its PR.

After M7: `docs/BACKLOG.md`.

## Design coverage

Every criterion of DESIGN §12, in order. A criterion with parts in several
places lists each part.

### M0

1. PROTOCOL.md examples decode; unknown keys and methods ignored: done #5.
2. 19 replay fixtures in both forms; replay property: done #7.
3. `history.json`, message 700 shown with F = 850; old message moved into a later tip [P-M1]: done #7 (retained), #8 (shown).
4. Segment property test, I1 [P-M1, S-M9]: done #7.
5. `ValidatePage` table by direction [P-m2, V-P-2]: done #7.
6. Display modes [V-P-1]: done #8.
7. Byte accounting and eviction, I1 after [S-M9, V-S-6]: done #10.
8. Reaction totals by least `log_id` [P-n3]: done #7.
9. Room record without `log_id` replaces [N2]: done #7.
10. Sanitizer table and fuzz [decision 6, S-M2, V-S-3, S-M3, S-L8]: done #6;
    "both marked look-alikes" [V-S-3], which needed the known users: done #480
    (M3, item 6).
11. `sanitize.URL` [S-M4]: done #6.
12. No Charm import outside `ui`, `render`, `vtembed`, `notify`: done #5.

### M1

1. `login` by pasted URL and loopback; `--guest`, `--token`, `--register` [P-m6]; `conform_client.py`: done #20, #21, #22.
2. Passkey addition and `reauthenticate` (N59): done #25.
3. Sign-in text golden and the `127.0.0.1` line; paste parser [UX-2, V-UX-2]; iPhone line: done #18 (parser), #20 (text).
4. Cancel at the waiting prompt [V-UX-1]; after a stale paste, Enter starts a new attempt: done #20 (`TestN52_NewAttemptReusesPageURL`).
5. `webauthn` and `guest` offered → `login` asks [V-UX-11]: done #21.
6. `client_id` in the page URL and the finish [decision 11]: done #18 (URL); done (reconstructed) for the finish: the login fakeserver checks it (`cmd/apron-tui/login_test.go`, the `p.ClientID != auth.ClientID` check).
7. Listener 404/400, taken port [S-L1]; foreign `iss` [S-L2]; bare finish [S-L3]; query encoding [S-L4]; page host warning, userinfo [S-M4]: done #18, #20, #21.
8. `login` adds to `servers.toml`; `logout` removes it [UX-1, decision 10]: done #15, #20.
9. Account files [S-L5]; concurrent sign-ins [S-M5]; ephemeral without a warning (N11, N49); `--token` byte-identical, `--save` [S-M5, decision 5]; `login` over another user asks [S-M5]: done #14, #15, #20, #25.
10. 302 on dial [S-M6]; `nip.io` and `localhost.evil` [S-L12]: done #11, #12.
11. Guest without a token signs in again, identity change reported [P-M5, D1]; no `guest` offered → `SignedOut` [V-P-9]: done #12, #13 (`TestTailPrintsLiveMessages` prints "a new guest identity"), #14, #21.
12. `room_list` timeout closes and backs off [V-P-9]: done #12, #29.
13. `config.toml` checks [V-S-7]; `PR_GET_DUMPABLE` 0 [S-L5]: done #11.
14. `cmd/` writes only through `out`; hostile fakeserver for `tail` and `login` [V-S-5]: done #11, #13, #20.
15. `ping: 0.01` and `retry_after: 0` [S-L6]: done #12.
16. `--debug` log test [S-M7]: done #11. A failed GET or PUT error holds no
    URL path or query: open for the GET of live text (M4.6b).
17. A request without a reply for 30 s: read fails, write's late result resolves [P-m3]: done (reconstructed): `TestCallTimeoutForgets`, `TestStartWaitTimeoutKeepsCall` (#5), and `TestPm3_TimeoutAndErrorFailRetryFromC` (#31) with the 30 s `ReadTimeout` on a fake clock.
18. `tail` format and `--json` [UX-27]: done #13. Proven on the demo as a
    guest: done #13. Proven on the user's server with a passkey: done by
    hand 2026-12-15 on apron-go/11 at main `a681a7dd` (`login` with a
    passkey, the browser on the same Mac; `tail` printed a message as
    `07:04 #<room> <name> <text> [link]`, and `tail --json` one object per
    message).
19. `apron-tui keys` [UX-3, V-UX-3]: done #23.
20. `keys --record` and CI replay [UX-3]: done #24.
21. By hand in rex: Mac `keys` items done #23, #24. Phone items: the `keys`
    ones (Return byte, capitalization, focus, swipe) done #738 (D§8.3), but for
    a word typed by sliding, with its Return; that, OSC 52 from the phone and
    `login` on iOS Safari with M3's boxes at M5 (Next).

### M2

1. [P-B1]: done #31, #33 (checkpoint).
2. [P-B2]: done #31; part (2)'s thread is in the switcher at its next open
   in that room, not at once: #568 (M3.7a3).
3. Every §6.6 row; session fixtures minus §6.8 [P-m1]; `reconnect-history` [V-P-10]: done #31 (`TestReconnectHistoryOurOrder`).
4. [V-P-2] newest page with `more: true`: done #31.
5. [V-P-1] without `history`, messages kept across a reconnect: done #29, #31 (client). In the pane above the "no history" row, under the failure row, and `R`: done #68 (`TestStateRowsGolden`, `TestRetryOnFailureRow`).
6. [V-P-3]: done #35.
7. [V-P-4]: done #34.
8. [V-P-7]: done #31.
9. More than 20/5 pages behind: newest page and the cap: done #34. Gap row, Enter loads, forward/backward, tombstone and `may be out of date` [decision 3, UX-8, V-UX-5, V-P-5], opening a capped room sends nothing: done #157, #172, #187.
10. Unread room opens with the divider in view: done #70. `R` does not move past a gap; `/read` [V-UX-5]: done #206.
11. `history` timeout and error → failed, `R` from unchanged C [P-m3, UX-10]: done #31 (client); retry notice and `R`: done #68 (`TestRetryOnFailureRow`). Oversized page halves, fails at 10 [P-m8]: done #34.
12. Later `server` frame adds or removes `history` [P-M3]: done #35.
13. `you.user_id` changes [P-M4, P-M2]: done #35. Failed outbox: done #118 (`TestN114_OtherUserWrittenMayHaveBeenSent`, `TestOutboxGolden/other`).
14. Account removed: own [N71]: done #35. Another user's messages → one row [N71, N74]: done #68 (`TestN74_OtherAccountRemoved`, `TestN74_RemovedAccountRows`).
15. `room_update.left` during recovery [P-m9]: done #31.
16. Outbox [decision 4, P-M2, UX-5, P-m8, V-UX-7, V-UX-12]: done #115 (the
    client) and #118 (the rows, R, x, e, the count, `no reply`:
    `TestOutboxGolden`, `TestOutboxKeys`, `TestOutboxCount`,
    `TestN113_RateLimitedRow`, `TestN115_SentRowUntilMessage`); `y` on a
    failed row: M3.10a1 (#588).
17. `tail --resume` prints each message once: done #33.
18. Conformance `token.shape.latest` without the note: done #29.
19. Works without `history` and without `rooms`: done #12, #29, #35 (client
    and `tail`). UI without `rooms`: done #57
    (`TestRoomListLearnsFromMessages`, `TestRoomRulesApply`,
    `TestSidebarGolden`: rooms learned from messages); without `history`:
    done #68 (`TestStateRowsGolden/lobby`, `TestNoHistoryTopRow`).
20. Markdown goldens, gutter and reply marker [S-M3]: done #40.
21. The shell:
    - sidebar, pane, input and status bar at four sizes [UX-7]: done #47 (`TestShellGolden`); the growing input: done #116 (`TestInputLayout`, `TestInputGolden`);
    - welcome screen [UX-1]: done #47 (`TestWelcomeGolden`); Enter runs the sign-in and keeps the draft: done #129 (`TestSignInFromWelcome`, `TestSignInKeepsDraftAndOutbox`);
    - mode goldens and the `Esc` rule [UX-4]: done #47 for the stack and
      `Esc` (`TestEscRule`, `TestShellGolden/select`); switcher: done #57
      (`TestSwitcherGolden`, `TestSwitcherKeys`, `TestEscRule`); selection:
      done #66 (`TestPaneGolden/select*`, `TestSelectionKeys`); input: done
      #116 (`TestInputGolden`); confirm: done #117, #123
      (`TestConfirmGolden`); help: done #55 (`TestHelpGolden`,
      `TestHelpKeys`, `TestEscRule`); view: done #293
      (`TestViewGolden`, `TestViewKeys`, `TestEscRule`);
    - binding table test [UX-3, decision 9]: done #47 (`TestBindingTable`; `i` assumed until the terminals are recorded again, docs/BACKLOG.md);
    - `Ctrl+K` among joined rooms: done #57 (`TestSwitcherKeys`, `TestSwitcherStartsOnPreviousRoom`, `TestSwitcherMatch`);
    - loading rows and `…` counts [UX-19]: `…` done #57 (`TestSidebarGolden`,
      `TestEllipsisFollowsTracked`, `TestRoomRecovered`); rows done #68
      (`TestStateRowsGolden/loading`);
    - reconnect status shows the reason [UX-23]: done #244
      (`TestConnStateGolden`, `TestReconnectCommand`, `TestStateBrief`);
    - the server panel and log, a restart told from a drop, the server's
      `description` (DESIGN §8.13): the panel and log, a restart told from a
      drop, a hostile-data test over every line, the address without its query:
      done #254 (`TestServerLogRestartAndDrop`,
      `TestServerPanelHostile`, `TestServerPanelHidesQuery`); the `description`:
      done #269 (`TestMarkdownGutterless`,
      `TestServerPanelDescriptionMarkdown`,
      `TestServerPanelDescriptionCleared`);
    - `server.welcome` rendered on the sign-in screen (DESIGN §7.2):
      done #316 (`TestLoginWelcomeMarkdown`, `TestLoginWelcomeNothing`,
      `TestLoginWelcomeWidth`, `TestLines`).
22. Paste and line endings [UX-9, V-UX-3]: typed line endings, and drafts holding `\n` only: done #116 (`TestTypedLineEndings`, `TestSetReturn`); paste and bursts: done #117 (`TestPasteThreeLinesSendsNothing`, `TestPasteAsksOver20Lines`, `TestBurstCRLFOnceEnhanced`).
23. Unread `●`, bell; focus and idle rule [UX-25, UX-6, V-UX-6]: `●`, focus and idle rule done #70; the bell done #72 (`TestBell`, `TestLimiterBusyRoom`; the full UI test of 1 000 mentions stays in M4 [S-L7]).
24. Mouse [D2]: done #296 (`TestMouseOnAtStart`, `TestMouseToggle`,
    `TestMouseWheelActsAsKeys`, `TestMouseTapSidebarRoom`,
    `TestMouseTapSelects`, `TestMouseTapGap`,
    `TestMouseTapReactionsOpensView`, `TestMouseTapQuote`,
    `TestMouseTapNewerRow`).
25. In-UI sign-in cancelled [V-UX-1]; unreachable address on the welcome screen [V-UX-11]: done #126, #129 (`TestLoginCancelKeys`, `TestSignInKeepsDraftAndOutbox`, `TestSignInWelcomeFails`).
26. Guest reconnects on its own: done #29 (`TestGuestNewIdentityDropsRooms`). `guest (new identity)` in the status bar and the notice per room [D1]: done #68 (`TestD1_GuestNewIdentity`).
27. `Alt+k` as `Esc`, `k` [V-UX-8]: done #116 (`TestAltKeyIsEscThenKey`). `Ctrl+C` with the switcher open asks to quit [V-UX-14]: done #57 (`Ctrl+C` quits, `Ctrl+K` closes the switcher: `TestSwitcherKeys`, `TestEscRule`); the question when the outbox is not empty, and `Up` reaching pending rows first: done #118 (`TestCtrlCAsks`, `TestUpSelectsNewestPost`).
28. Hostile-data UI test [S-M11]: done for the pane #60, in input and selection mode (`TestPaneHostileData`; b and c test what they draw); input paths: done #116, #117, #129, #149 (`TestKeysHostileInput`, `TestPasteHostile`, `TestSignInSanitizesServerText`, `TestSignInSanitizesUser`, `TestAddServerSanitizes`).
29. By hand in rex: 60-column split: done #47 (60 and 59 columns in rex, on a
    local aprond); app in the background, room not read: done #70 (its hand
    check, leaving the rex window or app; on the phone itself, with the
    phone checks at M5, Next); network down for two minutes: done #244
    (its hand check); for a day: done #244 (the M2.4 Done note); swipe and
    tap: open (with the phone checks at M5, Next); sign in and cancel:
    done #129 (its hand check); phone keyboard: with the phone checks at
    M5 (Next).
30. Every server error reaches the user (DESIGN §4.6, §8.5): an error without
    `id` shown by N93: done #68 (`TestN93_ServerErrorsReported`,
    `TestN93_ServerErrorShown`); an unknown code in reply to a `message` post:
    done #118 (`TestFailWords`, `TestOutboxGolden/long72`); an id-less `denied`
    as the signed-out reason: done #244 (`TestStateBriefSignedOut`,
    `TestStateReasonSignedOut`).

### M3

Each done part is tagged with its PR, as in M2's list; the slice each
open part goes to is in brackets (the slice lists of "Done"):

1. D§8.6–D§8.9 rows with fallbacks; a key its server's capabilities do not allow
   is left out of the help, per row, with a test (UX-N-c, from M2.2g). (M3.1b2,
   b3; M3.5a2, a3, a4; M3.9b1, b2) The `/...`, `//` and fallback rows of D§8.7:
   done #368; the local rows: done #370; `e`: done #504; `d`: done #519; `M`:
   done #526; typing: done #581, #587.
2. Mentions in `body.mentions`, look-alikes not [decision 8, UX-24, P-n4].
   (M3.3a1) Done #465.
3. `@mallory` shown as `@mallory` [S-M1]. (M3.3a3) Done #480.
4. Edit sends no `ext`; `ext:settings` ignored [P-m7]. (M3.5a1;
   `ext:settings`: M3.8a2) `ext`: done #494; `ext:settings`: done #574.
5. Queued edit and reaction against the current state; a lost edit result [P-M2,
   V-P-6]. (M3.5a1 edit; M3.6a1 reaction) Edit: done #494; reaction: done
   #535.
6. Completion with zero-width and look-alike IDs; look-alikes marked in the
   popup, the member list, and message text (also the M0 "both marked
   look-alikes" part) [V-S-3]. (M3.3a2 popup, a3 text; the member list:
   M4.4a3, done, #830) Popup: done #472; message text and M0's part: done #480.
7. Reaction picker `:100`; `/help` from the server [V-UX-10, V-UX-13]; `/keys`
   opens the help and the help lists the commands that run locally (rows
   with a `run`).
   (M3.1b2 `/help`, `/keys`; M3.6a3 `:100`) `/help`, `/keys`: done #368;
   `:100`: done #549.
8. `o` view and copy limits [V-S-7, V-UX-9]. (M3.10a1 `y`'s limit; a2 the view)
   Done #588, #591.
9. No bidi controls into the input; `⟨U+202E⟩` in the view [S-M11, decision 6].
   (M3.1c2 completion; M3.5a2 edit load; M3.7a2 thread prefill) Completion: done
   #373; edit load: done #504; the view: done #293 (`TestViewGolden`);
   thread prefill: done #562.
10. `y` copies drawn text; `o` lists what it copies; Apron links [S-M10, S-M4,
    S-L9]. (M3.10a1 `y`; a2 `o`; a3 Apron links) Done #588, #591, #597.
11. Unread and mention counts survive; read cursor via `activity` [P-n6, N14];
    the thread mark from `T`: item 13. (M3.8a1, a2) Received: done #570;
    sent: done #574.
12. Mode goldens, popup keys, `up_edits_last`, folding [UX-4, UX-16, UX-13,
    decision 1, UX-N-e]. (M3.1c1 popup; M3.4a1 reply, a2 folding; M3.5a2 edit,
    a3 `up_edits_last`; M3.6a2 picker; M3.7a2 thread title) Popup golden and
    keys: done #372; reply: done #482; folding: done #488; edit: done #504;
    `up_edits_last`: done #519; picker: done #534; thread title: done #562.
13. Checkpoints, the first M3 PR: each room's `C` and each thread's `T` saved in
    `state.json` (N101), never a resume point (D§6.2); a thread's changed mark
    from `T` [P-m5]. (M3.1a) Done #362.
14. Rooms not joined, with commands: listed in the switcher and joined on Enter,
    with `rooms` (spec 4.2.1). (M3.1d2 `/leave`; M3.1d3 `/join`; M3.1d4
    open once joined; M3.1d5 switcher; M3.7a3 a room's threads; M3.10i
    opened to read on Enter) Done #394, #399, #407, #412; a room's threads
    #568; opened to read #640.
15. Room management, with commands: create, rename, describe, add and remove
    people, move a message, with the private-room check (spec 4.2.2, 4.2.4, 4.4;
    open: N124, N126). (M3.2a2 create; a3 rename, describe; a4 add, remove;
    a5 lookup by name; moving a message: M3.5a4) Done #433, #440, #451, #457;
    moving a message #526.
16. Idle status with `status` (spec 4.5.3, N107). (M3.9a) Done #578.
17. Links: copy a room or message link without the address's query (spec A.4,
    N125); `/log`; `#room_id` with its title (spec A.3).
    (M3.10b) Done #601.
18. The unread count in the window title, opt-in with `title_unread` (D§8.1,
    UX-N-f). (M3.11a) Done #699.
19. The session fixtures D§6.8 holds until M3, `loadRoom` among them, and
    `status.json`'s idle cases. (M3.1b2, d1; M3.2a1, M3.3a1, a3, M3.5a1, M3.6a1,
    M3.7a1, M3.9a, M3.9b1: each slice's row names its fixtures) `commands.json`
    and `request-errors.json`'s command: done #368; join and leave: done #384;
    `rooms.json` and createRoom: done #419; `membership.json`'s members: done
    #465; `users.json`: done #480; `message-saves.json`, `ext-merge.json`,
    `ext-without-capability.json` and editMessage: done #494; `reactions.json`:
    done #535; `thread-recovery.json`, `live-checkpoint.json`'s thread variant
    and `loadRoom`: done #556; `status.json`'s idle cases: done #578;
    `core-session.json`'s typing: done #581.
20. By hand: OSC 52 from `y` and `o`; `Esc` delay. (M3.10a1, a2 OSC 52;
    M3.1c1 `Esc` delay) `Esc` delay: done #372; OSC 52: open, the
    pastes by hand in #588 and #591 are not ticked.
21. The upload card and image previews (D§8.10, D§9.5; added 2026-12-22, the
    user; the card from M4's 6a). (M3.10a2 `o` lists its `url`, done, #591;
    M3.12a card, done, #672; M3.12b fetch and decode, done, #679; M3.12c1 its
    limits, done, #686; M3.12c2 the drawing, done, #694; M3.12c3 taps, done,
    #725; M3.12d the server's media addresses, done, #700; M3.12e1, e2 the
    picture over the screen, done, #705, #710)
Items 13–19 added 2026-12-11 at the user's request, from a spec-architect pass over PROTOCOL.md for anything no PLAN row held. Their keys, commands and D§8 rows are designed at each slice's start.

### M4

Items 6a and 8 are done, and the PUT's part of item 7 and of [S-M7]. The rest
is open, for the M4.4, M4.6 and M4.x PRs; item 15 is owed by hand from M4.5:

1. `terminal.json` with the pre-filter.
2. Pre-filter bounds [S-H1, V-S-1].
3. Out-of-view renders cancelled [V-S-2].
4. OSC 0–2, 52, 10–12 change nothing [S-L11].
5. Live terminal and `append` embeds [UX-17, S-M9]. (`append`: M4.6c; the
   terminal: M4.x)
5a. The row under a growing text, the view and the fold (D§8.10). (M4.6c)
5b. `v`, `y`, `o`, no false `(edited)` and `[still writing]` for a growing text
    (D§8.10). (M4.6d)
6. Unknown kinds show `og` or the card. A web link's card shows the host
   from the address itself, since the title is only what the server says
   (the user, 2026-12-26). (M4.6a, #842)
6a. `/upload` (D§8.7) [D3]. The upload card is M3's item 21 (M3.12a).
    Where the server gives `ext.media.upload` (`ext:media`), a file over its
    `max_bytes`, or of a type it does not accept, is refused before the
    message is sent (N106; added 2026-12-28). (M4.2a2 the message and its
    write, done, #763; M4.2a4 the command and the question, done, #766;
    M4.2a6 the progress, done, #770; M4.2a7 a failure's row, done, #778;
    M4.2a3 the cancel, done, #784; M4.2a8 the outcome and the cleanup, done,
    #790; M4.2a9 trying again, done, #792; M4.2b extends it)
    A dropped or pasted path attaches one file to the message being
    written (M4.2b1, added 2026-12-30).
7. No fetch to an origin D§9.5 does not allow, or over `http`. (M4.2a1 the
   PUT of a file, done, #757; M4.6b the GET of live text)
8. Bell and OSC 9/777 rules [S-L7, UX-22]. (M4.5a, done, #826: the banner
   and its rules; M4.5b, done, #835: the test and tmux; M4.5c, done, #837:
   the limit for a flood, and counts, which closes the item)
9. `/members`; `Ctrl+U` only deletes [decision 9, changed in the key review,
   `docs/KEYS.md`]. (`/members`: M4.4a4 the list, done, #818; M4.4a5 asking
   for the people of a room not joined, done, #824; M4.4a3 the list on
   screen, done, #830; M4.4a6 the cursor, taps and the wheel in it, done,
   #838; M4.4a2 the menu, done, #845; a8 removing from it; a7 the
   search)
10. `tail` sends `status {idle: 0}` (D§8.9). (M4.4c)
11. Memory limits under load [S-M9, V-S-6]. (M4.6b, the limits of one live
    text; M4.6c, of all together; the rest: M4.x)
12. Room descriptions (spec 4.2) in the view that `/topic` opens, no longer
    in the member list (the user, 2026-12-31). (M4.4b1, b2)
13. `actions` embeds render as any unknown kind, `og` or the card; their
    `commands` are never sent (spec C.3, 3.5.2). (M4.6a, #842)
14. The session fixtures D§6.8 holds until M4. (Status, `seen` and roles:
    M4.4a1, done, #813; `status.json/mute`: M4.5a, done, #826; `avatar` stays
    out until something draws one.)
15. By hand: bell, OSC 9, OSC 777 on the Mac. On the phone, where Rex shows
    none, the server's push is in the guide; trying it there is dropped (the
    user, 2027-01-01). (M4.5a, done, #826: the Mac, by hand, in part;
    M4.5b, done, #835: `/notify test` to try them, and the guide's phone
    section; the rest by hand on the Mac is owed before the first release;
    M4.5c: nothing of this item)

Items 12–14 added 2026-12-11, from the same pass as M3's 13–19.

Also from M1: an error from a failed GET or PUT holds no URL path or query
[S-M7]. (M4.2a1 the PUT, done, #757)

### M5

All open, for M5:

1. `pipe` live output; final snapshot has `output`.
2. No `APRON_` variables in the PUT body [S-H2].
3. `--token` refused; descriptors; dumpable [V-S-4, S-L5].
4. `write_url` origin rules [D3].
5. `--room`, title, redirects, fences, stdin [S-M8].
6. Without `embed:terminal`, a code block.
7. `write_url` never shown [S-M7].
8. Retry with the same `id`; delete-and-repost [P-m10, N18].
9. Output copied locally; `Ctrl+C`; exit status [UX-26].
10. `send` with text and files [S-M7, D3].
11. `login --qr` (D§7.3, UX-2; added 2026-12-11, from the same pass).

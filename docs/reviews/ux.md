# UX review of docs/DESIGN.md

Reviewer: independent UX review (did not write the design). Scope: user
experience in a multiplexer (rex), possibly over SSH, with a browser on another
machine. Inputs: `docs/DESIGN.md` (draft), `NOTES.md`, `protocol/PROTOCOL.md`.
"§" means the spec. "D§" means `docs/DESIGN.md`.

## Verdict

The protocol side of the design is careful, and most UX rows map cleanly to the
spec. The UX side is not ready to implement yet. The design describes features
(which frame, which capability). It does not describe how the user gets into a
state, how they see that state, or how they leave it. There are four gaps:

1. There is no first run and no in-app sign-in.
2. There is no mode model: Esc, reply and edit composing, the popups, and their
   precedence.
3. It assumes keys and terminal features (Alt, Shift+Enter, F1, PgUp, focus
   events, OSC 52 and 9) that rex, tmux, macOS terminals, or SSH often do not
   deliver.
4. Failure states (offline sends, gaps, errors) are not shown on screen.

None of these needs an architecture change. Each needs a page of specification
before M2 starts, or every one of them becomes an ad-hoc choice during
implementation.

Counts: **10 major, 17 minor, 8 nits.**

---

## Findings

### Major

**UX-1. No first run, and no way to sign in from the TUI.** (D§7, D§5.1, D§8, D§12 M2)
Running `apron-tui` with no servers is not specified. The design also does not
say whether `login` records the server in the config, or where the UI gets its
server list. When a server returns `denied`, the UI goes to `SignedOut` and
"tells the user to run `apron-tui login`". In a multiplexer pane that means
quitting the client and losing the in-memory store, drafts, and the outbox.

*Recommendation:*
- `login` adds the address to the server list in `~/.config/apron-tui/` after
  sign-in succeeds. The default UI connects to every listed server.
- With no servers, the UI opens a welcome screen. It explains what an address
  looks like, accepts one typed in, and runs the sign-in flow.
- For in-app sign-in, suspend the TUI with Bubble Tea's exec/suspend support,
  run the same `login` code on the plain terminal, then resume.
- A `SignedOut` server row in the sidebar shows `signed out · Enter to sign
  in`, and Enter does the same.

**UX-2. The pasted-redirect path is correct but will confuse a first-time user.** (D§7.2 steps 6–7)
The user is not warned that the browser will show "This site can't be
reached" at `127.0.0.1`, and that this is the expected step. There are also
three ways the paste can fail:
- A long URL wrapped by the multiplexer is copied with inserted newlines or
  spaces.
- Canonical-mode terminal input truncates long lines (macOS `MAX_CANON` is
  1024 bytes).
- Bracketed-paste markers can arrive around the pasted text.

*Recommendation:* fix the wording in the design and add a golden test for it.
For example:

```text
Sign in to Example Chat (wss://chat.example/ws)
1. Open this link in any browser (copied to your clipboard if your terminal allows):
   https://chat.example/signin?...
2. After you sign in, the browser goes to http://127.0.0.1:41234/callback.
   If this terminal runs on another machine, that page will NOT load. This is expected.
3. Copy the whole address from the browser's address bar and paste it here:
>
```

- Print the URL on its own line, unwrapped. Also send it through OSC 52, and
  allow a `--qr` option.
- Read the paste in raw mode. Strip whitespace, newlines, and bracketed-paste
  markers before parsing.
- On a mismatch, say exactly what was wrong: wrong port, missing `state`, or
  `state` mismatch ("this link is from an older sign-in attempt; start again").
- When `$SSH_CONNECTION` is set, also print the
  `ssh -L <port>:127.0.0.1:<port>` recipe together with `--callback-port`.
- Show a waiting spinner with the 10-minute countdown.

**UX-3. Many default bindings will not arrive in the user's environment.** (D§8, D§8.1, D§8.2, D§8.4)

| Binding | Where it fails | Fallback to guarantee |
|---|---|---|
| `Alt+1..9`, `Alt+Enter` | macOS Terminal.app and iTerm2 by default send `¡ ™ £ …` for Option+digit; Alt needs "Option as Meta" | Digits `1`–`9` in selection mode; `Ctrl+N`/`Ctrl+P`; the switcher |
| `Shift+Enter` | Only with kitty-protocol or modifyOtherKeys support. tmux needs `extended-keys`; rex is unknown | `Ctrl+J` (always arrives; keep it documented first) |
| `F1` | GNOME Terminal and others take F1 for their own help; Mac laptops need Fn | `?` in selection mode, and `/keys` |
| `PgUp`/`PgDn` | Mac laptops have none; some terminals scroll their own scrollback on PgUp | `Shift+Up`/`Shift+Down` aliases; `j`/`k`/`g`/`G` and `Space`/`b` in selection mode; mouse wheel (UX-15) |
| `Esc` | Multiplexers add escape-time delay (tmux default 500 ms), so selection mode feels slow, and `Esc` then `j` typed quickly can be read as `Alt+j` | `Up` on an empty input also enters selection mode (see §13.1); document the multiplexer's escape-time setting |
| `Ctrl+Shift+…` | Not used. Keep it that way: it is not distinguishable without the kitty protocol | – |

Bubble Tea v2 asks for keyboard enhancements (kitty "disambiguate") and
reports what the terminal granted through `KeyboardEnhancementsMsg`.

*Recommendation:*
1. Every action needs at least one binding from the legacy-safe set: Ctrl+letter
   not taken by the terminal, Enter, Tab, Esc, arrows, and plain keys in
   selection mode. Enhanced keys are only extra bindings.
2. Use `KeyboardEnhancementsMsg` to show only the bindings that work in the
   help overlay and in the hint ("newline: Ctrl+J" when Shift+Enter is not
   available).
3. Add `apron-tui keys`, a diagnostic that prints each key as received, to
   check rex by hand at M2.
4. Add a test table of key → action that has no action reachable only through
   Alt or Shift+Enter.

**UX-4. There is no mode model.** (D§8.3, D§8.4, D§8.7)
The design has these states:

- input
- input while replying
- input while editing
- thread title prompt
- completion popup
- selection mode
- delete confirmation
- reaction picker
- Ctrl+K switcher
- member list
- help overlay
- expanded embed

It does not say what each looks like, what `Esc` does in each, or what happens
to a draft. `Esc` enters selection mode, but users also expect `Esc` to close a
popup or cancel a reply or edit.

*Recommendation:* specify a mode stack and one precedence rule for `Esc`:

1. Close the topmost overlay or popup.
2. Otherwise cancel the reply or edit, and restore the previous draft.
3. Otherwise, from the input, enter selection mode.

`Esc` never discards typed text.

The current mode is always visible in two places:
- A badge at the left of the status bar: `INSERT`, `SELECT`, `REPLY → alice`,
  `EDIT`, or `EMBED`.
- An input prompt that changes, for example `reply to alice: "first line…"
  (Esc cancels)`.

Every overlay shows its exit key in its frame (`Esc close`). The expanded
embed closes with `Esc` or `q`. Add a golden test for each mode.

**UX-5. Sending while offline, and pending or failed sends, are not shown.** (D§5.3, D§5.4, D§13.4)
"No local echo in the store; the input shows a 'sending' marker until the
result" raises three questions:
- Can the user type the next message while one is pending?
- Where does a queued message go when the connection is down?
- Where are "not confirmed", retry, and discard shown?

*Recommendation:*
- Clear the input on Enter.
- Show each outbox entry as a dimmed pending row at the bottom of its room's
  pane. This is UI-local, not in the store. The states are `sending…`,
  `queued (offline)`, `not confirmed — r retry · x discard · y copy text`, and
  `failed: <sanitized message> — e edit and resend`.
- The row disappears when the broadcast with its `message_id` arrives.
- A failed send must never lose the text.
- Apply the 60 s rule only to frames that were **written** to a socket and not
  answered. A message queued while offline was never sent, so it cannot be
  duplicated and can be sent whenever the connection returns.
- Show an outbox count in the status bar (`2 unsent`).
- `/quit` with a non-empty outbox asks for confirmation.

**UX-6. Read cursors may never advance because the design depends on focus events.** (D§4.5, D§8.8)
The read cursor `R` advances only "when the terminal has focus". Focus
reporting (DEC mode 1004) is off by default in tmux (`focus-events`), is unknown
in rex, and is often lost over nested SSH. If no focus event ever arrives,
unread counts never clear.

*Recommendation:* treat the terminal as focused until a FocusOut has been
received. Also count any key press as focus. With focus events unavailable,
"not in view" for notifications means "another room", so an unfocused
terminal showing a room still gets the bell. Document this in D§4.5 and test
both cases.

**UX-7. Narrow panes and resizing are not specified.** (D§8, D§8.7, D§11 "narrow terminal")
A 60-column split is the normal case. The design does not specify:
- where the sidebar collapses;
- where the current room name goes when the sidebar is hidden;
- what the status bar drops first;
- how an 80-column terminal embed fits a 45-column pane;
- how tall the embed box may be in a 20-row pane.

*Recommendation:* define breakpoints.
- At ≥ 90 columns: full layout.
- At 60–89 columns: the sidebar is narrow (names cut, counts kept) or toggled
  with a key.
- At < 60 columns: the sidebar is hidden, a one-line room header shows
  `#room · server · 3 unread elsewhere`, and the switcher is the way to
  navigate.

Status bar priority, from most to least important: mode, connection state,
server title, outbox, typing, hint. The embed box shows the right edge cropped
with a `›` marker, and is at most `min(12, pane_height/3)` rows. The expanded
view scrolls horizontally. Golden tests at 60×20 and 40×15.

**UX-8. Messages the user was reading disappear after a long sleep.** (D§6.4 step 3 cap, D§6.5, D§13.3)
After a suspend that exceeds the five-page cap (common for a laptop running
SSH), recovery "forgets lo". Coverage is a single interval, so everything the
user had on screen is hidden below the new `lo`. Clearing a room for a moved
floor does the same. The only signal is a divider, and only in the retention
case.

*Recommendation:* the pane must explain a gap and offer to fill it.
- Show a row such as
  `··· more than 1000 changes not loaded · scroll up or press Enter to load ···`
  between the newest page and the older messages that are still stored.
- If coverage stays a single interval, at least keep the earlier messages on
  screen, marked as "before the gap".
- Show every local divider in one notice style, with a key where an action is
  possible.

**UX-9. A multi-line paste must never send.** (D§8.4)
Enter sends. Without bracketed paste, a pasted block of text sends one message
per line into a room. Bubble Tea v2 enables bracketed paste. Multiplexers pass
it only when the outer terminal supports it.

*Recommendation:*
- State that a paste event only inserts text.
- Without bracketed paste, a burst of input that contains newlines within a
  few milliseconds is treated as a paste.
- A paste of more than N lines (for example 20) asks "send as a code block?"
  before it goes out.
- The input grows to at most about a third of the pane, then scrolls.

**UX-10. Errors and retries have no place on screen and no keys.** (D§5.3, D§6.5, D§8.4, D§5.5)
The design names four messages and keys without placing them:
- "a retry key" for `history unavailable`;
- "a manual 'reconnect now' key";
- "command errors: the error's message";
- "reported as timed out".

Permission errors (`forbidden` on edit, delete, join, or post) are not
mentioned.

*Recommendation:* use one **local notice** row type (styled like `~private`,
marked `apron-tui`) in the affected room, near the input.
- Command and permission errors: the sanitized `message`. The command text goes
  back into the input so it can be corrected.
- Timeouts: `"/kick" timed out — R retry`.
- History failure: `history unavailable: <msg> — R retry`.

Name the keys, for example `Ctrl+R` reconnect now from anywhere and `R` retry
in selection mode on a notice. Show both in the help overlay and in the status
bar hint while relevant.

### Minor

**UX-11. `?` on an empty input opens help, so a message cannot start with "?".** (D§8)
"?" alone is a common chat message.
*Rec:* `?` opens help in selection mode only. Keep `F1` where it arrives. Add a
local `/keys`. Make `/help` show the local overlay and also send the server's
`/help` command when the server has `command`.

**UX-12. `Up` also conflicts with input history.** (D§4.6 lists "input history"; D§13.1)
There are three uses for one key: Slack's edit-last, the brief's selection
mode, and irssi or weechat's history recall.
*Rec:* see §13.1. Put input history on `Ctrl+Up`/`Alt+Up`, with
`/`-prefixed history browsable from the completion popup.

**UX-13. `Ctrl+N`/`Ctrl+P` and `Tab` when a completion popup is open.** (D§8.1, D§8.5)
Many users navigate popups with `Ctrl+N`/`Ctrl+P`.
*Rec:* while a popup is open, `Ctrl+N`/`Ctrl+P`, `Up`/`Down`, and
`Tab`/`Shift+Tab` move in the popup. Otherwise they switch rooms.

**UX-14. `Ctrl+U` shadows "kill line", which is shell muscle memory.** (D§13.9)
*Rec:* see §13.9: open the member list only when the input is empty.

**UX-15. Mouse behavior is not specified.** (D§8)
Wheel scrolling is the most discoverable scroll on laptops, but capturing the
mouse breaks native text selection.
*Rec:* turn on wheel and click (cell-motion) by default. Show "Shift/Option-drag
to select text" in help. Add `mouse = false` in the config. `y` and `o` are the
non-mouse paths.

**UX-16. The reaction picker is not specified.** (D§8.3 `+`)
*Rec:* `+` opens a small popup with recent and frequent emojis plus a
`:shortcode` search. An emoji already in my set is marked, and choosing it
removes it, because the request sends the complete set (§4.7). Also add quick
keys `1`–`5` for recent emojis in the picker.

**UX-17. The expanded terminal embed is not specified.** (D§8.7)
*Rec:* full screen with the title, a `live`/`ended` badge, and
`Esc`/`q close · ↑↓ PgUp scroll · ←→ pan · f follow`. Follow mode is on while
live. It closes on its own if the message is deleted.

**UX-18. Cues that rely only on color, and `NO_COLOR`.** (D§8.1, D§8.2)
"Bold unread" and "muted dimmed" disappear on monochrome terminals and some
themes.
*Rec:* add a glyph to each cue: `●` unread, `(3)` mentions, `~` or `[m]`
muted, `🔒` or `[p]` private (ASCII fallback), `▶` selection. Honor `NO_COLOR`
and Lip Gloss's detected color profile. Test golden output in the ASCII
profile.

**UX-19. There is no loading state at startup.** (D§4.6, D§6.4, D§13.2)
Without an on-disk cache, every pane is empty until its newest page arrives.
*Rec:* show `loading…` in the pane and `…` in place of counts until a room
recovers, and restore `active_room` first (already persisted). The sidebar
order must be stable while counts fill in.

**UX-20. Several servers in the sidebar, switcher, and `Alt+N`.** (D§8.1)
*Rec:* show the number 1–9 next to the rooms it selects. The switcher shows a
server tag when more than one server is configured. `/join #x` resolves only
within the current server. Two rooms with the same name show
`#general · chat.example`.

**UX-21. Copy and open can fail silently.** (D§8.3 `y`, `o`)
OSC 52 is off in tmux unless `set-clipboard` is set, and it is unknown in rex.
"Open a browser if local" never applies over SSH.
*Rec:* after `y`, flash `copied (OSC 52) — if nothing was copied, press v to
view the text`. `v` opens a plain overlay without mouse capture, so native
selection works. `o` always shows the full URL in that overlay.

**UX-22. Notifications in a multiplexer.** (D§8.8)
OSC 9 and OSC 777 are swallowed by tmux unless wrapped in passthrough
(`allow-passthrough`).
*Rec:* keep the bell as the default. Document the passthrough settings, and add
`notify_passthrough = "tmux"` to wrap the sequences. Add `/notify test` to check
the setup.

**UX-23. Reconnect status gives no reason.** (D§5.1, D§5.5)
`reconnecting in 12s` alone does not help diagnose a TLS error, DNS failure, an
oversized frame, or `retry_after`.
*Rec:* `reconnecting in 12s (connection refused) · Ctrl+R now`. Keep the last
error in the per-server notice log.

**UX-24. Mentions give no feedback in the input.** (D§8.5, D§13.8)
*Rec:* show resolved mentions as chips or in a highlight in the input as the
user types. A typed `@Ada` that is a display name and not a `user_id` stays
plain. Offer completion on it so the user learns. Role mentions `@&role` (A.3)
are not covered: either complete them or say they are out of scope.

**UX-25. Usability by milestone.** (D§12)
After M2 the user can read and send, but has no unread markers (M3) and no
mention bell (M4), so it is not usable for daily chat until M4.
*Rec:*
- Move into M2: bold unread from the local cursor; the bell on mentions and
  private rooms; the first-run screen (UX-1); pending rows (UX-5); paste safety
  (UX-9); the mode badge (UX-4).
- Say in which milestone `Ctrl+K` and `Ctrl+U` arrive.
- Add "try in rex: key diagnostic, 60-column split, kill network for 2
  minutes" to the M2 hand checks.

**UX-26. `pipe` user experience.** (D§8.9)
*Rec:*
- Echo the command's output to the local terminal (tee).
- Forward Ctrl+C and the window size to the command.
- Exit with the command's exit status.
- Print `posting to #room on <server>` at start and a link at the end.
- If the PUT fails halfway, say how much was sent.

**UX-27. The `tail` line format is not specified.** (D§8.9)
*Rec:* one line per change in the form `HH:MM #room <name> text`. Mark edits
as `(edited)` and deletions as `(deleted)`. Add `--json` for scripts. A
transient `~private` notice is printed with a marker.

### Nits

- **N-a.** Time format (12/24 h, time zone), day separators, and the grouping
  window are not specified. *Rec:* `HH:MM`, a separator at each day boundary,
  group the same sender within 5 minutes, and add a config option.
- **N-b.** When the link text equals the URL (autolinks), show the URL once.
  Wrap long URLs without inserting characters, so that the terminal's own URL
  detection still works.
- **N-c.** The help overlay should list capability-hidden keys greyed out with
  the reason ("e edit — this server has no edit") and allow `/` to filter.
- **N-d.** Typing line with many typists:
  `alice, bob and 2 others are typing…`, and only for the current room.
- **N-e.** Fold long messages (> ~30 lines) with `Enter` to expand in selection
  mode, so one paste does not fill the pane.
- **N-f.** The window title may carry a local unread count (`apron-tui (3)`),
  which is not server data and so is safe. Multiplexer tab bars pick it up.
- **N-g.** Delete confirmation wording: `Delete this message? y/N`, inline on
  the message. Edit refused because of a live embed: say why ("still
  streaming; edit when it ends").
- **N-h.** The version-mismatch warning should be readable by a user:
  `server speaks Apron v12; some features may not work`.

---

## Recommendations on §13 decisions

1. **`Up` in empty input.** `Up` enters selection mode on the newest message.
   When that message is mine it is pre-highlighted, so `Up` `e` edits it. Add
   `up_in_empty_input = "select" | "edit_last"` in the config. *Why:* the
   interim answer changes behavior depending on capability and on what is
   loaded, so the same key does different things. "Up, then e" keeps the Slack
   habit at the cost of one key.
2. **No on-disk message cache.** Agree. Add loading states (UX-19) and restore
   the active room first. *Why:* the safety and redaction reasons are sound,
   and startup only has to look deliberate.
3. **Five-page recovery cap.** Agree, but allow about 20 pages for the room in
   view, and show the gap explicitly with a load action (UX-8). *Why:* the cap
   protects startup, but the gap must not hide what the user was reading.
4. **60 s automatic retry.** Agree for frames that were written but got no
   reply. Messages queued while offline are sent whenever the connection
   returns, and both are shown as pending rows (UX-5). *Why:* a frame that was
   never written cannot duplicate.
5. **Token store default.** Agree: the 0600 file by default, keychain opt-in.
   *Why:* a keychain is missing or locked over SSH, and the cross-process lock
   for rotation (N11) is simpler with a file.
6. **Remove all bidi controls.** Agree. *Why:* a terminal cannot isolate
   direction, and the visible cost (marks in mixed-direction text) is small
   compared with names that reorder a row.
7. **Links as `text <url>`, no OSC 8.** Agree as the default. Show the URL once
   when the text equals it, and keep the full URL in `o`. *Why:* a visible
   destination prevents phishing, and multiplexers often drop OSC 8 anyway.
8. **A fully typed `@user_id` of a member is a mention.** Agree, with a
   highlight in the input (UX-24). *Why:* it matches A.3's token rule and
   other clients, and the highlight shows the user who will be pinged.
9. **`Ctrl+K`/`Ctrl+U` shadow readline.** Keep `Ctrl+K` for the switcher.
   `Ctrl+U` opens the member list only when the input is empty, and otherwise
   deletes to the start of the line. Also add `/members`. *Why:* `Ctrl+K`
   as a switcher is a Slack and Discord habit, and kill-to-end-of-line is rare
   in chat. `Ctrl+U` to clear is common shell muscle memory, and it does
   nothing on an empty input anyway.
10. **Logout is local only.** Agree. Print: `Removed the local token and state.
    The server may keep this session until it expires.` Also warn when a
    running UI or `tail` holds the lock. *Why:* the spec has no sign-out (N10),
    and the user should not think the session was revoked.
11. **`client_id` = `apron-tui`.** Agree. Check in M1 that the passkey page
    shows something a user recognizes, and record the result in N9. *Why:* it
    is stable, readable, and the only identifier the user sees on the page.

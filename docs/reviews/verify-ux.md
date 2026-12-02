# Verification of the UX disposition (DESIGN.md revision 2)

Verifier: independent, did not write the design or the UX review. Inputs:
`git diff HEAD -- docs/DESIGN.md`, `docs/reviews/ux.md`,
`docs/reviews/decisions.md`, `rex --help` and `rex keymap` on the owner's Mac.
"D§" is `docs/DESIGN.md`, "§" is the spec.

## Verdict

**Ready for M1/M2, with seven partial items to close (all small, all text).**
Every UX finding has a row in Appendix A, and the cited sections hold concrete
screens, keys, and texts. Nothing contradicts `decisions.md`. The declined or
changed items (Ctrl+T reconnect, Ctrl+R history, `--qr` later, no window-size
forwarding in `pipe`, `/help` not doing both) have reasons that hold.

The remaining gaps fall into three groups:
- Phone input. A burst that ends in a line break may never send. Return may
  arrive as LF. iOS Safari hides the full callback URL.
- Sign-in from inside the UI has no cancel path.
- Catching up after a gap. It is not clear from which side a gap fills. Landing
  at the bottom marks the whole room read, also the part behind the gap.

Counts (35 findings: UX-1 to UX-27 and 8 nits): **28 verified, 7 partly,
0 not fixed, 0 disagree.**

## Finding by finding

| ID | Result | Reason |
|---|---|---|
| UX-1 | partly | The welcome screen, `servers.toml`, the `tea.Exec` sign-in and the `signed out · Enter to sign in` row are specified. Missing: how to cancel the suspended sign-in (Ctrl+C in raw mode must abort the sign-in and resume the UI, not kill the process and lose the outbox), and how to pick guest when passkey is also offered (the order in D§7.2 always chooses passkey, and the welcome screen has no `--guest`). |
| UX-2 | partly (deferral agreed) | The text, raw-mode paste, stripping, named mismatch errors, countdown, OSC 52 and the SSH recipe are all there with a golden test. `--qr` later is fine: on the phone a QR is useless, and on the Mac the Mac browser can sign in. Gaps for the phone are in Journey (a): iOS Safari shows only the host in the address bar, and an HTTPS upgrade of `127.0.0.1` would fail the strict scheme match. |
| UX-3 | verified | Legacy-safe column for every action, a table test, the `keys` diagnostic in M1, and the hint driven by `KeyboardEnhancementsMsg`. (Only Shift+Enter-type support can be detected that way. Alt, F1 and PgUp support is learned only from `keys` by hand.) |
| UX-4 | verified | Mode stack table with badge, entry, exit and the four-step `Esc` rule. "Esc never discards text". Golden tests per mode in M2/M3. |
| UX-5 | verified | Matches decision 4: queued, sending, unconfirmed, failed; pending rows; `2 unsent`; quit asks; text never lost. Small gaps (send order, retrying several) are in Journey (c). |
| UX-6 | verified | Presumed attended until FocusOut; any key counts as focus. It creates the opposite risk on a phone (marks read while away), see Journey (b). |
| UX-7 | verified | Four width breakpoints, status bar drop order, input growth, embed crop `›` and height rule, golden tests at four sizes. |
| UX-8 | partly | Segments plus gap, older, start and discarded rows; the earlier messages stay on screen (decision 3). But `LoadGap = LoadOlder(the segment above the gap)` is either wrong or ambiguous. `LoadOlder` pages *below* `seg.lo`, so it must take the newer segment, which is drawn *below* the gap. A reader reaching the gap from above then sees pages appear below the gap row, not where they are reading. See Journey (e). |
| UX-9 | partly | A bracketed paste only inserts; a burst heuristic; a confirm over 20 lines. Risk: a phone terminal often sends a composed word or line together with its `\r` in one write. Under the heuristic as written, Enter would insert a line break and never send. |
| UX-10 | verified (change agreed) | One local-notice row type with texts and `R`. Reconnect on `Ctrl+T` instead of `Ctrl+R` holds, because `Ctrl+R` is now history search (UX-12), a shell habit. Small gap: it is not stated that selection can land on pending or notice rows, or which row `Up` selects first when one needs attention. |
| UX-11 | partly (accepted) | `?` only in selection, `/keys`, `F1` as an extra. Sending `/help` to the server alone is reasonable, but for an owner who does not use IRC clients, `/help` is the first thing typed. Add one local line under the server's answer: `apron-tui keys: /keys (or Esc, then ?)`. |
| UX-12 | verified (change agreed) | Decision 1. Moving history to `Ctrl+R` holds: `Ctrl+Up` is taken by macOS Mission Control and often does not arrive; `Alt+Up` stays an extra. |
| UX-13 | verified | Popup navigation rule stated. |
| UX-14 | verified | Decision 9. Side effect: `Ctrl+U Ctrl+U` (clear, then clear again) opens the member list the second time. Acceptable, and `Esc` closes it. |
| UX-15 | partly | Wheel on, `mouse = false`, the Shift/Option-drag hint, `v` without capture. What a click or tap does is not defined: select that row and enter SELECT? Open an embed? Open D2 too. |
| UX-16 | verified | Picker with `1`–`5` recent, `:shortcode` search, toggling removes. Nit: after `:`, digits must go to the search (`:100:`), not pick a recent emoji. |
| UX-17 | verified | Full screen, `live`/`ended`, key line, follow, closes on delete. |
| UX-18 | verified | A glyph for every cue (`●`, `(3)`, `3+`, `…`, `◦`, `[m]`, `🔒`/`[p]`, `▶`), `NO_COLOR`, ASCII mode. |
| UX-19 | verified | `loading…`, `…` counts, stable order, active room first. |
| UX-20 | verified | Numbers next to rooms, server tag, same-name suffix, `/join` scoped to the current server. |
| UX-21 | verified | `copied — if nothing was copied, press v`; `o` shows the full URL and copies it; rex OSC 52 to be checked by hand (M3). |
| UX-22 | verified | Bell default, `notify_passthrough`, `/notify test`, rex hand check in M4. |
| UX-23 | verified | `reconnecting in 12s (connection refused) · Ctrl+T now`; last error in the server notice log. |
| UX-24 | verified (partly agreed) | Highlight in the input; `@Ada` stays plain and Tab offers completion. Roles out of scope (N21) is a reasonable cut. |
| UX-25 | verified | Unread, bell, first run, pending rows, paste safety and the mode badge are in M2. `Ctrl+K` in M2, `Ctrl+U` in M4. The M2 hand checks include a 60-column split and cutting the network. |
| UX-26 | verified (decline holds) | Tee, Ctrl+C, exit status, start line, link at the end, half-way failure. Not forwarding the window size is correct: §4.8.6 readers render 80×40. |
| UX-27 | verified | Line format, `(edited)`, `(deleted)`, `*` notice, `--json`. |
| N-a | verified | `HH:MM` 24 h, day separators, 5-minute grouping, `time_format`. |
| N-b | partly | URL once: done. "Wrap without inserted characters so the terminal's URL detection works" contradicts the gutter of D§9.2, which starts every continuation line. Also, the TUI draws wrapped rows itself, so most terminals do not see them as one soft-wrapped line. Say plainly that in the pane a long URL is *not* expected to be detectable, and that `o` (a URL starting at column 0, no frame or gutter on its rows) plus OSC 52 is the path. |
| N-c | verified | Greyed with reason; `/` filters. |
| N-d | verified | `alice, bob and 2 others are typing…`, room in view only. |
| N-e | verified | Fold over 30 lines to 10, Enter unfolds. |
| N-f | verified | Opt-in `title_unread`; a fixed default title is a fine choice. |
| N-g | verified | `Delete this message? y/N` inline; `still streaming; edit when it ends`. |
| N-h | verified | `server speaks Apron v12; some features may not work` (D§1). |

Consistency with `decisions.md`: decisions 1, 3, 4, 6, 7, 8, 9 and 10 are
reflected word for word where they touch UX (`up_edits_last`, 20/5 pages and
the gap row, the outbox states and identity drop, `⟨U+202E⟩` in `v`, OSC 52
only on a key press, the input highlight, Ctrl+K/Ctrl+U, the logout text). The
discussion note "say up front that the 127.0.0.1 page is expected to fail" is
in the golden text.

## Journeys

### (a) First run on the Linux box, passkey from the phone via paste

1. `apron-tui` with no `servers.toml` opens the welcome screen and takes an
   address. Specified. *Unspecified:* what an unreachable or non-Apron address
   shows (timeout? the 10 s `server` wait?), and whether the welcome screen
   offers a choice when the server offers both guest and passkey.
2. The UI suspends with `tea.Exec` and prints the sign-in text. On the
   headless box `$DISPLAY` is unset, so no browser is started. Correct.
3. The URL is printed unwrapped, but on a 40–50 column phone screen the
   terminal wraps it. Copying a wrapped URL by long-press on a phone is
   unreliable. OSC 52 is the real path here, and the M1 hand check
   "login from the phone" must record whether rex's phone app accepts OSC 52.
   **If it does not, promote `--qr` for the Mac-viewing case, and consider
   printing the URL inside the box with the countdown as its only other line,
   so that a long-press selects it whole.**
4. Passkey on the phone, then a redirect to `http://127.0.0.1:41234/callback`
   and an error page. *Gaps:*
   - iOS Safari shows only the host in the address bar. The text should say
     "tap the address bar to see the whole address, then Select All and Copy".
   - If a browser upgrades the address to `https://127.0.0.1…`, the strict
     scheme match rejects it with an unclear message. Nothing is fetched on the
     paste path, so accepting `https` there costs nothing; or name the fault
     (`this address starts with https; that is fine, try again` is worse than
     just accepting it).
5. Paste into rex: raw mode, stripping, named mismatch errors. Specified.
6. *Unspecified:* how to leave. Ctrl+C at `Waiting (9:58 left) >` should
   abort the sign-in and return to the welcome screen or the UI with the store
   intact. A `state` mismatch says "start again", but not how (a key, or
   automatically with a new `state`).
7. On success: saved to `servers.toml`, UI resumes, rooms load with
   `loading…`. Specified.

### (b) From a phone (Alt, Shift+Enter, F-keys, PgUp may not arrive)

- Every action has a legacy-safe key, and the hint says `newline: Ctrl+J`.
  Good. But on a phone, Ctrl and Esc come only from rex's accessory row, if it
  has one, and arrows may be missing. The phone-friendliest paths are tap
  (mouse) and slash commands. Selection actions (reply, edit, react, copy,
  retry) have **no slash form and no tap path** until UX-15 says what a tap
  does. Recommend: a tap on a message row enters SELECT on that row. Then the
  plain letter keys, which a phone keyboard has, do the rest.
- **Return may arrive as LF** (`Ctrl+J`) from some phone terminals. Then
  Enter would insert a line break, never send. Add "Return on the phone
  keyboard" to the M1 `keys` hand check, and, if it is LF, make LF send when
  the terminal never sends CR.
- **Burst with trailing `\r`** (UX-9 above): treat a single line break at the
  very end of a burst as Enter. Only line breaks *followed by more text* make
  a burst a paste.
- Case-sensitive pairs `r`/`R` (reply/retry) and `g`/`G`: harmless if rex's
  phone keyboard turns off auto-capitalization. Note it in the hand check.
- Scrolling: with mouse capture on, a swipe can become wheel events (if rex
  sends them), which is why D2 should stay on. With it off, a swipe scrolls
  rex's own scrollback, which is empty in the alternate screen.
- **Presumed attended** (UX-6) on a phone: rex's app goes to the background
  with the room in view at the bottom. If rex sends no FocusOut, every new
  message is marked read and the bell does not ring for the room in view
  ("not in view" = another room). Recommend: after the existing idle timer
  (5 min without input, D§8.9), treat the terminal as **not attended**. `R`
  stops advancing, and the room in view rings like another room, until the
  next key. Hand-check in M2 whether rex sends focus events when the phone app
  or Mac window loses focus.

### (c) Connection drops while typing; two messages sent; back after 2 minutes

- Most likely in practice, the drop is not yet detected (a half-open TCP
  connection on Wi-Fi). Both messages are **written** to the dead socket:
  rows show `sending…`, then `no reply yet — R retry · x discard` after 30 s,
  while the status bar still says `live` until the ping timeout
  (2 × interval + 10 s). Specified, but:
  - the status bar should show `no reply` or `checking connection` as soon as
    a write waits more than a few seconds, so that `live` is not shown over a
    dead link;
  - what `R` does on a `sending` row while the socket is still believed open
    is unstated.
- After 2 minutes both are past the 60 s window and become `failed`. That is
  correct per decision 4, but the user must press `R` on each, **in order**.
  Retrying the second first posts them out of order. Recommend: `R` on a
  failed message retries every failed message of that room, oldest first, or
  at least say that the rows are listed in send order and that the user should
  retry from the top.
- If the drop *was* detected first, both are `queued (offline)` and go out
  after sign-in. It is not stated that queued messages of one room are sent
  one at a time in order, waiting for each result. D§5.3 says the client
  never assumes reply order, so say so for the outbox.
- Reconnect: backoff caps at 60 s, so after the network returns the user may
  wait up to a minute. `reconnecting in 41s (…) · Ctrl+T now` says what to do.
  Good.
- The draft being typed stays in the input throughout. Good.

### (d) Opening a link and copying text when the browser is on the Mac

- `o`: the view lists every URL in full, with its ASCII host emphasized.
  Enter copies it through OSC 52; no browser on the box. Then the user pastes
  into the Mac browser. Good, **if** rex's macOS app honors OSC 52 (M3 hand
  check).
- If it does not: `v` drops mouse capture so that native selection works.
  Make sure the `o` view also drops capture, and that URL rows have no border
  or prefix, so that a drag or Cmd-click on the URL in rex selects exactly the
  URL (see N-b).
- `y`: `copied — if nothing was copied, press v`. A copy of several lines asks
  first. Good.
- Cmd-click on a URL in the pane: not dependable (gutter on continuation
  lines, app-drawn wrapping). Say so in help: "to open a link: `o`".

### (e) A busy room after a day away

- On start, the room in view pages forward from `C` for up to 20 pages
  (4 000 records), other rooms 5 (1 000). Past the cap, the newest page is
  loaded, and a gap row `··· not loaded: 14:02 – 16:40 · Enter to load ···`
  sits between what was fetched and the newest page. Specified.
- *Unspecified:* **where the pane opens** in a room with unread messages: at
  the "new messages" divider (after the old `R`) or at the bottom. If it opens
  at the bottom, D§4.5 advances `R` to the newest message at once, so
  everything above, including what is behind the gap, counts as read before
  it was seen. Recommend: open at the divider when there are unread messages,
  and never let `R` jump across a gap row: it advances only to the newest
  message of the segment that is on screen.
- **Gap direction** (UX-8 above): a reader coming down from the divider meets
  the gap from above. Loading from the newer side puts the new pages under
  the gap row, away from where they read. Fix the wording of `LoadGap`. When
  the user reaches the gap from above, page **forward** from the older
  segment's `hi` (the same forward paging that step 3 uses). When they scroll
  up into it from below, page backward.
- A room recovered with the 5-page cap that the user then opens: is it topped
  up to 20 pages, or does it keep its gap until Enter? Unstated. Either is
  fine; say which.
- The unread count shows `N+` while a gap lies above the tip. Good: honest
  lower bound.
- The memory trim (5 000 per room) runs only at the bottom or out of view, so
  it does not remove what the user is reading. Good.

## Key conflicts

Checked against the D§8.2 mode table and the D§8.3 key table.

- **No key is bound twice in one mode.** Overloads are by row or context and
  are intended: `Enter` (expand, unfold, load gap), `e` (edit, edit and
  resend), `y` (copy; "yes" only in Confirm, which is on top of the stack when
  open). `1`–`5` in the reaction picker vs `1`–`9` rooms are different modes.
  Nit: in the picker, digits after `:` must go to the search.
- **Legacy encodings.** None of the chosen Ctrl keys collides with another key
  in legacy mode: `Ctrl+J` = LF (0x0A) vs Enter = CR (0x0D); `Ctrl+K` 0x0B,
  `Ctrl+L` 0x0C, `Ctrl+N` 0x0E, `Ctrl+P` 0x10, `Ctrl+R` 0x12, `Ctrl+T` 0x14,
  `Ctrl+U` 0x15. The design correctly avoids `Ctrl+I` (= Tab), `Ctrl+M`
  (= Enter), `Ctrl+H` (= Backspace), `Ctrl+[` (= Esc), and `Ctrl+S`/`Ctrl+Q`
  (flow control). `Shift+Tab` arrives as `CSI Z` and is distinguishable. The
  one risk is a terminal that sends LF for Return (Journey b).
- **Esc + key read as Alt + key.** Under a multiplexer's escape time, `Esc`
  then `k` typed quickly arrives as `Alt+k`. That is unbound, so nothing
  happens and the user does not know why. Recommend: in INSERT, an `Alt+<x>`
  with no binding is handled as `Esc` followed by `x`.
- **Multiplexer prefixes.** tmux `Ctrl+B` and screen `Ctrl+A`: no clash.
  **zellij** (default, unlocked) takes `Ctrl+T` (tab mode), `Ctrl+N`
  (resize), `Ctrl+P` (pane), `Ctrl+O`, `Ctrl+S`, `Ctrl+H`, `Ctrl+G`, `Ctrl+Q`.
  That clashes with reconnect and next/previous room, but each has another
  path (`/reconnect`, the switcher, `1`–`9`), and all keys can be rebound.
  Mention it in the README.
- **rex.** `rex --help` documents no prefix key. `rex keymap` on the owner's
  Mac lists no bindings: `~/.config/rex/init.lua` has none, so the client's
  built-in defaults apply, and `rex keymap` without `--request` does not show
  them. The macOS app's defaults appear to be Cmd-based (the help example is
  `cmd+d`), which cannot clash with Ctrl keys. The phone app's keys are
  unknown. The M1 `keys` hand check settles both.
- **Readline habits shadowed** (accepted by decision 9): `Ctrl+K`
  (kill to end), `Ctrl+T` (transpose). Both are rare in chat.
- Minor: what `Ctrl+C` does while a popup or overlay is open (close it, or
  quit?), and `Ctrl+K` pressed while the switcher is open (close it?).

## Open decisions D1–D3

**D1, guest without a token: auto-reconnect as a new identity.**
*Recommend: keep the interim (reconnect automatically), with two additions.*
Stopping at "signed out" after every Wi-Fi blip strands a phone user with a
dead pane, and on a demo server a new guest name is low-stakes. The cost is
unsent messages. Show them as `failed: signed in as another user — R send as
@guest-42`, which D§5.4 already nearly says. Show a `guest` marker next to the
server in the status bar so that identity churn is expected. For `tail`,
automatic is the only sensible choice.

**D2, mouse capture on by default.**
*Recommend: on, plus a runtime toggle.* On a phone, wheel events from a swipe
are the only scroll that needs no accessory keys. Without capture, a swipe
scrolls rex's empty scrollback. Text selection is covered by `v` and `o`
dropping capture. Add `/mouse` (or a key) to toggle capture for the session,
because a phone user cannot easily edit `config.toml` mid-session. Define a
tap as "select this row" (UX-15). The M2 hand check decides whether rex's
phone app sends wheel events for a swipe; if not, revisit.

**D3, `pipe` refuses a `write_url` on another origin.**
*Recommend: refuse by default, as the interim says.* The box sits on a home
network, so a server that points the `PUT` at a LAN host is exactly the risk
the default must stop. The spec does not promise same-origin (N23). Improve
the failure, because the message was already posted before `write_url` was
seen:
- print the offered origin and the exact flag (`--write-origin
  https://uploads.chat.example`);
- allow a per-server `write_origins = [...]` in the config, so that the flag
  is not retyped;
- with `edit`, delete the empty embed message that was just posted, so that
  the room is not left with a dead "waiting for writer" card.

## Short list of text changes before M2

1. Ctrl+C cancels the suspended sign-in and resumes the UI (UX-1).
2. Phone hint for the address bar. Accept `https` on the pasted callback
   (UX-2).
3. A trailing line break ends a burst as Enter. Check whether the phone sends
   LF for Return (UX-9).
4. Define what a tap does. Add a runtime mouse toggle (UX-15, D2).
5. Fix the `LoadGap` wording and direction. Define where a room opens. Never
   advance `R` across a gap (UX-8).
6. Use the idle timer as "not attended" (UX-6 follow-up).
7. Send the outbox in order per room. `R` retries a room's failed messages in
   order (UX-5 follow-up).
8. Treat an unbound `Alt+x` in INSERT as `Esc`, `x`.
9. Say plainly that URLs in the pane are not clickable; `o` is the path
   (N-b).
10. Add a `/help` footer that points to `/keys` (UX-11).

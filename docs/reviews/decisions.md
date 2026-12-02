# Decisions on DESIGN.md §13 (2026-12-01)

Made by the project owner after the independent protocol, security, and UX
reviews in this directory. DESIGN.md is to be revised to match.

Deployment context that informed these: apron-tui mainly runs on a headless
Linux box on a home network inside rex, viewed from a phone or the macOS rex
app. The browser is never on the box.

| # | Topic | Decision |
|---|---|---|
| 1 | `Up` in empty input | Enters selection mode on the newest message; `e` edits it if it is mine. Config option (`up_edits_last`) restores Slack-style edit-last. |
| 2 | Message cache | No on-disk cache for now; show visible loading states. Revisit if there is demand. Keep the store interface swappable. |
| 3 | Recovery cap | Up to 20 pages for the room in view, 5 for other rooms (both configurable). Skipped history shows an explicit gap marker with a way to load it. |
| 4 | Retries / outbox | Queued-while-offline: sent on reconnect, shown "pending". Sent-but-unanswered: auto-retried with the same id only within 60 s, else "failed — R to retry". Edits, reactions, and `room_set` expire the same way. Drop the outbox (shown as failed) if `you.user_id` changed. (UX + protocol M2.) |
| 5 | Token store | 0600 file by default, keychain opt-in (`token_store = "keyring"`). Apply security M5: separate lock file, lock held across the auth round trip, one-off `--token` / `APRON_TOKEN` / `--guest` tokens not persisted unless `--save`. |
| 6 | Bidi controls | Strip all (overrides, isolates, direction marks) from displayed text and from the user's own input (security M11). A selection-mode info view shows removed characters as visible `⟨U+202E⟩` placeholders. |
| 7 | Links | Show `text <url>` (once when text equals URL); no OSC 8. What is shown is exactly what `o` opens (security M4). On a host without a local browser, `o` shows the URL and copies it via the client's own OSC 52 (user-initiated only; embeds' OSC 52 stays ignored); same for `y`. Verify rex OSC 52 support in M3. |
| 8 | Mentions | Both Tab-completed and fully typed `@user_id` of a room member count; recognized mentions highlighted in the input. In messages, show `@user_id`; display name only when unique and not confusable (security M1/M2). |
| 9 | Keybindings | `Ctrl+K` = room switcher always. `Ctrl+U` = member list when input is empty, delete line otherwise. Every action has a binding that always arrives (e.g. `Ctrl+J` newline, `Ctrl+N`/`Ctrl+P` rooms); help overlay reflects detected keyboard support; all rebindable. |
| 10 | Logout | Local only: delete the token and that server's state. Message says the server was not told and the token may still be valid there. |
| 11 | `client_id` | `io.github.laraande.apron-tui` (reverse-DNS app ID, as in §4.12.2 examples). Stable once released. N9 closed: §4.12.2–4.12.3 answer it. `agent` stays `apron-tui/<ver>`. |

Additional notes from the discussion:
- Passkey login: the paste-the-redirect-URL path is the normal case for this
  deployment; `login` must say up front that the `127.0.0.1` page is expected
  to fail and that the user should copy its address. Possible later:
  `login --qr` to show the URL as a QR code for a phone.
- §4.12.3 says the sign-in page "shows the server and the host or scheme of
  `redirect_uri`" (so a loopback client appears as 127.0.0.1). An earlier
  version of this note wrongly said this wasn't in the spec. The design
  relies on nothing about what the page displays.

## Decisions on DESIGN.md revision 2 open items (2026-12-01)

| # | Topic | Decision |
|---|---|---|
| D1 | Guest reconnect without a token | Auto-reconnect as a new guest. Status bar shows `guest (new identity)`; each room gets a one-line notice that earlier messages are no longer editable. |
| D2 | Mouse capture | On by default: wheel/swipe scrolls, tap selects a room or a message (entering selection mode on it). A toggle key, shown in the status-bar hint, turns capture off so the terminal's native select/copy works. Config default overridable. |
| D3 | `pipe` write_url origin | Same origin as the server only, by default. Per-server config allowlist (`pipe_write_origins`). The error names the origin and how to allow it; the empty embed message left behind is deleted. |

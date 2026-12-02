# Verification of the protocol-review disposition

Checks `docs/DESIGN.md` revision 2 (working tree, against `HEAD`) and `NOTES.md`
against every finding of `docs/reviews/protocol.md`, with
`docs/reviews/decisions.md` as binding and `protocol/PROTOCOL.md` as normative.
"D§" is DESIGN.md. "§" is the spec.

## Verdict

**Needs fixes: two small text fixes before M0, the rest before M2.**

Every protocol finding has a row in Appendix A, and 22 of 23 are fixed in the
text that the row cites. The two blockers and M1 cannot happen under the new
algorithm (re-run below). One minor (m2) is only partly fixed, and the fix
adds a new bug: read literally, the new validation rule rejects every valid
newest page. The revision also added one gap in display: the new segment-based
display rule shows nothing for a room that has no segment. Both bugs are in
M0's scope (`store`). The M0 criteria would test the first bug and miss the
second.

Counts: **22 verified, 1 partly, 0 not fixed, 0 disagree.** Also 2 major, 4
minor, and 3 nit new issues, plus 1 observation.

## Disposition table

| ID | Result | Reason |
|---|---|---|
| P-B1 | verified | D§5.5 sets every tracked room to `pending` on disconnect. D§5.2 step 4 and D§6.3 start buffering when `auth` is written. I4 states the invariant. Re-run below. |
| P-B2 | verified | D§6.3 makes `direct` the default for any `room_id`, and only `pending`/`recovering` buffer. Unjoined threads come from `updated` (D§6.4 Threads), and `~server` notices go through D§4.6/N22. Re-run below. New issue 3 reopens part of it through D§5.6/D§5.7. |
| P-M1 | verified | D§4.4 shows a message when its `message_id` **or** its winning `log_id` is in a segment, and the tip has no upper end. Order is by `message_id`, with an "earlier message" mark. M0 tests both failures. Unread counts still use `message_id > R` (D§4.5), not "the same rule". That is reasonable, because a moved-in old message is not new. |
| P-M2 | verified | D§5.4: 60 s for every written write, entries scoped to `user_id`, state-setting writes kept as intents with a base `log_id`, and `invalid_params` handled. Matches decision 4. New issue 6 is a side effect. |
| P-M3 | verified | D§5.6 acts on each capability change. N19 is added. M2 tests it. |
| P-M4 | verified | D§5.7: state file switch (copied on `old`), outbox failed, per-user state derived again, re-list, `Trim` of rooms no longer visible, notice. D§5.2 step 5 also catches a change across connections. New issue 3 applies to step 4 ("every room"). |
| P-M5 | verified | D§7.6 stores the scheme. D§5.2 step 4 has the guest branch, and D§7.2 has the warning and `login --register`. Decision D1 is open, with an interim. M1 has a criterion. Nit: D§5.2 does not say what happens when the server stops offering `guest`. |
| P-m1 | verified | D§6.8 names each deviation and the session fixtures that it skips, and N20 is added. See observation 10. |
| P-m2 | **partly** | Both-or-neither, valid IDs, and `== after` valid: fixed. "`more: true` and `last_log_id` not below `H`" has no direction. It holds only for forward requests, but D§6.5 and the M0 test apply it to every page. That rejects valid backward pages (new issue 2). |
| P-m3 | verified | D§5.3: a read fails after 30 s, and `history` becomes a recovery failure (D§6.5 outcomes row). Writes keep their waiter, so `pipe` gets a late `write_url`. Nit: what a `room_list` timeout leads to (reconnect? retry?) is not said. |
| P-m4 | verified | D§6.4 step 1 takes `H` from the frame, keeps `R`, and is labelled defensive. N3 is rewritten with the right premise. |
| P-m5 | verified | `T` is defined (D§6.1), persisted (D§6.2 example), and used for the "changed" mark (D§6.4 Threads). |
| P-m6 | verified | D§7.2 rows 4 and the `--register` bullet use `register` on a signed-in connection (§4.10.1). M1 tests it. |
| P-m7 | verified | D§1 and D§4.2: saves never send `ext`. D§8.6 `e` row says "except `ext`". D§1 and D§4.5 check `ext:settings`. M3 runs `ext-without-capability`. |
| P-m8 | verified | D§5.3 checks size before sending and handles `too_large`. D§6.5/N13 stop halving at 10 and mark the room failed. |
| P-m9 | verified | D§6.4 "Leaving": stop recovery, drop buffer and requests, forget messages, segments, and `C`, and keep `R`. This is spec-safe. |
| P-m10 | verified | N18 is added. D§8.12 retries with the same `id`, and deletes and posts again without `write_url`. M5 tests it. |
| P-n1 | verified | D§1 now names the §4.9.2–4.9.4 title change. |
| P-n2 | verified | D§8.5 reactions row states the terminal form of §4.7's placeholder. |
| P-n3 | verified | D§4.4: least `log_id` seen per emoji. M0 tests it. |
| P-n4 | verified (partly, as disposed) | `@&role` is shown as a role and never as a user (D§4.3, D§8.8). Expansion on send is deferred to N21, which is a real ambiguity in A.3. |
| P-n5 | verified | D§4.6: the pre-`auth` notice replaces the previous one. |
| P-n6 | verified | D§8.9: typing "not from me". |
| NOTES assessment | verified | N9, N14, and N16 are closed with spec citations. N3 is rewritten. N6 and N8 are narrowed (N8 now states the spec's origin rule). N2, N5, N13, and N15 are extended as asked (log the missing `log_id`, drop buffered records below F, retry cap). N18 and N19 are added. N14 ignores other users' cursors. |

## Re-run of the blocker and M1 scenarios

**P-B1.** Room A is `live` with C = 100. The connection drops, and D§5.5 sets A
to `pending`. 110 and 120 are posted. The client reconnects and writes `auth`,
so A's records buffer from here (D§5.2 step 4). 130 arrives live, and A is
`pending`, so 130 is buffered and C stays 100. `room_list` then gives H = 130.
`Recover`: step 1, 130 < 100 is false. Step 2, F > 101 is false. Step 3, C < H,
so it sends `history {after: 101, before: 130}`, and 110 and 120 apply. Step 5
applies 130, and C = 130. **Impossible now.** I also checked the variants: a
`failed` room (D§5.5 covers every tracked room), an identity change mid-connection
(D§5.7 step 4), `history` reappearing (D§5.6), and a room waiting for a
recovery slot (`pending`, D§6.3). All of them buffer.

**P-B2.** (1) Bob moves a reply from `general` into thread T, which Ada has not
joined. T has no phase, so it is `direct` and the snapshot applies at once. The
winning snapshot now has `room_id` T, so the message leaves `general`. The move
snapshot's `log_id` counts for `prev_room_id` `general`, moving `C` if
`general` is live or counting as a buffered `log_id` if it is recovering. (2) A
new thread arrives in `updated`. It is `direct`, so it is installed and listed
in the switcher. (3) A `~server` notice in an unjoined room is applied and
shown in the notice log (D§4.6). (4) No buffer exists for these rooms, so
nothing can overflow. **Impossible now**, except through new issue 3.

**P-M1.** In the fixture, message 700 has a winning `log_id` of 875, and the
segment after `Trim(850)` is `[850, …]`, so the message is shown. Message 710
(`log_id` 810) is trimmed. The move case: `#general` is live with tip
`[5000, ∞)`, and message 100 moves in at a `log_id` above 5000. That `log_id`
is in the tip, so the message is shown and marked `↑ earlier message`. In
`#random`, the winning snapshot is no longer homed there, so the message
leaves. **Impossible now** for rooms that have a segment. See new issue 1 for
rooms without one.

**Checked against `history.json`:** `discarded-history` gives F = 501 > H, and
step 4 makes the empty tip `[501, 500]`. `empty-page-retains-room-boundary`
gives `lo := F`. `exact-checkpoint-boundary` has C = 99 and F = 100: no clear,
and `after = 100`. `overtaken-checkpoint` has C = 98 and F = 100: the room is
cleared, and the newest page loads, a named deviation (D§6.8).
`floor-advances-with-old-message-id-retained` is covered by the M1 re-run
above, and N5 drops the reaction records below F. All five agree with the
revised algorithm.

**New sequence (stale message, constructed as asked).** Room A is live with
C = 1000, and message 900 is shown. The client is offline while about 25 pages
of changes happen, including a delete of 900 at `log_id` 9000. On reconnect,
step 3 applies 20 pages up to P = 8000 and hits the cap. The old tip
`[…, 8000]` becomes an older segment. Step 4 loads the newest page `[12000, H]`.
The delete at 9000 is in the gap `(8000, 12000)`. **Message 900 stays visible,
undeleted, in the older segment below the gap row**, and nothing says it may
be outdated. The same holds for an edit or a move out of A in the gap. Nothing
is lost or duplicated, and the gap loads on Enter. But a redaction (§4.4) stays
on screen. This is new issue 5. I found no sequence that loses or duplicates a
message for a joined, tracked room.

## New issues

1. **(Major) A room without a segment shows nothing.** D§4.4 shows a message
   only when its `message_id` or `log_id` is in a segment. Rooms that never
   get a segment include every room on a server without `history`: all are
   `direct`, with no recovery, so there is no tip. D§6.7 promises
   "session-only scrollback" and a "no history" row there. A room whose first
   recovery failed before step 4 made a tip is in the same position: D§6.5
   says that live records "still apply" in `failed`, but they are never shown.
   M2's "works on a fakeserver without `history`" would fail. Fix: a room
   without coverage tracking shows every message that is homed in it. A
   `failed` room without a tip gets a tip that starts at its first live
   record. Also draw a gap row in a `failed` room between `C` and the first
   live record after the failure, because today the tip's open upper end
   joins them with no mark.
2. **(Major, M0) Validation rejects valid backward pages.** D§6.5 invalidates
   "`more: true` and `last_log_id` … not below `H`", and M0 tests "`more: true`
   with `last_log_id >= H` is invalid". The fixture rule (wire README
   "Failure") is for forward pages `{after, before: H}` only. Step 4's
   `{before: H}` and `LoadOlder` run backward. A valid newest page of a room
   with more than 200 changes has `last_log_id == H` and `more: true`, so
   every such room would go `failed` on its first recovery. Fix: apply the
   `after`/`H` checks only to requests with `after`. For backward requests,
   check `first_log_id <= last_log_id <= before`.
3. **(Minor) "Every room becomes pending" in D§5.6 and D§5.7 brings P-B2
   back.** D§5.5 and D§6.3 put only tracked rooms in `pending`. D§5.6
   (`history` appears: "every joined room") and D§5.7 step 4 ("every room")
   do not. A joined thread that the user has not opened is in `room_list`
   `joined` (§4.2.1: threads at all depths), but it is not tracked, so
   `Recover` never runs for it. It would buffer forever, and on overflow it
   would "restart" a recovery that does not exist. Fix: say "every tracked
   room" in both places.
4. **(Minor) `H` after a buffer overflow is underspecified.** D§6.3: "the head
   of the next room record frame or history result". A restarted recovery has
   to send `before: H` before it has any history result, and a room record
   frame may not come. The new `H` must be at least every dropped record's
   `log_id`. Use `head` (D§6.1, which counts live records) at the time of the
   overflow. Also cap the restarts: a room that gets 10 000 records per
   recovery loops for ever.
5. **(Minor) Older segments below a cap gap can show stale or deleted
   messages** (sequence above). This follows from decision 3, but the gap row
   ("not loaded: 14:02 – 16:40") suggests that only messages from that time
   are missing. Fix: say in the gap row or the older segment that earlier
   messages may be out of date. Or, for the room in view, load the gap in the
   background after the newest page. At least state the limit in D§6.6, row
   "More changes than the cap".
6. **(Minor) A successful edit whose result was lost fails with "changed
   meanwhile".** D§5.4 retries an `unconfirmed` entry after recovery. If the
   server ran it, recovery brings back my own edit as a snapshot newer than
   the entry's base, so the intent rule refuses to send it and fails it. This
   is not data loss, but it is a false failure every time the connection drops
   during an edit or `room_set`. Fix: within 60 s, send an `unconfirmed` entry
   again with the same `id` and do not rebuild it. Alternatively, treat a newer
   snapshot from me that matches the intent as success.
7. **(Nit) Spurious recoveries.** D§6.4 starts `Recover` when a frame reports
   `latest_log_id > C` for a `live` room. A `room_update.updated` carries the
   record at that same `log_id`, so the comparison must come after the
   frame's own records are applied. Otherwise every rename starts a recovery.
8. **(Nit) "Tracked" should say "joined thread".** D§6.3 tracks "a thread that
   the user opened". The wire README notes that an unjoined thread "delivers
   nothing live", but its record changes still arrive in `updated`. If an
   unjoined thread were ever tracked, a rename at 800 would move `T` past
   messages 600 and 700, which were never delivered, and they would be lost.
   Today the switcher joins on Enter (D§8.4), so the problem is latent. Write
   down the condition.
9. **(Nit)** D§5.2 step 4 does not say what happens when a stored guest
   account meets a server that no longer offers `guest`. D§5.3 does not say
   what a `room_list` timeout leads to.
10. **(Observation)** D§6.8 skips 5 of 21 session fixtures (`auth-barrier`,
    `reconnect-history`, `room-list-delta`, `history-boundaries`,
    `history-recovery-failure`). `reconnect-history` is also the shared test
    of the new-guest-identity path (P-M4, P-M5). Port its identity assertions
    to a fakeserver script so that the skip does not drop that coverage.

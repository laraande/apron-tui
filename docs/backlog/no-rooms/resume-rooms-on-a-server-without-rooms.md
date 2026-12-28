# Resume rooms on a server without `rooms`

- **Kind:** enhancement
- **What:** on a server with `history` and without `rooms`, the rooms are
  found by a `history` request without `room_id` (NOTES N6) and stay
  direct: after a reconnect, what was sent meanwhile is not loaded, and
  `tail --resume` prints from now.
- **Proposal:** docs/DESIGN.md §6.7: a room kept from an earlier connection
  is `pending` and resumes with `history {room_id, after: max(C + 1, F)}`
  without `before`; `H` is the `latest_log_id` of the first page. This
  needs a recovery that starts without an `H` from a room record.
- **Why later:** no server without `rooms` is known (the demo and apron-go
  both have it); the user chose the probe only in M2.1d1 (2026-12-02).
- **Done when:** on a fakeserver without `rooms`, a room recovers what was
  sent while disconnected, and `tail --resume` prints each message once
  across a restart.

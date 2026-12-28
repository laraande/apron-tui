# Reconnect soon after the network comes back

- **Kind:** enhancement
- **What:** after an outage, the backoff (full jitter, capped at 60 s)
  can leave `tail` waiting 20–40 s after the network is back; seen in rex
  with wifi off and on, 2026-12-02 (docs/DESIGN.md §5.5).
- **Proposal:** watch the OS for a network change (Linux netlink route
  and address events on the Pi; the macOS path monitor) and end the current
  backoff wait at once, as `ReconnectNow` does, when an interface comes up
  or the default route changes.
- **Why later:** the user chose to keep the backoff as it is for now; the
  watch needs per-OS code, cgo-free on both.
- **Done when:** with wifi off for two minutes and on again, `tail`
  reconnects within a few seconds on the Pi and on the Mac.

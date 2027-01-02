# A deletion while disconnected hides a new message from the bell

- **Kind:** bug
- **What goes wrong:** after a reconnect, apron-tui rings, and sends a banner
  for the room, only if the room has more unread messages, or more unread
  mentions, than before. When as many unread ones were deleted meanwhile as
  new ones came, neither goes. Once one goes, the banner's counts are right.
- **Where seen:** the code review of M4.5c, 2027-01-01; on `main` before it
  too. Not seen in use.
- **Severity:** low: it needs unread messages deleted during a disconnection,
  and the sidebar counts right.
- **Fix:** make `Notify.Why` in `ringMissed` (`internal/client/unread.go`) from
  the counts by message that the event has since M4.5c. `recMentions` and
  `recCount` stay: they count a message that stopped counting during the
  recovery and counts again (`TestN100_MissedCountsEachMessage`). M4.5c left
  it, since its brief keeps the bell as it is. Route: `fix-brief`.

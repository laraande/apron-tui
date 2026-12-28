# Room order in the sidebar

- **Kind:** enhancement
- **What:** the sidebar lists servers in config order, and each server's
  rooms alphabetically, threads alphabetically under their room (M2.2c).
  The numbers `1`–`9` follow that order. Nothing else orders rooms yet.
- **What the protocol offers today (v11):** `room_list` lists rooms "most
  recently active first" (spec 4.2.1), but later updates carry no
  position; there is no favorite, pin, or room order, for a user or for a
  server. Mutes (spec 4.5.3) are the only private per-user room state.
  User `ext` (spec 4.13) is sent to everyone who shares a room, so it
  cannot hold a private list of rooms.
- **Proposal:** refine the order from how it is used, for example: pinned
  rooms first, muted rooms last, or the server's activity order frozen at
  start. Then, as the protocol, servers, or an extension allow it, take
  an order or favorites from the server, so that they follow the user
  across devices and clients (a private per-account store would do; an
  `upstream` row in NOTES.md, raised with shazow only with the user's
  approval of the text).
- **Why later:** the user chose alphabetical to start, during the M2.2c
  mockup review (2026-12-04), to refine with feedback and with later
  protocol, server, or extension support.
- **Done when:** the agreed order is in DESIGN §8.4 with a golden test;
  any local state follows DESIGN §7.7; docs/GUIDE.md says how to
  change it.

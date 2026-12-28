# Rooms you have not joined, in the sidebar

- **Kind:** feature
- **What:** the sidebar lists joined rooms only (DESIGN §8.4). The web
  client also lists, under "Other Rooms", the rooms you can see but have
  not joined, each with its member count. apron-tui reaches them only
  through `Ctrl+K` and `/join` (M3.1d).
- **Proposal:** a collapsed "Other rooms" heading under each server's rooms.
  The sidebar cursor (M2.2d4) opens it with `Enter`; each room shows its
  member count, as the switcher does (NOTES N35). The list comes from
  `room_list {filter:"not_joined", members:true}` (spec 4.2.1), asked when the
  heading is opened, not at every start. `Enter` on a room does what it does
  in the switcher, opening it to read (M3.10i; never because the cursor passed
  it, A.4). Unjoined rooms take no number. Sections like the web client's
  "Rooms" and "Private" may come with it; that, and whether it belongs with
  "Room order in the sidebar" above, is decided on the item's mockup.
- **Why later:** raised by the user on the M2.2d4 mockup (2026-12-04);
  the not-joined listing and joining it needed came with M3.1d (#384,
  #399, #412), so it waits only to be picked, mockup first.
- **Done when:** the heading, its rooms, and joining from it are in DESIGN
  §8.4 with goldens; a server without `rooms` shows no heading; the help
  lists its keys.

# Add a private room's members to its new threads

- **Kind:** feature
- **What:** a thread made in a private room by `/thread` or `t` has only
  you in it; the web client adds the room's members to it.
- **Why later:** adding people is a request per member (spec 4.2.2), with
  its own failures to show; not asked for yet (M3.7a2, decided
  2026-12-21).
- **Done when:** the new private thread has the parent's members, and a
  member that could not be added is said.

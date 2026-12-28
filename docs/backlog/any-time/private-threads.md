# Private threads

- **Kind:** feature
- **What:** making a private thread in a public room: spec 4.2.4's
  `room_set` with `private: true` and a `parent_room_id` (aprond allows
  it). `/thread` makes one only where the room or thread in view, or any
  room above it that you have joined, is private (M3.7a1, decided
  2026-12-21).
- **Why later:** no command for it until someone asks: DESIGN §8.15
  would make it a word of its own, such as `/thread-private`.
- **Done when:** a command makes one, and the private-room check (N124)
  covers it.

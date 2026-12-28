# Read a room before joining

- **Kind:** feature
- **What:** open a room or thread you have not joined and read its
  messages before you join it, as the web client does: joining is a
  choice, not a side effect of opening it. `Enter` in the switcher opens
  such a room to read since M3.10i, and `Enter` in the `o` view on an Apron
  link or a `#room_id` to a known one since M3.10j1, and to one not known,
  after asking the server about it, since M3.10j2. Asked again
  2026-12-24, from the `o` view on the phone: a thread's link could not
  be followed, and nothing on screen said why.
- **Proposal:** the room opens in the pane, read through its history
  (spec 4.3), with a line that says it is not joined and how to join.
  Opening it logs no membership and never joins. `Enter` opens it from
  the switcher's rooms not joined, from an Apron link on a listed server
  and from a `#room_id`; a link that names a message selects it as in a
  joined room. The web client (its source, read 2026-12-24) does so, and
  posting or reacting there joins the room first; it joins straight from
  a click on a `#room_id` only when it can't open the room to read. The
  choices are made (2026-12-24): docs/PLAN.md, M3.10, slices h to k, says
  what each slice does.
- **When:** before M3.12, in slices M3.10h to k. Whether a server answers
  `history` for a room not joined is its own policy (spec 4.2); aprond and
  the public demo do (tried 2026-12-24, docs/PLAN.md). It may need a NOTES
  entry.
- **Done when:** a room not joined can be opened to read from the
  switcher, from an Apron link and from a `#room_id`, with a way to join
  it from there; opening it sends no `room_join`; a server that refuses
  the history says so in the pane; a link with a token is still only
  copied; docs/GUIDE.md and DESIGN §9.3 say so.

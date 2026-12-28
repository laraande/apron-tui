# A click on an Apron link's label goes there

- **Kind:** enhancement
- **What:** a click or tap on the short label of an Apron link in a
  message (`↗ #ops`, `↗ Message in #ops`) only selects the message; to
  go there takes `o`, then `Enter`. The user often clicks one and
  expects apron-tui to go to the room (2026-12-24).
- **Proposal:** a click on a label does what `Enter` does on that link
  in the `o` view, on the first click, as a tap on a reply's `↪` quote
  does: it goes to the room, on any server in the list, and selects the
  message the link names once it is loaded. A label is drawn only where
  `Enter` would go, so the click never joins a room and never opens a
  browser. A link still drawn as its address (an invite, a room not
  joined) and a web address keep today's click, which selects the
  message. No setting of its own: `mouse = false` and `Ctrl+Y` turn
  clicks off. All the rows of a wrapped label count as the label.
- **Why later:** M3 comes first. It also changes the rule that a tap
  never opens a link (docs/DESIGN.md §8.1), and the choice of slice
  M3.10f that a click on a label selects the message, so the brief
  settles the new wording with the user.
- **Done when:** tests show a click on a label going to a room, to a
  thread, to a message and to a room on another server, also on a
  wrapped label's second row; a click on an address selecting the
  message as before; and a room left between the press and the release
  not gone to. A `handcheck/*.hc` scenario clicks a label, and
  docs/DESIGN.md and docs/GUIDE.md say the new rule.

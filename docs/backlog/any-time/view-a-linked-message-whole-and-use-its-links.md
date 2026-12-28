# View a linked message whole, and use its links

- **Kind:** enhancement
- **What:** under a message that links to another one, apron-tui quotes
  the first line of the linked message (slice M3.10m). The rest of it,
  and any address in it, can be used only by going there with `o`, then
  `Enter`: `v` shows the message without the quote, `o` lists only the
  message's own links, and an address in the quote is plain text. The
  user shared a message of one server on another, saw an address in the
  quote, and expected `v` to show the shared message, and to open or
  copy its address from there (2026-12-28).
- **Proposal:** `v` opens on the message as now. When the message has a
  quote, a key there, named in the status bar, shows the linked message
  whole in the same view, with its room, server, author and time, and
  the same key goes back; with two or three quotes it steps through
  them. While a linked message is shown, `o` lists its links and `y`
  copies its text, with the rules they have in the room, so a
  `[suspicious link]` is still only copied. It shows only what
  apron-tui holds, as the quote does: nothing is asked of a server, and
  no room is joined, left or marked as read. The user decides the key,
  and whether an address in the quote itself becomes a terminal link
  too.
- **Why later:** after M4.1, which moves the keys (the user, 2026-12-28).
  It changes what slice M3.10m chose (its brief, B3 and B16: no links in a
  quote, none of it in `v`), so the brief settles the new wording with the
  user, on a mockup first.
- **Done when:** tests show the linked message whole in the view, for
  one in another room and one on another server; its links opened and
  copied from there; two quotes stepped through; an edit followed, and
  a delete, a sign-out of its server and a message no longer held each
  said in the view; and no key offered on a message without a quote. A
  `handcheck/*.hc` scenario does it, and docs/DESIGN.md and
  docs/GUIDE.md say the new rule.

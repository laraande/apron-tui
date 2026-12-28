# Suggested reactions

- **Kind:** feature
- **What:** `ext:suggest_reactions` lets a message suggest reactions
  with a label each, such as a bot's 👍 Publish, 👎 Don't publish. It is
  for clients only: shown on messages from any server. apron-tui shows
  nothing of it, so the choices are known only if the text names them.
- **Proposal:** for a user it is offered to (`scope`), show the entries
  first in the reactions row, faint with a count of 0, and first in the
  `+` picker with their labels. Choosing one is a reaction like any
  other. Labels and entries go through `sanitize`, with a limit on how
  many are shown. Sending suggestions is left out.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28), and new upstream (2026-12-14).
- **Done when:** goldens show the row and the picker for `all`, for
  `mentioned` with and without you, and for an unknown `scope` (shown
  to nobody); the suggestions go when the sender clears them; a
  malformed `ext` shows none.

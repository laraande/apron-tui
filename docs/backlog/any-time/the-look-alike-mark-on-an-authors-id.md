# The look-alike mark on an author's ID

- **Kind:** enhancement
- **What:** docs/DESIGN.md §4.3 puts `[≈]` on a look-alike `user_id`
  wherever it is shown. Message text marks one since M3.3a3, but an
  author line does not: `Alice (@aIice)` carries no mark when another
  user's ID has the same collision key (the line already adds the ID
  when the name is shared).
- **Proposal:** mark the ID in the author line, the reply quote and the
  view overlay's header the way message text does (`PeopleIndex.
  LookAlike`, and `sanitize.IdentUnchanged` for an ID with invisible
  characters), with `[~=]` in ASCII mode.
- **Why later:** M3.3a3 left author lines unchanged (its brief, B9);
  the member list's mark is M4.
- **Done when:** an author whose ID looks like another user's shows the
  mark in the pane, the quote and the overlay, with a golden each.

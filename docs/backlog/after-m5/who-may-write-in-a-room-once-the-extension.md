# Who may write in a room, once the extension is final

- **Kind:** enhancement
- **What:** `ext:access` (a draft) gives a room rules for who may read,
  post, react and edit it, such as an announcements room. apron-tui
  offers every write and shows the server's `denied`.
- **Proposal:** compare the rules with your roles and `user_id`; where
  you may not post, say who can in place of the input's hint, still
  taking commands, and offer only the writes you may make. Setting the
  rules is left out. Roles are display only today (DESIGN §9.9), so that
  rule changes with it. It shares its hint with "Offer only what the
  server lets you do".
- **When:** the extension is no longer a draft upstream. Found in the
  review of the spec's extensions (2026-12-28).
- **Done when:** a read-only room, one with open threads and one with
  named posters each offer what their rules allow; a change of the rules
  or of your roles applies at once; the server's `denied` still works.

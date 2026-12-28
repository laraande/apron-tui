# Say who edited a shared message

- **Kind:** feature
- **What:** with `ext:editors` the sender of a message lets the users it
  mentions save its text too, such as a lunch list. apron-tui reads
  nothing of it: a text that Bob saved in Ada's message shows as Ada's
  words, marked only `(edited)`, or not at all on a message with a file
  (N7), and Bob cannot edit it from here.
- **Proposal:** in two steps. First show `edited_by`: `(edited by Bob)` in
  the pane, also on a message with a file, and in the `v` view, the name
  through the same rules as an author's (sanitized, look-alikes marked).
  Then let `e` open a message whose sender shared `body.text` with you,
  sending the text alone; `d` stays for your own messages.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); it waits only to be picked (the user, 2026-12-28). The
  first of them to do, since the pane can show one user's words as
  another's. aprond lists the extension.
- **Done when:** a save by a mentioned user shows who saved it, live and
  from history, and only on a server that lists `ext:editors`; `e` works
  on a shared message and still refuses one that is not; an unknown
  value shares nothing; a `handcheck/*.hc` scenario shows it.

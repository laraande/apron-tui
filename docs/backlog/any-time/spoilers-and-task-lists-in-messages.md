# Spoilers and task lists in messages

- **Kind:** enhancement
- **What:** `ext:markdown` is the common syntax for messages, on any
  server. Tables, strikethrough and bare links are drawn; `||text||`
  and `- [ ]` are not. So a spoiler is shown in the clear, and a task
  list as brackets.
- **Proposal:** draw a spoiler as a block of its own width until it is
  revealed, by a key on the selected message, and as a placeholder in
  the quote of a reply, in `tail` and in notifications; draw a task's
  box. Ticking a box, which edits the message, is left out at first.
  The user decides how a spoiler looks and which key reveals it.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); it needs a choice about how it looks.
- **Done when:** goldens show both, a spoiler in a table and one in
  code (which stays as written); no place shows a hidden text before it
  is revealed; `FuzzXxx` covers the new parser; docs/GUIDE.md has the
  key.

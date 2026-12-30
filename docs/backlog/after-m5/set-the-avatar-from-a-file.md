# Set the avatar from a file

- **Kind:** feature
- **What:** `/avatar <path>`, sending a picture as the user's avatar: a
  `command` with one `upload` embed (spec 4.8.7, and the `/avatar` example
  in 4.1). Noted in the spec review of the attachments design, 2026-12-06.
- **Proposal:** the file steps of `/upload` (DESIGN §8.7: open once, the
  checks, the question), sent as a `command` whose `text` is exactly
  `/avatar`, with one `upload` embed whose `title` is the base name (the
  spec 4.1 example); the path is never sent, as for `/upload`. The server
  sets `avatar` and sends `user` when the write finishes.
- **Why later:** it needs `/upload` (M4.2a4); `command` is in (#368).
- **Done when:** `/avatar ~/me.png` changes the avatar in the web client;
  the file checks of `/upload` hold.

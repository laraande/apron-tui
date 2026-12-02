# Backlog

Work that is agreed but scheduled after the milestones of `CLAUDE.md`
(M0–M5). Each item says why it waits and what done means. When one is
picked up, it becomes a PR like any other: tests, reviews, NOTES.md.
Distribution (Homebrew, apt) is also after M5; it is described in
`CLAUDE.md`.

## After M5

### Quieter `tail`: no `(updated)` line that repeats the last one

- **What:** `tail` marks a later snapshot `(updated)` when the message has,
  or had, an upload, append, or terminal embed (`classify` in
  `internal/client/classify.go`, N7 (b)); a text edit of such a message is
  `(updated)` too. An upload is published twice: pending, without `url`,
  then finished (§4.8.2, §4.8.4). So every upload prints two lines that
  read the same, as seen on apron-go/10 on 2026-12-01:

  ```text
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp]
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp] (updated)
  ```

- **Proposal:** skip a `(updated)` line when the line `tail` would print,
  without the marker, is the same as the last line it printed for that
  `message_id`. A pending upload that finishes reads the same and is
  skipped. A failed upload (the embed removed, §4.8.2), a text edit, and a
  growing append or terminal embed whose title changes still print.
  `--json` keeps printing every change.
- **First:** capture both snapshots of an upload with `tail --debug` on
  apron-go/10 and record what changes between them as an `observed:` note
  on N7.
- **Why later:** `(updated)` is correct today, just noisy; the milestones
  come first.
- **Done when:** a finished upload prints one line; a failed upload, a text
  edit of a message with an upload, and an append or terminal embed whose
  printed line changes still print a line; tests pin each; N7 and DESIGN
  §8.12 say so.

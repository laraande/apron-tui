# Backlog

Work that is agreed but scheduled after the milestones of `CLAUDE.md`
(M0–M5). Each item says why it waits and what done means. When one is
picked up, it becomes a PR like any other: tests, reviews, NOTES.md.

## After M5

### Quieter `tail`: no `(updated)` line for upload embeds

- **What:** `tail` prints a later snapshot of a message whose only change is
  in its embeds as a second line marked `(updated)` (N7). On apron-go/10 an
  upload produces two snapshots, so every upload prints twice:

  ```text
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp]
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp] (updated)
  ```

- **Proposal:** skip the `(updated)` line when the change is only in an
  upload embed (`embed:upload`), and keep it for live embeds (`embed:append`,
  `embed:terminal`), where growth is the point. `--json` keeps printing
  every change.
- **First:** capture both snapshots with `tail --debug` on apron-go/10 and
  record what changes between them as an `observed:` note on N7. The rule
  depends on it.
- **Why later:** `(updated)` is correct today, just noisy; the milestones
  come first.
- **Done when:** an upload prints one line in `tail`; a growing append or
  terminal embed still prints `(updated)`; a test pins both; N7 and DESIGN
  §8.12 say so.

# Markdown over 8 KiB, formatted

- **Kind:** enhancement
- **What:** `internal/render` shows markdown over 8 KiB as plain text, since
  goldmark's parse time grows with the square of some hostile inputs (DESIGN
  §10.1). A long bot report loses its formatting.
- **Proposal:** parse the block structure first, then each paragraph and
  table cell on its own when it is at most 8 KiB (longer ones as plain text),
  with at most 16 nested container marks per line, and the reference
  definitions carried from the first pass. Possibly report the quadratic
  cases to goldmark (with the user's OK on the text).
- **Why later:** chosen 2026-12-03 for M2.2a: the simple cap first.
- **Done when:** a 256 KiB message of hostile shapes renders in linear time
  (a work-bound test) and long messages keep their formatting.

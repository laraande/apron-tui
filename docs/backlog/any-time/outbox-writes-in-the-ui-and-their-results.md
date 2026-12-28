# Outbox writes in the UI and their results

- **Kind:** chore
- **What:** what the outbox refactor (its own PR, before M3.1b) left to
  the first slices whose writes are not posts, found by its code and spec
  reviews, 2026-12-16. Done: `command` (M3.1b2) and `me {name}` (M3.1b3),
  each filed by `Method` with its own row or words and its result
  reaching the UI; join, leave and the room writes, routed by kind with
  their results (M3.1d, M3.2; `ui/outbox.go`); the edit's save, its
  `saving…` and failure rows, and `changed meanwhile` offering `e` and
  `x` but no `R` (M3.5a2, #504). Left:
  - The delete and move saves' rows and words (M3.5a3, a4).
  - `command`'s result can carry `embeds` with write URLs (spec 4.1):
    its body is not read yet (M4's uploads).
  - A write that sets state waiting on its room's failed recovery
    (N143, decided 2026-12-16: it waits) shows a plain waiting row;
    the row says why it waits.
- **When:** each with the slice named beside it; the N143 row with the
  next slice that changes the outbox rows.
- **Done when:** the delete and move saves have their rows, `command`'s
  result reaches the upload slice, and a write waiting on a failed
  recovery says so, each with a test.

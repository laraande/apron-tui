# Wrap the input at word breaks

- **Kind:** enhancement
- **What:** a long line in the input breaks at the last cell that fits,
  so a word is split across two rows ("na" / "vigate"), while messages
  in the pane break where `render`'s word wrap allows (`wordWrap`,
  `internal/render/wrap.go`). Seen by the user, 2026-12-11, in a room
  on a friend's apron-go/11 server; it is how `inputLayout`
  (`internal/ui/input.go`) works on `main`. Low impact: only how the
  draft looks; the text sent and the cursor are right.
- **Proposal:** break the input where the pane would, by sharing
  `render`'s break rule (or saying why the input differs); split a word
  only when it is wider than the row. The space at a break stays on the
  row before it, drawn when it fits and hanging past the edge undrawn
  otherwise, so every rune of the draft still has a row (the cursor and
  the paste dimming, `dimRange`, rely on that). The layout stays one
  linear pass: it runs on every keystroke, over drafts up to `maxDraft`.
- **Why later:** planned as part of slice M4.1c (docs/PLAN.md); the entry
  goes when that slice is built.
- **Done when:** tests show a long word moving whole to the next row, a
  word wider than the row still split, the cursor at the right row and
  column before, on and after the space at a break, and paste dimming
  across a break; a work-bound test lays out a `maxDraft` draft with and
  without spaces in one pass; and DESIGN's input section says the draft
  wraps at word breaks.

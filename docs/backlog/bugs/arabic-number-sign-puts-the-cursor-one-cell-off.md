# An Arabic number sign in the draft puts the cursor one cell off

- **Kind:** bug
- **What goes wrong:** a typed or pasted U+0600 to U+0605, U+06DD (`end of
  ayah`) or another prepended concatenation mark, with a digit after it, stays
  in the draft, but the input doesn't draw it. The digit is drawn, a cell wide,
  and the layout counts no cells for the two (`sanitize.Clusters` gives the
  cluster no width). So the cursor stands one cell left of the text it is after,
  a tap finds the character beside the tapped one, and a row that is full by the
  drawing loses its last cell. A pasted U+2028 or U+2029 does the same: it is
  drawn as a space and counted as nothing. The message is sent as typed.
- **Where seen:** `FuzzInputLayout` in the review fixes of M4.1c, 2026-12-30; on
  `main` before it too: `ab`, U+06DD, `12` ends at cell 6 with the cursor at 5.
  A text an edit loads has no such mark (`sanitize.Load`).
- **Severity:** low: the cursor is a cell off, in drafts that hold one of a few
  characters.
- **Fix:** measure a cluster as the input draws it, or take these marks out of
  what is typed, as `Load` does; then have `FuzzInputLayout` check the drawn
  width alone. Route: `fix-brief`.

# Width of Thai and Indic clusters, and the other terminals

- **Kind:** enhancement
- **What:** the client's width table (the renderer's, docs/DESIGN.md
  §9.1) counts some clusters of Thai, Lao and Indic scripts one cell
  narrower than rex draws them, with or without Unicode mode 2027:
  `กำ` is 1 to the table and 2 in rex, `क्ष` 1 and 2, `नमस्ते` 3 and 4
  (docs/TERMINALS.md). A row holding one is then wider on screen than
  the layout made it and can move a rule. Without the mode, the
  stand-ins keep rows aligned by dropping letters (`สำ` as `ส`).
  Ghostty, Terminal.app and LXTerminal are not measured yet, for these
  or for the emoji of the table there. A known limit, not a bug: the
  width table does what it was built to do, and the fix is new width
  support for these scripts.
- **Proposal:** measure them with the script in docs/TERMINALS.md. Then
  choose: stand-ins for these clusters in every mode (rows aligned,
  letters dropped), or a width table that follows the terminal (the
  renderer's would still disagree), or accept it for these scripts.
- **When:** any time (M2.2d, which it waited for, is done); Ghostty's
  measurement waits for "Ghostty compatibility" (after M5).
- **Done when:** rex and Terminal.app are measured and the choice is
  pinned by a test (Ghostty's and LXTerminal's measurements go with
  "Ghostty compatibility" and "LXTerminal compatibility").

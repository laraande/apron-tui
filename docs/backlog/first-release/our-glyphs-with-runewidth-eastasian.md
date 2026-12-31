# Our glyphs with `RUNEWIDTH_EASTASIAN`

- **Kind:** enhancement
- **What:** with `RUNEWIDTH_EASTASIAN=1` (East Asian Ambiguous as wide,
  read by Bubble Tea and by the client's width table alike), the rule and
  box glyphs (`─`, `│`, `┼`, `▏`, `…`, `›`, `·`) are 2 cells, and rows
  built with them (the rules, the help box, the render tables and gutter)
  are wider than the screen. The renderer counted them so before the
  width table changed too; the goldens show it now. A known limit, not
  a bug: the variable is measured, never answered, and the fix is new
  support for it.
- **Proposal:** use the ASCII glyphs when the variable is set, as
  `--ascii` does.
- **When:** after the newer-version line, before 0.1.0 (docs/PLAN.md, "Next").
- **Done when:** with the variable set, no row of the UI and render golden
  cases is wider than its screen. The golden files drawn with the normal
  glyphs can't match then; those drawn with `--ascii` still do, or the pull
  request says why not.

# `Space` can skip lines of a tall message

- **Kind:** bug
- **What goes wrong:** in selection mode `Space` can scroll past lines that
  were never on the screen. In a pane of 13 rows, with messages of 1, 13, 10
  and 1 lines from two people in turn, `g` shows the second message up to its
  line 8; `Space` then shows from its line 13 on, so lines 9 to 12 are never
  shown. `page` (`internal/ui/select.go`) moves the view by a screenful less
  two rows and selects the first message that starts in it; `settle` then
  scrolls on until all of that message shows, past rows not read yet.
- **Where seen:** the reviews of slice M4.2a6 (2026-12-30), reproduced on
  main's code by a test. The rows of running uploads can make it a few lines
  more.
- **Severity:** low: `k` or `b` brings the lines back, but nothing says that
  some were skipped.
- **Fix:** never let `Space` move the view further than one page: where all
  of the next message doesn't fit in that page, keep the selection on the
  message being read, or show only the next one's start; the same for `b`, if
  it does this too. Through the `fix-brief` skill.

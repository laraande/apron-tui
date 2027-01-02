# A message that comes above a page's view goes unsaid

- **Kind:** bug
- **What goes wrong:** an upload whose message is not loaded, or an unsent
  post, has its row below every message. Where `Space` or `b` left the view
  off the bottom with such a row, or the blank one above it, as the pane's top
  row, a message that comes goes wholly above the view. The screen does not
  change, and no `↓ 1 newer message` row tells of it: that row counts only
  what is below the view.
- **Where seen:** the code review of the fix that keeps a page's view when a
  message comes, 2027-01-01, with 12 uploads in a pane of 7 rows. Not seen in
  use.
- **Severity:** low: it needs more such rows than the pane holds, and `b`
  shows the message.
- **Fix:** say it, as with a row that counts what came above the view, or move
  the view so that the message shows; which one is a choice to make in the
  brief. `keepBottomRow` (`internal/ui/paging.go`) places the view there, and
  `newerIn` counts. `pagedrow_test.go` skips the case (`above < 1`). Route:
  `fix-brief`.

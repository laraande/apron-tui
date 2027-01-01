# A message that comes moves a view that Space left on an upload's row

- **Kind:** bug
- **What goes wrong:** an upload whose message is not loaded in the room has
  its row, running or failed, at the room's bottom. Where `Space` or `b` left
  the view off the bottom with that row selected, a message that comes goes
  above the row, and the row keeps its place on the screen. So the text above
  it moves up, by 2 to 10 rows in the tests, and the start of the new message
  can end up above the view with no `↓ 1 newer message` row to say so. A
  page's view is to stay (DESIGN 8.6).
- **Where seen:** a random test in the review of #784's merge with main,
  2026-12-30, confirmed on the drawn screen; on `main` before it with a failed
  upload's row.
- **Severity:** low: it needs an upload whose message is not loaded and a page
  that ends right there; nothing is lost, and `b` shows what moved.
- **Fix:** in `keepSel` (`internal/ui/paging.go`), while a page's view is held
  (`paneView.paged`), anchor on the view's top row, not on the selected one,
  as `holdUploadRows` does. That alone would not do: `settle`
  (`internal/ui/select.go`) would scroll back to the upload's row, so it needs
  the change too. Decided by the user, 2027-01-01: where the new message
  pushes the upload's row out of view, the selection goes to a message in
  view, as `settle` does for a row that went (`carried`). Route: `fix-brief`.

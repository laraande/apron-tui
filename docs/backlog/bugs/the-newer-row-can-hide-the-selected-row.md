# The newer-messages row can hide the selected row until the next update

- **Kind:** bug
- **What goes wrong:** after `j`, the selected row can stand on the pane's
  last row, under `↓ 3 newer messages`, until something else redraws the
  pane. No `▶` is in view then, and a key acts on a row you cannot see: the
  status bar can offer `d cancel` for a running upload out of view.
- **Where seen:** a random test in the review of #784's merge with main,
  2026-12-30: 12 cases there and 13 on `main`, in panes of 4 rows and more.
- **Severity:** low: the next update puts it right, `d` on your own message
  asks first, and the status bar says what `d` does.
- **Fix:** `settle` (`internal/ui/select.go`) moves the view one row down for
  this only where `top < maxTop`, and `maxTop` is the end of the laid-out
  window, not of the room: lay the window out again where it ends before the
  room does (`c.end < len(items)`) and `top` is at its end. Route:
  `fix-brief`.

# M2.4e1: the server log and its panel. F3 opens the panel anywhere, S
# in selection mode and the sidebar cursor; it shows the server's
# address, title, protocol and state, then its log, newest last, each
# line with its local time. Each check is a checkbox of the PR's "Try it
# by hand".
#
# The runner cannot restart aprond or cut a connection (docs/BACKLOG.md),
# so the `1012 service restart` and `connection lost` lines and
# `reconnected after` are checked by hand behind a proxy (the PR's
# checkboxes). Here, the lines of one connection.

server --title "Panel check"
me     email me@hc.test

check "F3 opens the panel: the top and the connection's lines"
  start
  see   "#General"
  key   f3
  see   "SERVER" in bold
  see   "Panel check · live"
  see   "Address       ws://127.0.0.1:"
  see   "Title         Panel check"
  see   "Protocol      apron 1"
  see   "State         live since"
  see   "Log"
  see   "connecting"
  see   "server: Panel check, apron 1"
  see   "signed in as @"
  # The log's own live line: the status bar's `live` has one space after it.
  see   "rooms listed: " above "  live  "
  see   "  live  " above "j/k scroll"
  see   "j/k scroll · g top · G end · Tab next · Esc close"

check "Esc closes it, back to the input"
  key   esc
  see-not "Protocol      apron"
  see   "WRITE"

check "S in selection mode opens it, Esc goes back to selection mode"
  key   esc
  see   "MESSAGES"
  type  "S"
  see   "SERVER" in bold
  see   "Title         Panel check"
  key   esc
  see-not "Title         Panel check"
  see   "MESSAGES"

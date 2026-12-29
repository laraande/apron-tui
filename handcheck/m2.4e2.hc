# M2.4e2: the server's notices without a room and its errors without a
# request go to the server log and the status bar, never into a room.
# Each check is a checkbox of the PR's "Try it by hand".
#
# aprond, at the commit handcheck.conf pins, sends no notice without a
# room: its welcome is the server frame's `welcome` field, and its
# notices are `~private` notices of a command, which apron-tui sends from
# M3 (until then `/help` is not sent). So the notice slot and its hints
# are checked by tests and goldens, and the shutdown error by hand (the
# PR's checkboxes). Here: a connection with no notice leaves the status
# bar's hint and the log as they were.

server --title "Notice check"
me     email me@hc.test

check "No notice without a room: the status bar keeps its usual hint"
  start
  see   "#General"
  see   "live · Notice check"
  see   "Esc messages"
  see-not "F3 log"

check "F3's log has the connection's lines and no notice or error"
  key   f3
  see   "SERVER" in bold
  see   "rooms listed: " above "  live  "
  see-not "~private:"
  see-not "~server:"
  see-not "server error:"
  key   esc
  see   "WRITE"

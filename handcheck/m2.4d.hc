# M2.4d: reconnect states. While a connection is down the status bar
# counts down to the next try, with the short reason and `Ctrl+T now`;
# for a minute after a live connection comes back it says `reconnected
# 14:02 (<reason>)`. `/reconnect` in the input does what Ctrl+T does.
# Each check is a checkbox of the PR's "Try it by hand".
#
# The runner cannot cut a connection (docs/BACKLOG.md), so the countdown,
# Ctrl+T and /reconnect while waiting, and `reconnected` are checked by
# hand behind a proxy (the PR's checkboxes). Here, with the server live:
# the help lists /reconnect, and it says nothing waits.

me    email me@hc.test

check "the help lists /reconnect"
  start
  see   "#General"
  key   f1
  see   "HELP"
  type  "/reconnect"
  see   "filter: reconnect"
  see   "/reconnect"
  see   "Reconnect now"
  key   esc esc
  see   "INSERT"

check "/reconnect while live says nothing waits, and keeps the line"
  see   "live"
  type  "/reconnect"
  key   enter
  see   "no server is waiting to reconnect"
  see   "› /reconnect"

check "/reconnect with a word after it says it takes none"
  type  " now"
  key   enter
  see   "/reconnect takes nothing after it"
  see   "› /reconnect now"

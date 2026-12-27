# M3.10m (PR #687): the quote under a link to a message, against aprond, at
# 100 columns. In #design a link to a message apron-tui holds has two dim
# rows under its own message: the room, the author and the time, then the
# message's first line. It follows an edit and goes with a delete. A link
# to a message that is not held has its label alone. A user named `↗ #ops`
# is followed by the ID, so their header doesn't read as a quote.
#
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it, if you press Enter or y in the pane yourself.

me    email me@hc.test
user  bob   guest Bob
user  eve   guest "↗ #ops"
room  ops by me with bob say "start of ops"
post  me ops "deploy at noon"
room  design by me with bob eve say "start of design"
post  eve design "hello from eve"
post  bob design "gone https://link.apron.chat/#room=general&message=1"

check "a name with a quote's mark is followed by the ID"
  start
  type  "/join design"
  key   enter
  see   "hello from eve"
  see   "↗ #ops (@"

check "a link to a message that is not held has no quote"
  see     "gone ↗ Message in #General"
  see-not "↗ #General ·"

check "a link to a message in another room has its quote"
  type  "/join ops"
  key   enter
  see   "deploy at noon"
  type  "/join design"
  key   enter
  see   "hello from eve"
  post  bob design "see" link ops "deploy at noon"
  see   "see ↗ Message in #ops"
  see   "↗ #ops ·"
  see   "  deploy at noon"

check "the quote follows an edit"
  type  "/join ops"
  key   enter
  see   "start of ops"
  key   esc
  key   e
  see   "EDIT"
  type  " sharp"
  key   enter
  see   "deploy at noon sharp"
  type  "/join design"
  key   enter
  see   "  deploy at noon sharp"

check "the quote goes with a delete"
  type  "/join ops"
  key   enter
  see   "start of ops"
  key   esc
  key   d
  see   "Delete this message?"
  key   y
  see   "deleted"
  key   i
  type  "/join design"
  key   enter
  see     "see ↗ Message in #ops"
  see-not "deploy at noon"
  see-not "↗ #ops ·"

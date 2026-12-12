# M2.4b: marking read on purpose. /read marks the room in view read,
# /read all every room of its server, and any other /read line warns.
# Each check is a checkbox of the PR's "Try it by hand". The held-back
# room (a capped recovery after a cut connection) is a check by hand: the
# runner cannot cut a connection.
# aprond has a #General room of its own; the sidebar lists rooms
# alphabetically: #design, #General, #ops. #design is the room shown at
# the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "welcome to #ops"

check "/read clears the mark of the room in view"
  start
  see   "welcome to #design"
  # A message taller than the pane, then the newest: #ops opens at the
  # rule, the newest message out of view, so it stays unread.
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "the newest message"
  row   "#ops" has "●"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "new messages"
  see-not "the newest message"
  row   "#ops" has "●"
  type  "/read"
  key   enter
  see   "marked read"
  row   "#ops" lacks "●"

check "/read all clears the other rooms' marks"
  post  bob design "news in #design"
  row   "#design" has "●"
  type  "/read all"
  key   enter
  see   "marked read: 1 room on"
  row   "#design" lacks "●"

check "/read foo warns and keeps the draft"
  type  "/read foo"
  key   enter
  see   "/read or /read all"
  see   "› /read foo"

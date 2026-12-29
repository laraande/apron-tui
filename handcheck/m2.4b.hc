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
  # Messages that together are taller than the pane, each short enough not
  # to be folded, then the newest: #ops opens at the rule, the newest
  # message out of view, so it stays unread.
  post  bob ops "part 1, line 1\npart 1, line 2\npart 1, line 3\npart 1, line 4\npart 1, line 5\npart 1, line 6\npart 1, line 7"
  post  bob ops "part 2, line 1\npart 2, line 2\npart 2, line 3\npart 2, line 4\npart 2, line 5\npart 2, line 6\npart 2, line 7"
  post  bob ops "part 3, line 1\npart 3, line 2\npart 3, line 3\npart 3, line 4\npart 3, line 5\npart 3, line 6\npart 3, line 7"
  post  bob ops "part 4, line 1\npart 4, line 2\npart 4, line 3\npart 4, line 4\npart 4, line 5\npart 4, line 6\npart 4, line 7"
  post  bob ops "part 5, line 1\npart 5, line 2\npart 5, line 3\npart 5, line 4\npart 5, line 5\npart 5, line 6\npart 5, line 7"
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

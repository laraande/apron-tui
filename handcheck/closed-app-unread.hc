# fix-closed-app-unread: a message from someone else that came while
# apron-tui was closed marks its room unread at start (the saved read
# cursor starts the count, N96), and the room opens with the divider
# above it.

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "welcome to #ops"

check "a message from while apron-tui was closed marks the room unread"
  start
  key   ctrl+k                  # choose #design, so it counts as read
  type  "design"
  key   enter
  see   "welcome to #design"
  quit                          # saved: read up to the welcome
  post  bob design "bob while you were away"
  start
  row   "#design" has "●"
  row   "#ops" lacks "●"        # nothing came there, and nothing saved
  key   ctrl+k
  type  "design"
  key   enter
  see   "new messages" above "bob while you were away"
  see   "welcome to #design" above "new messages"

check "read, it is not unread at the next start"
  quit
  start
  row   "#design" lacks "●"

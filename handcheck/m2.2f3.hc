# PR #73 (M2.2f3): start in the last run's room, with the divider where
# you read to. Each check is a checkbox of the PR's "Try it by hand".
# aprond has a #General room of its own; the sidebar lists rooms
# alphabetically: #design, #General, #ops.

me    email me@hc.test          # the same user on every start
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "welcome to #ops"

check "opens in the room you quit in"
  start
  see   "welcome to #design"    # first start: the first room
  key   ctrl+k                  # choose #design, so it counts as read: the
  type  "design"                #   first room shown is not read until you
  key   enter                   #   pick a room (M2.2f)
  key   ctrl+k                  # the switcher: go to #ops
  type  "ops"
  key   enter
  see   "welcome to #ops"
  quit
  start
  see   "welcome to #ops"

check "rule above what was posted while closed, and the unread mark"
  quit                          # quit in #ops
  post  bob design "posted while you were away"
  start
  see   "welcome to #ops"
  row   "#design" has "●"      # counted from the saved cursor (fix-closed-app-unread)
  key   ctrl+k
  type  "design"
  key   enter
  see   "new messages" above "posted while you were away"
  see   "new messages" in red

check "no rule the next time"
  quit
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "posted while you were away"
  see-not "new messages"

check "a second apron-tui saves nothing, and says so"
  start on 2
  see   "another apron-tui runs for this server" on 2

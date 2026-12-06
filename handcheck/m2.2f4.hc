# PR #80 (M2.2f4): unread mentions in Rex's own panels, through the
# terminal's program status record (OSC 7501). Each check is a checkbox
# of the PR's "Try it by hand". The record is read the way Rex keeps it
# (rex block call program_status), not from the screen. config.toml is
# not set: notify is its default, ["status"].
# aprond has a #General room of its own; the sidebar lists rooms
# alphabetically: #design, #General, #ops.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "welcome to #ops"

check "no record while nothing is unread"
  start
  see   "welcome to #design"
  status none

check "a mention in another room: 1 mention"
  key   ctrl+k                  # choose #design, so it is the room in view
  type  "design"
  key   enter
  post  bob ops "@you, a look at the deploy?" mention me
  row   "#ops" has "(1)"
  status "1 mention"

check "a second one: 2 mentions, a plain message does not count"
  post  bob ops "and the logs" mention me
  post  bob ops "nothing for you here"
  row   "#ops" has "(2)"
  status "2 mentions"

check "the record stays while you look at apron-tui"
  key   ctrl+k
  type  "general"
  key   enter
  status "2 mentions"

check "reading #ops takes it away"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "nothing for you here"
  status none

check "quitting takes it away"
  key   ctrl+k
  type  "design"
  key   enter
  post  bob ops "one more" mention me
  status "1 mention"
  quit
  status none

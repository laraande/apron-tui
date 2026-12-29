# M2.4h: a switch keeps the mode. A room picked from the sidebar cursor
# opens in selection mode, on the first message you have not read, so the
# selection keys move the selection instead of being typed. Each check is
# a checkbox of the PR's "Try it by hand".
# aprond has a #General room of its own; the sidebar lists rooms
# alphabetically: #design, #General, #ops. #design is the room shown at
# the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "ops one"

check "Enter in the sidebar cursor opens #ops in selection, on the first unread message"
  start
  see   "welcome to #design"
  key   ctrl+k                  # read #ops once, then back to #design
  type  "ops"
  key   enter
  see   "ops one"
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  post  bob ops "ops two"       # unread in #ops, posted while in #design
  post  bob ops "ops three"
  row   "#ops" has "●"
  key   esc                     # selection mode, then the cursor
  key   left
  see   "ROOMS"
  key   j                       # #General
  key   j                       # #ops
  key   enter
  see   "ops one"
  see   "MESSAGES"
  see   "▶ ops two"             # the first unread message is selected
  see   "new messages" above "ops two"

check "k moves the selection up instead of being typed"
  key   k
  see   "▶ ops one"
  see   "MESSAGES"
  see-not "› k"

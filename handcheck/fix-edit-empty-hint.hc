# fix-edit-empty-hint: Enter in the EDIT mode with no text names a key
# that works: `d` in MESSAGES mode. The scenario then does what the hint
# says, and the message is deleted. bob's message is the newest one, where
# selection mode starts, so `k` moves back to yours.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "i think the deploy is done"
post  bob design "all quiet on #ops"

check "Enter with no text says where d works, and stays in EDIT"
  start
  see   "all quiet on #ops"
  key   esc
  key   k
  key   e
  see   "EDIT"
  key   ctrl+u
  key   enter
  see   "empty — d on the message deletes it"
  see   "editing your message"

check "d in MESSAGES mode asks, and y deletes the message"
  key   esc
  see   "WRITE"
  key   esc
  see   "MESSAGES"
  key   k
  key   d
  see   "Delete this message? y/N"
  key   y
  see   "message deleted"
  see-not "i think the deploy is done"
  see   "all quiet on #ops"

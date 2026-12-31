# Refused actions end: a move that aprond refuses (only the author may move
# a message) holds nothing and leaves no failed row; a box above the rule
# says so until Enter or Esc closes it, against aprond.
# You made #design and #ops with bob, and bob posted in #design. The box
# takes no key for its first 500 ms: the see-not before a closing Enter
# waits a second.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "i think the deploy is done"
room  ops by me with bob say "welcome to #ops"
post  bob design "all quiet on #ops"

check "moving bob's message is refused: a box says so, and no failed row stays"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  key   esc
  key   G
  key   enter
  see   "MENU"
  key   down down down down down down down down down down down down down
  see   "▶ Move to another room…"
  key   enter
  type  "ops"
  key   enter
  see   "not moved to #ops"
  see   "Only the author may edit, move,"
  see   "Enter ok"
  see-not "failed:"
  see-not "unsent"

check "Enter closes the box alone; the next one makes a thread, with nothing to discard first"
  key   i
  type  "/thread pager rota"
  see   "/thread pager rota"
  see   "not moved to #ops"
  see-not "failed:"
  key   enter
  see-not "not moved to #ops"
  # The line was not run: it is still in the input.
  see   "/thread pager rota"
  # Past the second in which another Enter does nothing.
  see-not "not moved to #ops"
  key   enter
  see-not "/thread pager rota"
  see   "pager rota"
  see-not "not sent"

check "a second refusal has its own box, which stays while you type and in another room"
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  key   esc
  key   G
  key   enter
  see   "MENU"
  key   down down down down down down down down down down down down down
  see   "▶ Move to another room…"
  key   enter
  type  "ops"
  key   enter
  see   "not moved to #ops"
  see-not "1 of 2"
  see-not "failed:"
  key   i
  type  "hello"
  see   "hello"
  see   "not moved to #ops"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "welcome to #ops"
  see   "not moved to #ops"

check "Enter closes it in #design and does not send the draft there"
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  see   "hello"
  see   "not moved to #ops"
  see-not "failed:"
  key   enter
  see-not "not moved to #ops"
  see   "› hello"
  see-not "unsent"
  key   ctrl+u
  see-not "hello"

check "a third refusal has its own box, and Esc closes it"
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  key   esc
  key   G
  key   enter
  see   "MENU"
  key   down down down down down down down down down down down down down
  see   "▶ Move to another room…"
  key   enter
  type  "ops"
  key   enter
  see   "not moved to #ops"
  see-not "1 of 2"
  see-not "failed:"
  key   esc
  see-not "not moved to #ops"

# M3.7a2 (PR #562): `t` on a message opens the thread title in the input,
# against aprond. You made #design and bob posted in it. The new thread opens
# replying to the message (m3.7a4.hc checks that). The thread nests under
# #design, not #General: the scenario language posts only in rooms it
# declares. The bar's and title's other states are checked by the tests.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob
post  bob design "ship it today"

check "t on bob's message: the badge says THREAD, the bar names the room, and the title is the message's first line"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "ship it today"
  type  "half a thought"
  key   esc
  type  "G"
  type  "t"
  see   "THREAD"
  see   "↳ new thread in #design (Esc cancels)"
  see   "› ship it today"
  see   "Enter create · Esc cancel"

check "Esc cancels and the draft comes back"
  key   esc
  see-not "new thread in"
  see   "› half a thought"
  see   "INSERT"

check "t and Enter makes the thread and opens it, nested under its room"
  key   ctrl+u
  key   esc
  type  "G"
  type  "t"
  see   "THREAD"
  key   enter
  see   "↳ ship it today" in reverse
  see   "#design" above "↳ ship it today"

check "t on a deleted message says so"
  key   ctrl+k
  type  "design"
  key   enter
  see   "ship it today"
  type  "wrong room"
  key   enter
  see   "wrong room"
  key   esc
  type  "G"
  type  "d"
  see   "Delete this message?"
  type  "y"
  see   "message deleted"
  type  "t"
  see   "can't start a thread from a deleted message" in yellow
  see-not "new thread in"

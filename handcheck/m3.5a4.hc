# M3.5a4 (PR #526): the menu's `Move to another room…` moves a message,
# against aprond.
# You made #design and #ops with bob (aprond refuses a move to a room fewer
# people can see, so both are public with the same two members), posted in
# #design, and bob posted after you. The picker, `Esc`, the move itself with
# `moved to #ops` in the bar, the message in #ops, and aprond's refusal of
# bob's message (only the author may move it) in its box are checked here; the dim
# `moving to #ops…` row is checked by the tests (a local aprond answers
# before the next screen is read), and so are the failure rows by cause, a
# server without `edit` and the shared-text editor's move that aprond answers
# and leaves in its room (`ext:editors`: the scenario language cannot make
# that client).

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "i think the deploy is done"
room  ops by me with bob say "welcome to #ops"
post  bob design "all quiet on #ops"

check "Move in your message's menu opens Move to, listing #ops"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  key   esc
  key   k
  key   enter
  see   "MENU"
  key   down down down down down down down down down down down down
  see   "▶ Move to another room…"
  key   enter
  see   "Move to"
  see   "#ops"
  type  "ops"
  see   "▶ #ops"
  see   "Enter move · Esc close"

check "Esc closes the picker saying nothing, and the message stays"
  key   esc
  see-not "Move to"
  see   "i think the deploy is done"

check "choosing #ops moves it: it leaves #design and the bar says moved to #ops"
  key   enter
  key   down down down down down down down down down down down down
  see   "▶ Move to another room…"
  key   enter
  type  "ops"
  key   enter
  see   "moved to #ops"
  see-not "i think the deploy is done"
  see   "all quiet on #ops"

check "the message is in #ops"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "i think the deploy is done"

check "moving bob's message: aprond refuses it and a box says why"
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  # Another key between the switcher's Enter and the menu's (M4.1e2, B10).
  key   G
  key   enter
  see   "MENU"
  key   down down down down down down down down down down down down
  see   "▶ Move to another room…"
  key   enter
  type  "ops"
  key   enter
  see   "not moved to #ops"
  see   "Only the author may edit, move,"
  see   "Enter ok"
  see-not "failed:"

check "Enter closes the box, and the message is as it was"
  # The box takes no key for its first 500 ms: the see-not waits a second.
  see-not "failed:"
  key   enter
  see-not "not moved to #ops"
  see   "all quiet on #ops"

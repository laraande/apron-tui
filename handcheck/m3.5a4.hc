# M3.5a4 (PR #526): `M` moves a message to another room, against aprond.
# You made #design and #ops with bob (aprond refuses a move to a room fewer
# people can see, so both are public with the same two members), posted in
# #design, and bob posted after you. The picker, `Esc`, the move itself with
# `moved to #ops` in the bar, the message in #ops, and aprond's refusal of
# bob's message (only the author may move it) are checked here; the dim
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

check "M on your message opens Move to, listing #ops"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "all quiet on #ops"
  key   esc
  key   k
  type  "M"
  see   "Move to"
  see   "#ops"
  type  "ops"
  see   "▶ #ops"
  see   "Enter move · Esc close"

check "Esc closes the picker saying nothing, and the message stays"
  key   esc
  see-not "Move to"
  see   "i think the deploy is done"

check "M then Enter on #ops moves it: it leaves #design and the bar says moved to #ops"
  type  "M"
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

check "M on bob's message, Enter: aprond refuses it and the failed row says why"
  key   ctrl+k
  type  "design"
  key   enter
  type  "M"
  type  "ops"
  key   enter
  see   "failed: Only the author may edit, move, or delete this message"

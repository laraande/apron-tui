# M3.5a3 (PR #519): `d` deletes your own message, against aprond. You made
# #design and posted in it, and bob posted after you. The confirm in the
# status bar, `not deleted`, the delete turning your message into a
# tombstone, and the refusals on bob's message and on the tombstone are
# checked here; the dim `deleting…` row and the failure rows are checked by
# the tests (a local aprond answers before the next screen is read, so only
# the row's going is checked here), and so are `up_edits_last`, a server
# without `edit` and a message with a live embed: the scenario language
# cannot make aprond drop a capability.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "i think the deploy is done"
post  bob design "all quiet on #ops"

check "d on your message asks Delete this message? y/N in the status bar"
  start
  see   "all quiet on #ops"
  key   esc
  key   k
  key   d
  see   "Delete this message? y/N"

check "n says not deleted and the message stays"
  key   n
  see   "not deleted"
  see-not "Delete this message?"
  see   "i think the deploy is done"

check "d then y turns your message into a tombstone, with no deleting… left"
  key   d
  key   y
  see   "message deleted"
  see-not "deleting…"
  see-not "i think the deploy is done"
  see   "all quiet on #ops"

check "d on the tombstone says already deleted"
  key   d
  see   "already deleted"
  see-not "Delete this message?"

check "d on bob's message says why and asks nothing"
  key   j
  key   d
  see   "can't delete someone else's message"
  see-not "Delete this message?"

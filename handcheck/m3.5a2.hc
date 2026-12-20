# M3.5a2 (PR #504): `e` edits your own message, against aprond. You made
# #design and posted in it, and bob posted after you. The EDIT mode, its bar
# and the badge, what the draft and the save show, and the refusal on
# bob's message are checked here; the colors (the bar dim italic), the
# `changed meanwhile` row, a server without `edit` and a message with a
# live embed are checked by the tests: the scenario language cannot make
# another client change your message, or aprond drop a capability. The
# dim `saving…` row is checked by TestEditSavingRow: a local aprond sends
# the new snapshot before the next screen is read, so here only its going
# is checked.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "i think the deploy is done"
post  bob design "all quiet on #ops"

check "e on your message: the badge says EDIT, the bar sits above the input, and the hint lists Enter and Esc"
  start
  see   "all quiet on #ops"
  key   esc
  key   k
  key   e
  see   "EDIT"
  see   "✎ editing your message (Esc cancels)"
  see   "Enter save · Esc cancel"
  see   "i think the deploy is done" above "EDIT"

check "Esc cancels and the draft comes back: nothing was typed, the input is plain INSERT"
  key   esc
  see-not "editing your message"
  see   "INSERT"

check "e on bob's message says why and changes nothing"
  key   esc
  key   k
  key   j
  key   e
  see   "can't edit someone else's message"
  see-not "EDIT"

check "a draft is set aside while you edit and comes back after Esc"
  key   i
  type  "half a thought"
  key   shift+up
  key   k
  key   e
  see   "EDIT"
  key   esc
  see   "half a thought"
  see   "INSERT"

check "Enter saves: saving… shows, then the message has the new text and the row is gone"
  key   ctrl+u
  key   esc
  key   k
  key   e
  key   ctrl+u
  type  "i think the deploy is done, for real"
  key   enter
  see   "i think the deploy is done, for real" above "all quiet on #ops"
  see-not "saving…"
  see   "INSERT"

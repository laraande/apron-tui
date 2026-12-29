# M3.6a2 (PR #534): `+` opens the reaction picker, against aprond (whose
# pinned commit lists `reactions`). You made #design with bob, who posted in
# it. The picker above the input, a digit that adds 👍, the reactions row
# `[👍 1]` once aprond's record arrives, `+` again with the emoji marked,
# and a digit that removes it are checked here. The dim `adding 👍…` row
# is checked by the tests (a local aprond answers before the next screen is
# read), and so are the failure rows by cause, the refusals, a server
# without `reactions` and the recent list.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "pager handover at eleven"
post  bob design "ship it? the checks are green"

check "+ opens the picker above the input, titled with the author"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "ship it? the checks are green"
  key   esc
  type  "+"
  see   "react to Bob"
  see   "1 👍"
  see   "5 👀"
  see   "REACT"
  see   "1–5 pick · : search · Esc close"

check "Esc closes the picker, and the selection stays"
  key   esc
  see-not "react to"
  see   "MESSAGES"
  see   "ship it? the checks are green"

check "+ then 1 adds 👍: the reactions row shows it when aprond's record arrives"
  type  "+"
  type  "1"
  see-not "react to"
  see   "[👍 1]"

check "+ shows 👍 marked, and 1 again removes it"
  type  "+"
  see   "1 [👍]"
  type  "1"
  see-not "react to"
  see-not "[👍 1]"

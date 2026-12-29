# M3.10a2 (PR #591): `o` in selection mode lists the selected message's
# links, against aprond. You made #design; bob posted a message without
# links, then one with two. `o` on the second shows each host and address,
# the first host in reverse video; `j` moves it to the second; `y` says
# `copied`; `q` closes. `o` on the first says `no links in this message`.
# The other rows, the warnings, Enter and the browser are checked by the
# tests: a scenario can't read your clipboard.
#
# It NEVER PRESSES ENTER in the view: that would open a page in a browser
# on the Mac that runs it.
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it: what you had there is replaced. Paste somewhere
# afterwards to see the second address.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
post  bob design "nothing to open here"
post  bob design "see https://example.org/one and https://example.com/two"

check "o lists both links, the first host selected"
  start
  see   "https://example.com/two"
  key   esc
  key   o
  see   "VIEW"
  see   "example.org" in reverse
  see   "https://example.org/one" above "https://example.com/two"
  see-not "https://example.org/one and"

check "j selects the second"
  key   j
  see   "example.com" in reverse

check "y copies and says so, the view still open"
  key   y
  see   "copied — "
  see   "VIEW"

check "q closes the view"
  key   q
  see   "MESSAGES"
  see   "see https://example.org/one and"

check "o on a message without links says so"
  key   k
  key   o
  see   "no links in this message"
  see-not "VIEW"

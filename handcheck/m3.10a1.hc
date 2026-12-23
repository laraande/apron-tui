# M3.10a1 (PR #588): `y` in selection mode copies the selected message,
# against aprond. You made #design; bob posted a message of three lines,
# then one of one line. `y` on the one line says `copied`; on the three
# lines it asks, `n` says `not copied`, and `y` then `y` says `copied`.
# The question ignores keys for its first 500 ms: the see-not before each
# answer waits a second.
# What is copied, the other rows and the limit are checked by the tests:
# a scenario can't read your clipboard.
#
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it: what you had there is replaced. Paste somewhere
# afterwards to see the three lines.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
post  bob design "first line\nsecond line\nthird line"
post  bob design "one line only"

check "y on a one-line message says copied, asking nothing"
  start
  see   "one line only"
  key   esc
  key   y
  see   "copied — if nothing was copied, press v"
  see-not "copy 1 lines?"

check "y on a message of three lines asks, and n says not copied"
  key   k
  key   y
  see   "copy 3 lines? y/N"
  see-not "copied"
  key   n
  see   "not copied"
  see-not "copy 3 lines?"

check "y then y copies it"
  key   y
  see   "copy 3 lines? y/N"
  see-not "copied"
  key   y
  see   "copied — if nothing was copied, press v"

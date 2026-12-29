# PR #574 (M3.8a2): what you read here is read in your other clients.
# `cursor me ROOM` is what your other connection is sent as your own
# read position. aprond has a #General room of its own; the sidebar lists
# the server's heading, then the rooms alphabetically, and #design is the
# room shown at the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "welcome to #ops"
room  zoo    by bob with me say "welcome to #zoo"

check "the room you view is read elsewhere; a room not opened sends nothing"
  start
  see   "welcome to #design"
  # Until a key, the room shown is not read: nothing is assumed.
  cursor me design none
  cursor me ops none
  key   ctrl+k
  type  "design"
  key   enter
  cursor me design at "welcome to #design"
  cursor me ops none
  cursor me zoo none
  post  bob design "design one"
  see   "design one"
  cursor me design at "design one"

check "/read sends the newest message of the room"
  # More than the pane holds, then the newest: #ops opens at the rule,
  # the newest message out of view, so viewing sends nothing.
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "part 01 of a long message\n\npart 02 of a long message\n\npart 03 of a long message\n\npart 04 of a long message\n\npart 05 of a long message\n\npart 06 of a long message\n\npart 07 of a long message\n\npart 08 of a long message\n\npart 09 of a long message\n\npart 10 of a long message\n\npart 11 of a long message\n\npart 12 of a long message\n\npart 13 of a long message\n\npart 14 of a long message\n\npart 15 of a long message\n\npart 16 of a long message\n\npart 17 of a long message\n\npart 18 of a long message\n\npart 19 of a long message\n\npart 20 of a long message\n\npart 21 of a long message\n\npart 22 of a long message\n\npart 23 of a long message\n\npart 24 of a long message\n\npart 25 of a long message\n\npart 26 of a long message\n\npart 27 of a long message\n\npart 28 of a long message\n\npart 29 of a long message\n\npart 30 of a long message\n\npart 31 of a long message\n\npart 32 of a long message\n\npart 33 of a long message\n\npart 34 of a long message\n\npart 35 of a long message\n\npart 36 of a long message\n\npart 37 of a long message\n\npart 38 of a long message\n\npart 39 of a long message\n\npart 40 of a long message"
  post  bob ops "the newest message"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "new messages"
  see-not "the newest message"
  cursor me ops none
  type  "/read"
  key   enter
  see   "marked read"
  cursor me ops at "the newest message"

check "/read all sends the other rooms too"
  post  bob zoo "zoo one"
  row   "#zoo" has "●"
  cursor me zoo none
  type  "/read all"
  key   enter
  see   "marked read: 1 room on"
  cursor me zoo at "zoo one"

check "while invisible nothing is sent; it goes at the next status"
  key   ctrl+k
  type  "design"
  key   enter
  see   "design one"
  key   esc
  see   "MESSAGES"
  key   left
  see   "ROOMS" in bold
  key   k s 3
  see   "your status is Invisible."
  key   ctrl+k
  type  "design"
  key   enter
  post  bob design "design while invisible"
  see   "design while invisible"
  cursor me design at "design one"
  # The room opened from the sidebar is selected, not in the input.
  see   "MESSAGES"
  key   left
  see   "ROOMS" in bold
  key   k s 1
  see   "your status is Online."
  cursor me design at "design while invisible"

check "what was unsent at a quit goes at the next start"
  key   s 3
  see   "your status is Invisible."
  key   ctrl+k
  type  "design"
  key   enter
  post  bob design "design before the quit"
  see   "design before the quit"
  quit
  cursor me design at "design while invisible"
  start
  see   "design before the quit"
  see   "· invisible"
  key   esc
  see   "MESSAGES"
  key   left
  see   "ROOMS" in bold
  key   k s 1
  see   "your status is Online."
  cursor me design at "design before the quit"

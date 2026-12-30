# M4.1c (PR #767): the input breaks a long line between words, and Up and
# Down move by its rows. A letter typed after each move shows where the
# cursor went. A tap has no step here: try it by hand.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"

check "A word that does not fit moves whole to the next row"
  size  100x30
  start
  see   "welcome to #design"
  type  "start aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa wholeword more"
  see   "› start aaaa"
  see   "  wholeword more"
  see-not "aaaa whole"

check "Up moves to the row above, at the same column"
  key   up
  type  "^"
  see   "› start aaaaaaaa^aaaa"
  see   "  wholeword more"
  see   "WRITE"

check "Down moves to the row below, and past its text to its end"
  key   down
  type  "!"
  see   "  wholeword more!"
  see   "› start aaaaaaaa^aaaa"
  see   "WRITE"

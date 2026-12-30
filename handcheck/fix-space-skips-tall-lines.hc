# fix-space-skips-tall-lines: `Space` in selection mode reads on through two
# messages that together are taller than the pane (13 and 10 lines in a
# screen of 16 rows), skipping no line, and `b` goes back to the first.

size 80x16
me    email me@hc.test
user  bob email bob@hc.test
user  alice email alice@hc.test
room  tall by bob with me alice say "start"
post  bob tall "alpha-01\nalpha-02\nalpha-03\nalpha-04\nalpha-05\nalpha-06\nalpha-07\nalpha-08\nalpha-09\nalpha-10\nalpha-11\nalpha-12\nalpha-13"
post  alice tall "beta-01\nbeta-02\nbeta-03\nbeta-04\nbeta-05\nbeta-06\nbeta-07\nbeta-08\nbeta-09\nbeta-10"
post  bob tall "end of the room"
read  me tall

start
see   "General"
key   ctrl+k
type  "tall"
key   enter
see   "end of the room"
key   esc g
see   "start"

check "g shows the start of the first long message"
see   "alpha-01"
see-not "alpha-13"

check "Space shows the lines that follow, and the next one's start"
key   space
see   "alpha-10" above "▶ beta-01"
see   "alpha-13"
see-not "end of the room"

check "b goes back to the first"
key   b
see   "alpha-01"

check "b from the newest message reaches the first"
key   G
see   "end of the room"
key   b
key   b
key   b
see   "alpha-01"

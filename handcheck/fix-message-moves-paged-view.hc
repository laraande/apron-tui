# fix-message-moves-paged-view: a message that comes leaves the text that
# `Space` shows where it is. aprond lets each user post one new message a
# minute here, so your second post is rate limited and stands at the room's
# bottom, with two more that wait behind it. A message of bob's goes above
# those rows: they move down, and alice's text above them stays. It slid up
# before, out of the view.

size 80x16
server --messages-per-minute 1
me    email me@hc.test
user  alice email alice@hc.test
user  bob email bob@hc.test
user  carol email carol@hc.test
room  tall by carol with me alice bob

start
see   "General"
key   ctrl+k
type  "tall"
key   enter
see   "WRITE"
type  "first post"
key   enter
see   "first post" above "─"
post  alice tall "alpha-01\nalpha-02\nalpha-03\nalpha-04\nalpha-05\nalpha-06\nalpha-07\nalpha-08\nalpha-09\nalpha-10\nalpha-11\nalpha-12"
see   "alpha-12"
type  "second post"
key   enter
see   "rate limited — sending again in" above "┆ second post"
type  "third post"
key   enter
see   "2 unsent"
type  "fourth post"
key   enter
see   "3 unsent"
key   esc g
see   "alpha-01"

check "Space stops on the post that waits, off the room's bottom"
  key   space
  see   "alpha-08" above "▶ second post"
  see-not "fourth post"

check "a message from bob comes, and the text above stays"
  post  bob tall "bob-01\nbob-02\nbob-03\nbob-04\nbob-05\nbob-06"
  see   "alpha-12" above "bob-01"
  see   "alpha-08" above "alpha-12"
  see-not "second post"

check "bob's message is selected in place of the post that left the view"
  see   "▶ bob-01"

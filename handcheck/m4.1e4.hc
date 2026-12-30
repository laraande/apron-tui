# M4.1e4 (PR #751): Enter on the rows that are no message. aprond lets
# each user post one new message a minute here, so the second post is
# rate limited and the third waits behind it. Enter on either opens a
# menu of what can be done, and the bar names Enter, not the letters. A
# failed row, a gap, the older row and a failure row need what the
# scenario language can't make aprond do (refuse a post, leave a hole):
# the UI tests pin them (TestRowEnter, TestRowMenuRows). Taps are tried
# by hand, on the phone.

server --messages-per-minute 1
me    email me@hc.test

check "the post that waits behind a rate limited one: the menu tries the one above first"
  start
  see   "#General"
  type  "first post"
  key   enter
  see   "first post" above "─"
  type  "second post"
  key   enter
  see   "rate limited — sending again in"
  type  "third post"
  key   enter
  see   "waiting for the message above"
  key   up
  see   "Enter actions · d discard · e edit"
  key   enter
  see   "MENU"
  see   "your message"
  see   "▶ Try the one above again"
  see   "Discard"
  key   esc
  see-not "Try the one above again"
  see   "MESSAGES"

check "the rate limited post: Edit first, Discard last, and no retry"
  key   k
  see   "Enter actions · d discard · e edit"
  key   enter
  see   "▶ Edit"
  see   "Copy text" above "Discard"
  see-not "Try again"
  key   esc
  see-not "Copy text"

check "Discard in the menu drops the post behind"
  key   j
  key   enter
  see   "▶ Try the one above again"
  key   d
  see   "discarded"
  see-not "third post"
  see   "1 unsent"

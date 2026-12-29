# M4.1e2 (PR #746): the message menu, against aprond. bob makes #design
# with a 40-line message, then asks a short one; you post a note. Enter on
# a selected message opens a box at it with what can be done; a second
# Enter does the first row. Taps and the wheel are tried by hand, on the
# phone.

me    email me@hc.test
user  bob   guest Bob
room  design by bob with me say "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\nline 11\nline 12\nline 13\nline 14\nline 15\nline 16\nline 17\nline 18\nline 19\nline 20\nline 21\nline 22\nline 23\nline 24\nline 25\nline 26\nline 27\nline 28\nline 29\nline 30\nline 31\nline 32\nline 33\nline 34\nline 35\nline 36\nline 37\nline 38\nline 39\nline 40"
post  bob design "can we ship today?"

check "the bar says Enter actions, and Enter opens the menu at Bob's message"
  start
  see   "can we ship today?"
  key   esc
  see   "Enter actions"
  key   enter
  see   "MENU"
  see   "Bob's message"
  see   "▶ Reply"
  see   "Copy link to message"
  see   "↑↓ move · Enter · Esc"

check "a second Enter does the first row: the reply"
  key   enter
  see   "REPLY → Bob"
  see-not "Bob's message"

check "Esc closes the menu and does nothing else"
  key   esc
  key   esc
  key   enter
  see   "▶ Reply"
  key   esc
  see-not "Bob's message"
  see   "MESSAGES"

check "on the long message the first row is Unfold"
  key   k
  key   enter
  see   "▶ Unfold"
  key   enter
  see   "line 11"

check "with an edit open, Reply is in the menu and says why"
  key   G
  key   i
  type  "my note"
  key   enter
  see   "my note"
  key   esc
  key   e
  see   "EDIT"
  key   page_up
  see   "MESSAGES"
  key   enter
  see   "MENU"
  key   r
  see   "finish or Esc the edit first"

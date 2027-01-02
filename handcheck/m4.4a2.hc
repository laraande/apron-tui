# M4.4a2: the menu of a person in the member list, against aprond, on a
# phone's width. The runner has no mouse step: the taps are tried by hand.
# apron-tui has no way to remove someone from the menu yet (/remove does).

me    email me@hc.test
user  bob guest Bob id bob
room  design by me with bob say "welcome to #design"

check "Enter on a person shows the menu, and Esc closes it alone"
  size  44x24
  start
  see   "welcome to #design"
  type  "/members"
  key   enter
  see   "MEMBERS"
  see   "▶ ● Bob"
  # Any key ends the wait on an Enter held since /members.
  key   k
  key   enter
  see   "MENU"
  see   "Mention in your message"
  see   "Copy @bob"
  key   esc
  see-not "Mention in your message"
  see   "▶ ● Bob"

check "c copies the ID"
  key   c
  see   "copied @bob"
  see   "MEMBERS"

check "Enter twice mentions them in the input"
  key   enter
  see   "Mention in your message"
  key   enter
  see-not "MEMBERS"
  see   "› @bob"

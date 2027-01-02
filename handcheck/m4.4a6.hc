# M4.4a6: the cursor in the member list, against aprond, on a phone's width.
# The runner has no mouse step: the taps and the wheel are tried by hand.

me    email me@hc.test
user  bob guest Bob id bob
user  carol guest Carol id carol
user  abe guest Abe id abe
room  design by me with bob carol say "welcome to #design"

check "the list opens with the cursor on the first person"
  size  44x24
  start
  see   "welcome to #design"
  type  "/members"
  key   enter
  see   "MEMBERS"
  see   "#design · 3 people"
  see   "▶ ● Bob"
  see   "Enter menu"

check "j moves the cursor"
  key   j
  see   "▶ ● Carol"
  see-not "▶ ● Bob"

check "a person who joins before the one under the cursor leaves it on them"
  post  abe design "hello from abe"
  see   "#design · 4 people"
  see   "Abe" above "▶ ● Carol"
  see   "▶ ● Carol"
  see-not "▶ ● Abe"

check "Esc closes the list"
  key   esc
  see-not "MEMBERS"
  see   "hello from abe"

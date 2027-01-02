# M4.4a3: /members shows the people of the room in view, against aprond,
# on a phone's width. alice and aIice (a capital I) are both named alice,
# so both IDs are needed and marked. lab is a room you have not joined.

me    email me@hc.test
user  alice guest alice id alice
user  look  guest alice id aIice
user  carol guest Carol id carol
room  design by me with alice look say "welcome to #design"
room  Lab by carol with alice say "hi from lab"

check "the people of a joined room: you, and two look-alike IDs marked"
  size  44x24
  start
  see   "welcome to #design"
  type  "/members"
  key   enter
  see   "MEMBERS"
  see   "#design · 3 people"
  see   "Here now"
  see   "you · online"
  see   "alice (@alice [≈])"
  see   "alice (@aIice [≈])"

check "Esc closes the list"
  key   esc
  see-not "MEMBERS"
  see   "welcome to #design"

check "the people of a room not joined, asked for as the list opens"
  key   ctrl+k
  type  "Lab"
  key   enter
  see   "hi from lab"
  type  "/members"
  key   enter
  see   "MEMBERS"
  see   "#Lab · 2 people"
  see   "Carol (@carol)"
  see   "alice"
  see-not "you · online"

check "Esc closes that list too"
  key   esc
  see-not "MEMBERS"
  see   "hi from lab"

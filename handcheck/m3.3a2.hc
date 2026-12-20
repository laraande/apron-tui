# M3.3a2: the `@` popup, against aprond. The room has bob, bobby, u_42
# (Bo Peep), alice and aIice; the `user` steps ask aprond for those IDs
# with `id` (the runner's #467). A scenario cannot write the zero-width
# character, so that case is a test only. Each check is a checkbox of the
# PR's "Try it by hand". If aprond refuses an ID (aIice), drop its line:
# the look-alike check then stands as a test.

me    email me@hc.test
user  bob   guest Bob id bob
user  bobby guest Bobby id bobby
user  peep  guest "Bo Peep" id u_42
user  alice guest Alice id alice
user  look  guest Mallory id aIice
room  design by me with bob bobby peep alice look say "welcome to #design"

check "@bo lists bob first (the ▶ on it), with bobby and u_42 (Bo Peep)"
  start
  see   "welcome to #design"
  type  "@bo"
  see   "people"
  see   "▶ @bob"
  see   "@bobby"
  see   "@u_42"
  see   "Bo Peep"

check "@a lists alice and aIice marked [≈], each saying what it looks like"
  key   ctrl+u
  type  "@a"
  see   "[≈] @alice"
  see   "[≈] @aIice"
  see   "looks like @aIice"
  see   "looks like @alice"

check "picking @bob puts @bob and a space in the input, in cyan"
  key   ctrl+u
  type  "hi @bo"
  key   enter
  see   "hi @bob"
  see   "@bob" in cyan

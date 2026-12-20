# M3.3a3: mentions in messages, against aprond (PR #480). The room has
# bob, u_42 (Bo Peep), alice, aIice and mallory, whose name is "Alice"; the
# `user` steps ask aprond for those IDs with `id` (as m3.3a2.hc does). A
# scenario cannot name your own user_id, so a message that mentions you
# (your @ in yellow reverse video) and the zero-width ID are checked by
# hand and by the tests. If aprond refuses an ID (aIice), drop its line:
# the look-alike check then stands as a test.

me    email me@hc.test
user  bob   guest Bob id bob
user  peep  guest "Bo Peep" id u_42
user  alice guest Alice id alice
user  look  guest Mallory id aIice
user  mal   guest Alice id mallory
room  design by me with bob peep alice look mal say "welcome to #design"
post  bob design "swap Friday? @bob @u_42 cc @carol" mention bob peep

check "a mentioned @bob is cyan and @u_42 gets its name, dim"
  start
  see   "welcome to #design"
  see   "@bob" in cyan
  see   "@u_42" in cyan
  see   "@u_42 (Bo Peep)"

check "@carol, not mentioned, is drawn as written (no step asserts no color: look that it is plain)"
  see   "@carol"

post  bob design "ask @alice or @aIice" mention alice look

check "both look-alike IDs carry [≈]"
  see   "[≈] @alice"
  see   "[≈] @aIice"

post  mal design "@mallory is me" mention mal

check "@mallory shows no name: another user is called Alice"
  see   "@mallory is me"
  see-not "@mallory (Alice)"

post  bob design "cc @&ops" mention bob

check "@&ops is a role: magenta, and no mention"
  see   "@&ops" in magenta

# M3.3a1: a member named as @<user_id> is sent in body.mentions, and the
# input draws the tokens that will be sent in cyan and bold. Against
# aprond: /kick @carol sends her in mentions, so aprond removes her where
# it answered with its usage before. Each check is a checkbox of the PR's
# "Try it by hand".
#
# The `user` step asks for a chosen user_id with `id carol` (B9 of the
# brief). That is the opt-in the runner's tools PR adds; until it is
# merged this scenario cannot run, and the by-hand steps of the PR stand
# in. By hand also: `@Carol` (her name) stays plain, which this language
# cannot say (`see-not` is about text, not its color).

me    email me@hc.test
user  carol guest Carol id carol
room  design by me with carol say "welcome to #design"

check "@carol, a member, is cyan in the input while it is typed"
  start
  see   "welcome to #design"
  type  "hello @carol"
  see   "@carol" in cyan

check "Enter sends it, and the message shows in the room"
  key   enter
  see   "hello @carol" above "─"

check "/kick @carol removes her, where the usage text came before"
  type  "/kick @carol"
  see   "@carol" in cyan
  key   enter
  see   "@carol was removed by @"
  see-not "Usage: /kick"

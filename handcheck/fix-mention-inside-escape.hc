# fix-mention-inside-escape: an @id inside an escape that is drawn as one
# ESC symbol is not highlighted and not sent as a mention. A reference can
# be typed in the client, unlike a raw ESC.
#
# By hand, with bob in the room: in the input, before Enter, the `@bob` of
# `x &#27;]0;@bob&#7; y` is in the plain text color, not cyan and bold.
# This language cannot say it (`see-not` is about text, not its color), so
# the check below also passes without the fix; that bob is not mentioned is
# what TestN202_HiddenMentionNotSent holds.

me    email me@hc.test
user  bob guest Bob id bob
user  cy  guest Cy id cy
room  design by bob with me cy say "welcome to #design"

check "a mention outside an escape is cyan; the message shows the escape as ␛"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "x &#27;]0;@bob&#7; @cy ok"
  see   "@cy" in cyan
  key   enter
  see   "x ␛ @cy ok"
  see   "@cy" in cyan
  see-not "@bob"

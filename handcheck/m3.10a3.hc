# M3.10a3 (PR #597): Apron links in the `o` view, against aprond. You made
# #design; bob posted three messages, each with one link: to the room
# general (#General), to a room the server does not have, and to #General
# with a message it does not hold. From #design, `o` shows `Apron link`, where it
# leads and `Enter go`; Enter puts #General in view in MESSAGES and says
# `that message is not loaded`. A link to a room the server does not have is
# asked about (M3.10j2): it says `can't open` and stays in the view. Since
# M3.10f the links to #General are drawn as labels in the messages.
#
# It presses Enter ONLY ON APRON LINKS, which start no browser.
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it: a link that is only copied replaces what you had
# there.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
post  bob design "to general https://link.apron.chat/#room=general"
post  bob design "elsewhere https://link.apron.chat/#room=nope"
post  bob design "old https://link.apron.chat/#room=general&message=1"

check "a link with a message goes to its room and says it is not loaded"
  start
  see   "old ↗ Message in #General"
  key   esc
  key   o
  see   "Apron link"
  see   "a message"
  see   "Enter go ·"
  key   enter
  see   "that message is not loaded"
  see   "MESSAGES"
  see-not "VIEW"

check "a link to a room the server does not have says why"
  key   ctrl+p
  see   "elsewhere https://link.apron.chat/#room=nope"
  key   k
  key   o
  see   "Apron link"
  see   "#nope"
  see-not "Enter go"
  see   "Enter read"
  key   enter
  see   "can't open #nope: Unknown room \"nope\""
  see   "VIEW"

check "a link to a room you are in goes there at once"
  key   q
  key   k
  key   o
  see   "Apron link · #General"
  see-not "in Hand check"
  see   "Enter go ·"
  key   enter
  see   "MESSAGES"
  see-not "VIEW"
  see-not "old ↗"
  see-not "not loaded"

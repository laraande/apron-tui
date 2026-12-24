# M3.10f (PR #623): short labels for Apron links, against aprond, at 100
# columns. In #design, bob posted a link to the room general (#General) and
# one to a message in it: both are drawn as labels, and so is a reply's
# quote. `o` shows the address. After `/rename` in the linked room the label
# has the new title; after `/leave` the address is back.
#
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it, if you press Enter or y in the pane yourself.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
post  bob design "room https://link.apron.chat/#room=general"
post  bob design "there https://link.apron.chat/#room=general&message=1"

check "links to a room and to a message in it are labels"
  start
  see   "room ↗ #General"
  see   "there ↗ Message in #General"
  see-not "link.apron.chat"

check "a reply's quote has the label"
  key   esc
  key   r
  type  "seen"
  key   enter
  see   "↪ Bob: there ↗ Message in #General"

check "o on the message shows the address"
  key   esc
  key   k
  key   o
  see   "https://link.apron.chat/#room=general&message=1"
  key   q

check "a rename gives the label the new title"
  key   i
  type  "/join general"
  key   enter
  see   "INSERT"
  type  "/rename Operations"
  key   enter
  see   "renamed #General to #Operations"
  type  "/join design"
  key   enter
  see   "room ↗ #Operations"
  see   "there ↗ Message in #Operations"

check "after /leave the address is back"
  type  "/join general"
  key   enter
  type  "/leave"
  key   enter
  see   "room https://link.apron.chat/#room=general"

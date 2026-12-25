# fix-apron-link-line-room-id: the line of an Apron link names a room you
# are not in by its ID when its title reads as another room's, against
# aprond. You rename aprond's first room, `#General` (ID `general`), to
# Commons and leave it, then give #design the title Commons too. `o` on a
# link to the room you left shows `not joined · #general`, and `Enter`
# says `you are not in #general: /join general`.
#
# It presses Enter ONLY ON AN APRON LINK, which starts no browser. This
# WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where the
# terminal passes it: the link replaces what you had there.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"

check "rename #General and leave it"
  start
  see   "#General"
  key   ctrl+k
  type  "general"
  key   enter
  type  "/rename Commons"
  key   enter
  see   "renamed #General to #Commons"
  type  "/leave"
  key   enter
  see   "left #Commons"

check "give #design the same title"
  key   ctrl+k
  type  "design"
  key   enter
  see   "start of design"
  type  "/rename Commons"
  key   enter
  see   "renamed #design to #Commons"

check "o and Enter name the room you left by its ID"
  type  "old room https://link.apron.chat/#room=general"
  key   enter
  see   "old room https://link.apron.chat/#room=general"
  key   esc
  key   o
  see   "Apron link · not joined · #general"
  see-not "not joined · #Commons"
  key   enter
  see   "you are not in #general: /join general"

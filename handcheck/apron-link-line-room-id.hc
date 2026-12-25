# fix-apron-link-line-room-id: the line of an Apron link names a room you
# are not in by its ID when its title reads as another room's, against
# aprond. You rename aprond's first room, `#General` (ID `general`), to
# Commons and leave it, then give #design the title Commons too. `o` on a
# link to the room you left shows `not joined · #general`, and `Enter`
# opens it to read (since M3.10j1).
#
# It presses Enter ONLY ON AN APRON LINK, which starts no browser.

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

check "o names the room you left by its ID, and Enter opens it"
  type  "old room https://link.apron.chat/#room=general"
  key   enter
  see   "old room https://link.apron.chat/#room=general"
  key   esc
  key   o
  see   "Apron link · not joined · #general"
  see-not "not joined · #Commons"
  see   "Enter read"
  key   enter
  see   "not joined: new messages don't show"
  see-not "copied"

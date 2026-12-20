# fix-help-keys-anywhere-screens: keys the help lists under "Anywhere"
# that a menu, the input-history popup and the sidebar cursor ignored.
# #design is the room shown at the start, with more messages than the
# pane holds, so that PgUp scrolls it.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
post  bob design "design 01"
post  bob design "design 02"
post  bob design "design 03"
post  bob design "design 04"
post  bob design "design 05"
post  bob design "design 06"
post  bob design "design 07"
post  bob design "design 08"
post  bob design "design 09"
post  bob design "design 10"
post  bob design "design 11"
post  bob design "design 12"
post  bob design "design 13"
post  bob design "design 14"
post  bob design "design 15"
post  bob design "design 16"
post  bob design "design 17"
post  bob design "design 18"
post  bob design "design 19"
post  bob design "design 20"
post  bob design "design 21"
post  bob design "design 22"
post  bob design "design 23"
post  bob design "design 24"
post  bob design "design 25"
post  bob design "design 26"
post  bob design "design 27"
post  bob design "design 28"
post  bob design "design 29"
post  bob design "design 30"
post  bob design "design 31"
post  bob design "design 32"
post  bob design "design 33"
post  bob design "design 34"
post  bob design "design 35"
post  bob design "design 36"
post  bob design "design 37"
post  bob design "design 38"
post  bob design "design 39"
post  bob design "design 40"

check "in the sidebar cursor, PgUp scrolls the pane and the cursor stays"
  start
  see   "design 40"
  see   "Esc select"
  key   esc
  key   left
  see   "ROOMS" in bold
  key   pageup pageup       # on main nothing moves: "design 40" stays
  see-not "design 40"
  see   "ROOMS" in bold     # still the sidebar cursor

check "Ctrl+K in the mute menu opens the switcher"
  key   m
  see   "Mute #design"
  key   ctrl+k              # on main the menu stays open
  see-not "Mute #design"
  see   "SWITCH"
  key   esc
  see   "ROOMS" in bold     # back to the cursor

check "Ctrl+R then Ctrl+K opens the switcher, the draft kept"
  key   i                   # from the cursor to the input
  see   "INSERT"
  type  "my draft"
  key   ctrl+r
  see   "HISTORY"
  key   ctrl+k              # on main the popup stays open
  see   "SWITCH"
  see-not "HISTORY"
  key   esc
  see   "INSERT"
  see   "my draft"

check "the help's Anywhere group says which keys need Esc first"
  key   esc                 # from the input to selection mode
  key   f1
  see   "Anywhere"
  see   "In a menu, the switcher, the input history"
  key   esc

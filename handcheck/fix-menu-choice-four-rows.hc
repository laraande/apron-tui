# fix-menu-choice-four-rows: at 4 rows the menus and the completion popup
# have a short form with a choice in it; at full height nothing changed.
# The runner draws every scenario at 100x30, so this checks only that the
# pause menu, a room's menu and the / popup still have their full form
# there; the short screen itself is checked by hand.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "at full height the pause menu has its keys row and no count"
  start
  see   "#ops"
  key   f2 p
  see   "Pause notifications" above "1  For 1 hour"
  see   "1  For 1 hour" above "4  Until I resume"
  see   "4  Until I resume" above "1–4 or j/k Enter · Esc"
  see-not "of 4"
  key   esc esc

check "a room's menu has its keys row and no count too"
  key   esc left j
  see   "ROOMS" in bold
  key   m
  see   "Mute #ops" above "1  For 1 hour"
  see   "1  For 1 hour" above "4  Until I unmute"
  see   "4  Until I unmute" above "1–4 or j/k Enter · Esc"
  see-not "of 4"
  key   esc esc

check "the / popup has its position in the bottom border"
  see   "INSERT" in bold
  type  "/"
  see   "Esc close" above "▶ /keys"
  see   "▶ /keys" above "1–8 of"

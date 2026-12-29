# fix-menu-choice-four-rows: at 4 rows the menus and the completion popup
# have a short form with a choice in it; at full height nothing changed.
# The first three checks are at the runner's 100x30, where the pause menu,
# a room's menu and the / popup have their full form; the last two are at
# 44 columns and 4 rows.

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
  see   "WRITE" in bold
  type  "/"
  see   "Esc close" above "▶ /keys"
  see   "▶ /keys" above "1–8 of"

check "at 4 rows the / popup shows one command and its position"
  size  44x4
  see   "─ 1 of" above "▶ /keys"
  see   "▶ /keys" above "› /"
  key   down down down
  see   "─ 4 of" above "▶ /mute"
  key   enter
  see   "› /mute"
  see-not "─ commands"

check "at 4 rows the pause menu shows two choices, and j reaches the last"
  key   esc
  see   "MESSAGES" in bold
  key   f2 p
  see   "─ Pause notifications " above "1  For 1 hour"
  see   "1–2 of 4 ─" above "1  For 1 hour"
  see   "2  For 8 hours"
  key   j j j
  see   "─ Pause notifications " above "4  Until I resume"
  see   "3–4 of 4 ─" above "4  Until I resume"
  key   esc
  see-not "Pause notifications"

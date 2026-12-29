# M4.1a1 (PR #738): the keys that need no new screen, and the modes'
# new names. aprond has a #General room of its own; the sidebar lists
# rooms alphabetically: #design, #General, #ops. #design is the room
# shown at the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "ops one"

check "the badge says WRITE and the hint names the messages and Ctrl+O"
  start
  see   "welcome to #design"
  see   "WRITE"
  see   "Esc messages · Ctrl+O rooms"
  see-not "INSERT"

check "Ctrl+O opens the room switcher"
  key   ctrl+o
  see   "SWITCH"
  see   "Enter go · Esc close"
  key   esc
  see   "WRITE"

check "n goes to the unread room, in the messages"
  post  bob ops "ops two"
  row   "#ops" has "●"
  key   esc
  see   "MESSAGES"
  see   "Enter actions · i write · ? help"
  see-not "SELECT"
  key   n
  see   "ops two"
  see   "MESSAGES"

check "Down on the newest message goes back to WRITE"
  key   G
  key   down
  see   "WRITE"

check "Alt+Up changes the room, and Alt+Down goes back"
  key   alt+up
  see   "#General"
  see-not "ops two"
  key   alt+down
  see   "ops two"

check "Ctrl+/ opens the help and closes it"
  key   ctrl+/
  see   "HELP"
  see   "F1, Ctrl+/"
  key   ctrl+/
  see-not "HELP"
  see   "WRITE"

check "/prefs opens the Preferences"
  type  "/prefs"
  key   enter
  see   "PREFS"
  key   esc
  see   "WRITE"

# M4.1a2 (PR #742): `/` on a message or in the room list opens a line
# for one command over the draft, which comes back afterwards. aprond has
# a #General room of its own; the sidebar lists rooms alphabetically:
# #design, #General, #ops. #design is the room shown at the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "ops one"

check "the hint names / only while the input is empty"
  start
  see   "welcome to #design"
  see   "Esc messages · Ctrl+O rooms · / commands"
  type  "half a thought"
  see   "› half a thought"
  see-not "/ commands"

check "/ on a message opens the line and its list, naming the room"
  key   esc
  see   "MESSAGES"
  type  "/"
  see   "command in #design (Esc cancels)"
  see   "COMMANDS"
  see   "▶ /keys"
  see   "↑↓ move · Enter run · Esc close"
  see-not "half a thought"

check "Esc brings the draft back, in the messages"
  key   esc
  see   "MESSAGES"
  see   "› half a thought"
  see-not "Esc cancels"

check "/mouse runs with one Enter and the draft stays"
  type  "/mou"
  see   "▶ /mouse"
  key   enter
  see   "mouse off"
  see   "MESSAGES"
  see   "› half a thought"
  # A second passes here: Enter does nothing for half a second after a
  # command ran.
  see-not "› /mou"

check "a command takes its words in the line"
  type  "/statu"
  see   "▶ /status"
  see   "Enter choose"
  key   enter
  see   "› /status"
  see   "command in #design (Esc cancels)"
  type  "dnd"
  key   enter
  see   "› half a thought"
  see   "dnd"
  see-not "Esc cancels"

check "from another row of the room list it acts on the room in view"
  key   left
  see   "ROOMS"
  key   down
  key   down
  type  "/"
  see   "command in #design (Esc cancels)"
  type  "unm"
  key   enter
  see   "#design is not muted"
  see   "ROOMS"
  see   "› half a thought"

# M4.1e1 (PR #744): c in the room list copies a link, and /refresh reads a
# room open to read again, against aprond. A public room Ops that bob made
# and you are not in. The sidebar lists rooms alphabetically: #design,
# #General. #design is the room shown at the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  Ops    by bob say "hi from ops"

check "c in the room list copies a link, to a room and to the server"
  start
  see   "welcome to #design"
  key   esc
  key   left
  see   "ROOMS"
  type  "c"
  see   "copied a link to #design"
  key   g
  type  "c"
  see   "copied a link to"
  see   "ROOMS"
  key   esc

check "c on a message still copies its text"
  key   esc
  see   "MESSAGES"
  type  "c"
  see   "copied — "
  see-not "copied a link"
  key   esc

check "/refresh in a joined room is refused and stays typed"
  type  "/refresh"
  key   enter
  see   "only in a room not joined" in yellow
  see   "› /refresh"
  key   ctrl+u

check "/refresh reads a room open to read and says there is nothing new"
  key   ctrl+k
  see   "not joined"
  type  "ops"
  key   enter
  see   "hi from ops"
  see   "not joined: new messages don't show"
  type  "/refresh"
  key   enter
  see   "nothing new"
  see-not "› /refresh"

check "a message bob posts shows after /refresh"
  post  bob Ops "ops moved on"
  see-not "ops moved on"
  type  "/refresh"
  key   enter
  see   "ops moved on"

check "from another row of the room list it reads the room in view"
  type  "half a thought"
  key   esc
  key   left
  see   "ROOMS"
  key   g
  post  bob Ops "ops again"
  type  "/"
  see   "command in #Ops (Esc cancels)"
  type  "refresh"
  key   enter
  see   "ops again"
  see   "› half a thought"

check "the help lists /refresh"
  key   esc
  key   f1
  type  "/"
  type  "refresh"
  key   enter
  see   "Read a room you have not joined again"

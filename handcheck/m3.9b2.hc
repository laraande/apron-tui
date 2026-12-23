# M3.9b2: your own typing. Two apron-tui, two guests in one room: pane 2
# shows that pane 1 is typing, and no longer after a send, a clear, a room
# switch or a / put in front. aprond drops a typing silently, so each
# see-not of it follows a see that showed it. A sign also runs out after
# 8 s; that a stop was sent, and when, is the integration test's to show.
# The server's title is short so that the guest's status bar has room.

server --title "H"
me    guest
user  ada guest Ada
room  ops by ada say "welcome to #ops"

check "both join the room"
  start
  see     "#General"
  type    "/join ops"
  key     enter
  see     "welcome to #ops"
  start on 2
  see     "#General" on 2
  type    "/join ops" on 2
  key     enter on 2
  see     "welcome to #ops" on 2

check "a send ends the typing that pane 2 shows"
  type    "hello there"
  see     "typing…" on 2
  key     enter
  see     "hello there" on 2
  see-not "typing…" on 2

check "a clear ends it"
  type    "never sent"
  see     "typing…" on 2
  key     ctrl+u
  see-not "typing…" on 2

check "a switch to another room ends it"
  type    "kept for later"
  see     "typing…" on 2
  key     ctrl+k
  type    "general"
  key     enter
  see-not "typing…" on 2

check "a / put in front ends it"
  key     ctrl+k
  type    "ops"
  key     enter
  type    "!"
  see     "typing…" on 2
  key     left left left left left left left left left left left left left left left
  type    "/"
  see-not "typing…" on 2

check "a command written from nothing shows nothing"
  key     right right right right right right right right right right right right right right right right
  key     ctrl+u
  type    "back"
  see     "typing…" on 2
  key     ctrl+u
  see-not "typing…" on 2
  type    "/nick Zed"
  see-not "typing…" on 2
  see     "welcome to #ops" on 2

# M3.1d3: /join from the input, against aprond. A public room Ops that
# bob made and you are not in: /join finds it by asking the server for
# the rooms you have not joined, joins it through the outbox, and the row
# comes with the server's room_update joined; since M3.1d4 the room it
# joined opens (m3.1d4.hc). Each check is a checkbox of the PR's "Try it
# by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"

check "/join alone says what it takes and sends nothing"
  start
  see   "#General"
  type  "/join"
  key   enter
  see   "/join takes a room name" in yellow
  key   ctrl+u

check "/join ops asks for the list, joins, and the room opens"
  type  "/join ops"
  key   enter
  see   "hi from ops"
  see   "#Ops"
  see   "#General"

check "/join Ops again moves to the room you are in"
  key   ctrl+k
  type  "General"
  key   enter
  see-not "hi from ops"
  type  "/join Ops"
  key   enter
  see   "already in #Ops"
  see   "hi from ops"

check "/join no such says no room has the name"
  type  "/join no such"
  key   enter
  see   "no room #no such" in yellow

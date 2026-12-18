# M3.1d3: /join from the input, against aprond. A public room Ops that
# bob made and you are not in: /join finds it by asking the server for
# the rooms you have not joined, joins it through the outbox, and the row
# comes with the server's room_update joined. This slice does not open
# the room it joined (d4). Each check is a checkbox of the PR's "Try it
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

check "/join ops asks for the list, joins, and the row comes"
  type  "/join ops"
  key   enter
  see   "joined #Ops"
  key   ctrl+l
  see   "#Ops"
  see   "#General"

check "/join Ops again moves to the room you are in"
  type  "/join Ops"
  key   enter
  see   "already in #Ops"
  see   "hi from ops"

check "/join no such says no room has the name"
  type  "/join no such"
  key   enter
  see   "no room #no such" in yellow

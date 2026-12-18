# M3.1d4: /join opens the room it joined, against aprond. A public room
# Ops that bob made and you are not in: /join ops joins it and, once its
# row is in the sidebar, the view moves to it, with no `joined` text. An
# edit of the draft before the row comes can't be driven by hand (aprond
# answers at once): tests only. Each check is a checkbox of the PR's "Try
# it by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"

check "/join ops opens #Ops, showing its message, with no joined text"
  start
  see   "#General"
  type  "/join ops"
  key   enter
  see   "hi from ops"
  see   "#Ops"
  see-not "joined #Ops"
  see-not "joining #Ops"

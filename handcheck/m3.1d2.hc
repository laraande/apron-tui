# M3.1d2: /leave from the input, against aprond. It leaves the room in
# view through the outbox; the row goes with the server's room_update
# left, and the view moves to the first row. Each check is a checkbox of
# the PR's "Try it by hand".
#
# Not here (the runner makes public rooms only): a private room asks
# `leave 🔒 ada, bob? you can only come back if a member adds you y/N`;
# the PR's checkboxes make one on the aprond web client, `n` sends
# nothing, `y` leaves.

me    email me@hc.test
user  bob guest Bob
room  Ops by bob with me say "hi from ops"

check "/leave with a word after it warns and sends nothing"
  start
  see   "#General"
  key   ctrl+k
  type  "Ops"
  key   enter
  see   "hi from ops"
  type  "/leave x"
  key   enter
  see   "/leave takes nothing after it" in yellow
  key   ctrl+u

check "/leave leaves the room, the bar says so, and the row goes"
  type  "/leave"
  key   enter
  see   "left #Ops"
  # The view is on the first row now: Ops's message is gone from the
  # pane. A key ends the notice, whose text names #Ops too; then the
  # sidebar row is gone.
  see-not "hi from ops"
  key   ctrl+l
  see   "#General"
  see-not "#Ops"

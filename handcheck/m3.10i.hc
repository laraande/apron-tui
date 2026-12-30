# M3.10i: Enter in the switcher opens a room to read, against aprond. A
# public room Ops that bob made and you are not in: it opens with its
# message and the line above the input, /leave is refused and stays
# typed (a post joins since M3.10k1: m3.10k1.hc), /refresh reads it again, /join
# with no name joins it, and a post then goes. Each check is a checkbox
# of the PR's "Try it by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"

check "Enter in the switcher opens the room to read, without joining"
  start
  see   "#General"
  key   ctrl+k
  see   "not joined"
  type  "ops"
  key   enter
  see   "hi from ops"
  see   "not joined: new messages don't show"
  row   "#Ops" lacks "2"

check "/leave is refused and stays typed"
  type  "/leave"
  key   enter
  see   "! not joined, nothing sent · /join first" in yellow
  see   "/leave"
  key   ctrl+u

check "/refresh reads it again and says there is nothing new"
  type  "/refresh"
  key   enter
  see   "nothing new"

check "a message bob posts shows only after /refresh"
  post  bob Ops "ops moved on"
  see-not "ops moved on"
  type  "/refresh"
  key   enter
  see   "ops moved on"

check "/join joins the room in view, and the line goes"
  type  "/join"
  key   enter
  see-not "new messages don't show"
  see   "hi from ops"
  type  "hello ops"
  key   enter
  see   "hello ops"
  see-not "not joined, nothing sent"

check "/join in a room you are in says so"
  type  "/join"
  key   enter
  see   "already in #Ops"

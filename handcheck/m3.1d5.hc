# M3.1d5: the switcher lists the rooms not joined, against aprond. A
# public room Ops that bob made and you are not in: Ctrl+K shows it under
# a dim `not joined` heading with its member count (aprond sends
# `members`, N151), and Enter joins it and opens it, with its message.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"

check "Ctrl+K shows the room not joined, with its count"
  start
  see   "#General"
  key   ctrl+k
  see   "not joined"
  see   "#Ops"
  see   "1 member"
  see-not "1 members"

check "Enter on it joins it and opens it"
  type  "ops"
  key   enter
  see   "hi from ops"
  see   "#Ops"
  see-not "not joined"

# M3.10k3: before a write joins a room open to read, apron-tui asks y/N,
# against aprond. Two public rooms bob made and you are not in. `n` sends
# nothing and keeps the draft; `y` joins and sends. The question ignores keys
# for its first 500 ms: the see-not before each answer waits a second.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"
room  Lab by bob say "hi from lab"

check "Enter asks before it joins, and n says nothing sent"
  start
  see   "#General"
  key   ctrl+k
  see   "not joined"
  type  "ops"
  key   enter
  see   "hi from ops"
  see   "posting joins"
  type  "hello ops"
  key   enter
  see   "posting joins #Ops, and its members see it: join and send? y/N"
  see-not "nothing sent"
  key   n
  see   "nothing sent"
  see   "› hello ops"
  see   "new messages don't show"
  see-not "join and send?"

check "Enter, then y posts it once, and the line goes"
  key   enter
  see   "join and send? y/N"
  see-not "could not join"
  key   y
  see-not "› hello ops"
  see   "hello ops"
  see-not "new messages don't show"
  see-not "join and send?"
  # Once: no unsent row and no sent row beside the message.
  see-not "1 unsent"
  see-not "it shows here when the room reloads"

check "a reaction in another room asks, and y sends it"
  key   ctrl+k
  type  "lab"
  key   enter
  see   "hi from lab"
  see   "new messages don't show"
  key   esc
  key   +
  key   1
  see   "reacting joins #Lab, and its members see it: join and react? y/N"
  see-not "nothing sent"
  key   y
  # The reactions row, once aprond's record came.
  see   "[👍 1]"
  see-not "new messages don't show"
  see-not "reaction not sent"

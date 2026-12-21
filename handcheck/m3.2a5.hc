# M3.2a5: /invite and /remove by name, against aprond. aprond gives users
# random IDs, so a person can only be named by the name the client keeps
# for them: carol shares the room lounge with you, and two users called
# Bob share the room twins. #ops is a room you make, where you add and
# remove carol by name, and where the two Bobs need their user_id. Each
# check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  carol guest Carol
user  bob1  guest Bob
user  bob2  guest Bob
room  lounge by carol with me say "carol was here"
room  twins  by bob1 with me bob2 say "two Bobs"

check "/invite @Carol adds her to #ops by her name"
  start
  see   "#General"
  type  "/create ops"
  key   enter
  see   "#ops"
  type  "/invite @Carol"
  key   enter
  see   "add Carol (@"
  # The question ignores keys for its first 500 ms: see-not waits a second.
  see-not "adding Carol"
  key   y
  see   "added Carol (@"
  see-not "no one here is called"

check "/remove @carol, case apart, removes her"
  type  "/remove @carol"
  # The @ popup is open on carol, a member now: Enter would put her user ID
  # in the line. Esc closes it, so the line runs as typed.
  see   "people"
  key   esc
  see-not "people"
  key   enter
  see   "remove Carol (@"
  see-not "removing Carol"
  key   y
  see   "removed Carol (@"

check "two users called Bob name their user_id"
  type  "/invite @Bob"
  key   enter
  see   "@Bob matches 2 people: use the user_id (" in yellow
  see-not "adding Bob to #ops"
  key   ctrl+u

check "someone no one is called says so"
  type  "/invite @Nobody Here"
  key   enter
  see   "no one here is called @Nobody Here" in yellow

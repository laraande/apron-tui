# fix-typed-id-name-question: a person found by a name that is not their
# user ID is asked about before /invite or /remove sends anything, against
# aprond. carol's user ID is u_carol and her name is Carol, so @Carol
# finds her by name. #ops is a room you make. The question ignores keys
# for its first 500 ms, so each answer waits for a see-not, which takes a
# second.

me    email me@hc.test
user  carol guest Carol id u_carol
room  lounge by carol with me say "carol was here"

check "/invite @Carol asks with her ID, and n sends nothing and keeps the line"
  start
  see   "#General"
  type  "/create ops"
  key   enter
  see   "#ops"
  type  "/invite @Carol"
  key   enter
  see   "add Carol (@u_carol) to #ops? y/N"
  see-not "adding Carol"
  key   n
  see   "nothing sent"
  see   "› /invite @Carol"

check "y adds her"
  key   enter
  see   "add Carol (@u_carol) to #ops? y/N"
  see-not "adding Carol"
  key   y
  see   "added Carol (@u_carol) to #ops"

check "/remove @carol asks, and y removes her"
  type  "/remove @carol"
  # The @ popup is open on carol, a member now: Enter would put her user ID
  # in the line. Esc closes it, so the line runs as typed.
  see   "people"
  key   esc
  see-not "people"
  key   enter
  see   "remove Carol (@u_carol) from #ops? y/N"
  see-not "removing Carol"
  key   y
  see   "removed Carol (@u_carol) from #ops"

# M3.2a4: /invite and /remove by user_id, against aprond. aprond gives
# users random IDs, so no line typed here can name another user: this
# scenario covers the synopsis, the ID gate and aprond's own error for an
# unknown user. An add and a remove that succeed are tests with the
# scripted fake server (TestInviteRemoveFakeserver), and a5's scenario
# will show them by name. Each check is a checkbox of the PR's "Try it by
# hand".

me    email me@hc.test

check "/invite and /remove alone give their synopsis and send nothing"
  start
  see   "#General"
  type  "/create ops"
  key   enter
  see   "#ops"
  type  "/invite"
  key   enter
  see   "/invite @user" in yellow
  key   ctrl+u
  type  "/remove @"
  key   enter
  see   "/remove @user" in yellow
  key   ctrl+u

check "an argument with a space in it says no one is called that"
  type  "/invite @Bob Smith"
  key   enter
  see   "no one here is called @Bob Smith" in yellow
  key   ctrl+u

check "/invite of someone aprond does not know ends with its error"
  type  "/invite @nobody"
  key   enter
  see   "could not add nobody to #ops: Unknown user"
  see-not "adding nobody to #ops"

check "/remove of someone aprond does not know ends with its error"
  type  "/remove @nobody"
  key   enter
  see   "could not remove nobody from #ops: Unknown user"

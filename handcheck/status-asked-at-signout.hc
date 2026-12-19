# fix-status-asked-at-signout: a status asked as the session ends has
# no result, and its `asking…` mark ended with the session. The runner
# cannot make the race itself (an ask made after `server restart` meets a
# connection that is not live and is answered "not connected"), so this
# is the sign-out path the fix's code runs on: the status is set, aprond
# restarts and refuses the stored token, and the heading carries no
# `asking…`. It guards that path against regressions and passes without
# the fix too; the unit tests are the fix's evidence. After the sign-out
# the sidebar lists no rooms, so neither `s` nor `/status` reaches the
# server: the "not connected" answer is checked by the unit tests.

me    email me@hc.test

check "s 2 sets Do not disturb on the heading"
  start
  see   "#General"
  key   esc left
  see   "ROOMS" in bold
  key   k
  key   s 2
  see   "· dnd"
  see-not "asking"

check "server restart signs the account out; no asking on the heading"
  server restart
  see   "signed out"
  see   "Hand check is signed out"
  see-not "asking…"

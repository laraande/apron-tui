# fix-quiet-after-new-sign-in: a pause and a dnd that the server no longer
# has are gone once you sign in to it again from inside the UI. aprond
# restarts with nothing in it and refuses the stored token, so the account
# is signed out; the sign-in is then as a new guest, another user, of whom
# the server says no pause. aprond sends a status at each sign-in, which
# replaces the old dnd even without the fix: only see-not "paused" fails
# without it.

me    email me@hc.test
room  "ops" by me

check "a pause and Do not disturb show in the status bar and on the heading"
  start
  see   "#ops"
  key   esc left
  see   "ROOMS" in bold
  key   k
  key   s 2
  see   "· dnd"
  key   ,
  see   "Preferences"
  key   p
  see   "4  Until I resume"
  key   4
  key   esc
  see   "paused"

check "server restart signs the account out"
  server restart
  see   "signed out"

check "after a sign-in as a guest nothing says paused or dnd"
  key   i enter
  see   "Sign in with:"
  type  "g"
  see   "[y/N]"
  type  "y\n"
  see   "signed in as"
  see   "#General"
  see-not "paused"
  see-not "dnd"

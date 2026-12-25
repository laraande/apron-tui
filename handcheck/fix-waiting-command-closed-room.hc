# fix-waiting-command-closed-room: a /help typed in a room open to read
# leaves nothing in the room you go to next: no row and no line, and
# nothing unsent. aprond answers at once, so the wait itself (no row in
# the other room until the answer) can't be shown against it: it is pinned
# by internal/ui/waitingcommand_test.go.

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"

check "a /help from a room open to read leaves no row in the next room"
  start
  see   "#General"
  type  "hi from general"
  key   enter
  see   "hi from general"
  key   ctrl+k
  see   "not joined"
  type  "ops"
  key   enter
  see   "hi from ops"
  type  "/help"
  key   enter
  see   "list the commands you can use here"
  key   esc
  key   1
  see   "hi from general"
  see-not "hi from ops"
  see-not "› /help"
  see-not "sending…"
  see-not "unsent"

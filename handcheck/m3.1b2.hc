# M3.1b2: a line that starts with one / goes to the server as a command
# (aprond has /help and /kick, and answers with ~private notices). The
# row of a waiting command, the echo that replaces it, the error on the
# echo, // as a message, and the local /keys line after /help.
#
# Not here (the scenario language cannot drop the connection): a command
# typed while disconnected waits with its row and runs on reconnect; the
# PR's checkboxes say so. A command's line breaks (N144) are by hand too:
# `/help`, Alt+Enter or Ctrl+J, `x`, Enter, where the terminal tells
# them from Return.

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"

check "/help is sent, then its echo and the answer, and the /keys line under them"
  start
  see   "welcome to #design"
  type  "/help"
  key   enter
  see   "› /help"
  see   "list the commands you can use here"
  see   "› /help" above "list the commands you can use here"
  see   "apron-tui keys: /keys (or Esc, then ?)"
  see   "› /help" above "apron-tui keys: /keys (or Esc, then ?)"
  see-not "waiting for the message above"

check "/kick bob, which mentions no one without the @, shows aprond's usage on the echo, and the line comes back"
  type  "/kick bob"
  key   enter
  see   "› /kick bob — "
  see   "Usage: /kick" in yellow
  see-not "failed"
  type  " x"
  see   "› /kick bob x"

check "/nosuch shows aprond's error"
  key   ctrl+u
  type  "/nosuch"
  key   enter
  see   "› /nosuch — Unknown command /nosuch; try /help"

check "//help sends a message, with no echo"
  key   ctrl+u
  type  "//help me"
  key   enter
  see   "/help me" above "─"
  see-not "› /help me"

check "/keys opens the help, and Esc closes it"
  type  "/keys"
  key   enter
  see   "Go to a room, or read it"
  key   esc
  see   "INSERT"

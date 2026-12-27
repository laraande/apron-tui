# M3.1b4: the command log. A command that ended is one entry in the
# server's log (F3), naming its room and how it ended, with the ~private
# notice that came while it was written under it. aprond's /help answers
# with a notice before its result, in the command's room; /kick bob
# answers with a usage error, since without the @ it mentions no one
# (after /kick @bob, Enter puts his ID, @guest_1, in its place; a kick
# by ID is in handcheck/m3.3a1.hc).

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"

check "/help's answer shows under its line in the log, with the count of the rest"
  start
  see   "welcome to #design"
  type  "/help"
  key   enter
  see   "list the commands you can use here"
  key   f3
  see   "› /help"
  see   "more lines in #design"
  see   "› /help" above "more lines in #design"
  key   esc

check "/kick bob adds aprond's usage after the dash, in the log"
  type  "/kick bob"
  key   enter
  see   "› /kick bob — "
  key   f3
  see   "#design › /kick bob — "
  see   "Usage: /kick" in yellow
  key   esc

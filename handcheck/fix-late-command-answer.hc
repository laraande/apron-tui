# fix-late-command-answer: a command that was answered leaves no hold on
# its room, so the next command's answer still goes under its line in the
# server's log (F4, C10). No x or e is pressed, so no hold is set here:
# the tests pin when one is set and ends. /help twice in #design, each
# with the count of the lines of aprond's ~private answer under it;
# /nosuch between them tells the second entry from the first. The late
# answer itself needs a server that answers after 30 s, which aprond
# can't give: the tests pin it.

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"

check "the first /help's answer shows under its line in the log"
  start
  see   "welcome to #design"
  type  "/help"
  key   enter
  see   "list the commands you can use here"
  key   f3
  see   "#design › /help" above "more lines in #design"
  key   esc

check "after an answered command, the next /help's answer does too"
  type  "/nosuch"
  key   enter
  see   "› /nosuch — "
  key   ctrl+u
  type  "/help"
  key   enter
  key   f3
  see   "#design › /nosuch — " above "#design › /help"
  see   "#design › /nosuch — " above "more lines in #design"
  key   esc

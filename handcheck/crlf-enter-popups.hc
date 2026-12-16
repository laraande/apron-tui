# fix-crlf-enter-switcher-popup: Return sent as \r\n in the Ctrl+K
# switcher or the Ctrl+R history popup chooses once; the \n is the same
# press, not a line break in the input. The type step writes its text in
# one write, as a terminal that sends Return as \r\n does.
# aprond has a #General room of its own, current at the start.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "Ctrl+K, a room's name and \\r\\n: no empty line in the new room's input"
  start
  see   "#General"
  key   ctrl+k
  type  "ops\r\n"
  see   "welcome to #ops"
  type  "word"
  see   "› word"
  see-not "  word"

check "Ctrl+R and \\r\\n: the recalled text has no line break after it"
  key   ctrl+u
  type  "lunch?\r"
  key   ctrl+r
  type  "\r\n"
  type  "again"
  see   "› lunch?again"

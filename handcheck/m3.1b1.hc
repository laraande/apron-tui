# M3.1b1: a local command is one line. A draft that starts with one and
# has a line break inside is refused; a break at the end does not count.
# Ctrl+J makes a line break only where the terminal tells it from Enter
# (keyboard enhancements: rex, Ghostty); elsewhere a \n on a one-line
# command runs it, as Enter does (DESIGN §8.3).

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"

check "a command with a line break inside says it takes one line"
  start
  see   "welcome to #design"
  type  "/read"
  key   ctrl+j
  type  "all"
  key   enter
  see   "/read takes one line"
  see   "› /read" above "  all"

check "a line break and spaces at the end do not count"
  key   ctrl+u backspace ctrl+u
  type  "/mouse"
  key   ctrl+j
  type  "  "
  key   enter
  see   "mouse off"
  see-not "takes one line"

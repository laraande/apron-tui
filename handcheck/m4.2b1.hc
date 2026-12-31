# M4.2b1: a paste that is only the path of a file attaches it to the message
# being written. A picture attaches at once and Backspace takes it off; Enter
# sends it with its text; any other file asks, and n leaves the path,
# which Enter does not send as a command.
#
# The files are made and removed from vi, the draft's editor (as in
# fix-upload-large-state-folder.hc: run it from a shell that sets neither
# $VISUAL nor $EDITOR), under /tmp, since the run's own folders are refused.
# The picture is a PNG of one pixel. A typed line break with text after it is
# a paste (the burst rule).

me email me@hc.test

check "the files are made"
  start
  see   "#General"
  key   ctrl+g
  see-not "#General"
  type  ":!echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > /tmp/hc-m42b1.png && echo note > /tmp/hc-m42b1.txt && echo ma''de\r"
  see   "made"
  type  "\r"
  type  ":q!\r"
  see   "#General"

check "a pasted picture's path shows the row, and Backspace takes it off"
  type  "\n/tmp/hc-m42b1.png"
  see   "Backspace takes it off"
  see   "hc-m42b1.png ("
  key   backspace
  see   "hc-m42b1.png taken off"
  see-not "Backspace takes it off"

check "Enter sends it with its text, and the card shows"
  type  "\n/tmp/hc-m42b1.png"
  see   "Backspace takes it off"
  type  "hc caption"
  key   enter
  see-not "Backspace takes it off"
  see   "hc caption" above "hc-m42b1.png"

check "a text file asks, and n leaves its path in the input"
  type  "\n/tmp/hc-m42b1.txt"
  see   "attach hc-m42b1.txt ("
  see   "y/N"
  # The question ignores keys for its first half second.
  see-not "was not attached"
  key   n
  see-not "y/N"
  see   "/tmp/hc-m42b1.txt"
  # The paste above began with a line break, which would make Enter send a
  # plain message: take it away, so the line starts with the path's "/".
  key   ctrl+a
  key   backspace
  # Enter does not send the path as a command: it stays.
  key   enter
  see   "looks like a path"
  see   "/tmp/hc-m42b1.txt"

check "the files are removed"
  key   ctrl+g
  see-not "#General"
  type  ":!rm -f /tmp/hc-m42b1.png /tmp/hc-m42b1.txt && echo go''ne\r"
  see   "gone"
  type  "\r"
  type  ":q!\r"
  see   "#General"

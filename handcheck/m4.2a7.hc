# M4.2a7 (PR #778): a file that could not be written leaves a red row that
# says why, until d. The server takes 1 MB a file and /bin/bash is over it,
# so the server refuses the write after the message is posted.

server --upload.max-mb 1
me email me@hc.test

check "the red row says why, and the status bar does not"
  start
  see   "#General"
  type  "/upload /bin/bash the shell"
  key   enter
  see   "to #General? y/N"
  # An early y is ignored; this waits a second.
  see-not "was not sent"
  key   y
  see   "the shell" above "was not sent: the server says 413"
  see   "1 failed"
  # The status bar's line, which holds the count.
  row   "1 failed" lacks "was not sent"
  see-not "uploading"

check "Enter opens its menu"
  key   esc
  key   enter
  see   "your upload"
  see   "Discard"
  key   esc
  see-not "your upload"

check "d takes the row and the count, and the message stays"
  key   d
  see   "discarded"
  see-not "was not sent"
  see-not "1 failed"
  see   "the shell"

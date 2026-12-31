# M4.2a8 (PR #790): a message that a file's write left with no text and no
# file is deleted by itself, and its red row stays under it; one with a
# caption stays. The server takes 1 MB a file and /bin/bash is over it, so
# the server refuses the write after the message is posted.

server --upload.max-mb 1
me email me@hc.test

check "without a caption the message is deleted, the red row under it"
  start
  see   "#General"
  type  "/upload /bin/bash"
  key   enter
  see   "to #General? y/N"
  # An early y is ignored; this waits a second.
  see-not "was not sent"
  key   y
  see   "message deleted" above "was not sent: the server says 413"
  see   "1 failed"
  see-not "deleting"
  see-not "unsent"

check "d takes the row, and the deleted message stays"
  key   esc
  key   d
  see   "discarded"
  see-not "was not sent"
  see-not "1 failed"
  see   "message deleted"
  key   esc

check "with a caption the caption stays"
  type  "/upload /bin/bash the shell"
  key   enter
  see   "to #General? y/N"
  see-not "was not sent"
  key   y
  see   "the shell" above "was not sent: the server says 413"
  see   "1 failed"
  see-not "deleting"
  see   "the shell"

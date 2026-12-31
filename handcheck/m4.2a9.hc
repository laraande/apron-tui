# M4.2a9 (PR #792): `Try again` in a failed upload's red row opens the file
# anew, asks, and posts it as a new message without the caption. The server
# takes 1 MB a file and /bin/bash is over it, so the server refuses each
# write after the message is posted.

server --upload.max-mb 1
me email me@hc.test

check "the upload fails, with a red row"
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

check "Try again asks as /upload does, and n keeps the row"
  key   esc
  key   enter
  see   "your upload"
  see   "Try again" above "Discard"
  key   enter
  see   "send bash ("
  see   "to #General? y/N"
  see-not "sending bash again"
  key   n
  see   "nothing sent"
  see   "was not sent: the server says 413"
  see   "1 failed"

check "at the y a second message without the caption is posted and refused"
  key   enter
  see   "Try again"
  key   enter
  see   "to #General? y/N"
  see-not "sending bash again"
  key   y
  # The new message has no text, so it is deleted by itself; its red row is
  # under it, and the first one's is gone.
  see   "message deleted" above "was not sent: the server says 413"
  see   "the shell" above "message deleted"
  see   "1 failed"
  see-not "2 failed"

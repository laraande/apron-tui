# M4.2b5: several paths in one paste attach several files, a second paste adds
# to them, Enter sends them in one message, and with more than three a line
# counts the rest and Enter asks. The server takes 1 MB a file, so two files
# over it are refused after the message is posted and leave two red rows.
#
# The files are made and removed from vi, the draft's editor (as in
# m4.2b1.hc: run it from a shell that sets neither $VISUAL nor $EDITOR),
# under /tmp, since the run's own folders are refused. The pictures are PNGs
# of one pixel. A typed line break with text after it is a paste (the burst
# rule).

server --upload.max-mb 1
me email me@hc.test

check "the files are made"
  start
  see   "#General"
  key   ctrl+g
  see-not "#General"
  type  ":!echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > /tmp/hc-m42b5-1.png\r"
  see   "Press ENTER"
  type  "\r"
  type  ":!cd /tmp && cp hc-m42b5-1.png hc-m42b5-2.png && cp hc-m42b5-1.png hc-m42b5-3.png && cp hc-m42b5-1.png hc-m42b5-4.png && echo ma''de\r"
  see   "made"
  type  "\r"
  type  ":!head -c 1100000 /dev/zero > /tmp/hc-m42b5-x.bin && cp /tmp/hc-m42b5-x.bin /tmp/hc-m42b5-y.bin && echo bi''g\r"
  see   "big"
  type  "\r"
  type  ":q!\r"
  see   "#General"

check "two pictures in one paste and a third in a second show three rows"
  type  "\n/tmp/hc-m42b5-1.png /tmp/hc-m42b5-2.png"
  see   "hc-m42b5-2.png ("
  type  "\n/tmp/hc-m42b5-3.png"
  see   "hc-m42b5-1.png (" above "hc-m42b5-2.png ("
  see   "hc-m42b5-2.png (" above "hc-m42b5-3.png ("
  see   "takes it off"

check "Backspace takes the third, and Enter sends two in one message"
  key   backspace
  see   "hc-m42b5-3.png taken off"
  # Enter does nothing for a second after the editor ends (the files check
  # ran vi); this waits that long.
  see-not "was not sent"
  type  "two shots"
  see   "› two shots"
  key   enter
  see-not "takes it off"
  see   "two shots" above "hc-m42b5-1.png"
  see   "hc-m42b5-1.png" above "hc-m42b5-2.png"

check "a fourth file brings the line, and Enter asks"
  type  "\n/tmp/hc-m42b5-1.png /tmp/hc-m42b5-2.png /tmp/hc-m42b5-3.png"
  see   "takes it off"
  type  "\n/tmp/hc-m42b5-4.png"
  see   "1 more file, "
  key   enter
  see   "send 4 files ("
  see   "y/N"
  # The question ignores keys for its first half second.
  see-not "nothing sent"
  key   n
  see   "nothing sent"
  see   "1 more file, "

check "the four are taken off"
  # A Backspace right after another is a held key, which takes nothing off:
  # each see-not waits a moment.
  see-not "was not sent"
  key   backspace
  see   "hc-m42b5-4.png taken off"
  see-not "was not sent"
  key   backspace
  see   "hc-m42b5-3.png taken off"
  see-not "was not sent"
  key   backspace
  see   "hc-m42b5-2.png taken off"
  see-not "was not sent"
  key   backspace
  see   "hc-m42b5-1.png taken off"
  see-not "takes it off"

check "two files the server refuses leave two red rows, and d takes one"
  type  "\n/tmp/hc-m42b5-x.bin /tmp/hc-m42b5-y.bin"
  see   "attach hc-m42b5-x.bin, hc-m42b5-y.bin ("
  see   "y/N"
  see-not "was not attached"
  key   y
  see   "takes it off"
  type  "two big"
  key   enter
  see   "2 failed"
  see   "was not sent: the server says 413"
  key   esc
  # d waits a second after the selection comes to a row by itself.
  see-not "discarded"
  key   d
  see   "discarded"
  see   "1 failed"

check "the files are removed"
  key   esc
  key   ctrl+g
  see-not "#General"
  type  ":!rm -f /tmp/hc-m42b5-* && echo go''ne\r"
  see   "gone"
  type  "\r"
  type  ":q!\r"
  see   "#General"

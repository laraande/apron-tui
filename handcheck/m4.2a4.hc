# M4.2a4 (PR #766): /upload <path> [caption] asks in the status bar and
# sends the file. /etc/shells is on every machine this runs on; on a Mac
# /etc is a symlink, so the question also names the real file.

me email me@hc.test

check "the question, and a no that keeps the line"
  start
  see   "#General"
  type  "/upload /etc/shells the shells"
  key   enter
  see   "send shells ("
  see   "to #General? y/N"
  # The question ignores keys for its first half second (B13).
  see-not "nothing sent"
  key   n
  see   "nothing sent"
  see   "/upload /etc/shells the shells"

check "a yes sends the message with its caption and card"
  key   enter
  see   "to #General? y/N"
  see-not "uploading"
  key   y
  see   "the shells" above "▤ shells"
  see-not "uploading"
  see-not "was not sent"
  key   esc
  see   "o: link"
  key   i

check "what is not a regular file is refused, and the line stays"
  type  "/upload /dev/null"
  key   enter
  see   "/dev/null is not a regular file"
  see-not "y/N"
  see   "/upload /dev/null"
  key   ctrl+u

check "without a caption the card alone shows"
  # Another file, so that its card is not the first message's; it too is on
  # every machine this runs on.
  type  "/upload /etc/profile"
  key   enter
  see   "send profile ("
  see   "to #General? y/N"
  see-not "uploading"
  key   y
  see-not "y/N"
  see   "▤ shells" above "▤ profile"
  see-not "uploading"
  # The path typed is not drawn as the message's text.
  see-not "/etc/profile"
  see-not "was not sent"

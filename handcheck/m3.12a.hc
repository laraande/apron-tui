# M3.12a (PR #672): a shared file is drawn as a card, against aprond. You
# made #design; bob shares a file that is still uploading, then a video.
# The video's card names its type and `o: link`; the pending one says
# `uploading…`. `o` on the video lists its address. A file's description
# can't come from aprond (it drops it), so the tests and goldens cover it.
#
# It NEVER PRESSES ENTER in the view: that would open a page in a browser
# on the Mac that runs it.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
share bob   design late.bin pending
share bob   design demo.mp4 type video/mp4

check "each shared file is a card"
  start
  see   "▤ demo.mp4 · video/mp4  o: link"
  see   "▤ late.bin  uploading…"
  see   "▤ late.bin" above "▤ demo.mp4"
  see-not "[upload:"

check "o lists the finished file"
  key   esc
  key   o
  see   "VIEW"
  see   "demo.mp4"
  see   "/files/"
  see-not "late.bin"

check "q closes the view"
  key   q
  see   "MESSAGES"
  see   "▤ demo.mp4 · video/mp4  o: link"

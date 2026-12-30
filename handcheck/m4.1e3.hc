# M4.1e3 (PR #759): `v` shows a picture nothing had opened, and the menu's
# `Read as plain text` shows the text, against aprond, with half-blocks
# (`▀`), which a report can show. You made #design; bob shares a picture:
# red and green above, blue and yellow below.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
share bob   design photo.png picture

check "v on a picture nobody opened shows it"
  start half-blocks
  see   "▤ photo.png  p: preview · o: link"
  key   esc
  key   v
  see   "▀▀▀▀" in red
  see   "▀▀▀▀" in green
  see   "· photo.png"
  see   "p text · q close"

check "q leaves the card at p: preview"
  key   q
  see   "▤ photo.png  p: preview · o: link"
  see-not "▀▀▀▀"

check "the menu's Read as plain text shows the text"
  key   enter
  see   "▶ View picture"
  key   down down down down down down down down down down down down
  key   up up
  see   "▶ Read as plain text"
  key   enter
  see   "p picture · q close"
  see   "▤ photo.png"
  see-not "▀▀▀▀"
  key   q

check "the letters that went do nothing on the message"
  type  "LMRxSm"
  see   "MESSAGES"
  see-not "Move to"
  see-not "copied a link"
  see-not "REPLY"

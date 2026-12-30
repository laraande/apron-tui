# M3.12e1: `v` shows the picture over the whole screen, after `p` or not
# (M4.1e3), against aprond, with half-blocks (`▀`), which a report can show. You made
# #design; bob shares a picture: red and green above, blue and yellow
# below.
#
# The kitty graphics rex draws without `half-blocks` can't be in a report:
# try those by hand (`p`, `v`, resize the window, `q`, quit).

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
share bob   design photo.png picture

check "v on a message with no preview open shows the picture"
  start half-blocks
  see   "▤ photo.png  p: preview · o: link"
  key   esc
  key   v
  see   "▀▀▀▀" in red
  see   "p text · q close"
  key   q
  see   "▤ photo.png  p: preview · o: link"
  see-not "▀▀▀▀"

check "after p, v shows the picture over the sidebar and the input"
  key   p
  see   "▀▀▀▀" in red
  key   v
  see   "▀▀▀▀" in red
  see   "▀▀▀▀" in green
  see   "Bob  Today"
  see   "· photo.png"
  see   "p text · q close"
  see-not "▤ photo.png"

check "p shows the text, and p the picture again"
  key   p
  see   "p picture · q close"
  see   "▤ photo.png"
  see-not "▀▀▀▀"
  key   p
  see   "▀▀▀▀" in red
  see   "p text · q close"

check "q leaves the small preview in the room"
  key   q
  see   "▤ photo.png  p: close · o: link"
  see   "▀▀▀▀" in red

# M3.12e2: the view's picture and its sizes, against aprond, with
# half-blocks. The runner's picture has 320 by 192 pixels and fits the
# screen, so it has one size: no Enter and nothing to move. The sizes of a
# large picture, the keys and the trackpad that move over it are by hand in
# rex.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
share bob   design photo.png picture

check "v after p shows a picture that fits at its actual size"
  start half-blocks
  see   "▤ photo.png  p: preview · o: link"
  key   esc
  key   p
  see   "▀▀▀▀" in red
  key   v
  see   "actual size"
  see   "p text · q close"
  see-not "Enter"
  see-not "move"

check "Enter and j change nothing"
  key   enter
  key   j
  see   "actual size"
  see   "▀▀▀▀" in red
  see   "p text · q close"
  see-not "Enter"
  see-not "% down"

check "q leaves the small preview in the room"
  key   q
  see   "▤ photo.png  p: close · o: link"

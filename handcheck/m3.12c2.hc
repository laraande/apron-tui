# M3.12c2 (PR #694): `p` draws a shared picture under its card, against
# aprond, with half-blocks (`▀`), which a report can show. You made
# #design; bob shares a text file named as a picture, then a real picture:
# red and green above, blue and yellow below.
#
# The kitty graphics rex draws without `half-blocks` can't be in a report:
# try those by hand (`p` on the picture, then scroll, open help, `p`,
# quit).

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
share bob   design demo.png type image/png
share bob   design photo.png picture

check "the cards name p, and nothing is drawn yet"
  start half-blocks
  see   "▤ photo.png  p: preview · o: link"
  see   "▤ demo.png  p: preview · o: link"
  see-not "▀▀▀▀"

check "p draws the picture under its card"
  key   esc
  key   p
  see   "▀▀▀▀" in red
  see   "▀▀▀▀" in green
  see   "▤ photo.png  p: close · o: link"
  see   "Enter actions"

check "help stands over it whole"
  type  "?"
  see   "Ctrl+K"
  type  "/previews"
  see   "Show or close image previews"

check "p closes it"
  key   esc esc
  see   "▀▀▀▀" in red
  key   p
  see-not "▀▀▀▀"
  see   "▤ photo.png  p: preview · o: link"

check "a text file named as a picture can't be read"
  key   k
  key   p
  see   "no preview: not a picture I can read"
  see   "p: try again"

# M4.3b (PR #803): auto_pictures = "show", against aprond, with half-blocks
# (`▀`), which a report can show. You made #design; bob shares a text file
# named as a picture, then a real picture.
#
# It counts on vi, apron-tui's default when $VISUAL and $EDITOR are unset
# (the runner can't set them, as in editor-gets-terminal.hc), and on a
# config folder with no config.toml, so that e creates the starter file and
# the scenario adds a line at its end.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
share bob   design demo.png type image/png
share bob   design photo.png picture

check "with no config.toml the cards name p"
  start half-blocks
  see   "▤ photo.png  p: preview · o: link"
  see-not "▀▀▀▀"

check "show, written in vi from the Preferences, applies"
  key   f2
  see   "PREFS" in bold
  key   e
  see   "# apron-tui settings."
  type  "Goauto_pictures = \"show\""
  key   esc
  type  ":wq\r"
  see   "applied: auto_pictures."
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "auto_pictures  show"

check "back in the room, with no p, the picture is drawn"
  key   esc
  see   "▀▀▀▀" in red
  see   "▤ photo.png  p: close · o: link"
  see   "▤ demo.png  p: try again · o: link"
  see-not "no preview"

check "at 7 rows it is not drawn"
  size  100x7
  see-not "▀▀▀▀"
  see   "▤ photo.png  p: preview · o: link"

check "at 30 rows it is drawn again"
  size  100x30
  see   "▀▀▀▀" in red
  see   "▤ photo.png  p: close · o: link"

check "p closes it"
  key   esc
  key   p
  see-not "▀▀▀▀"
  see   "▤ photo.png  p: preview · o: link"

check "in another room and back it is still closed"
  key   ctrl+n
  see-not "photo.png"
  key   ctrl+p
  see   "▤ photo.png  p: preview · o: link"
  see-not "▀▀▀▀"

check "p draws it"
  key   p
  see   "▀▀▀▀" in red
  see   "▤ photo.png  p: close · o: link"

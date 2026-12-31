# M4.3a (PR #796): auto_pictures = "download", against aprond, with
# half-blocks (`▀`), which a report can show. You made #design; bob shares a
# text file named as a picture, then a real picture. M4.3a2 (PR #799), C15:
# the same with the rule for your own network in, which leaves the chat
# server's own pictures loading; aprond lists no other address.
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

check "the setting, written in vi from the Preferences, applies"
  key   f2
  see   "PREFS" in bold
  key   e
  see   "# apron-tui settings."
  type  "Goauto_pictures = \"download\""
  key   esc
  type  ":wq\r"
  see   "applied: auto_pictures."
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "auto_pictures  download"

check "back in the room, with no p, the pictures were loaded"
  key   esc
  see   "▤ demo.png  p: try again · o: link"
  see   "▤ photo.png  p: preview · o: link"
  see-not "▀▀▀▀"
  see-not "no preview"

check "p draws it at once, and p closes it"
  key   esc
  key   p
  see   "▀▀▀▀" in red
  see   "▤ photo.png  p: close · o: link"
  key   p
  see-not "▀▀▀▀"
  see   "▤ photo.png  p: preview · o: link"

# fix-preferences-r-after-e: r in the Preferences, on the file that e has
# just applied, says when it was applied and what, and keeps the ✓ mark.
# Opened again, the Preferences have no marks, and r says nothing has
# changed.
#
# It counts on vi, apron-tui's default when $VISUAL and $EDITOR are unset
# (the runner can't set them, as in editor-gets-terminal.hc), and on a
# config folder with no config.toml, so that e creates the starter file and
# the scenario adds a line at its end.

me guest

check "e sets auto_pictures in vi, and it is applied"
  start
  key   f2
  see   "PREFS" in bold
  key   e
  see   "# apron-tui settings."
  type  "Goauto_pictures = \"download\""
  key   esc
  type  ":wq\r"
  see   "applied: auto_pictures."

check "r says already applied, not that nothing has changed"
  key     r
  see     "Already applied at"
  see-not "nothing has changed"

check "the mark stays on auto_pictures"
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "✓ auto_pictures  download"

check "opened again, there are no marks, and r says nothing has changed"
  key     esc
  key     f2
  see     "PREFS" in bold
  key     r
  see     "nothing has changed."
  see-not "Already applied"
  key     j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key     j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see     "auto_pictures  download"
  see-not "✓ auto_pictures"

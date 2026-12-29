# M3.9a: idle status. idle_after = "3s", set in the editor, then the
# status bar says idle after it, a key ends it, and no error or notice
# shows. A refused report shows nothing on screen (B8), so that the server
# takes it, and who else sees you idle, is checked by TestIntegrationIdle
# and, by hand, with the web client as another user.
#
# vi is apron-tui's default when $VISUAL and $EDITOR are unset, as in
# editor-gets-terminal.hc: run it from a shell that sets neither. The
# guest's config folder is empty, so e creates the starter file.

me guest

check "idle_after = 3s is set in the editor"
  start
  key   f2
  see   "Preferences"
  key   e
  see   "# apron-tui settings."
  type  "Goidle_after = \"3s\""
  key   esc
  type  ":wq\r"
  see   "Preferences"
  see   "applied: idle_after."
  key   j j j j j j j j j j
  see   "✓ idle_after     3s"
  key   esc
  see   "WRITE"

check "idle after 3 s; a key ends it, with no error or notice"
  see     "idle · not marking read"
  type    "x"
  see-not "idle · not marking read"
  see-not "too many"
  see-not "Too Many"
  see     "idle · not marking read"
  type    "y"
  see-not "idle · not marking read"
  see-not "! "

# fix-editor-ctrl-c-quits: a Ctrl+C typed inside vi (raw: a key, not a
# signal) leaves the editor and apron-tui as they were: vi stays open,
# and after :q! the Preferences are back with apron-tui still up. It
# pins vi's path only; the signal itself is covered by
# TestUIEditorSurvivesSIGINT and the by-hand check (the runner can't set
# $VISUAL). Run it from a shell that sets neither $VISUAL nor $EDITOR.

me guest

check "F2, e, ctrl+c in vi, :q!: back on the Preferences, still up"
  start
  key   f2
  see   "Preferences"
  key   e
  see   "# apron-tui settings."
  key   ctrl+c
  see   "# apron-tui settings."
  type  ":q!\r"
  see-not "# apron-tui settings."
  see   "Preferences"

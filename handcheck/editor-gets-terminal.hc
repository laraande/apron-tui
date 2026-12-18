# fix-editor-gets-terminal: e on the Preferences gives the editor the
# terminal itself, not a pipe: vi starts with no "Input is not from a
# terminal", and leaving it brings the Preferences back with no other key.
#
# vi is apron-tui's default when $VISUAL and $EDITOR are unset. The
# runner can't set them (client-env takes only {config} and {state}
# values), so the pane keeps the shell's: run it from a shell that sets
# neither. With another editor the check fails (vi's :q! doesn't leave
# it); it never passes without vi. The guest's config folder is empty,
# so e creates the starter file, and only the render after the editor
# shows "Created at".

me guest

check "F2, e: vi opens on a terminal, :q! returns to the Preferences"
  start
  key   f2
  see   "Preferences"
  key   e
  see   "# apron-tui settings."
  see-not "Input is not from a terminal"
  type  ":q!\r"
  see-not "# apron-tui settings."
  see   "Created at"
  see   "no setting changed."
  see   "Preferences"

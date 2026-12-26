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
#
# The second check is of fix-ui-events-byte-bound (C14): what bob posts
# while vi has the terminal waits in the relay, and is there on return, in
# order. The runner posts only once vi is up, so all of it waits.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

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

check "what is posted while vi has the terminal is there on return, in order"
  key   esc
  key   ctrl+k
  type  "ops"
  key   enter
  see   "welcome to #ops"
  key   f2
  see   "Preferences"
  key   e
  see   "# apron-tui settings."
  post  bob ops "held one"
  post  bob ops "held two"
  post  bob ops "held three"
  see-not "held three"
  type  ":q!\r"
  see   "Preferences"
  key   esc
  see   "held one" above "held two"
  see   "held two" above "held three"

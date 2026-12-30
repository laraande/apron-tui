# M4.1d2: the draft in your editor. Ctrl+X then Ctrl+E, or Ctrl+G, opens
# the input's text in the editor, and what is saved there comes back into
# the input, not sent.
#
# It counts on vi, apron-tui's default when $VISUAL and $EDITOR are unset
# (the runner can't set them, as in editor-gets-terminal.hc): run it from a
# shell that sets neither. With another editor a check fails; it never
# passes without vi. In vi, A appends at the line's end.

me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me say "welcome to lounge"

check "Ctrl+X says what comes next, and Ctrl+E opens vi on the draft"
  start
  see   "#General"
  key   ctrl+n
  see   "welcome to lounge"
  type  "hello draft"
  see   "› hello draft"
  key   ctrl+x
  see   "Ctrl+X · then Ctrl+E for your editor"
  key   ctrl+e
  see   "hello draft"
  see-not "welcome to lounge"

check "what is saved in vi is in the input, not sent, and Ctrl+Z takes it back"
  type  "A and more"
  key   esc
  type  ":wq\r"
  see   "welcome to lounge"
  see   "› hello draft and more"
  key   ctrl+z
  see-not "and more"
  see   "› hello draft"

check "leaving vi with :q! leaves the draft"
  key   ctrl+g
  see-not "welcome to lounge"
  type  "A dropped"
  key   esc
  type  ":q!\r"
  see   "welcome to lounge"
  see   "› hello draft"
  see-not "dropped"

check "Ctrl+G in an edit brings the saved text back into the edit"
  key   ctrl+u
  post  me lounge "edit me"
  see   "edit me"
  key   up
  key   e
  see   "EDIT"
  see   "› edit me"
  key   ctrl+g
  see-not "welcome to lounge"
  type  "A now"
  key   esc
  type  ":wq\r"
  see   "› edit me now"
  see   "EDIT"

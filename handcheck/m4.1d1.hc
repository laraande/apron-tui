# M4.1d1: undo and the delete keys. Ctrl+Z takes back the last change of
# the text, a word of typing at a time; Ctrl+K deletes to the end of the
# line and Ctrl+U to its start; Ctrl+Y puts back what was deleted. Each
# check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me say "welcome to lounge"

check "words typed are undone one at a time"
  start
  see   "#General"
  see   "WRITE"
  type  "see the log"
  see   "› see the log"
  key   ctrl+z
  see-not "see the log"
  see   "› see the"
  key   ctrl+z
  see-not "see the"
  see   "› see"
  key   ctrl+z
  see-not "› see"

check "Ctrl+K in the middle of a line says so, and Ctrl+Y puts it back"
  type  "one two three"
  key   left left left left left left
  key   ctrl+k
  see   "deleted to the end · Ctrl+Y puts it back"
  see   "› one two"
  see-not "three"
  key   ctrl+y
  see   "› one two three"

check "Ctrl+U deletes to the start of the line"
  key   ctrl+u
  see-not "one two three"
  key   ctrl+y
  see   "› one two three"

check "Ctrl+K at the end of the line opens the switcher"
  key   ctrl+k
  see   "SWITCH" in bold
  key   esc
  see   "› one two three"

check "a draft emptied keeps its steps through another room"
  key   ctrl+u
  see-not "one two three"
  key   ctrl+n
  see   "welcome to lounge"
  key   ctrl+p
  see-not "welcome to lounge"
  key   ctrl+z
  see   "› one two three"

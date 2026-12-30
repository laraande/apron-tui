# M2.4g: the mouse. Capture is on by default: taps and the wheel go to
# apron-tui. /mouse turns it off and on until apron-tui quits, with a
# notice; the status bar's hint says how to select text, or that capture
# is off, and only where `/` opens a command line (M4.1d1, which took
# Ctrl+Y from the mouse). The view overlay turns capture off while it is
# open, and its bar has no hint. Each check is a checkbox of the PR's
# "Try it by hand". The runner has no mouse step, so taps, the wheel and
# the View's mouse mode are pinned by tests (TestMouse*), and checked by
# hand on the Mac and the phone (the PR's checkboxes).
#
# At the runner's 100 columns MESSAGES's longest hint does not fit, so the
# mouse's hint is the first thing the bar drops there (B5); the hint in
# MESSAGES is pinned at 130 columns by TestMouseGolden/select-on.

me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me say "a message to view"

check "/mouse shows the notice, and the hint says mouse off · /mouse"
  start
  see   "#General"
  see   "WRITE"
  see   "Esc messages · Ctrl+O rooms · / commands · /mouse select text"
  type  "/mouse"
  key   enter
  see   "mouse off · /mouse turns it back on"
  see   "Esc messages · Ctrl+O rooms · mouse off · /mouse"

check "/mouse again brings /mouse select text back"
  type  "/mouse"
  key   enter
  see   "mouse on"
  see   "Esc messages · Ctrl+O rooms · /mouse select text"
  see-not "› /mouse"

check "/mouse with a word after it says it takes none"
  type  "/mouse off"
  key   enter
  see   "/mouse takes nothing after it"
  see   "› /mouse off"
  key   ctrl+u

check "in MESSAGES the mode's keys show, the mouse's hint dropped first at 100 columns"
  key   esc
  see   "MESSAGES"
  see   "Enter actions · i write · ? help"
  see-not "/mouse select text"

check "VIEW's bar has q close and no hint"
  key   ctrl+k
  type  "lounge"
  key   enter
  see   "a message to view"
  key   G v
  see   "VIEW" in bold
  see   "q close"
  see-not "mouse"
  key   q
  see   "MESSAGES"

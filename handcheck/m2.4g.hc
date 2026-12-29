# M2.4g: the mouse. Capture is on by default: taps and the wheel go to
# apron-tui. Ctrl+Y and /mouse turn it off and on until apron-tui quits,
# with a notice; the status bar's hint says how to select text, or that
# capture is off. The view overlay turns capture off while it is open,
# and its bar has no hint. Each check is a checkbox of the PR's "Try it
# by hand". The runner has no mouse step, so taps, the wheel and the
# View's mouse mode are pinned by tests (TestMouse*), and checked by hand
# on the Mac and the phone (the PR's checkboxes).
#
# At the runner's 100 columns MESSAGES's longest hint does not fit, so the
# mouse's hint is the first thing the bar drops there (B5); the hint in
# MESSAGES is pinned at 130 columns by TestMouseGolden/select-on.

me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me say "a message to view"

check "Ctrl+Y shows the notice and mouse off · Ctrl+Y in WRITE"
  start
  see   "#General"
  see   "WRITE"
  see   "Esc messages · Ctrl+O rooms · / commands · Ctrl+Y select text"
  key   ctrl+y
  see   "mouse off · Ctrl+Y turns it back on"
  see   "Esc messages · Ctrl+O rooms · mouse off · Ctrl+Y"

check "/mouse brings Ctrl+Y select text back"
  type  "/mouse"
  key   enter
  see   "mouse on"
  see   "Esc messages · Ctrl+O rooms · Ctrl+Y select text"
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
  see   "? help · i write"
  see-not "Ctrl+Y select text"

check "VIEW's bar has q close and no hint"
  key   ctrl+k
  type  "lounge"
  key   enter
  see   "a message to view"
  key   G v
  see   "VIEW" in bold
  see   "q close"
  see-not "Ctrl+Y"
  key   q
  see   "MESSAGES"

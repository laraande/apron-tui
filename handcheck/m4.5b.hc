# M4.5b (PR #835): /notify test in rex. The runner can't see a banner of the
# desktop, so this checks the status bar: the countdown, then what was sent,
# which a key takes away.
#
# It counts on vi, apron-tui's default when $VISUAL and $EDITOR are unset
# (as in m4.5a.hc), and on a config folder with no config.toml, so that e
# creates the starter file and the scenario adds a line at its end.

me    email me@hc.test

check "notify with desktop and bell, written in vi from the Preferences"
  start
  key   f2
  see   "PREFS" in bold
  key   e
  see   "# apron-tui settings."
  type  "Gonotify = [\"status\", \"desktop\", \"bell\"]"
  key   esc
  type  ":wq\r"
  see   "PREFS" in bold
  key   esc
  see-not "PREFS"

check "/notify test counts down, then says what was sent"
  type  "/notify test"
  key   enter
  see   "switch to another app"
  see   "test sent: banner (OSC 777) and bell"

check "the result goes at a key"
  key   x
  see-not "test sent"

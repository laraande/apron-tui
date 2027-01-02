# M4.5a (PR #826): the banner. The runner can't see a banner of the
# desktop, so this checks the Preferences' row: off until notify names
# "desktop", then the sequence for rex, which names itself in TERM_PROGRAM.
#
# It counts on vi, apron-tui's default when $VISUAL and $EDITOR are unset
# (as in m4.3a.hc), and on a config folder with no config.toml, so that e
# creates the starter file and the scenario adds a line at its end.

me    email me@hc.test

check "with no config.toml the banner is off, and the row says why"
  start
  key   f2
  see   "PREFS" in bold
  key   j j j j j j j j j j
  see   "banner         off"
  see   "notify leaves out \"desktop\"."

check "notify with desktop, written in vi from the Preferences, turns it on"
  key   e
  see   "# apron-tui settings."
  type  "Gonotify = [\"status\", \"desktop\"]"
  key   esc
  type  ":wq\r"
  see   "banner         on, OSC 777"
  see   "Sent while you are away from apron-tui."

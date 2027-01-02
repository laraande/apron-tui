# PR #835's state for `make try` (handcheck/README.md, "Trying a pull
# request yourself"): a room with messages, and notify with the banner and
# the bell, so that /notify test has something to send.
#
# It writes config.toml in vi from the Preferences, as m4.5b.hc does.

me    email me@hc.test
user  sam email sam@hc.test id sam
room  lounge by sam with me say "welcome to lounge"

check "the app runs with the banner and the bell on"
  start
  see   "#General"
  key   ctrl+n
  see   "welcome to lounge"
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

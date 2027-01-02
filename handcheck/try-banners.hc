# PR #837's state for `make try` (handcheck/README.md, "Trying a pull
# request yourself"): seven quick messages for you while you are away, which
# give five banners on the desktop.
#
# The pause is for you: click into the window once and leave it again, so
# that apron-tui knows that you are away, then press Enter where you ran
# make. With no terminal to read from, as in an agent's run, it goes on at
# once. It writes config.toml in vi from the Preferences, as m4.5b.hc does.

me    email me@hc.test
user  sam email sam@hc.test id sam
room  lounge by sam with me say "welcome to lounge"

check "the app runs with the banner on"
  start
  see   "#General"
  key   ctrl+n
  see   "welcome to lounge"
  key   f2
  see   "PREFS" in bold
  key   e
  see   "# apron-tui settings."
  type  "Gonotify = [\"status\", \"desktop\"]"
  key   esc
  type  ":wq\r"
  see   "PREFS" in bold
  key   esc
  see-not "PREFS"

check "seven quick mentions while you are away"
  pause
  post  sam lounge "message 1" mention me
  post  sam lounge "message 2" mention me
  post  sam lounge "message 3" mention me
  post  sam lounge "message 4" mention me
  post  sam lounge "message 5" mention me
  post  sam lounge "message 6" mention me
  post  sam lounge "message 7" mention me
  see   "message 7"

# PR #97 (M2.2h6): a starter config.toml. Each check is a checkbox of the
# PR's "Try it by hand". The runner's config folder is empty, and the
# scenario language can neither choose the editor nor run a shell
# command, so e itself (the file it creates, the notice on return) and
# apron-tui config init are checked by hand (the PR's checkboxes).
# aprond has a #General room of its own, current at the start.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "with no config.toml, the Preferences say what e does"
  start
  see   "#ops"
  key   f2
  see   "PREFS" in bold
  see   "No config.toml: every setting is its default."
  see   "To change: e creates it, every setting commented out, and opens it"

check "the settings and what they do come from the file's table"
  see   "Notifications"
  see   "notify_about"
  key   j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j
  see   "Display"
  see   "Unset: from the locale"
  see   "(ASCII when it is not UTF-8)."

check "r with no file still reads nothing, and creates nothing"
  key   esc f2
  see   "No config.toml: every setting is its default."
  key   r
  see   "Read again at"
  see   "nothing has changed."
  see   "No config.toml at"

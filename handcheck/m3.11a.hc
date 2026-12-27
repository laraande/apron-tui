# M3.11a (PR #699): the unread count in the window title, against aprond.
# The runner can't set config.toml, so this checks the Preferences row with
# its default. The title itself is checked by the tests (a screen doesn't
# show it) and by hand in rex with `title_unread = true`: a mention from
# another user puts `apron-tui (1)` in the tab, and reading it takes the
# number away.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "the Preferences show title_unread false by default, and what it does"
  start
  see   "#ops"
  key   f2
  see   "PREFS" in bold
  see   "title_unread   false"
  row   "title_unread" has "default"
  see   "true: the terminal's title counts what is unread for you, such as"
  see   "apron-tui (3). false: it is always apron-tui."
  see   "status record" above "title_unread"

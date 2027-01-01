# The state `make try PR=<n>` starts from when the pull request brings no
# setup of its own (handcheck/README.md, "Trying a pull request yourself"):
# two rooms beside #General, with other people in them, one open and one
# unread.

me    email me@hc.test
# Accounts, not guests: a guest leaves its rooms when the setup ends.
user  sam email sam@hc.test id sam
user  ada email ada@hc.test id ada
room  lounge by sam with me ada say "welcome to lounge"

check "the app runs with a room open, and another unread"
  start
  see   "#General"
  key   ctrl+n
  see   "welcome to lounge"
  post  sam lounge "anyone up for lunch?"
  post  ada lounge "yes, at noon"
  share sam lounge "menu.png" picture
  # Made last, so that Ctrl+N above can only open lounge.
  room  garden by ada with me say "the tomatoes are in"
  see   "menu.png"
  row   "#garden" has "●"

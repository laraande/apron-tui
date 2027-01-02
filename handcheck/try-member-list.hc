# PR #838's state for `make try` (handcheck/README.md, "Trying a pull
# request yourself"): a room with nine people, whose member list scrolls in
# a window of 17 rows or fewer. aprond refuses more than about ten email
# sign-ins at once, so there are no more.

me    email me@hc.test
# Accounts, not guests: a guest leaves its rooms when the setup ends.
user  abe  email abe@hc.test id abe
user  ada  email ada@hc.test id ada
user  ben  email ben@hc.test id ben
user  cleo email cleo@hc.test id cleo
user  dan  email dan@hc.test id dan
user  emma email emma@hc.test id emma
user  finn email finn@hc.test id finn
user  greta email greta@hc.test id greta
room  lounge by ada with me abe ben cleo dan emma finn greta say "welcome to lounge"

check "the app runs in a room with nine people"
  start
  see   "#General"
  key   ctrl+n
  see   "welcome to lounge"

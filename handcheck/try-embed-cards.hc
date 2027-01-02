# The state `make try` starts from for the cards of M4.6a (PR #842): a room
# with a web page, a poll, and an embed whose kind is written like a host,
# which its card does not show.

me    email me@hc.test
# An account, not a guest: a guest leaves its rooms when the setup ends.
user  sam email sam@hc.test id sam
room  design by sam with me say "start of design"
embed sam design bank.example "Sign in" url https://other.example.org/in
embed sam design iframe "Build 12 of the main branch" url https://ci.example.org/builds/12
embed sam design poll "Lunch on Friday?" url https://vote.example.org/p/7

check "a room with three cards is open"
  start
  see   "▤ Sign in  embed  other.example.org  o: link"
  see   "▤ Build 12 of the main branch  iframe  ci.example.org  o: link"
  see   "▤ Lunch on Friday?  poll  vote.example.org  o: link"
  see-not "bank.example"

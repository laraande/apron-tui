# fix-address-query-errors: a sign-in link listed in servers.toml by
# mistake shows #… for what follows its #, so its token is on no screen.
#
# By hand, in a shell pane (the PR's checkbox):
#   apron-tui login a.example 'https://chat.example/login#token=SECRET'
#   apron-tui 'wss://h.example/?key=SECRET'
# print no SECRET.

servers-entry "https://chat.example/login#token=s3cretT0ken"

check "a listed sign-in link shows with #… and no token"
  start
  see   "login#…"
  see-not "s3cretT0ken"

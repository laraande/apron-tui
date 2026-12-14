# M2.4e3: the rest of the server panel's top. Under Address and Title,
# the server's description as CommonMark (no raw HTML: a tag shows as
# its text); under State, the account, the capabilities and the server's
# directory. Each check is a checkbox of the PR's "Try it by hand".
#
# The runner cannot restart aprond with another --description
# (docs/BACKLOG.md): a new text after a reconnect is checked by hand
# (the PR's checkboxes). The capability-change line comes from a server
# frame that changes them on a live connection, which aprond sends only
# when an extension makes its first link after start-up (none of its
# bundled ones does), or from a reconnect to another set, which needs
# aprond restarted with flags that change them (`--max-private-rooms`
# adds ext:settings): the runner cannot do either, so a reconnect to
# another set is a by-hand check, and tests
# (TestServerLogCapabilitiesChanged) pin both.

server --title "Top check" --description "A *test* server for <b>hand</b> checks"
me     email me@hc.test

check "F3's top shows the description, the account, the capabilities and the files"
  start
  see   "#General"
  key   f3
  see   "SERVER" in bold
  see   "Top check · live"
  see   "Address       ws://127.0.0.1:"
  see   "Title         Top check"
  see   "Description   A test server for <b>hand</b> checks"
  see-not "*test*"
  see   "Description   A test" above "Protocol      apron 1"
  see   "State         live since"
  see   "Account       token · @"
  see   "Capabilities  "
  see-not "Capabilities  not yet"
  see-not "Capabilities  none"
  see   "Files         "
  see   "Account       token" above "Capabilities  "
  see   "Capabilities  " above "Files         "

check "Esc closes it"
  key   esc
  see-not "Account       token"
  see   "INSERT"

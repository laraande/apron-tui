# fix-own-message-divider: after a restart the divider goes after your
# own newest message past the saved cursor (N128), not at the cursor.
# `post me` is you posting from another client (apron-web,
# `apron-tui pipe`): the runner's own sign-in as your account.

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"

check "the divider goes after your own message, above the next one"
  start
  key   ctrl+k                  # choose #design, so it counts as read
  type  "design"
  key   enter
  see   "welcome to #design"
  quit                          # saved: read up to the welcome
  post  bob design "bob before you"
  post  me design "my message from elsewhere"
  post  bob design "bob after you"
  start
  see   "new messages" above "bob after you"
  see   "my message from elsewhere" above "new messages"

# fix-outbox-twin-name-rows: your own pending rows are told apart from
# another user of your name, as your delivered messages are. The other
# user is a guest named Sam, and /nick makes you Sam too. aprond lets
# each user post two new messages a minute here (the other Sam's room
# join and post use up theirs), so the third post of yours is a pending,
# rate limited row.
# The room is lounge, which you switch to with Ctrl+K.

server --messages-per-minute 2
me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me
post  sam lounge "the other Sam was here first"

check "your name is changed to Sam, as the other user's"
  start
  key   ctrl+k
  type  "lounge"
  key   enter
  see   "the other Sam was here first"
  type  "/nick Sam"
  key   enter
  see   "Sam (@" above "the other Sam was here first"

check "your first post, delivered, shows (@ in its header, the other Sam's too"
  type  "first post"
  key   enter
  see   "first post" above "─"
  see   "the other Sam was here first" above "Sam (@"
  see   "Sam (@" above "first post"

check "your third post, rate limited, is a pending row that shows (@ too"
  type  "second post"
  key   enter
  see   "second post"
  type  "third post"
  key   enter
  see   "rate limited — sending again in" above "┆ third post"
  # The row's name and words share its line: ")  rate limited" is only
  # yours when your name ends in "(@<id>)", and the bare form is gone.
  see   ")  rate limited — sending again in"
  see-not "Sam  rate limited"

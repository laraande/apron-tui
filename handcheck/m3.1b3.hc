# M3.1b3: /nick, /status, /mute and /unmute from the input, against
# aprond. /nick is the outbox's first write that sets state (me {name});
# the other three run the requests of the s and m menus. Each check is a
# checkbox of the PR's "Try it by hand".
#
# Not here (the scenario language cannot resize the pane or drop the
# connection): under 60 columns, with no sidebar, /status dnd and /mute 30m
# work and the Preferences name them; /nick typed while disconnected waits
# as `N unsent` and runs on reconnect. The PR's checkboxes say so.
# aprond has a #General room of its own, current at the start.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "/nick Ada changes your name, and the bar says so"
  start
  see   "#General"
  type  "/nick Ada"
  key   enter
  see   "Hand check: your name is Ada."
  see-not "unsent"

check "your next message is by Ada"
  type  "hello from Ada"
  key   enter
  see   "Ada" above "hello from Ada"

check "/nick with nothing after it warns and sends nothing"
  type  "/nick"
  key   enter
  see   "/nick <name>" in yellow
  key   ctrl+u

check "/status dnd sets Do not disturb, with the s menu's words"
  type  "/status dnd"
  key   enter
  see   "Hand check: your status is Do not disturb."
  see   "· dnd"

check "/status dnd again finds it in effect; a word aprond does not take warns"
  type  "/status dnd"
  key   enter
  see   "Hand check: already Do not disturb; nothing sent."
  type  "/status away"
  key   enter
  see   "/status online, dnd, invisible or none" in yellow
  key   ctrl+u
  type  "/status online"
  key   enter
  see   "Hand check: your status is Online."

check "/mute 30m mutes this room until then"
  type  "/mute 30m"
  key   enter
  see   "#General muted until"

check "a bad time warns and sends nothing"
  type  "/mute soon"
  key   enter
  see   "/mute [30m, 2h or seconds]" in yellow
  key   ctrl+u

check "/unmute unmutes it"
  type  "/unmute"
  key   enter
  see   "#General unmuted."

check "/unmute on a room that is not muted says so"
  type  "/unmute"
  key   enter
  see   "#General is not muted; nothing sent"

# M3.1c4 (PR #376): the server's commands in the `/` popup, against aprond
# at the runner's 100 columns, as a guest. The first `/` typed on a
# connection asks aprond for its commands (ext:command_list); they are
# listed after apron-tui's own, each with its hint and description. A
# guest gets help, avatar, embed-terminal [<title>] and embed-append
# [<markdown>] (kick, emoji and the member and admin commands are listed
# only to those who may use them). /help is listed once, as apron-tui's
# row. Enter on the start of a listed name (`/emb`) puts the name in the
# draft and sends nothing.
#
# Not here (aprond answers at once, so the `asking` row, a failure, a
# kept list across a reconnect and a second server cannot be seen): the
# goldens and tests of the PR cover them.

me    guest Ann

check "the first / asks aprond, and its commands come after apron-tui's"
  start
  see   "#General"
  type  "/emb"
  see   "commands"
  see   "/embed-terminal [<title>]"
  see   "/embed-append [<markdown>]"
  see-not "asking"
  see   "INSERT"

check "/help is listed once"
  key   ctrl+u
  type  "/help"
  see   "▶ /help"
  see-not "List the commands that you can use"
  key   ctrl+u

check "Enter on /emb puts the name in the draft and sends nothing"
  type  "/emb"
  see   "▶ /embed-terminal"
  key   enter
  see   "› /embed-terminal"
  see-not "▶ /embed-terminal"
  key   ctrl+u

check "a name typed in full sends it as a command"
  type  "/embed-terminal"
  key   enter
  see-not "▶ /embed-terminal"
  see   "Stream a terminal into this room"

# M2.3a: typing and sending. Enter sends through the outbox, and the
# message shows when the server's broadcast of it comes back; Ctrl+J
# makes a new line, and the input grows to a third of the pane; a line
# that starts with one / is a command, not a message; /set return lf; a
# draft per room; Alt+k as Esc, then k. Each check is a checkbox of the
# PR's "Try it by hand". Ctrl+C with unsent posts, a failed post, a terminal that sends
# \n for Return, and typing on the phone keyboard are checked by hand
# (the PR's checkboxes): the scenario language cannot stop the server or
# choose the bytes Return sends.
# aprond has a #General room of its own, current at the start; the
# sidebar lists #General, then #ops.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "Enter sends, and the message shows when the server sends it back"
  start
  see   "#General"
  type  "hello from the terminal"
  see   "hello from the terminal"
  key   enter
  see   "hello from the terminal" above "─"
  see-not "› hello from the terminal"

check "Ctrl+J makes a new line, and the input grows a row"
  type  "first line"
  key   ctrl+j
  type  "second line"
  see   "› first line" above "  second line"
  key   enter
  see   "first line" above "second line"
  see-not "› first line"

check "a line that starts with / is a command, not a message"
  type  "/topic hello"
  key   enter
  see   "set the topic of #General to hello"
  see-not "/topic hello"

check "Ctrl+U deletes to the start of the line; // sends a line that starts with /"
  type  "not this"
  see   "› not this"
  key   ctrl+u
  see-not "not this"
  type  "//shrug"
  key   enter
  see   "/shrug" above "─"

check "the input grows to a third of the pane, then says what is out of view"
  type  "l1"
  key   ctrl+j
  type  "l2"
  key   ctrl+j
  type  "l3"
  key   ctrl+j
  type  "l4"
  key   ctrl+j
  type  "l5"
  key   ctrl+j
  type  "l6"
  key   ctrl+j
  type  "l7"
  key   ctrl+j
  type  "l8"
  key   ctrl+j
  type  "l9"
  key   ctrl+j
  type  "l10"
  key   ctrl+j
  type  "l11"
  key   ctrl+j
  type  "l12"
  see   "more"
  see   "  l12"
  see-not "› l1"
  key   up up up up up up up up up up up
  see   "› l1"
  # Ctrl+U stops at its line's start (M4.1d1): a Backspace joins the line
  # to the one above.
  key   down down down down down down down down down down down ctrl+e
  key   ctrl+u backspace ctrl+u backspace ctrl+u backspace ctrl+u backspace
  key   ctrl+u backspace ctrl+u backspace ctrl+u backspace ctrl+u backspace
  key   ctrl+u backspace ctrl+u backspace ctrl+u backspace ctrl+u
  see-not "more"

check "the draft stays with its room"
  type  "draft for General"
  key   ctrl+n
  see   "welcome to #ops"
  see-not "draft for General"
  key   ctrl+p
  see   "› draft for General"
  key   ctrl+u

check "/set return lf says how to keep it, and Preferences show it"
  type  "/set return lf"
  key   enter
  see   "Return sends now, until apron-tui quits."
  see   "return_key = \"lf\""
  key   f2
  see   "PREFS" in bold
  key   j j j j j j j j j j j j j j j j j j j j
  see   "return_key     lf"
  see   "/set, until quit"
  key   esc

check "Alt+k is Esc, then k: the messages, one message up"
  key   alt+k
  see   "MESSAGES" in bold
  see   "▶ /shrug" above "Return sends now"
  key   i
  see   "WRITE" in bold

check "help lists Enter, Ctrl+J and /set return"
  key   esc
  type  "?"
  see   "HELP" in bold
  type  "/send"
  row   "Enter  " has "Send"
  key   esc
  type  "/new line"
  row   "Ctrl+J" has "New line"
  key   esc
  type  "/return"
  key   enter
  see   "/set return"
  key   esc esc
  quit

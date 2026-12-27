# PR #100 (M2.2h5): your status, set on the server's heading in the
# sidebar (me with status). Each check is a checkbox of the PR's "Try it
# by hand". Only the you that aprond sends back changes the screen. A
# status set in the web client, a server that refuses (retry_after), a
# second server, and the phone width are checked by hand (the PR's
# checkboxes): the scenario language has no step for them.
# aprond has a #General room of its own, current at the start; the
# sidebar lists the server's heading (Hand check, then its host), then
# #General and #ops.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "k from the first room goes onto the server's heading"
  start
  see   "#ops"
  key   esc left
  see   "ROOMS" in bold
  key   k
  see   "▶ Hand check"
  see   "s status"
  see-not "Enter go"

check "Enter on the heading switches nothing and points at s"
  key   enter
  see   "s sets your status here"
  see   "ROOMS" in bold

check "s opens the status menu: what aprond takes, with what others see"
  key   s
  see   "Your status"
  see   "1 ● Online"
  see   "others see online, or idle"
  see   "2   Do not disturb"
  see   "3   Invisible"
  see   "4   None"
  see   "Esc back"

check "Esc closes the menu and sends nothing"
  key   esc
  see-not "Your status"
  see-not "· dnd"

check "2 sets Do not disturb once aprond sends it back; dnd on the heading"
  key   s 2
  see   "Hand check: your status is Do not disturb."
  see   "· dnd"

check "dnd in the status bar once the notice goes"
  key   j k
  see   "Hand check · dnd"

check "Preferences lists your status read-only"
  key   f2
  see   "PREFS" in bold
  # To the end of the list: more presses than it needs today, since it
  # grows with each setting, and one past the end does nothing.
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "status         Do not disturb"
  see   "s on a server's heading in the sidebar sets your status"
  key   esc

check "None: the heading says no status, and dnd leaves the status bar"
  key   s 4
  see   "your status is None."
  see   "· no status"
  key   j k
  see-not "· dnd"

check "Invisible, then Online: the heading shows nothing for Online"
  key   s 3
  see   "your status is Invisible."
  see   "· invisible"
  key   s 1
  see   "your status is Online."
  see-not "· invisible"

check "s on a room points at the heading"
  key   j s
  see   "s: on the server's heading"
  see-not "Your status"

check "help lists s under the sidebar"
  key   esc esc
  type  "?"
  see   "HELP" in bold
  type  "/status"
  see   "Your status, on a server's heading"

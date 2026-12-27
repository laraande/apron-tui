# PR #96 (M2.2h3): pause notifications and mute rooms from the terminal,
# the server's setting (status with mute). Each check is a checkbox of the
# PR's "Try it by hand". What aprond sends back is what changes the
# screen. A pause or mute set in the web client, a server that refuses
# (retry_after, denied), and the phone width are checked by hand (the
# PR's checkboxes): the scenario language has no step for them.
# aprond has a #General room of its own, current at the start; the
# sidebar lists #General, then #ops.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "m on the sidebar cursor opens the room's menu"
  start
  see   "#ops"
  key   esc left j
  see   "ROOMS" in bold
  see   "m mute"
  key   m
  see   "Mute #ops"
  see   "1  For 1 hour"
  see   "4  Until I unmute"
  see   "Esc back"

check "Esc closes the menu and sends nothing"
  key   esc
  see-not "Mute #ops"
  see   "ROOMS" in bold
  see-not "🔕 #ops"

check "4 mutes #ops until you unmute, once the server sends it back"
  key   m 4
  see   "#ops muted until you unmute."
  see   "🔕 #ops"

check "m on a muted room offers Unmute first; 1 unmutes it"
  key   m
  see   "1  Unmute"
  key   1
  see   "#ops unmuted."
  see-not "🔕 #ops"

check "a timed mute: For 1 hour, and Preferences lists it with its end"
  key   m 1
  see   "#ops muted until"
  key   f2
  see   "PREFS" in bold
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "on the server"
  see   "muted rooms    #ops until"
  # The text below the server part wraps in the Preferences box: `see`
  # matches one row, so look for a part of each of its rows, as they
  # break at the runner's default -size 100x30.
  see   "p pauses every" above "m in the sidebar mutes a room."

check "p pauses: the pause menu names the server, 4 pauses until you resume"
  key   p
  see   "Pause notifications"
  see   "on Hand check"
  see   "4  Until I resume"
  key   4
  see   "notifications paused until you resume."
  see   "notifications  paused"

check "paused in the status bar once the notice goes"
  key   j
  see   "Hand check · paused"

check "Resume all, first in the menu while paused, resumes"
  key   p
  see   "1  Resume all"
  key   1
  see   "notifications resumed."
  see   "notifications  on"
  key   j
  see-not "· paused"

check "help lists p under Preferences and m under the sidebar"
  key   esc
  type  "?"
  see   "HELP" in bold
  type  "/mute"
  see   "Mute or unmute this room"
  key   esc
  type  "/pause"
  see   "Pause notifications, or resume"

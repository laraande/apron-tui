# M3.1c1 (PR #372): the completion popup and `/`, against aprond at the
# runner's 100 columns. Typing `/` as the draft's first character opens
# a list above the input of the commands apron-tui runs itself; typing
# narrows it, the arrow keys, Ctrl+P/Ctrl+N and Tab move the ▶, Enter
# puts the name in the draft (since M4.1a2 it runs most commands that
# take no words), Esc closes it and keeps the text, and a command typed in
# full runs with Enter. Since M3.1c4 aprond's own
# commands come after apron-tui's (handcheck/m3.1c4.hc), so the count in
# the edge includes them and the ▶ does not wrap to /quit.
#
# Not here (left to hand checks; written before the runner had `size`, and
# it cannot press a key through a multiplexer or tap): under 60 columns
# the list takes the whole width; in rex, a lone Esc closes it and Esc
# then k typed quickly closes it and types k (item 20); taps and the
# wheel do nothing while it is open. The PR's checkboxes say so.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"

check "typing / opens the list above the input, with the badge WRITE and its hint"
  start
  see   "welcome to #design"
  type  "/"
  see   "commands"
  see   "▶ /keys"
  see   "/unmute"
  see   "1–8 of"
  see   "WRITE"
  see   "↑↓ move · Enter run · Esc close"

check "typing narrows it to the names that start with the text"
  type  "se"
  see   "/set return"
  see-not "/unmute"
  see-not "1–8 of"

check "Down, Tab and Ctrl+N move the ▶ and wrap"
  key   ctrl+u
  type  "/"
  see   "▶ /keys"
  key   down
  see   "▶ /help"
  key   tab
  see   "▶ /prefs"
  key   down
  see   "▶ /mute"
  key   ctrl+n
  see   "▶ /unmute"
  key   up
  see   "▶ /mute"
  key   up
  key   up
  key   up
  see   "▶ /keys"
  key   up
  see-not "▶ /keys"
  key   down
  see   "▶ /keys"

check "Enter puts the chosen name in the draft with a space and sends nothing"
  key   ctrl+u
  type  "/ni"
  see   "▶ /nick"
  key   enter
  see   "› /nick"
  see-not "▶ /nick"
  see-not "Enter choose"
  key   ctrl+u

check "Esc closes it and keeps the text; typing on keeps it closed; Tab opens it again"
  type  "/re"
  see   "commands"
  key   esc
  see-not "commands"
  see   "› /re"
  see   "WRITE"
  type  "a"
  see-not "commands"
  key   tab
  see   "▶ /read"
  key   ctrl+u

check "a command typed in full runs with Enter, the popup or not"
  type  "/keys"
  see   "▶ /keys"
  key   enter
  see   "HELP"
  key   esc
  see-not "HELP"

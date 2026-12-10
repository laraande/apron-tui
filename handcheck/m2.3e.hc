# M2.3e: input history. Ctrl+R opens a search popup over what was sent
# in this room in this run, newest first; typing searches it, case
# ignored; Enter puts the chosen text in the input and sends nothing;
# Esc closes and leaves the draft. Each check is a checkbox of the PR's
# "Try it by hand". Alt+Up and Alt+Down are checked by hand in each
# terminal (rex on the Mac, Ghostty, LXTerminal on the Pi): whether they
# arrive at all is the terminal's, which the scenario cannot choose.
# aprond has a #General room of its own, current at the start; the
# sidebar lists #General, then #ops.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "with nothing sent, Ctrl+R says so, and Esc closes it"
  start
  see   "#General"
  key   ctrl+r
  see   "HISTORY"
  see   "history"
  see   "nothing sent yet"
  see   "Enter use · Esc close"
  key   esc
  see   "INSERT"
  see-not "nothing sent yet"

check "what was sent is listed newest first, a text of more lines with ↵ +1 line"
  type  "good morning"
  key   enter
  see   "good morning" above "─"
  type  "Rolling back now"
  key   ctrl+j
  type  "the login page is broken"
  key   enter
  see   "the login page is broken" above "─"
  type  "lunch?"
  key   enter
  see   "lunch?" above "─"
  key   ctrl+r
  see   "▶ lunch?" above "Rolling back now"
  see   "Rolling back now" above "good morning"
  see   "↵ +1 line"
  see   "│   good morning"

check "typing searches, case ignored, and shows the line that matched after …"
  type  "LOGIN"
  see   "history LOGIN"
  see   "▶ … the login page is broken"
  see   "login" in reverse
  # The pane behind the box still shows every message: look for the
  # box's own row (its border, then a row without the ▶).
  see-not "│   good morning"
  see-not "│   lunch?"

check "no match says so"
  type  "zz"
  see   "no match"
  key   backspace backspace
  see   "▶ … the login page is broken"

check "Enter puts the text in the input, replacing nothing, and sends nothing"
  key   enter
  see   "INSERT"
  see   "› Rolling back now" above "  the login page is broken"

check "with a draft, the box says Enter replaces it, and Esc keeps the draft"
  key   ctrl+u ctrl+u
  type  "half typed"
  key   ctrl+r
  see   "Enter replaces your draft"
  key   esc
  see   "› half typed"
  see-not "Enter replaces your draft"

check "Ctrl+R in the popup moves to the next older match; Enter replaces the draft"
  key   ctrl+r ctrl+r
  see   "▶ Rolling back now"
  key   enter
  see   "› Rolling back now"
  see-not "half typed"

check "another room has its own history"
  key   ctrl+u ctrl+u
  key   ctrl+n
  see   "welcome to #ops"
  key   ctrl+r
  see   "nothing sent yet"
  key   esc

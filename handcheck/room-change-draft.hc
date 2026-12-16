# fix-room-change-draft: typing in a room chooses it. A room that appears
# meanwhile and sorts first does not take the view, nor the draft.

me    email me@hc.test
user  ada  guest Ada
room  General by ada with me say "welcome to #general"
room  Random  by ada with me say "welcome to #random"

check "a room that appears while you type does not take the view or the draft"
  start
  see   "welcome to #general"
  type  "hel"
  room  Aardvark by ada with me say "welcome to #aardvark"
  see   "#Aardvark"
  see   "welcome to #general"
  see   "› hel"
  type  "lo"
  key   enter
  see-not "› hello"
  see   "welcome to #general" above "hello"
  see-not "welcome to #aardvark"

# M4.1b (PR #754): keys that move and delete in the input. A letter typed
# after each move shows where the cursor went.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"

check "Ctrl+A and Ctrl+E go to the start and end of the line"
  start
  see   "welcome to #design"
  type  "alpha beta gamma"
  key   ctrl+a
  type  "1"
  see   "› 1alpha beta gamma"
  key   ctrl+e
  type  "2"
  see   "› 1alpha beta gamma2"

check "Alt+B, Alt+F and Alt with the arrows move by a word"
  key   alt+b
  type  "3"
  see   "› 1alpha beta 3gamma2"
  key   alt+left
  key   alt+left
  type  "4"
  see   "› 1alpha 4beta 3gamma2"
  key   alt+f
  type  "5"
  see   "› 1alpha 4beta5 3gamma2"
  key   alt+right
  type  "6"
  see   "› 1alpha 4beta5 3gamma26"
  see   "WRITE"

check "Ctrl+W, Alt+Backspace and Delete delete"
  key   ctrl+w
  see   "› 1alpha 4beta5"
  see-not "3gamma26"
  key   alt+backspace
  see   "› 1alpha"
  see-not "4beta5"
  key   ctrl+a
  key   delete
  see   "› alpha"
  see-not "1alpha"
  see   "WRITE"

check "Home and End go to the start and end of the row on screen"
  key   ctrl+e
  key   ctrl+u
  type  "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy"
  see   "  yyyyyyyyyyyyyyyyyyyyyyyyyyyyyy"
  key   home
  type  "<"
  see   "  <yyyyyyyyyyyyyyyyyyyyyyyyyyyyyy"
  key   end
  type  ">"
  see   "  <yyyyyyyyyyyyyyyyyyyyyyyyyyyyyy>"
  see   "› xxxxxxxxxx"
  see   "WRITE"

# M3.1c3 (PR #375): `:` emoji in the completion popup, against aprond at
# the runner's 100 columns. `:` at the start of a word and two characters
# list the gemoji names above the input, titled `emoji`, each row the
# emoji and `:name:`; typing narrows it, Esc closes it for that word, and
# Enter puts the emoji and a space in the draft, never sending. A `:`
# after a digit (`10:30`) opens nothing.
#
# The terminal may draw an emoji as a space or a letter pair, so the
# checks look for the `:name:` of a row and read the draft's emoji by
# eye in the report.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"

check "great :ta lists the names that start with ta, titled emoji"
  start
  see   "welcome to #design"
  type  "great :ta"
  see   "─ emoji ─"
  see   ":tada:"
  see   "Enter choose"
  see   "INSERT"

check "narrowing it keeps it open down to one character"
  type  "d"
  see   ":tada:"
  key   backspace
  key   backspace
  see   "─ emoji ─"
  see   ":tada:"
  type  "ada"

check "Esc closes it for the word and keeps the text"
  key   esc
  see-not "Enter choose"
  see   "› great :tada"

check "Enter puts the emoji and a space in the draft and sends nothing"
  key   backspace
  type  "a"
  key   tab
  see   "─ emoji ─"
  key   enter
  see-not "Enter choose"
  see-not ":tada"
  see   "› great"
  key   ctrl+u

check "a : after a digit opens nothing"
  type  "at 10:30"
  see-not "Enter choose"
  see   "› at 10:30"
  key   ctrl+u

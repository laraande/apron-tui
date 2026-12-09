# M2.3c: paste. A paste only goes into the input, and Enter sends it;
# more than 20 lines ask, in the status bar, "paste 21 lines as a code block? y/N". The type step
# writes its text to the terminal in one write, with no paste markers:
# what a terminal without bracketed paste sends for a paste, so these
# checks are of the burst rule (the input tap). A bracketed paste (the
# terminal's own paste, also from the phone keyboard in rex) is checked
# by hand (the PR's checkboxes): the scenario language cannot paste.
# aprond has a #General room of its own, current at the start.

me    email me@hc.test

check "a paste of three lines goes into the input, and nothing is sent"
  start
  see   "#General"
  type  "paste one\npaste two\npaste three\n"
  see   "› paste one" above "  paste two"
  see   "  paste three"
  key   enter
  see   "paste one" above "paste two"
  see-not "› paste one"

check "a word and its Return in one write is sent, as from a phone keyboard"
  type  "phone word\r"
  see   "phone word" above "─"
  see-not "› phone word"

check "a word, then CR LF in one write, is sent"
  type  "crlf word\r\n"
  see   "crlf word" above "─"
  see-not "› crlf word"

check "21 lines ask, in yellow in the status bar, with the paste faint in the input"
  type  "alpha 1\nalpha 2\nalpha 3\nalpha 4\nalpha 5\nalpha 6\nalpha 7\nalpha 8\nalpha 9\nalpha 10\nalpha 11\nalpha 12\nalpha 13\nalpha 14\nalpha 15\nalpha 16\nalpha 17\nalpha 18\nalpha 19\nalpha 20\nalpha 21\n"
  see   "INSERT  paste 21 lines as a code block? y/N"
  see   "paste 21 lines as a code block? y/N" in yellow
  see   "› alpha 1" above "paste 21 lines as a code block? y/N"
  see   "y yes · n no"
  see   "INSERT"
  see   "› alpha 1"

check "a key other than y or n does nothing while it asks"
  key   x
  see   "paste 21 lines as a code block? y/N"
  see-not "alpha 1x"

check "y puts the paste in the input as a code block, and Enter sends it"
  key   y
  see-not "paste 21 lines as a code block? y/N"
  see   "  alpha 21" above "  ```"
  see   "more"
  key   enter
  see   "alpha 20" above "alpha 21"
  see-not "  ```"

check "n puts the paste in as it is"
  type  "beta 1\nbeta 2\nbeta 3\nbeta 4\nbeta 5\nbeta 6\nbeta 7\nbeta 8\nbeta 9\nbeta 10\nbeta 11\nbeta 12\nbeta 13\nbeta 14\nbeta 15\nbeta 16\nbeta 17\nbeta 18\nbeta 19\nbeta 20\nbeta 21\n"
  see   "paste 21 lines as a code block? y/N"
  key   n
  see   "  beta 20" above "  beta 21"
  see   "more"
  key   enter
  see   "beta 20" above "beta 21"
  see-not "  beta 21"

check "Esc is no, too"
  type  "gamma 1\ngamma 2\ngamma 3\ngamma 4\ngamma 5\ngamma 6\ngamma 7\ngamma 8\ngamma 9\ngamma 10\ngamma 11\ngamma 12\ngamma 13\ngamma 14\ngamma 15\ngamma 16\ngamma 17\ngamma 18\ngamma 19\ngamma 20\ngamma 21\n"
  see   "paste 21 lines as a code block? y/N"
  key   esc
  see   "  gamma 20" above "  gamma 21"
  see-not "SELECT"

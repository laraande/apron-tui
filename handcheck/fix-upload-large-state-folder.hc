# A /upload refused because of apron-tui's own folders names the folder: with
# more than 10,000 entries in the state folder the bar says so and the line
# stays; once they are removed the question comes.
#
# The files are made and removed from vi, the draft's editor (as in
# m4.1d2.hc, run it from a shell that sets neither $VISUAL nor $EDITOR).
# What the commands print is typed with '' in it, so that only the output
# matches. The run's state folder has a long path, so the bar shows the short form.

me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me say "welcome to lounge"

check "too many files in the state folder: the bar names it, and the line stays"
  start
  see   "#General"
  key   ctrl+n
  see   "welcome to lounge"
  key   ctrl+g
  see-not "welcome to lounge"
  type  ":!cd $XDG_STATE_HOME/apron-tui && mkdir many && cd many && seq 10001 | xargs touch && echo ma''de\r"
  see   "made"
  type  "\r"
  type  ":q!\r"
  see   "›"
  type  "/upload /etc/shells the shells"
  see-not "looking at"
  key   enter
  see   "too many in ~/"
  see   "› /upload /etc/shells the shells"

check "once they are removed the question comes"
  key   ctrl+g
  see-not "welcome to lounge"
  type  ":!cd $XDG_STATE_HOME/apron-tui && rm -r many && echo go''ne\r"
  see   "gone"
  type  "\r"
  type  ":q!\r"
  see   "› /upload /etc/shells the shells"
  see-not "looking at"
  key   enter
  see   "y/N"
  # The question ignores keys for its first half second.
  see-not "nothing sent"
  key   n
  see   "nothing sent"

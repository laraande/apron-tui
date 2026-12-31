# M4.2a5 (PR #782): Tab completes the path in /upload. /etc/shells,
# /etc/profile, /etc/protocols and /etc/ssh are on every machine this runs on.

me email me@hc.test

check "one name is filled in"
  start
  see   "#General"
  type  "/upload /etc/shel"
  key   tab
  see   "/upload /etc/shells"
  type  "after"
  see   "/upload /etc/shells after"
  see-not "y/N"
  key   ctrl+u

check "several are listed, and Esc keeps the text"
  type  "/upload /etc/pr"
  key   tab
  see   "profile" above "protocols"
  see   "/etc "
  key   esc
  see-not "protocols"
  see   "/upload /etc/pr"
  key   ctrl+u

check "a chosen folder goes on inside"
  type  "/upload /etc/ss"
  key   tab
  # /etc/ssh and /etc/ssl are on every machine this runs on.
  see   "ssh/" above "ssl/"
  key   enter
  see   "/upload /etc/ssh/"
  see   "/etc/ssh "
  key   esc
  key   ctrl+u

check "an unknown folder is said"
  type  "/upload /no-such-folder/"
  key   tab
  see   "no such folder: /no-such-folder"
  see   "/upload /no-such-folder/"
  key   ctrl+u

# fix-url-closing-quote: a closing quote after a URL is not part of it. Both
# messages are typed in the client, in curly quotes: one with the URL after
# `“see `, one with the quote right before a URL that ends in a slash. `o` on
# each lists the URL alone.
#
# It NEVER PRESSES ENTER in the view: that would open a page in a browser
# on the Mac that runs it.

me    email me@hc.test
user  bob guest Bob id bob
room  design by bob with me say "welcome to #design"

check "a URL in curly quotes is drawn as typed"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "“see https://chat.example”"
  key   enter
  see   "“see https://chat.example”"
  see-not "xn--"
  see-not "%E2"

check "o lists it without the quote"
  key   esc
  key   o
  see   "VIEW"
  see   "https://chat.example"
  see-not "https://chat.example”"
  see-not "xn--"
  see-not "%E2"
  key   q

check "a URL after a quote, ending in a slash, is drawn as typed"
  key   i
  type  "“https://chat.example/”"
  key   enter
  see   "“https://chat.example/”"
  see-not "xn--"
  see-not "%E2"

check "o lists it without the quote too"
  key   esc
  key   o
  see   "VIEW"
  see   "https://chat.example/"
  see-not "https://chat.example/”"
  see-not "xn--"
  see-not "%E2"
  key   q

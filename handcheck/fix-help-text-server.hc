# fix/help-text-server: /help is listed as "This help, or server's" in
# the / popup and the help overlay; /keys, ? and F1 keep "This help".
# aprond has a #General room of its own. In
# the help, a / starts the filter, so "//help" types the filter /help.

me    email me@hc.test

check "typing /he lists /help with the text that holds on either server"
  start
  see   "#General"
  type  "/he"
  see   "/help"
  see   "This help, or server's"

check "/keys opens the help; its filter /help shows the same text"
  key   ctrl+u
  type  "/keys"
  key   enter
  see   "HELP" in bold
  type  "//help"
  see   "filter: /help"
  see   "This help, or server's"

check "the filter /keys still reads This help"
  key   esc
  key   esc
  see   "INSERT"
  type  "/keys"
  key   enter
  see   "HELP" in bold
  type  "//keys"
  see   "filter: /keys"
  see   "This help"
  see-not "or server's"

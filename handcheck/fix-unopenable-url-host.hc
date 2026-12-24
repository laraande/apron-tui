# fix-unopenable-url-host: a URL that cannot be opened shows a look-alike
# host (the а in exаmple.com is Cyrillic, U+0430) as punycode. All are
# typed in the client: a link whose destination starts with an escape
# written as a reference, and an ftp:// URL. Then a scheme in capitals,
# which starts a link, and wss://, which does not (the а in bаnk.example is
# Cyrillic too).

me    email me@hc.test
user  bob guest Bob id bob
room  design by bob with me say "welcome to #design"

check "a link after an escape and an ftp URL show punycode in the pane"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "[a](&#27;[31mhttps://exаmple.com/)"
  key   enter
  see   "a <https://xn--exmple-4nf.com/>"
  type  "files ftp://exаmple.com/ here"
  key   enter
  see   "files ftp://xn--exmple-4nf.com/ here"
  see-not "exаmple"

check "the v view of the ftp URL shows punycode"
  key   esc
  key   v
  see   "VIEW" in bold
  see   "files ftp://xn--exmple-4nf.com/ here"
  see-not "exаmple"
  key   q

check "the v view of the link shows the escape and punycode"
  key   k
  key   v
  see   "VIEW" in bold
  see   "a <⟨ESC⟩[31mhttps://xn--exmple-4nf.com/>"
  see-not "exаmple"
  key   q

check "a scheme in capitals is a link, another scheme only shows punycode"
  key   i
  type  "both HTTPS://bаnk.example/ and wss://bаnk.example/ here"
  key   enter
  see   "both https://xn--bnk-6cd.example/ and wss://xn--bnk-6cd.example/ here"
  see-not "bаnk"

check "o lists the first alone"
  key   esc
  key   o
  see   "VIEW"
  see   "https://xn--bnk-6cd.example/"
  see-not "wss://"
  key   q

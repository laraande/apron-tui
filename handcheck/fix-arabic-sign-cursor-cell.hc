# fix-arabic-sign-cursor-cell: the input measures what it draws. A draft of
# 54 digits, each after U+06DD (the Arabic end of ayah, which is not drawn),
# is longer than a row at 44 columns (42 cells). Every digit is on the
# screen, over two rows, and the message is sent. The marks are in this file
# as typed. That the sent text still holds them is checked by the tests.

me    email me@hc.test

check "digits after U+06DD wrap with every digit on the screen"
  size  44x20
  start
  see   "#General"
  type  "۝1۝2۝3۝4۝5۝6۝7۝8۝9۝0۝1۝2۝3۝4۝5۝6۝7۝8۝9۝0۝1۝2۝3۝4۝5۝6۝7۝8۝9۝0۝1۝2۝3۝4۝5۝6۝7۝8۝9۝0۝1۝2۝3۝4۝5۝6۝7۝8۝9۝0۝1۝2۝3۝4"
  see   "› 123456789012345678901234567890123456789012"
  see   "  345678901234"

check "the message is sent, and the input is empty again"
  key   enter
  see-not "› 1234567890"
  see   "345678901234"

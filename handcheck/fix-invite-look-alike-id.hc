# fix-invite-look-alike-id: the question marks an ID that looks like the
# typed one, and cuts a long one so that its difference shows, against
# aprond. aIice (a capital I) is named alice, and so is found by
# /invite @alice. The second person's ID is their name's, but for its last
# character. #ops is a room you make. The question ignores keys for its
# first 500 ms, so each answer waits for a see-not, which takes a second.

me    email me@hc.test
user  alice guest alice id aIice
user  dana guest u3f2a9c10-7b1e-4c55-9d02-aa10ffee1234 id u3f2a9c10-7b1e-4c55-9d02-aa10ffee1235
room  lounge by alice with me say "alice was here"
room  den by dana with me say "dana was here"

check "/invite @alice marks the look-alike ID, and n sends nothing"
  start
  see   "#General"
  type  "/create ops"
  key   enter
  see   "#ops"
  type  "/invite @alice"
  key   enter
  see   "add alice (@aIice [≈]) to #ops? y/N"
  see-not "adding alice"
  key   n
  see   "nothing sent"
  see   "› /invite @alice"

check "a long ID that differs only at its end shows its end"
  # The line kept from the check before is cleared first.
  key   ctrl+u
  type  "/invite @u3f2a9c10-7b1e-4c55-9d02-aa10ffee1234"
  key   enter
  see   "@u3f2a…2-aa10ffee1235"
  see-not "adding"
  key   n
  see   "nothing sent"

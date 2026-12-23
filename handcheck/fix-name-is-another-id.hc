# fix-name-is-another-id: a name that is another user's ID is followed by
# the ID of the one who has the name, against aprond. mallory's name is
# "alice", which is the user_id of the user named Alice Smith. The `user`
# steps ask aprond for those IDs with `id`. #lounge lists after aprond's
# #General in the sidebar. The runner has no reaction step, so the v
# view's reactors are pinned by TestN86_ViewNameIsAnotherID.

me    email me@hc.test
user  alice guest "Alice Smith" id alice
user  mal   guest alice id mallory
user  bob   guest Bob id bob
room  lounge by alice with me mal bob say "Alice Smith was here"
post  mal lounge "the other one"
post  bob lounge "ask @mallory" mention mal

check "the author line says alice (@mallory), and Alice Smith has no ID"
  start
  key   ctrl+k
  type  "lounge"
  key   enter
  see   "Alice Smith was here"
  see   "alice (@mallory)" above "the other one"
  see   "Alice Smith" above "Alice Smith was here"
  see-not "Alice Smith (@"

check "a mention of mallory says @mallory alone"
  see   "ask @mallory"
  see-not "@mallory (alice)"

check "the v view's header says alice (@mallory)"
  key   esc
  key   k
  key   v
  see   "VIEW" in bold
  see   "the other one"
  see-not "ask @mallory"
  see   "alice (@mallory)  Today"

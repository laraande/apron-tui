# fix-sender-name-not-counted: a sender named only in their messages

Agreed: 2026-12-27
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A sender named only in their messages
does not count by name". Found by the code review of fix-shared-names-count
(2026-12-23), by reading the code; not seen in use. Severity: low. The user
lifted the hold on low bugs for it (2026-12-27).

Two users of one name must be told apart (spec 3.3.1; NOTES N86). The people
index does it for mentions, the typing part, `/invite` and `/remove`. For a
user it knows only as a sender, in a room with no member list, it asks for the
kept name alone (`buildPeopleIn`, `internal/client/people.go`). A message's
`from` is a recorded object, which is never merged into the kept users, so
where no listing, `user` notification or live join named the sender, the index
has no name for them.

Eve writes as Alice in #other, which has no member list. Mallory, a member
elsewhere, is also named Alice. Another room then shows `@mallory (Alice)`,
`Alice is typing…` and `adding Alice to #ops…`, as if there were one Alice.

## Reproducing test

In `internal/client/people_sender_name_test.go`, a new file. Both fail at the
brief commit:

```
mallory is named Alice, as eve's messages name her: not told apart
eve's name = "", want the one her message records
eve's newest message names her Alice; the index has ""
```

- `TestN86_SenderNamedOnlyInMessages`: through the loop, a room with a member
  list that holds mallory, named Alice, and a message of eve, recorded as
  Alice, in a room with no list.
- `TestN86_SenderRenamedInMessages`: eve writes as Eve, the index is built,
  then she writes as Alice. It needs both the name and the rebuild: the index
  counts eve already, so today nothing marks one.

Each first checks that its case is built. The builder may tighten the tests,
never weaken them.

## Intended behavior

- **F1** A sender with no kept name counts in the people index by their
  recorded name: the `from.name` of their newest message, the one with the
  greatest `message_id`, over all the rooms with no member list that the build
  visits and all the user IDs of their account. Not the greatest `log_id`: an
  edit may repeat the name of the time of posting (spec 3.3.1, 4.4). Where that
  message records no name, or an empty one, the sender has none.
- **F2** A kept name always comes first. One kept as cleared gives no name: the
  recorded one never replaces it. A user kept with no name field (N168) gets
  the recorded name, as in the pane, but you do not (`shownName` has this rule).
- **F3** For a user past the index's cap who is a member of one room and a
  sender in another, the member's name comes first, whichever room is visited
  first. A person of the index keeps their name as today, also an empty one.
- **F4** The recorded name is the sender's name in all that the index answers:
  `NameOf`, `RoomPeople`, `NameShared`, `NameTaken`. So the `@` popup lists and
  finds these senders by name, and a mention of one gets ` (Name)` after it
  when the name is unique. `/invite` and `/remove` still find only people of
  the index.
- **F5** A message that changes the recorded name of a sender with no kept name
  marks a rebuild, though the index counts them already. One that changes
  nothing marks none, nor does an older message from a history page, nor any
  for a kept name, a system identity or a room with a complete member list.
  Rebuilds stay at most one a `PeopleEvery`.
- **F6** The store keeps one name per sender and room as messages apply. No
  build reads the messages, and a build still makes one collision key of a name
  per user and visits what it does today. The name stays while the room holds
  any message of the sender, also when the message that gave it is trimmed or
  moved away, and goes with the last one.
- **F7** The bytes of these names count in the store's budget (`s.bytes`), so
  that many long names trim messages as other records do. The index cuts a name
  as a kept one is cut (`keptName`, 4 096 bytes).

## Code

- `internal/store/senders.go`: the set keeps each sender's name and the
  `message_id` it came from. `store.go` reads `from.name` in `msgHead` (a name
  that is no string must not drop the message). Leave the signature of
  `Senders` as it is and add a method that gives a sender's name and its
  `message_id`: tests on main call `Senders`.
- `internal/store/limits.go`, `dropRecord`, deletes a set too: its bytes go.
- `internal/client/people.go`: a new optional field of `peopleSrc` for the
  recorded name, used in the sender fallback of `buildPeopleIn`.
- `internal/client/message.go`, `applyDecoded`: the mark (F5).
- Tests: the reproducing tests and the Checklist's. `recount`
  (`internal/store/limits_test.go`) and `checkSenders`
  (`internal/store/senders_test.go`) also check the names: the only tests on
  main that change.
- `NOTES.md`: N86 (its bullet on the people index, the Tests list and the
  Tracker row) and N168, which says that nothing in the index takes a sender's
  `from`.
- `docs/DESIGN.md` §4.3: "one whose name only their messages give counts by
  `user_id` alone" goes, and the rule of F1 and F2 comes in. §9.10: the row on
  `senderSet` says that the names are counted and the rest is not.
- `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN86_SenderNamedOnlyInMessages` and `TestN86_SenderRenamedInMessages` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The newest message's name wins: across two rooms in either order of visit, for an account's earlier and newest ID, and when an edit of an older message (greater `log_id`) carries another name; a newest message with no name or an empty one gives none | F1 | test |
| C3 | Kept name first; a cleared one gives no name though the messages record one; a user kept with no name field gets the recorded one; you, kept so, get none | F2 | test |
| C4 | A member past the cap keeps the member's name, with the sender's room visited before and after; a person with an empty name stays without one | F3 | test |
| C5 | `RoomPeople` and `NameOf` give the recorded name; the `@` popup finds the sender by it; `Find` does not | F4 | test |
| C6 | A mention, the typing part, `/invite` and `/remove` add the ID to a name that only a sender's messages also give | F4 | test |
| C7 | A recorded name with an escape sequence, a bidi override or a line break reaches the `@` popup and the text after a mention only sanitized | F4 | test |
| C8 | Builds are counted: one for a changed name; none for the same name, an older message's name, a user with a kept name, a `~` sender, or a room with a complete list | F5 | test |
| C9 | The name stays after its message is trimmed or moved away while another message of the sender is held, and goes with the last one; a `from.name` that is no string drops no message | F6 | test |
| C10 | `TestSendersReadsAreNotTheMessages` and the visit bound tests pass unchanged | F6 | test |
| C11 | The byte total equals a recount with the names over random applies, edits, moves, trims and dropped rooms; long names past the budget trim messages | F7 | test |
| C12 | A name over 4 096 bytes is cut in the index at a character's start | F7 | test |
| C13 | N86's entry and Tracker row name both reproducing tests | Reproducing test | notes N86 |
| C14 | docs/DESIGN.md says what the Code section says | F1, F2, F7 | design |

No scenario: the client asks for the member lists of joined and not joined
rooms, and a server that supports `members` gives one for each (spec 4.2.1), so
the hand-check runner has no step that shows the bug. The tests above do,
through the loop.

## Out of scope

- The BACKLOG entry "Someone who changes their ID after being quoted counts as
  two people": its own fix.
- Merging a recorded object into the kept users (spec 3.3.1 forbids it), and
  N137, a kept name older than a later message's.
- The message pane's own rule for names (`shownName`, `RoomView.Names`).
- The other memory of `senderSet` that §9.10 lists.
- A sender in a room with a member list that does not name them (one who left,
  or past a truncated list): a list held never falls back to the senders.
- A sender seen only in an embedded `reply_to` marks no rebuild, as today.

## Stop and ask

- A test on main other than the two helpers named in Code has to change.
- A text on screen would change for a user who has a kept name.

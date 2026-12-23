# fix-shared-names-count: who else has a name is counted wrong

Agreed: 2026-12-23
Kind: fix

## Symptom

Two low bugs, one PR (a batch, picked by the user on 2026-12-23). Both
miscount who else has a user's name, which decides whether the `user_id`
is shown (spec 3.3.1). Their answers meet in `mentionName`
(`internal/ui/mentiontext.go`) and `typistName` (`internal/ui/typing.go`).
Both were found by reviews and probes; neither was seen in use. It fixes
these `docs/BACKLOG.md` Bugs entries:

1. "A mention's name ignores a user the people index knows only as a sender".
   One too few: `PeopleIndex.taken` reads `twins` and `ids`, which hold the
   index's people, not `extra` (the senders of a room with no member list,
   and the members past the index's cap). So `@mallory (Alice)`,
   `Alice is typing…` and `adding Alice to #ops…` show while the client
   knows another Alice.
2. "One account's earlier and current user_id count as two people".
   One too many: the pane keys the owners of a name by `user_id`
   (`noteOwner`, `internal/ui/pane.go`). While it holds messages of a guest
   who registered, under both IDs, the author lines read `Ada (@guest_1234)`
   and `Ada (@ada)`, a mention loses its name, and the status bar says
   `@ada is typing…`, though nobody else is named Ada. The client knows the
   link (`keptUsers.newest`); the UI is not told.

A mention never gets a name equal to its ID ignoring case, so the entry's
example `@ada (Ada)` can't show: the tests name her `Ada L`.

## Reproducing test

Each fails at the brief commit. The builder may tighten them, never weaken
them. A throwaway prototype passed them all.

### Bug 1: "A mention's name ignores a user the people index knows only as a sender"

- `internal/client/people_room_test.go`: `TestPeopleIndexSenderHasTheName`
  (new), and `TestPeopleIndexNameTaken` and `TestPeopleIndexNameIsAnotherID`,
  which pinned the bug and now expect a sender to count.
- `internal/ui/sendertwin_test.go`: `TestN86_MentionNameIsASenders`,
  `TestN187_SenderHasTheTypistsName` and `TestN86_InviteNameIsASenders`. Their
  index is built past its cap, the one way for a UI test to fill `extra`;
  `checkSenderTwin` fails if that stops being so.

The "false" cases reach the new code: a sender's own name and ID, a user who
is a member and a sender, and a sender under an earlier ID.

### Bug 2: "One account's earlier and current user_id count as two people"

They don't build until `RoomView` has the field `Newest` (F3).

- `internal/client/viewnewest_test.go`: `TestN87_RoomViewNewest` and
  `TestN87_NewestOfQuotes`.
- `internal/ui/earlierid_test.go`: `TestN86_EarlierIDIsOnePerson`,
  `TestN87_MentionBesideAnEarlierID`,
  `TestN187_EarlierIDInThePaneIsTheTypist`,
  `TestN86_ViewEarlierIDIsOnePerson`, `TestN87_LinkRedrawsThePane` and
  `TestN87_QuotedEarlierID`.
- `internal/ui/typing_test.go` loses the test that pinned the bug
  (OwnEarlierIDInThePaneShownByID); the new typing test holds its cases.

## Intended behavior

- **F1** A user the index knows only as a sender, or as a member past its
  cap, counts like its people, by name and by `user_id`, in `NameShared`,
  `NameTaken` and `Twin`. A user's own name and ID never count against them,
  and one who is a person and a sender counts once.
- **F2** So where such a user has the name: a mention in message text shows
  `@mallory` alone, the status bar `@mallory is typing…`, and `/invite` and
  `/remove` say `Alice (@mallory)`. No new words; each text is cut and
  wrapped as today.
- **F3** `RoomView.Newest` (`map[string]string`) gives, for each user its rows
  show (the users `Names` covers: authors, quoted authors, reactors) whose
  `user_id` is an earlier one of an account, the newest one
  (`keptUsers.newest`); nil when there is none. It has no entry for a user
  under the newest ID, nor for an earlier ID that no row shows. `viewSum`
  covers it, so a link that changes no name sends the view again.
- **F4** The pane counts an owner of a name under the newest `user_id`, in
  the author lines, quotes, mentions, the typing part and the `v` view. One
  account under two IDs is one person: `Ada`, with no ID. Your own account
  too.
- **F5** The ID shown does not change: when another account has the name,
  each line keeps the ID its message has (`Ada (@guest_1234)`, `Ada (@ada)`,
  `Ada (@eve)`). An earlier ID stays taken: another user named `guest_1234`
  still shows as `guest_1234 (@mallory)`.
- **F6** IDs the client does not link (a link never seen, or past the 64 kept)
  are two people, as today.
- **F7** When the link arrives, the author lines and the mentions already
  drawn follow, with the messages unchanged.
- **F8** If one account reacted under both IDs, the `v` view names it twice
  (`Ada, Ada`), as the count is 2; the IDs no longer follow.

## Code

- `internal/client/people.go`: the build counts `extra`'s keys in `twins` and
  `ids`, for those who are no person; `taken` takes off the user's own keys
  for a sender too; the comments (F1).
- `internal/client/view.go`, `internal/client/users.go`: `Newest`, `viewSum`
  (F3).
- `internal/ui/pane.go`, `internal/ui/viewoverlay.go`,
  `internal/ui/mentiontext.go`: owners under the newest ID; `nameOwned`
  compares the newest ID of its user (F4). `addOwners` also serves the room
  names (`internal/ui/rooms.go`), which don't change.
- `internal/ui/typing.go`: the comment on `typistName`.
- `docs/DESIGN.md`: 4.3 (who counts, for authors and mentions; the sentence
  that points to BACKLOG goes), 4.6 (the build's cost), and the people index
  row in 9.10: one more collision key, of the whole kept name, for each such
  sender per build.
- `docs/GUIDE.md`, typing: "That can be the same person: …" goes.
- `NOTES.md`: N86, N87 and N187, with their Tests lists and Tracker rows.
- `docs/BACKLOG.md`: the two entries go, each in its own bug's commit.
- Commits: bug 1, then bug 2, each with its code, docs and BACKLOG entry;
  then `docs(notes)`.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The six tests of bug 1 and the eight of bug 2 fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A sender counts by name and by ID; never against themselves, and once when also a member or under an earlier ID | F1 | test TestPeopleIndexSenderHasTheName; test TestPeopleIndexNameTaken |
| C3 | A mention, the typing part, `/invite` and `/remove` tell a member from a sender of the same name | F2 | test TestN86_MentionNameIsASenders; test TestN187_SenderHasTheTypistsName; test TestN86_InviteNameIsASenders |
| C4 | `Newest` holds authors, quoted authors and reactors under an earlier ID and nobody else, one hop to the newest; a link with no name change sends the view | F3 | test TestN87_RoomViewNewest; test TestN87_NewestOfQuotes |
| C5 | One account under two IDs shows as `Ada` in author lines, yours too, in the `v` view, and when typing; a mention keeps its name | F4 | test |
| C6 | Another account with the name is told apart from both IDs, each line with its own ID; a user named as the earlier ID too | F5 | test TestN86_EarlierIDIsOnePerson |
| C7 | IDs not linked show as today, in the author lines and the typing part | F6 | test |
| C8 | The link's arrival redraws the author lines and a drawn mention | F7 | test TestN87_LinkRedrawsThePane |
| C9 | A reactor listed under both IDs of one account shows as `Ada, Ada` | F8 | test |
| C10 | `handcheck/fix-name-is-another-id.hc` still passes: two people with one name are told apart in the pane, a mention and the `v` view | F5 | hc fix-name-is-another-id.hc |
| C11 | N86 says that senders count and that one account's IDs are one person; it and its Tracker row name the new tests | Reproducing test | notes N86 |
| C12 | N87 names `RoomView.Newest` and its tests, in the entry and its Tracker row | Reproducing test | notes N87 |
| C13 | N187 no longer lists the two gaps; it and its Tracker row name the new tests and not the removed one | Reproducing test | notes N187 |
| C14 | DESIGN 4.3, 4.6 and 9.10 say who counts and what the build costs | F1 | design |
| C15 | The guide no longer says that a registered guest shows as the `@user_id` | F4 | readme |

## Out of scope

- A quoted author under an earlier ID whom no row of the view shows (the
  draft's or an outbox row's copy of a message no longer loaded): counted
  under the ID the copy has, as today, unless the view's `Newest` has it.
- The names of rooms named after their people, which come from the member
  lists (N85, N87).
- The second after a link in which the people index still lists the earlier
  ID (N187).
- `@guest_1234` in a text keeps that ID, and gets no name once the index has
  the new one.
- A room whose member list the server cut short (`member_count`): the index
  counts no senders there, so one the list leaves out still doesn't count.
- A new hand-check scenario. For bug 2 the runner has no step that changes a
  user's ID; for bug 1 aprond always sends a member list, and the index
  counts senders only where none came.

## Stop and ask

- Any change to which ID is shown (F5), or any new words.
- A cost past one collision key per sender and index build.
- An existing test or golden, other than those named above, that would have
  to change.

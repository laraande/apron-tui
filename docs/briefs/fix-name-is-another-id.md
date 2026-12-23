# fix-name-is-another-id: a name that is another user's ID passes for them

Agreed: 2026-12-22
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A name that is another user's
user_id is shown with no ID".

docs/DESIGN.md §4.3 shows an author as `Name (@user_id)` when another
known user has the same collision key as their name, "or the same key as
that user's `user_id`". Only the first half is built. With `alice` known
under the name `Alice Smith`, mallory sets the name `alice`, and then:

- mallory's messages and quotes of them are headed `alice`
  (`paneData.twin`, `internal/ui/pane.go`), in the `v` view too, where
  the reactors have the same gap (`viewAuthor`, `whoReacted`,
  `internal/ui/viewoverlay.go`);
- a mention of mallory reads `@mallory (alice)` (`mentionName`,
  `internal/ui/mentiontext.go`);
- the texts of `/invite @mallory` and `/remove @mallory` say `alice`
  (`personWords`, `internal/ui/invite.go`);
- a private room named after its people is called `alice` in the sidebar
  (`peopleName`, `internal/ui/rooms.go`). The entry does not name this
  place: found while writing this brief.

Found by the code review of M3.9b1, 2026-12-22, by reading the code; not
seen in use. Severity: medium, since anyone who can choose their name can
pass for the user whose ID it is.

## Reproducing test

These fail at the brief commit:

- `TestPeopleIndexNameIsAnotherID` (`internal/client/people_room_test.go`)
- `TestN86_AuthorNamedAsAnotherID` and `TestN86_AuthorNamedAsYourID`
  (`internal/ui/authors_test.go`)
- `TestN86_ViewNameIsAnotherID` (`internal/ui/viewoverlay_test.go`)
- `TestN86_MentionNameIsAnotherID` (`internal/ui/mentiontext_test.go`)
- `TestN86_InviteNameIsAnotherID` (`internal/ui/invite_test.go`)
- `TestN86_PeopleNamedAsAnotherID` (`internal/ui/rooms_test.go`)
- `TestInviteByName` (`internal/ui/invite_test.go`) and
  `TestN86_OutboxRowsUnderKeptName` (`internal/ui/outbox_test.go`), which
  were on main and expected the bug: a user named `Carol` beside the ID
  `Carol`, and one named `Lars` beside your ID `lars`. The brief's commit
  changes that one expected text in each.

```
people_room_test.go:237: NameShared("mallory") = false, want true
people_room_test.go:241: Twin({UserID:mallory Name:alice}) = false, want true
invite_test.go:2085: /invite @mallory: waiting "adding alice to #ops…",
    want "adding alice (@mallory) to #ops…"
rooms_test.go:686: r2: "alice", want "alice (@mallory)"
```

Each has alice (`Alice Smith`) and a user named `alice`, or you and a user
named as your ID. Each no-change case is in the same data, so it reaches
the new comparison: the ID's owner (`Alice Smith`), and `Bo`, whose name
is their own ID `bo` but for its case. In the index's test `cy` is named
`sam`, the ID of a user known only as a sender. The mention's second half
has alice only among the pane's authors, not in the index.

## Intended behavior

In each place the users compared stay the ones compared today (NOTES
N86). What is new is that each counts with their `user_id`'s collision key
(`sanitize.Key`) as well as their shown name's. "Told apart" is today's
form, `Name (@user_id)`: no new text.

- **F1** In the pane, an author line and a reply quote tell a name apart
  when it has the key of the `user_id` of another author of the view, of a
  quoted author, or of you. The rows that name an author through the same
  function (your outbox rows, the reply and reaction boxes) follow.

  ```text
  alice (@mallory)  09:10
  ↪ alice (@mallory): first
  ```

- **F2** The `v` view does so with the message's reactors counted too, in
  its header, its quote and the names of who reacted.
- **F3** A mention's name is left out when it is the ID of another person
  of the people index or of another of the pane's owners: `@mallory`, not
  `@mallory (alice)`.
- **F4** The texts of `/invite` and `/remove` tell the name apart when it
  is the ID of another person of the index.

  ```text
  adding alice (@mallory) to #ops…
  ```

- **F5** A room named after its people does so among the members compared
  today: those of all such rooms of the server, and you.
- **F6** A user's own ID never counts against them: `Bo` with the ID `bo`
  stays `Bo`. The owner of the ID keeps their name alone: `Alice Smith`.
  In a room name, a member shown by their own ID still gets it repeated,
  as before this fix, when another of the users compared is *shown by a
  name* with the same key: two private rooms with `alice` and `aIice`,
  neither with another name, stay `alice (@alice)` and `aIice (@aIice)`.
  One whose ID alone looks like theirs (`u_l7`, named Vera, beside `u_17`)
  adds nothing.
- **F7** The status bar's typing part takes the pane's authors from the
  same owners, so a typist whose name is the ID of an author the index
  does not hold is shown by the ID (N187's form). The people of the index
  and the other typists count there as they do now.
- **F8** An ID that follows a name is never pushed out by the name (the
  user, 2026-12-22, after the reviews; the same gap was on main). The name
  is cut, ending in `…`, not the ID. In an author line, a reply quote and
  the `v` view (its reactors too), `Name (@user_id)` still takes 64 cells
  at most: the ID gets up to 40 of them and is cut only past that, the name
  the rest. A name of few cells and very many bytes hides no ID either.
  Nor does padding: `sanitize.Ident` takes the blank U+2800 as white space
  (a run is one space, none at either end), so `alice` followed by any
  number of them is `alice`, with the same collision key.

  ```text
  3f2a9c10-7b1e-4c55-9d02… (@77777777-7b1e-4c55-9d02-aa10ffee9999)
  ```

- **F9** In the name of a room named after its people, a name and its ID
  are cut as in an author line (F8), so the room switcher still finds the
  room by the name. The whole room name keeps its 64 cells: with several
  members, its end is still cut. The sidebar's narrow column cuts a long
  name as before, its ID with it; the switcher and the header show it.
- **F10** The texts of `/invite` and `/remove` cut the name to 40 cells and
  then add the ID, for a person given by their exact ID as for one found by
  name (docs/briefs/M3.2a5.md, B10: the ID cut to 20 cells, with its mark).
  This replaces the cut of the whole to 40 cells in that brief's B3. When
  no ID is added, nothing changes.

No path here waits, asks or has work in flight, so there is no table of
states and inputs.

## Code

- `internal/client/people.go`: `NameShared` and `Twin` read `ids` as
  `NameTaken` does (F3, F4). The three can share one body.
- `internal/ui/rooms.go`: `addOwners`, which the pane's owners
  (`ownNames`) and the room names share, notes each user under both keys
  (F1, F5). `internal/ui/viewoverlay.go`: `reactorOwners` does the same for
  the reactors (F2). A user whose two keys are equal is one owner of it.
- `ownNames` runs on every build of the pane: work out a user's keys once
  per build, not once for each of their messages.
- `ownersEqual` and `ownGen` then see an ID come or go as they see a name,
  so the cached bodies with mentions are drawn again.
- Tests: the reproducing ones, one for F7 and one for C5. The brief's commit
  also gives you the ID `u_1` in `TestN86_YouCountUnderKeptName`
  (`internal/ui/authors_test.go`), which passes before and after: another
  author there was named as your ID by accident. A trial of this fix on
  2026-12-22 passed every other test of `internal/client`, `internal/ui`
  and `cmd`, so no other test should change.
- F8 to F10: one helper joins a cut name and its ID, for `authorName`,
  `peopleName` and `personWords`, and does not put the joined text through
  `sanitize.Ident` again, whose cell and byte bounds cut the end.
- NOTES.md: N86's interim answer says that IDs count, in each place, and
  lists the new `TestN86_` tests, with its Tracker row. docs/DESIGN.md
  §4.3 already states the rule; its mention paragraph names `NameShared`
  and gets the ID half. docs/BACKLOG.md: the entry is removed.
- docs/GUIDE.md, on `/invite`, says when the ID follows a name: "when
  another person has the same name" gains "or has it as their ID".

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The nine reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The author line and the quote show `alice (@mallory)`, also for `Alice`, for a Cyrillic look-alike, and for a name that is your ID | F1 | test TestN86_AuthorNamedAsAnotherID; test TestN86_AuthorNamedAsYourID |
| C3 | The `v` view tells the author apart from a reactor's ID, and a reactor from the author's ID | F2 | test TestN86_ViewNameIsAnotherID |
| C4 | A mention gets no name that is another's ID, whether the index or only the pane knows that user | F3 | test TestN86_MentionNameIsAnotherID |
| C5 | A mention already drawn loses its name when the ID's owner becomes an author of the pane, with the index and the message unchanged | F3 | test |
| C6 | `/invite` and `/remove` say `alice (@mallory)` | F4 | test TestN86_InviteNameIsAnotherID |
| C7 | A room named after its people says `alice (@mallory)`, within a room, across rooms, and against your ID | F5 | test TestN86_PeopleNamedAsAnotherID |
| C8 | A name that is the user's own ID, and the ID owner's name, get no ID added, in each place | F6 | test |
| C9 | A typist named as the ID of an author only the pane knows shows as `@mallory` | F7 | test |
| C10 | N86 says that IDs count, in each place, and it and its Tracker row name the new tests | Reproducing test | notes N86 |
| C11 | DESIGN §4.3's mention paragraph names the ID half | F3 | design |
| C12 | The guide's sentence on `/invite` names the ID half | F4 | readme |
| C13 | `handcheck/fix-name-is-another-id.hc`: against aprond, with `alice` named "Alice Smith" and `mallory` named "alice", the author line and the `v` view say `alice (@mallory)`, a mention says `@mallory` alone, and `Alice Smith` has no ID | F1 | hc fix-name-is-another-id.hc |
| C14 | Two private rooms with look-alike IDs, no other names, say `alice (@alice)` and `aIice (@aIice)`; `u_17` beside Vera (`u_l7`) stays `u_17` | F6 | test |
| C15 | The author line, the quote, and the `v` view's header and reactors show the ID after a name of 64 cells, one padded with 58, 60 or 200 U+2800, one that is a UUID (with a UUID as the ID, whole), and one of about 2 000 bytes in few cells; an ID past 40 cells is cut and leaves the name its cells | F8 | test |
| C16 | A room named after one such person shows the ID; the switcher finds the rooms of two people both named `Alexandra Constantinou` by `constantinou`; no name without an ID is cut | F9 | test |
| C17 | `/invite` and `/remove` show the ID after such names, for a person given by their exact ID, in the waiting, done and error texts | F10 | test |
| C18 | DESIGN and N86 say that the name is cut and not the ID, in each place; the guide wherever it describes the cut | F8 | design |

## Out of scope

- Which users are compared (N86's open question). An author line is
  compared with the pane's users only, so mallory is headed `alice` while
  the view holds nothing from alice, as with two equal names today.
- A user the index knows only as a sender, and one account's earlier and
  current ID: each has a Bugs entry of its own.
- The look-alike mark `[≈]` on an author's ID (docs/BACKLOG.md).
- `tail` and `pipe`, which show no ID beside a name.
- The one-line labels that cut an author again to a small width: the REPLY
  badge (16 cells) and the title of the reaction picker on a narrow screen;
  and any line a narrow terminal cuts, the `/invite` texts with a name of
  hundreds of bytes a character on 41 to 49 columns among them.

## Stop and ask

- Any new wording, or a case where an ordinary user would get an ID beside
  their name that F1 to F5 don't call for.
- An existing test or golden that would have to change.

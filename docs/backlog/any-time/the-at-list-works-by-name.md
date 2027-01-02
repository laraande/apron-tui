# The `@` list works by name, as in the web client

- **Kind:** enhancement
- **What:** the `@` list (slice M3.3a2) finds a person by the start of
  their ID or name, but its rows put the ID first and the name dim, it
  closes at a space, so a name of two words can't be typed in full, and
  it never lists someone outside the room. apron-web puts the name first
  with the typed letters highlighted, keeps matching past a space, and
  lists people it knows outside the room last, marked "Not in room".
  After a choice its input shows the person's name (`@tui bot`) and sends
  `@user_id`; ours shows the raw `@user_id`.
- **Proposal:** three pull requests.
  1. The name first, the ID dim after it, and the letters that match
     highlighted; the ID alone where there is no name to show. The ID is
     never left out, also when the name is another person's ID. The
     look-alike marks stay, and a choice still inserts `@user_id`. The
     list stays open past a space while a name still starts with what is
     typed, and closes when none does, so `Enter` sends ordinary text.
  2. In the input, a chosen person is drawn as `@` and their name, in the
     mention color, and is one unit for the cursor and Backspace. The text
     sent still has `@user_id`. The ID is drawn as now where the name is
     like another known person's name or `user_id` (names are free text,
     spec 5.3, so one can copy another's ID; `NameShared` tells), where it
     starts with `~`, `@` or `#`, or where there is no name to show.
  3. After at least one character, the people known on the server who are
     not in the room, after the members, dim and marked `not in room`;
     none while the room's member list is incomplete. A choice mentions
     the person and doesn't add them to the room. This changes the rule
     of M3.3a1 that a message never carries a mention of a non-member, so
     its brief settles what an ID typed by hand does.
- **Still open (the user is thinking about it, 2027-01-01):** how a
  picked name looks in the input. Three forms were discussed:
  - `@tui bot`, with the ID in its place where the name could be taken for
    someone else (part 2 above; the recommendation: as in apron-web);
  - `@@tui bot`, so that a name never looks like an ID. Only on screen:
    spec A.3 has no `@@`, and apron-web reads none as a mention. Two
    people with one name still need the ID;
  - `@tui bot (bot_1234)`, the ID always there and dim: the safest, but
    long on a phone.
- **Other terminal clients** (from their source and docs, 2027-01-01, not
  every file read; none was seen to use `@@`):
  - iamb (Matrix): `Tab` after `@`; the input gets the name and the ID,
    `[User 2][@user2:example.com]`.
  - gomuks (Matrix): `Tab`, switched off in its current source; the code
    that is commented out put in the name as a link that holds the ID.
  - discordo (Discord): `@` opens a list and `Tab` completes; what the
    input then shows was not confirmed.
  - wee-slack (Slack): `Tab` puts in the nickname, with or without `@`;
    how two people with one name are told apart was not confirmed.
  - WeeChat (IRC): `Tab` puts in the nickname, which on IRC is the ID.

  Matrix has names and IDs apart, as Apron does, and both of its clients
  keep the two together in the input.
- **Why later:** M3.3 is done, and the work of M4 comes first (asked for
  by the user, 2027-01-01).
- **Done when:** `@tui b` finds a member named "tui bot", whose row
  starts with the name, its typed letters highlighted; choosing them
  shows `@tui bot` in the input and sends their `@user_id`; someone
  named as another person's ID is shown by their own ID there; a known person
  outside the room is listed last and marked, and choosing them sends
  the mention; tests cover each, and the guide's "Completing a person"
  says so.

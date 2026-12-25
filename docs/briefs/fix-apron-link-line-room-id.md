# fix-apron-link-line-room-id: a link's line names a look-alike room

Agreed: 2026-12-24
Kind: fix

## Symptom

In the `o` view, the line of an Apron link to a known room you are not in
names the room by its title alone, also when that title reads as another
room's. With `#General` in the sidebar, a link to another room `r9` titled
`General` says `Apron link · not joined · #General`, and `Enter` on it says
`copied; you are not in #General: /join r9`. The message itself draws `#r9`
in that case (docs/DESIGN.md §4.3), and so does that room's own line in the
view. The name comes from `apronRoom` (`internal/ui/apronlink.go`), which
takes the learned title without asking whether it can name one room.

This is the docs/BACKLOG.md Bugs entry "An Apron link's line names a room by
a title that looks like another's", found by the code review of M3.10g
(2026-12-24), there since M3.10d. Severity: low. The line says `not joined`
first, and `Enter` goes nowhere. The user decided on 2026-12-24 to work this
low entry before M3 ends.

The entry's own rule (the ID wherever `learned.titles` has no title) is too
wide: a title that is the ID ignoring case has none there either, and the
line of room `lab` titled `Lab` would change to `#lab` for nothing.

## Reproducing test

Both are in `internal/ui/apronlookalike_test.go`, fail at the brief commit
in each of their six cases, and share the table `alikeCases`: a title that
is a joined room's, one that is another known room's, one that could read
as a user (`~bob`), a private room, a thread after its room, and a thread
whose room is not in the sidebar.

`TestApronLineNamesLookAlikeByID` compares the whole host line. The first
case:

```
host line "Apron link · not joined · #General, a message",
want "Apron link · not joined · #r9, a message"
```

`TestApronEnterNamesLookAlikeByID` presses `Enter` and compares the bar's
text and its short form:

```
bar "copied; you are not in #General: /join r9",
want "copied; you are not in #r9: /join r9"
```

The builder may tighten them, never weaken them.

## Intended behavior

- **F1** The host line of an Apron link to a known room or thread you are
  not in names it by its ID, without its title, when the title is one the
  message does not draw in place of the ID (§4.3: another room's title or
  ID, or one that could read as a user, a role or two rooms):
  `Apron link · not joined · #r9, a message`. A private room keeps its lock
  (`🔒 r9`), and a thread keeps its room before it (`#ops › t9`), or stands
  alone when that room is not in the sidebar (`#t9`).
- **F2** The text after `Enter` names it in the same way, in both its forms:
  `copied; you are not in #r9: /join r9`, and `copied; you are not in #r9`
  where the bar has no room for the rest; for a room on another server
  `copied; you are not in #r9 on Home Lab`.
- **F3** A title that is the ID ignoring case is kept as today: room `lab`
  titled `Lab` is `#Lab`. So is every title that the message draws.
- **F4** The texts of `/join` do not change: `/join r9` still says
  `joining #General…`, then `joined #General`, as `/join` with a title does.
- **F5** The ID reaches the screen only through `sanitize`. The line is cut
  as today: at 44 columns `Apron link · not joined · #1724803200042` takes
  40 cells and is whole, and a longer name is cut at its end.

## Code

- `internal/ui/apronlink.go`: `apronRoom` or its callers `apronLead` and
  `apronWhy` (F1, F2). `joinFind` (`internal/ui/join.go`) calls `apronRoom`
  too, and must keep the title (F4). `otherTitle`
  (`internal/ui/roomtitles.go`) already leaves out a title that is the ID
  ignoring case (F3). How is the builder's choice.
- Tests: the reproducing tests. No existing test changes;
  `TestJoinHostileName` fails if F4 is missed.
- docs/DESIGN.md §9.3, "Apron links": the host line's paragraph, and the
  sentence "A learned title names a room in the `Enter` text of an Apron
  link too".
- docs/GUIDE.md, "Apron links": the paragraph on the `o` list's host line.
- docs/BACKLOG.md: the Bugs entry goes, in the fix's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestApronLineNamesLookAlikeByID` and `TestApronEnterNamesLookAlikeByID` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The line follows the title: a rename in `updated` that ends the clash brings the title back when the view is opened again, and one that makes a clash brings the ID | F1 | test |
| C3 | A link to a look-alike room on another listed server names it by its ID in the line and after `Enter`; the clash is looked for on that server, not on the message's | F1, F2 | test |
| C4 | Room `lab` titled `Lab` stays `#Lab` in the line and after `Enter`, and a title that only one room has stays | F3 | test |
| C5 | `/join r9` for the look-alike room still says `joining #General…`, and `joined #General` at the answer | F4 | test |
| C6 | A look-alike room whose ID is as hostile as a link that can be read allows (`proto.ValidOpaqueID`: bidi overrides, wide characters, thousands of bytes): nothing unsafe in the line or the bar, and neither is wider than the screen, at 100 and 44 columns | F5 | test |
| C7 | Golden of the `o` view at 44 columns: an Apron link to room `1724803200042` titled `General` beside a joined `#General` | F1, F5 | golden |
| C8 | In rex: with `#General` renamed and left, and `#design` given its new title, `o` on a link to it shows `not joined · #general`, and `Enter` says `you are not in #general: /join general` | F1, F2 | hc apron-link-line-room-id.hc |

## Out of scope

- The line of a link to a room you are in: it names the room as the sidebar
  does, and has no `not joined`.
- The room before a thread's name, when two joined rooms share its title.
- An ID that itself reads as another room's title: there is no better name
  to give, and the address under the line tells them apart.
- The titles in the switcher's `not joined` list and in `/join`'s texts.

## Stop and ask

- Any other wording than F1 and F2 give.
- A change to how a message draws a `#room_id`, or to the short labels.

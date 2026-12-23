# fix-rename-lost-reply-words: a room write that may have been done says so first

Agreed: 2026-12-23
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A change's lost reply does not say
it may have changed already".

A `/rename` or `/topic` that was written and got no usable answer says
`/rename #x failed: may not have been sent: …; it is in the input
history`, with no word that the room may have changed. `changeFailedWords`
(`internal/ui/rename.go`) adds those words only for `NoRoomsCapability`.
Severity low; the user chose on 2026-12-23 to work it before M3 ends.

Reading the code on 2026-12-23 added two things to the entry:

- `/create`, `/create-private` and `/thread` have the same gap
  (`commandsFailed`, `internal/ui/command.go`), though DESIGN's `/create`
  row promises the words. It matters more there: typing one again makes a
  second room.
- `/invite` and `/remove` do say it (`memberFailedWords`,
  `internal/ui/invite.go`), but at the end of the line, where the status
  bar cuts it below about 130 columns. The user chose to put the words
  first, for all seven commands.

The entry is wrong on one point: it wants the words for `Expired` too. A
change of a room reaches `Expired` only after its check
(`roomSetWrite.check` in `stepCheck`, then `stepExpire`,
`internal/client`) read the room's record on the new connection and found
the change not there; one that went through ends as `already has that
name`. So there `it may have changed already` would nearly always be
wrong, and the user kept today's words for it. A create has no such check
(`stepSetsState`), and an add's or remove's reads nothing.

## Reproducing test

Four tests of `internal/ui` get new cases, or new words in cases they
have, and fail at the brief commit: `TestRoomChangeFailed`
(`rename_test.go`), `TestCreateEndTexts` (`create_test.go`),
`TestThreadEndTexts` (`thread_test.go`) and `TestInviteRemoveFailed`
(`invite_test.go`). One line of each kind:

```
rename_test.go:546: "/rename incidents": bar "/rename #incidents failed:
  may not have been sent: the server's answer was not understood; it is
  in the input history", want "/rename #incidents failed: it may have
  changed already: the server's answer was not understood; it is in the
  input history"
rename_test.go:555: "/rename incidents": cut at 80 columns
```

Each feeds the shell a failed entry with the cause and `MayBePosted`, and
reads the status bar's text. The cases that keep today's words reach the
code the fix changes: an `Expired` change with `MayBePosted` set, and an
`OtherUser` one never written.

## Intended behavior

`<may>` is `it may have <did> already`, with `did`'s words: `changed`,
`been created`, `been added`, `been removed`. `<reason>` is what follows
`may not have been sent: ` today: `no answer before the connection
dropped`, `the server's answer was not understood`, `signed in as another
user` or `your account's user id changed`.

- **F1** `/create`, `/create-private`, `/thread`, `/invite` and `/remove`
  that failed as `Expired`, `InvalidReply` or `OtherUser` with
  `MayBePosted` say `<line> failed: <may>: <reason>; it is in the input
  history`, as in `/create #vault failed: it may have been created
  already: no answer before the connection dropped; it is in the input
  history`.
- **F2** `/rename` and `/topic` say the same for `InvalidReply` and
  `OtherUser` with `MayBePosted`: `/rename #incidents failed: it may have
  changed already: the server's answer was not understood; it is in the
  input history`.
- **F3** `/rename` and `/topic` that failed as `Expired` keep today's
  words: `/rename #incidents failed: may not have been sent: no answer
  before the connection dropped; it is in the input history`.
- **F4** Nothing else changes: an entry without `MayBePosted`; the
  `NoRoomsCapability` texts (`…; it may have changed already`, N146 and
  N158); a stall's `dropped, no reply in 30 s; …`; `/join`, `/leave`,
  `/nick`, commands, posts, saves and reactions; the warning style; and
  `; it is in the input history` left out when the line was not saved.
- **F5** (added 2026-12-23, the user's answer to the code review's
  question) A write the server answered only with `retry_after` did not
  run (N113), so it is not marked `MayBePosted` when it fails as
  `OtherUser`: it reads as one never written, `/create #vault failed: may
  not have been sent: signed in as another user; it is in the input
  history`. This holds for every kind of write in the outbox: room
  writes, posts, saves and reactions. One with a write that may have run
  keeps the mark: unanswered, in flight at a later write after a
  `retry_after`, or marked before. A post refused, then queued again by
  `R` and not written since, stays unmarked, as today.
- **F6** (added 2026-12-23, the user's answer to the re-check's findings)
  A `retry_after` that arrives after the change of user holds as one that
  came before it: when the entry's own user comes back within the wait,
  the write goes again only once the wait is over. `R` as the new user
  still drops the wait. A `/rename` answered so, whose room has the title
  already when its user is back, ends as `already has that name`, since
  none of its writes ran.

Every cause by command, each cell the rule that decides it:

| Cause | creates, `/invite`, `/remove` | `/rename`, `/topic` |
|---|---|---|
| `Expired` (always `MayBePosted`) | F1 | F3 |
| `InvalidReply` (always `MayBePosted`) | F1 | F2 |
| `OtherUser`, written | F1 | F2 |
| `OtherUser`, written, each write answered `retry_after` | F5 | F5 |
| `OtherUser`, never written | F4 | F4 |
| `NoRoomsCapability` | F4 | F4 |
| any other | F4 | F4 |

Width: the status bar cuts the line at its end, as today. At 80 columns
`<may>` shows whole after a short name; a title near its 40-cell cap can
still cut it. At 44 columns the line is cut before `<may>`, at about
`/rename #incidents fail…`; the user accepted that.

No key, state or order of events changes, only the words of an entry that
has already failed, and for F5 its mark.

## Code

- `internal/ui/command.go`, `rename.go`, `invite.go`: one helper for the
  `<may>: <reason>` words, used by the create, change and member cases of
  `commandsFailed`, rather than a copy in each. `failWords` itself keeps
  its words: posts, saves and reactions draw them in rows.
- `internal/client/outboxidentity.go`: `otherUser` marks an entry only
  when it was written since it was last queued (`e.written`) and a write of
  it may have run (`e.ran()`). `ran()` alone is not enough: a post's counts
  outlive `R`. The comments that say `OtherUser once written`
  (`internal/client/outbox.go`) follow.
- `internal/client/outboxreply.go`: `refusedAfterIdentityChange` counts a
  `retry_after` as not run (F5) and keeps its wait (F6), clamped as
  `retryAfter` does.
- Tests: the four above, and a golden of the status bar. For F5, new ones
  in `internal/client`, red before the change; an entry built by hand in a
  test there that means a write that may have run gets `writes: 1`.
- docs/DESIGN.md: the rows of `/create`, `/rename`, `/invite` and
  `/thread` in section 8.7, and section 8.15 where it gives these texts.
- NOTES.md: N124 quotes a create's lost reply; N4 and N114 name the tests
  of the three causes. N146's and N158's texts stand.
- docs/BACKLOG.md: the entry is removed, and so is "A rate-limited write
  reads as maybe done once another user is signed in" (F5). NOTES.md N113
  or N114 says F5's rule.
- Merged briefs (`docs/briefs/M3.2a2.md` to `M3.2a4.md`) keep the old
  words: they are not edited.

No new hand-check scenario: the runner has no step that loses a reply
(its `server restart` signs the account out and empties the server), so C7
is by hand. C8 plays the room-change scenario there is, for the ends that
must not change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRoomChangeFailed`, `TestCreateEndTexts`, `TestThreadEndTexts` and `TestInviteRemoveFailed` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | A create, a thread, an add and a remove say `<may>: <reason>` for `Expired`, `InvalidReply` and a written `OtherUser`, also with `SameAccount` | F1 | test |
| C3 | `/rename`, `/topic x` and `/topic` say it for `InvalidReply` and a written `OtherUser`, and the bar shows `it may have changed already` whole at 80 columns | F2 | test |
| C4 | A `/rename` failed as `Expired` keeps today's words, with `MayBePosted` set | F3 | test |
| C5 | Unchanged, each with a test: a never-written `OtherUser`, `NoRoomsCapability` with and without `rooms` in the frame, a stall, a `/join` and a `/leave` failed as `Expired`, and a line the history did not save | F4 | test |
| C6 | A golden of the status bar at 44 and 80 columns with a `/create` failed as `Expired`: cut with the ellipsis, nothing wrapped | F1; Width | test |
| C7 | By hand in rex, against a local aprond started in a second pane: once apron-tui is up and shows its room, `kill -STOP` aprond's process, type `/create vault` and Enter, wait until the status bar shows the connection lost and 70 s have passed since Enter, then `kill -CONT` it. After the reconnect the bar, read within 10 s in a pane of 100 columns or more, says `/create #vault failed: it may have been created already: no answer…` | F1 | by-hand |
| C8 | `handcheck/m3.2a3.hc` still passes: the ends of a `/rename` and a `/topic` that got their reply | F4 | hc m3.2a3.hc |
| C9 | A room write, a post and a save answered `retry_after`, then another user signed in during the wait: failed as `OtherUser` without `MayBePosted`; also when the account's `user_id` changes | F5 | test |
| C10 | Still marked: a write with no answer; one answered `retry_after`, written again and not answered. Not marked: a post refused, queued by `R`, not written since | F5 | test |
| C11 | A write in flight when the `user_id` changes, then answered `retry_after`: with its own user back within the wait it is not written before the wait ends, and then is; `R` as the new user sends it at once | F6 | test |
| C12 | A `/rename` answered so, its room holding the title when its user is back, ends with `Holds` true | F6 | test |

## Out of scope

- `/join`, `/leave` and `/nick`: doing one again does no harm, and DESIGN
  promises no such words for them.
- `already has that name; nothing sent` for a change that was sent and
  went through: the words stay.
- What else the client marks `MayBePosted`, and the 60 s rule (N4), also
  for a write answered `retry_after` whose own user comes back later.

## Stop and ask

- Any wording other than F1 to F3's.
- A cause outside the table that turns out to reach one of these commands
  with `MayBePosted`.

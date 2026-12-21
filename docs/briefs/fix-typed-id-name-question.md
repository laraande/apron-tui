# fix-typed-id-name-question: a name that took a typed ID is asked about

Agreed: 2026-12-21
Kind: fix

## Symptom

The Bugs entry "A typed user ID can be taken by someone named like it".
`/invite @u_42` (or `/remove @u_42`), when no one the app holds has the
ID `u_42`, finds by name anyone whose display name is `u_42`, and adds
or removes them instead. `PeopleIndex.Find`
(`internal/client/people.go`) looks the argument up by `user_id`, then
by name, and `memberCmd` (`internal/ui/invite.go`) sends what it found;
the typed ID is sent only when no name matches. A valid ID can't be told
from a name. The bar shows `adding u_42 (@u_99) to #ops…`, but only
after the write is queued.

Found by the code, security and spec reviews of M3.2a5 (#457),
2026-12-19; not seen in use. Severity: medium. In a private room the
person added can read it until `/remove`.

The user decided the form (2026-12-21): a y/N question before any
`/invite` or `/remove` whose person was found by a name that is not
their ID. A flag for IDs, and a question in private rooms only, were
turned down: each leaves the swap possible.

The question uses confirm mode as `/leave` of a private room does
(`leaveLine`, `internal/ui/localcmd.go`; `confirmState` with `anyNo`,
`internal/ui/paste.go`).

## Reproducing test

`TestInviteByNameAsks` (`internal/ui/invite_test.go`) fails at the brief
commit:

```
invite_test.go:986: "/invite @u_42": no question;
    writes [{room:ops user:u_99 add:true}],
    bar "adding u_42 (@u_99) to #ops…"
```

It types `/invite` and `/remove` of a name held by someone with another
ID, and expects the question's two forms and no write; then `y` (one
write, to the ID named) and seven other keys (no write, the line kept),
each after the 500 ms of F3, since an earlier key would answer nothing.
Its last part, the lines that ask nothing, passes today: each must reach
the lookup, so each is typed against the same index of people.

## Intended behavior

- **F1** `/invite` and `/remove` whose person was found by name, with a
  `user_id` that is not exactly the argument, ask in the status bar
  before anything is queued, in public and private rooms and threads
  (the user, 2026-12-21). An ID that differs only by case is another
  one, so it is asked about too, and the waiting and done texts then
  name it, as for any other name match (the user, 2026-12-21, after the
  reviews: `byName` in `memberCmd` ignored case until then). The
  person and the room are named as in the waiting text, taken when the
  line ran:

  ```text
  add u_42 (@u_99) to #ops? y/N
  remove u_42 (@u_99) from #ops? y/N
  ```

  Where that does not fit, the short form, the ID as `idWords` gives it
  (cut to 20 cells, ` [≈]` after one that `sanitize.Ident` changes):

  ```text
  add @u_99? y/N
  remove @u_99? y/N
  ```

  The short form is at most 37 cells, so it is whole in a status bar of
  44, without the badge when it needs the room (`askStatus`). Narrower
  than 38 columns its end may be cut, as today's questions are.
- **F2** `y` or `Y` queues the write to the `user_id` the question named,
  in the room it named, whatever the people index holds or the view
  shows by then. Then all is as today: the line saved, the draft
  cleared, the waiting text. When the view moved while it asked, the
  line goes to that room's history and that room's parked draft clears,
  as `leaveAccepted` does; the input is left as it is.
- **F3** Any other key is a no (`anyNo`): `nothing sent`, the draft kept,
  the line not saved. The draft and the history stay as they are until
  the answer. The question settles (`settle`, 500 ms, as the
  insecure-connection one; `/leave`'s does not): a key typed before it
  showed answers nothing and is dropped, `Ctrl+C` aside, which is a no
  at once.
- **F4** No question, sent as today: a person found by `user_id`,
  exactly as typed; a valid ID that no one held has or is named. The
  gates, `matches N people`, `no one here is called` and `/leave leaves
  the room` come before the question, as today.
- **F5** At `y`, what changed while it asked, first match wins, as
  `/leave` orders the first two: another `user_id` of yours than the one
  known when it asked, `nothing sent: you are signed in as another
  account now`; signed out or the session ended, `<server> is not signed
  in: nothing sent`; a `/remove` whose person is you, your ID not known
  when it asked, `/leave leaves the room`. Each sends nothing and keeps
  the draft.

The question, states against inputs (planner, 2026-12-21, but for F1):

| State | `y`, `Y` | `Ctrl+C`, `Esc`, Enter, any other key | A paste, the mouse | A signal |
|---|---|---|---|---|
| the first 500 ms | dropped, no answer (F3) | `Ctrl+C` a no; the others dropped, no answer (F3) | as below | as below |
| asks, nothing changed | queues it (F2) | a no (F3); a `\n` that is not Return does nothing, as today (`confirmKey`) | as today: a paste is left out and the bar says so (`update`), but one line pasted with no bracketed paste arrives as keys, and its first answers (`pasteTap`); the mouse answers nothing (`mouseTakes`) | as today: the UI ends, nothing sent (`cmd/apron-tui/signals.go`) |
| the view moved, or the room left the sidebar | queues it for the room asked about (F2); the server answers | a no; the parked draft stays (F3) | as above | as above |
| the index changed: someone has the typed ID now, or the person left or was renamed | queues the ID the question named (F2) | a no (F3) | as above | as above |
| signed out, or the session ended | not signed in, nothing sent (F5) | a no (F3) | as above | as above |
| signed in as another user, or your known ID changed, also when signed out after | another account, nothing sent (F5) | a no (F3) | as above | as above |
| `/remove`, and your ID, not known before, is the person's | `/leave leaves the room` (F5) | a no (F3) | as above | as above |
| your ID, not known before, is not the person's | queues it (F2) | a no (F3) | as above | as above |
| offline, or reconnected to an older server or one without `rooms` | queued. Then as today: sent once live; ended with its text by a server too old or without `rooms` (`memberDone`); a failed entry when you come back as another user (`otherUser`) | a no (F3) | as above | as above |
| idle or away: the bar shows the away hint for the keys | queues it, as `/leave`'s does today (`askStatus`, `confirmKey`) | a no, also for the key that ends the idle state (F3) | as above | as above |
| the terminal shrank below the minimum size | queues it, as today for every question (`key`) | a no (F3) | as above | as above |

A server's insecure-connection question waits until this one is
answered, as today (`nextAsk`). No second question of this kind can open
meanwhile: the question has the keys.

## Code

- `internal/ui/invite.go`: `memberCmd` asks for `byName`; the rest of it,
  from the write on, moves into a function that the direct path and `y`
  share (as `queueLeave`).
- `internal/ui/localcmd.go`: `leaveAccepted` serves both; rename it if
  that reads better.
- Tests in `invite_test.go` whose lines find a person by name now answer
  `y` first, their checks unchanged: `TestInviteByName`,
  `TestN86_InviteNamesToldApart`, `TestInviteRemoveFailedByName`,
  `TestInviteByNameShowsID`. A golden test of the question, new.
- `handcheck/m3.2a5.hc`: its two by-name lines answer the question; a new
  `handcheck/fix-typed-id-name-question.hc`.
- `docs/DESIGN.md`: §8.2 (the Confirm row), §8.7 (`/invite`, `/remove`),
  §8.15 (Arguments, and Questions, which says `/remove` asks nothing).
- `README.md`: "Adding and removing people".
- `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestInviteByNameAsks` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test TestInviteByNameAsks |
| C2 | The question, long at 100 columns and short at 44, for a name and ID at their widest (40 and 20 cells, with ` [≈]`): the short one is whole at 44 | F1 | golden TestInviteQuestionGolden |
| C3 | `y` after the view moved, and after the room left the sidebar, writes to the room asked about, saves the line there, clears that room's parked draft, and leaves the input of the room in view | F2 | test |
| C4 | `y` after the index changed (someone has the typed ID; the person is gone) writes to the ID the question named | F2 | test |
| C5 | No question for a person found by ID, or for an ID no one has; two matches, no match and `/remove` of yourself by name answer as before, with no question | F4 | test |
| C6 | `y` after a sign-out, after `Closed`, after a sign-in as another account, and for a `/remove` of what turns out to be you: each text of F5, no write, the draft kept; another account and then a sign-out gives the account's text; your ID learned meanwhile, not the person's, queues the write | F5 | test |
| C7 | A no after the view moved keeps the parked draft; a `\n` that is not Return answers nothing; a bracketed paste while it asks is left out | F3 | test |
| C8 | `y` offline queues the write; one that then meets a server too old or without `rooms` ends with today's texts | F2 | test |
| C9 | `hostile.All` in the person's name, their ID and the room's name is drawn safe in both forms of the question, with a marker | F1 | test |
| C10 | Against aprond: `/invite @Carol` asks with her ID; `n` says `nothing sent` and keeps the line; `y` adds her; `/remove @carol` asks and `y` removes her | F1; F2; F3 | hc fix-typed-id-name-question.hc |
| C11 | `handcheck/m3.2a5.hc` answers the question and passes | F1 | hc m3.2a5.hc |
| C12 | DESIGN §8.2 (Confirm), §8.7 and §8.15 say when it asks, and no longer that `/remove` asks nothing | F1; F4 | design §8.2; design §8.7; design §8.15 |
| C13 | The README says when `/invite` and `/remove` ask, and what `y` and any other key do | F1; F3 | readme |
| C14 | In the first 500 ms `y`, Enter and other keys answer nothing and change neither the draft nor the outbox, and `Ctrl+C` is a no; after it `y` queues; while idle, `y` queues and another key is a no | F2; F3 | test |
| C15 | A person found by a name whose ID differs from the argument only by case is asked about, in `/invite` and `/remove`; `y` writes to the ID found, and the waiting and done texts name it | F1 | test |

## Out of scope

- A flag or prefix that says "this is an ID" (turned down).
- The order of the lookup, `PeopleIndex.Find`, and the texts of the
  waiting, done and error lines.
- `/leave`'s question, which goes on not settling, and the away hint
  over a question.
- `@` mentions in messages, which have their own rules (M3.3).

## Stop and ask

- Any text on screen that F1 to F5 do not give.
- A test on main, other than those named under Code, that needs another
  expectation.

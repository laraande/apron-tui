# fix-quoted-id-change: an author's ID changes after the quote has gone

Agreed: 2026-12-27
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "Someone who changes their ID after being
quoted counts as two people". Found by the second code review of M3.10m
(2026-12-27), by reading the code; not seen in use. Severity: low. The user
lifted the hold on low bugs for it (2026-12-27).

A pane remembers the authors it quoted under a link (`paneData.authors`,
`noteQuoted`, `internal/ui/linkquote.go`), so that names don't change as you
scroll. Each is kept with the newest `user_id` of their account as it was when
the quote was last drawn. The session tells that ID with the quoted messages
alone (`QuotedMessage.Newest`), and the UI names those only while they are laid
out. So once the quote has scrolled away, nothing corrects the ID. Two things go
wrong, both reproduced:

- **One person counts as two.** Bob, a guest with the ID `g1`, is quoted, and
  you scroll on. He registers, becomes `bob` and writes: his headers read
  `Bob (@bob)`. The same happens to you when your own ID changes, and to an
  author whose ID changes a second time.
- **Two people count as one.** Bob was `g1` and is `bob` when his old message is
  quoted. You scroll on, and the server gives `g1` to another account, also
  named Bob (NOTES N94). The pane still takes `g1` for `bob`, so the header
  reads `Bob`, with no ID. The BACKLOG entry does not say this; it is the same
  stale link, the other way round.

## Reproducing test

In `internal/ui/quotedid_test.go`, a new file, over a live session with the
fakeserver. All fail at the brief commit, in every case:

```
one person counts as two: ... Bob (@bob)  16:00
you count as two: ... Ada (@lars)  16:00
two people count as one: ... Bob  16:00
```

- `TestN87_QuotedAuthorChangesIDLater`: a `user` notification with `old`, with
  a name and without one; two changes; a change after a quote drawn when the
  account had changed once already; a change while another room is in view.
- `TestN87_QuotedYouChangeIDLater`: your own ID, as `you` with `old` and as
  `new` with `old` (N70).
- `TestN94_QuotedAuthorsIDTakenLater`: the earlier ID named as an account that
  exists: `new` without `old`, with a name and without one; `new` with the `old`
  of another account; a live join.

The helper `quotedAway` checks first that the quote was drawn, has gone and is
no longer named to the session, and that its author is remembered. The builder
may tighten the tests, never weaken them.

## Intended behavior

- **F1** For the authors that the pane in view remembers, the UI tells the
  session of each author's server their `user_id`s, and the session tells it the
  newest `user_id` of each account, at once and after each change. This goes on
  for as long as the pane remembers them, whether the quote is laid out or not.
  The IDs come in the `Quotes` event, beside the messages, so that both are of
  one state and an older quote can't undo a newer ID (planner, 2026-12-27).
  While nothing is laid out (a tiny terminal, a room still loading), the authors
  last named stay named.
- **F2** An answer sets the newest ID of each remembered author it names, in
  both directions: a new link, a link to a still newer ID, and no link any more.
  It reaches every pane that remembers the author, and the pane in view is built
  again when something changed. The remembered name stays the one last quoted.
- **F3** It holds for the authors of each server, also one other than the
  pane's: that server's session is asked, and those authors are still compared
  only with each other.
- **F4** The client learns of a change in these ways, and each reaches a
  remembered author by the one lookup that the rows use (`keptUsers.newest`):

  | What the server sends | What the pane then takes |
  |---|---|
  | `user`, `new` with `old`, with or without a name | one account |
  | `user`, `you` or `new`, `old` your current ID | one account |
  | `user`, `you` with a new ID and no such `old` | authors forgotten |
  | `user` with `old`, sent once you have the new ID already | no link (as today) |
  | a later change of the newer ID | one account, under the newest |
  | `user`, `new` without `old`, for an ID not linked | two people |
  | `user`, `new` of the earlier ID, no `old` or another's | two people |
  | `user`, `new` of the earlier ID, `old` its newer one | one account |
  | `user`, `new` with an `old` that is an earlier ID | that ID goes with `new`; the one it stood for is another person (as today) |
  | a live join of the earlier ID that ends the link (N94) | two people |
  | a join delivered again, late, or with several members | no change (N94) |
  | a `users` object or a listing that names it | no change (N94) |
  | another's account removed (`new: {}`), or its link let go | no link |
  | your account removed | the authors are forgotten (as today) |
  | a sign-in again as the same user | links stay; no change told |
  | a sign-in as another user | the authors are forgotten (as today) |

  An ID that changed while the client was away, and that no notification links,
  is two people, as in the rows (N87).
- **F5** Same limits as today: 500 authors and 256 KiB a pane. A newer ID counts
  in the bytes, so after an answer the pane is bounded again, by `boundAuthors`
  with the authors of the quotes laid out now counted as now, as `noteQuoted`
  does: the next draw then keeps the same ones. A look costs one lookup for
  each named ID, at most every `ViewEvery`, and asks the server nothing.
- **F6** Nothing changed sends nothing and builds nothing: the same authors are
  not named again at each draw, the same answer is not told twice, and the same
  answer does not build the pane.
- **F7** After a change to another account, on a server with `rooms`, nothing is
  told until the rooms are listed, as for quotes (N84), and with `Config.NoView`
  nothing at all.

Orders of events, for one author:

| Order | Outcome |
|---|---|
| the change, then the quote is drawn | as today: `QuotedMessage.Newest` |
| the quote gone, then the change | F2 |
| the change between the quote's last answer and the UI naming the author | F1: told at once when named |
| two changes before the session looks | F2: the last state is told |
| the change, then the change back | F2: as before the first |
| an answer for an author the pane has forgotten since | ignored |
| an answer without an author remembered since | they keep the ID their quote gave until the next answer |
| the change while the quote is laid out, which then goes before the answer | F1, F2: the answer still sets the newest ID |
| the room view's links before or after the answer | up to about one `ViewEvery` apart, the header may be a step behind; then both agree (planner, 2026-12-27) |
| the pane changes, then the change, then back | F1: named again, told at once |
| two panes remember the author, one in view | F2: both corrected |
| the server's quotes dropped (sign-out, a new session), then the same authors again | F1: named and told anew |
| the change between connections | can't happen: only a frame changes a link |

## Code

- `internal/client/quotes.go`: a method beside `NameQuotes` that takes the IDs,
  and a new field of `Quotes` with the newest ID of each, looked at with the
  quotes (`sendQuotes`, `quotesWait`). Leave the signature of `NameQuotes` and
  the field `Messages` as they are: tests on main use them.
- `internal/client/doc.go`: the method, where it lists `NameQuotes`.
- `internal/ui/linkquote.go`: naming the authors when they or the pane change
  (`handQuotes`), and applying the answer (`paneQuotes`), also when no quote is
  named any more.
- Tests: the reproducing tests and the Checklist's. No test on main changes.
- `NOTES.md`: N86 ("one who was quoted under a link and whose ID changes after
  the quote has scrolled away still does" goes), N87 and N94 (their text, Tests
  lists and Tracker rows).
- `docs/DESIGN.md` §4.3: "One case is not covered" goes. §3, the paragraph on
  `NameQuotes`: the authors too. §4.6, the paragraph on the quotes of linked
  messages: how a remembered author's newest ID is kept current.
- `docs/BACKLOG.md`: the entry goes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN87_QuotedAuthorChangesIDLater`, `TestN87_QuotedYouChangeIDLater` and `TestN94_QuotedAuthorsIDTakenLater` fail at the brief commit and pass at HEAD, in every case, not weakened | Reproducing test | test |
| C2 | The session tells the newest ID of each named author at once when named, also between connections, and after each change | F1 | test |
| C3 | One table test in the client over every row of F4's table whose outcome is not that the authors are forgotten: the named earlier ID, the frame, and the newest ID told, or that nothing is told | F4 | test |
| C4 | With the quote gone, these change nothing on screen: a `users` object and a listing that name the earlier ID; and an account that takes its earlier ID back stays one person, with no ID added | F4 | test |
| C5 | With the quote gone, `new` without `old` for an ID that is not linked leaves two people, both with their ID | F4 | test |
| C6 | A sign-in again as the same user keeps the links, and a change after it reaches a remembered author; as another user, after `you` with no `old`, and after your account is removed, the authors are forgotten and nothing of the first account is told | F4, F7 | test |
| C7 | An author of another server is asked of that server's session alone, and is corrected; two of one ID on two servers are not mixed | F3 | test |
| C8 | Two panes that remember one author are both corrected by one answer | F2 | test |
| C9 | The orders: an answer for a forgotten author, an answer without one remembered since, a change and its reverse before a look, the same authors again after `dropQuotes`, a change while the quote is laid out that is told once the quote has gone; an author stays named while nothing is laid out | F1, F2 | test |
| C10 | Draws with nothing changed: no naming, no event, no build of the pane, counted; the same with an author past the byte bound | F6 | test |
| C11 | A newer ID of over 256 KiB: the authors stay within the bound, no other author is dropped for it. One that fits pushes out others by today's rule, those on screen last. Later draws build nothing in either case | F5 | test |
| C12 | A look makes one lookup for each named ID, however many users and messages are held, and looks come at most every `ViewEvery` | F5 | test |
| C13 | A waiting `Quotes` that a newer one replaces loses no author's change | F1 | test |
| C14 | Nothing is told while the rooms of another account are not listed, nor with `Config.NoView` | F7 | test |
| C15 | A newer ID with an escape sequence or a bidi override, learned after the quote has gone, reaches the header only sanitized | F2 | test |
| C16 | N87's and N94's entries and Tracker rows name their reproducing tests | Reproducing test | notes N87; notes N94 |
| C17 | The link quotes' scenario passes, unchanged: a quote's rows come, follow an edit and go with a delete | F6 | hc m3.10m.hc |
| C18 | docs/DESIGN.md says what the Code section says | F1, F2, F5 | design |

No new scenario: the hand-check runner has no step that changes a user's ID, so
none can show the bug. The reproducing tests do, over a real session. C17 only
shows that nothing else moved; it passes at the base (2026-12-27).

## Out of scope

- The authors that a draft's or an outbox row's copy of a message names (N87's
  accepted gap).
- The remembered name: it stays the one last quoted, also after a rename.
- IDs that no notification links, a link let go when the kept users pass their
  limit, and an account past 64 earlier IDs: two people everywhere, not only
  here.
- An account that takes over an ID and only posts under it: N94's accepted gap.

## Stop and ask

- A test on main has to change.
- The fix seems to need a request to the server.

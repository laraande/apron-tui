# fix-links-enter-clue: the `o` list doesn't say what Enter does

Agreed: 2026-12-25
Kind: fix

## Symptom

In the `o` view nothing near a link says that `Enter` follows it, or what it
does there. The only hint is the status bar's (`linkHints`,
`internal/ui/links.go`), at the far right; in a narrow window it is only `q
close`, and on the user's phone (56 columns) `away · any key` takes its place.
The user found it on 2026-12-25 while trying slice M3.10j2 (PR 648).

This is an enhancement the user agreed, built in the fix lane. It has no
docs/BACKLOG.md entry and no docs/PLAN.md row, so none is removed or changed.

A first `Enter` while the bar says `away` or `idle` already follows the link:
a key ends `away` (`attend`, `internal/ui/unread.go`) and is then handled as
any other. So the line is true in those states too.

## Reproducing test

All three are in `internal/ui/linkclue_test.go` and fail at the brief commit,
as no row says what `Enter` does:

```
the row above the bar is "", want " Enter goes to the room"
```

- `TestLinksEnterClue`: the words on each kind of link, in one view of seven
  Apron links at 44 columns, on the room open to read, and on a web address,
  a suspicious link and a `mailto:` with no browser, a local one, `$BROWSER`
  and a `$BROWSER` that is not supported.
- `TestLinksEnterClueLive`: the words during an ask, during the server's
  wait, after the connection drops and returns, and after a join, with the
  view open throughout.
- `TestLinksEnterCluePlace`: the line's row at 30x4, 44x12 and 100x30, with
  40 links and with one address taller than the screen; after `G` the last
  address is still on the screen.

The helper clueRow also fails when any other row of the screen above says
`Enter `.

## Intended behavior

- **F1** The `o` view has one row of its own right above the status bar, at
  every size the view is drawn at (30x4 and up), which says what `Enter` does
  on the selected link. It is dim, starts one cell in, and is there whatever
  the bar shows (`away`, a notice, a hint), except a question: `Enter` then
  answers that, so the row stays but is blank. The list has one row fewer: it
  scrolls and pages by the rows it has, and no row of it is hidden behind the
  line. `j` and `k` move no row because of it. The longest text takes 28 cells
  with its space, so it is never cut or wrapped.
- **F2** The words are, for the selected link:

  | Selected link | Line |
  |---|---|
  | An Apron link or `#room_id` to a room or thread you are in | `Enter goes to the room` |
  | One to the room that is open to read, in view | `Enter goes to the room` |
  | One to a room not joined, known or not, that `Enter` opens or asks about | `Enter opens it to read` |
  | Any other Apron link (a token, no room, unreadable, not your server, signed out, loading, not connected, no `rooms`) | `Enter copies it` |
  | A web address, where `Enter` starts `$BROWSER` or a local browser | `Enter opens it in a browser` |
  | Any other (no browser, a `[suspicious link]`, not a web link, any address on `link.apron.chat` that is not followed) | `Enter copies it` |

  They follow what is true now, as the bar's hint does: a join, a leave or a
  lost connection while the view is open changes them at once.
- **F3** While the ask about the selected link's room runs, and while the
  server's wait does, the line stays `Enter opens it to read`. `Enter` still
  says the time left in the bar.
- **F4** The status bar and its hints do not change, nor what any key does.

## Code

- `internal/ui/links.go`: `linkPage` (one row fewer), `overlayLinks` (the
  line), and the words beside `linkHints`, from the same `apronWhere`,
  `asked1` and `opensHere`, so that hint and line can't disagree.
- Tests: the reproducing tests. The goldens of `TestLinksGolden`,
  `TestApronLinkGolden`, `TestApronLookAlikeGolden` and
  `TestKnownRoomLinksGolden` change, by the new line only.
  `TestApronLinkWork` allows one lookup of the selected link per key and draw.
  The hint and the line may each make one: its bound may become 2, no more.
  No other existing test changes.
- docs/DESIGN.md §8.6, "The `o` view": the line, its place and its words.
- docs/GUIDE.md, "The links of a message": the line.
- A new scenario, `handcheck/fix-links-enter-clue.hc`. `m3.10a3.hc` and
  `m3.10d.hc` look for the bar's `Enter go ·`, as the line holds `Enter go`.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLinksEnterClue`, `TestLinksEnterClueLive` and `TestLinksEnterCluePlace` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The line is right above the status bar at 30x4, 44x12 and 100x30, and the last address of a long list can be seen | F1 | test TestLinksEnterCluePlace |
| C3 | The line is there, whole, at 56 columns while the bar says `away · any key`, and the first `Enter` then goes to the link's room | F1 | test |
| C4 | Goldens of the view at 100 and 44 columns, with color, without, and ASCII, show the line dim, one cell in, and differ from before by it alone | F1 | golden TestLinksGolden; golden TestApronLinkGolden |
| C5 | Each row of F2's table has its words | F2 | test TestLinksEnterClue |
| C6 | An Apron link to a room not joined on a server signed out, loading, and without `rooms` says `Enter copies it` | F2 | test |
| C7 | The words change with the view open: connection lost and back, a join | F2 | test TestLinksEnterClueLive |
| C8 | The words during an ask and during the server's wait | F3 | test TestLinksEnterClueLive |
| C9 | The bar's hints are as before: the tests that pin them pass unchanged | F4 | test TestApronOpenHint; test TestApronLinkHint |
| C10 | DESIGN 8.6 and the GUIDE's `o` section describe the line | F1, F2 | design; readme |
| C11 | In rex: `o` on a link to a room you are in, one to a known room you left and one with a token shows each line's words, and `Enter` does what they say | F1, F2 | hc fix-links-enter-clue.hc |
| C12 | Under a y/N question the row is blank, and its words are back once `Enter` has answered | F1 | test TestLinksEnterClueQuestion |

## Out of scope

- The status bar's hints, and what it shows while `away`.
- The `v` view, which has no links to follow.
- A countdown of the server's wait, or other words during it: the user
  decided on 2026-12-25 that the words stay.
- An address over 100 KiB, or a room ID over 4 096 bytes: the line says what
  `Enter` tries, and the bar why it did not, as the hint does today.

## Stop and ask

- Any other words than F2's, or another place than F1's.
- A change to an existing test that Code does not name.

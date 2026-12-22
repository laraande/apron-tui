# fix-session-state-ends: one list of what each session change ends

Agreed: 2026-12-21
Kind: fix

## Symptom

A product chore, not a bug: it closes no docs/BACKLOG.md Bugs entry. It
is the BACKLOG chore "One place that says what each session state ends",
from the repo health review of 2026-12-20
(docs/health/2026-12-20-m3.4.md, #2), wanted before M3.7a, whose
`/thread` adds a create check. The fix removes that entry. Nothing a
user sees changes.

Six waits in `internal/ui` end when a server's session changes, each on
a list of states of its own: the `/join` lines (`joinsState`,
`endForLive`, `dropJoins`), the join follow (`joinState`,
`endJoinFollow`), the create checks (`createState`,
`dropCreateChecks`), the command list (`cmdList.onState`, `signedIn`,
`drop`), the status and mute asks with their notice (`askingEnds`,
`askingNoticeEnds`), and the sign-in's follow (`followAdded`).
`(*Shell).event` names them one by one in three cases, and `dropJoins`
ends two waits that are not its own. A new wait can miss a cause and
nothing says so. What each state allows is one table already
(`internal/ui/gate.go`, fix-session-state-gate); this is its other half.

## Reproducing test

`TestSessionWaitsWalk` (`internal/ui/sessionwaits_test.go`) fails at the
brief commit, as the list is not there:

```
sessionwaits_test.go:15:20: undefined: sessionWaits
sessionwaits_test.go:23:12: undefined: endCause
sessionwaits_test.go:23:29: undefined: endCauses
```

It walks `sessionWaits()`: each wait has a name of its own, an end for
every cause ("kept" is one, written down), and cases in the behavior
table (`endsWaits`, `internal/ui/sessionends_test.go`), whose waits are
all listed. The builder may tighten it, never weaken it.

The behavior table is in the same commit and is no red test: it pins
what the code does today and passed on main (8ecc6dd2) before the walk
test was added beside it. It must pass unchanged at HEAD.

## Intended behavior

- **F1** One list, `sessionWaits()` (a function, so that the ends may
  call what they like with no initialization cycle), holds the six
  waits by name: `/join lines`, `join follow`, `create checks`,
  `command list`, `status and mute asks`, `sign-in follow`. Each has
  `end`, indexed by cause. A wait that a cause leaves alone says so
  with one shared "kept" end, never with a nil.
- **F2** `endCause` is a closed set of six, with a `String`, and
  `endCauses` counts them:
  - connection lost: `StateChanged` with Idle, Connecting or Backoff;
  - signed out: `StateChanged` with SignedOut;
  - closed: `StateChanged` with Closed;
  - another account: `SignedIn` with `AnotherAccount()`, and
    `IdentityChanged` without `SameAccount`;
  - renamed: `IdentityChanged` with `SameAccount` (N70);
  - replaced: a new session takes the old one's place (`connect`,
    `dropOtherUsers`).
- **F3** One step ends server i's waits for a cause, in the list's
  order, and returns their commands. `(*Shell).event` calls it once per
  cause, in place of the calls it makes today; `connect` and
  `dropOtherUsers` reach it through `dropJoins`, which keeps its name
  and signature (`TestN124_CheckEnds` calls it).
- **F4** The order keeps the bar's text: the command list, the asks,
  the sign-in's follow, the join follow, the create checks, then the
  `/join` lines, as today. `created #x` still comes after them: the
  follow's end only notes it, and `Update` says it (`createdSay`).
- **F5** Nothing a user sees changes: the table below is what the code
  does today, and every existing test passes with its file unchanged.
- **F6** What is no end stays a step of its own, outside the list:
  - at Live: `joinsState` looks the waiting lines up, `joinState` ends
    a follow whose row the reconnect lacks, `followState` ends the
    sign-in's follow with no list (N62);
  - in AwaitServer, SigningIn and Listing: the command list's ask goes
    idle and its rows stay, also in a relist on a live connection;
  - a server frame without `rooms` ends the join follow (the `/join`
    lines and the create checks stay), and one without the command
    capabilities drops the command list;
  - at `SignedIn`: a kept command list given for another user_id
    goes, also when no previous user is named (`cmdList.signedIn`);
  - `followAdded`'s own check for a server that is not connected.

The waits against the causes (`TestSessionEndsWaits` pins each cell):

| Wait | Lost | Signed out, closed | Another account | Renamed | Replaced |
|---|---|---|---|---|---|
| `/join` line waiting for Live | ends as an ask lost, `joinEnded`'s gates first (`has no rooms`, nothing queued); then a valid ID is queued, another name says why | ends: `is not signed in: nothing sent` | ends: `you are signed in as another account now` | kept | ends, no text |
| `/join` line that asked, its wait begun or not | kept: a `NotJoined` ends it | ends, the same text | kept: a `NotJoined` ends it | kept | ends, no text |
| Join follow, not answered | kept; with its line ended and nothing queued, `joinSettle` drops it in the same update | ends | ends | ends | ends |
| Join follow, answered, no row | ends | ends | ends | ends | ends |
| Join follow, answered, row there | kept, marked `dropped` | ends | ends | ends | ends |
| Create checks | end | end | end | end | end |
| Command list | the ask goes idle, the rows stay | signed out: all dropped; closed: as lost | all dropped | all dropped | kept |
| Status and mute asks | kept: the client answers them | marks dropped, and a notice that names the server, for other servers too | kept | kept | kept |
| Sign-in's follow | kept | ends | kept | kept | kept |

- A create's answered follow that ends says `created #x`, whatever
  the cause (B5 of M3.2a2).
- Signed out, closed and replaced also forget the listing kept
  (`s.nj`, `s.njHad`), with no line waiting too; the text comes only
  when a line waited.
- A cause of one server leaves every other server's waits alone
  (`TestSessionEndsOtherServersWaits`), but for the text of a notice
  that names both (a pause on two servers): the other's mark stays.
- `TestSessionEndsTogether` pins the cells where two waits meet.

Four cells differ between the waits, and the user keeps them (2026-12-21):
renamed ends the join follow, the create checks and the command list
but not the `/join` lines; another account leaves the sign-in's follow;
a relist resets the command list's ask; closed keeps the command list's
rows. The PR names the first three as possible later fixes.

Orders of events:

| Order | What happens |
|---|---|
| Backoff, then Connecting | as today: the second finds nothing more to end |
| `NotJoined` with `Lost`, then the state or account event | as today: it ends the lines whose wait had begun; the event finds none |
| The state or account event before the session ran the ask | as today: signed out and closed end the line; the others keep it, and the `NotJoined` with `NotLive` that follows ends it (a valid ID is queued, also as another account) |
| A status or mute sent, then signed out | as today: its `Lost` result comes first and its text stays; the event drops only what no result ended |
| Signed out, then a new session | as today: replaced finds nothing left, and the sign-in's follow of the new session stays |
| `/add-server` starts its follow, then `connect` | as today: replaced keeps it |

## Code

- A new file `internal/ui/sessionwaits.go`: `endCause`, the list, the
  step (F1 to F4).
- `internal/ui/events.go`: the `StateChanged`, `SignedIn` and
  `IdentityChanged` cases (F3); `askingEnds` and `askingNoticeEnds`
  become one end.
- `internal/ui/join.go`, `joinfollow.go`, `create.go`,
  `completion_server.go`, `signin.go`: each wait's end; the state lists
  go, but for F6's steps. The B-, F- and N-numbered comments move with
  their code.
- `docs/DESIGN.md` §8.7: after the paragraph on `gate.go`, two or three
  sentences: what ends the waits is one list in `sessionwaits.go`, and
  F6's steps are not in it.
- `docs/BACKLOG.md`: the chore's entry removed.
- Tests: `sessionwaits_test.go` and `sessionends_test.go` only.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestSessionWaitsWalk` fails at the brief commit and passes at HEAD, not weakened | Reproducing test, F1, F2 | test |
| C2 | `TestSessionEndsWaits`, `TestSessionEndsOtherServersWaits` and `TestSessionEndsTogether` pass at HEAD with `sessionends_test.go` unchanged since the brief commit; that file alone, copied into a worktree of main at 8ecc6dd2, passes there too | F5 | test |
| C3 | `git diff <brief commit> HEAD --stat -- '*_test.go' '**/testdata/**'` lists nothing but a tightened `sessionwaits_test.go`; `go test -race ./...` passes | F5 | test |
| C4 | `event` calls the step once in each of the three cases and names no wait's end there but F6's | F3, F6 | by-hand read the diff |
| C5 | TestJoinSignedOutEndsWaits, TestJoinClosedIsSignedOut, TestJoinWaitsForLiveCases, TestCreateFollowEndsAfterResult and TestAskingNoticeEndsWithSession pass with `-count=1`: the bar's text at each end is the same | F4 | test |
| C6 | TestJoinFollowReconnect, TestN62_AddServerFollowsOnlyFirstList, TestN149_KeptForOneUserID and TestCompletionServerDropped pass with `-count=1` | F6 | test |
| C7 | N70: a rename keeps the `/join` lines (the `renamed` cases) | F2 | test |
| C8 | `make handcheck` passes for the in-UI sign-in, the join, its follow and the create | F5 | hc handcheck/m2.3d2.hc; hc handcheck/m3.1d3.hc; hc handcheck/m3.1d4.hc; hc handcheck/m3.2a2.hc |
| C9 | By hand in rex, with a second local aprond: once the UI is live, `/add-server` to the second server; after the sign-in the view moves to its first room. | F5 | by-hand |
| C10 | DESIGN §8.7 as the Code section says; the BACKLOG chore removed | F1, F6 | by-hand read the diff |

No new hand-check scenario: what the UI shows does not change. The
runner can't type its server's address, so `m2.3d2.hc` does not reach
the sign-in's follow; C9 does.

## Out of scope

- The four cells above that differ: kept, not fixed. So is a valid ID
  queued as another account when the ask had not run.
- Waits that end through the outbox (a send, an edit's save, a
  reaction) or in the client: they have no list of states here.
- `internal/client`, and `gate.go`.
- A bug found on the way: a finding of the run, not a fix.

## Stop and ask

- Any cell where the code does something else than the table says, or
  any existing test that has to change.
- A wait or a cause the list cannot hold without a branch in the step
  that names it.
- Any new or changed text.

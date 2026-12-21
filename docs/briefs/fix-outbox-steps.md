# fix-outbox-steps: the outbox's step in named steps, a write's end in its write

Agreed: 2026-12-20
Kind: fix

## Symptom

A product chore, not a bug: it closes no docs/BACKLOG.md Bugs entry. It
is the BACKLOG chore "The outbox's step in named steps, a write's end in
its write", from the repo health review of 2026-12-20
(docs/health/2026-12-20-m3.4.md, #1). The fix removes that entry, and
nothing a user sees, sends or is told changes.

`(*loop).writable` (`internal/client/outbox.go`, cognitive complexity 89)
runs docs/DESIGN.md §5.4 for each queue's head in one loop, and writes
each outcome out by hand at every branch (delete the entry and step back,
fail with a cause and `maybe`, end unwritten, hold, write). Each write
type is told apart by type tests: `e.command()`, `e.name()`,
`e.membership()`, `e.save()`, `isCommandWrite`, `isNameWrite`,
`isMembershipWrite`, `isRoomsWrite`, `roomsEnded`'s and `roomsView`'s
type switches, and an `e.w.(roomSetWrite)` in `outboxReplyLocked`
(complexity 42). They sit in `writable`, `outboxReplyLocked`,
`capability`, `readsNoHistory`, `tooOld`, `ended`, `view`, `RetrySend`
(through `ownText`) and `endsOnError`. Each slice that added a write
added a branch in each of these places; the review comments in them
("found by the code review") are mostly a write one of them missed.
M3.6a adds the `reactions` write next (spec 4.7, docs/PLAN.md M3.6):
after this fix it should be one new type in one file.

This is PR 1 of 2. PR 2 (`fix/outbox-split`, built by hand after this
merges) splits `outbox.go` into files and brings `client/doc.go`'s Files
list and outbox bullet up to date; none of that is done here, but one
write type moves (F4).

Posts stay as they are: an entry with `w == nil`, its params in
`post`/`params`, its result a `Confirmed` (agreed 2026-12-20: a
`postWrite` is out of scope).

## Reproducing test

`TestWriteEndsAreMethods` (`internal/client/writeshape_test.go`) fails at
the brief commit, with 44 findings, among them:

```
outbox.go:1381:20: outboxReplyLocked tests for the write roomSetWrite, declared in roomwrites.go: make it a method of the write
outbox.go:1034:17: calls save, which tests a write's type (saves.go:326:16): make it a method of the write
outbox.go: the write commandWrite is declared beside the write interface; give it its own file
```

It parses and type-checks the package's non-test files (go/types, so a
call is matched to the function it calls, not by name: `name()` of
another type in names.go, people.go and status.go is not a finding). A
write is a type with every method `method`, `queue`, `creates`, `check`
and `build`; it fails when fewer than 6 are found, so that a rename
cannot make it pass by seeing none. It holds that:

- the file declaring the `write` interface declares no write;
- a type assertion or type switch to a write is only in the file that
  declares that write;
- a function holding one is called only from its own file.

So a write's file may keep a helper of its own (`ownText` comparing one
save with the others is fine where it is, if only `saves.go` calls it),
and the step and the replies reach every write through the interface.
The builder may tighten the test, never weaken it.

## Intended behavior

- **F1** Behavior does not change: every existing test in the repo passes
  with its `_test.go` file and `testdata/` unchanged, among them the
  outbox's unit and fakeserver tests, the N4, N113, N114, N115, N126,
  N141, N142, N143 and N146 tests, and `TestSessionFixtures` (the save
  fixtures). Every event (`CommandDone`, `NameDone`, `MembershipDone`,
  `RoomSetDone`, `MemberDone`, `Confirmed`, `OutboxChanged`) is emitted
  with the same fields, in the same order, under the same conditions; what
  runs after the lock (the name's apply, `ownRoom`) runs as it does now.
- **F2** The step: one function from a queue's head to an outcome, in
  named steps in §5.4's order, and one loop in `writable` that applies the
  outcome. The outcomes: skip (the queue waits), done (removed, the next
  entry is its queue's head), fail (with a cause and whether it may have
  run), end unwritten (`endWithout`), take again (the save rebuild of a
  stalled one: as unconfirmed, the same queue looked at again), and write.
  The steps, each a named function or method: ready (live, retry wait,
  room ready, same user); capability (N146, with the save's B6
  exception); hold (N143, with the join, leave and room writes'
  exception); check (§5.4 steps 1 and 2: holds, changed, unavailable); the
  60 s rule (N4, `late`); the save's rebuild on a newer snapshot; build
  (step 3, once per id, N141; too large, P-m8). The `Sending` head with R
  (rewrite) goes through the same function. Each N-number and review
  comment moves with the code it explains.
- **F3** A write's end is the write's: the `write` interface (or an
  interface beside it that every write implements) says, in place of
  each type test,
  - whether any error answer ends it with no failed entry (today's
    `endsOnError`);
  - how a result ends it, how an error ends it, and how step 1's "already
    holds" ends it: the event it reports, if any, and what runs after the
    lock;
  - how a late N146 error under an id R replaced reaches it (a join,
    leave or room write: yes; a command: only under its current id);
  - its capability (`capability`), whether its check reads history
    (`readsNoHistory`), whether its capability's loss is `tooOld`;
  - the save's particulars: B6 (step 1 before failing for the missing
    capability), `maybe` from `ran()` on changed and unavailable, the
    rebuild on a newer snapshot (`latest`, `builtFrom`), no `pending` on
    R, `ownText` on R;
  - what it adds to an `OutboxEntry` (`view`).

  A write with nothing particular for one of these gets it from a shared
  default (an embedded type or a helper), not a branch in the step.
- **F4** `commandWrite` and its params leave `outbox.go` for a file of
  their own (say `command.go`); nothing else moves files in this PR.
- **F5** `writable` and `outboxReplyLocked`, and every function the step
  and the replies are split into, are at most cognitive complexity 30
  (gocognit, as docs/health/README.md runs it).
- **F6** docs/DESIGN.md §5.4's paragraph on an entry ("An entry is a
  method and a builder of its params") says that a write also says how
  its result and its error end it, and where (`internal/client`, the
  `write` interface), in the same plain words as the rest.

## Code

- `internal/client/outbox.go`: the step function and its steps,
  `writable`'s loop, `outboxReplyLocked`, the `write` interface, the
  removal of `endsOnError`, `isCommandWrite`, `isNameWrite`,
  `isMembershipWrite`, `capability`, `readsNoHistory` and `view`'s type
  tests (F2, F3).
- `internal/client/command.go` (new): `commandWrite` (F4).
- `internal/client/name.go`, `membership.go`, `roomwrites.go`,
  `saves.go`: each write's methods for F3; `isRoomsWrite`,
  `roomsEnded`'s and `roomsView`'s switches, `e.name()`,
  `e.membership()`, `e.save()` go or stay file-local.
- `docs/DESIGN.md` §5.4 (F6).
- `docs/BACKLOG.md`: the chore's entry removed.
- Tests: the reproducing test only; no other `_test.go` file changes.
- No NOTES.md Tracker change is expected: no new spec question, and the
  N-number comments move with their code. If a `TestNxx_` test's place
  in a Tracker row changes, the `docs(notes)` commit updates it.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestWriteEndsAreMethods` fails at the brief commit and passes at HEAD, not weakened (still finds at least 6 writes) | Reproducing test | test |
| C2 | `git diff <brief commit> HEAD --stat -- '*_test.go' '**/testdata/**'` lists no file; `go test -race ./...` passes | F1 | test |
| C3 | The N4, N113, N114, N115, N126, N141, N142, N143 and N146 tests and `TestSessionFixtures` pass, run by name with `-count=1` | F1 | test |
| C4 | `writable` applies outcomes only; the steps are named functions in §5.4's order, ready → capability → hold → check → 60 s → save rebuild → build; R's rewrite goes through the same function | F2 | test |
| C5 | No type test of a write outside its file, and none in the step or the replies (C1's test); the interface's doc comment names each new method's job | F3 | test |
| C6 | `commandWrite` is in its own file; `git diff -M --stat` shows no other file moved | F4 | test |
| C7 | `gocognit -over 30 internal/client/` (v1.2.0, as docs/health/README.md) lists none of `writable`, `outboxReplyLocked` or the functions split from them, and nothing new in `outbox.go`, `command.go`, `name.go`, `membership.go`, `roomwrites.go` or `saves.go` | F5 | by-hand |
| C8 | DESIGN §5.4's entry paragraph names a write's end | F6 | design |
| C9 | By hand in rex against a local aprond, `make handcheck HC=handcheck/m3.1b3.hc`, then the same for `m3.1d2.hc`, `m3.2a2.hc`, `m3.5a2.hc` and `fix-stalled-command-no-row.hc` (a name write, a join and leave, a room write, a save, a stalled command): each passes, its report the same as at the brief commit | F1 | by-hand |

No new hand-check scenario: what the UI shows does not change.

## Out of scope

- The file split of `outbox.go` and `client/doc.go`'s Files list and
  outbox bullet: PR 2, `fix/outbox-split`.
- A post as a write type (`postWrite`): agreed to stay `w == nil`.
- The `reactions` write: M3.6a.
- Any change of behavior, however small or however clearly a bug: a bug
  found while refactoring goes to the run's findings, to be filed, not
  fixed here.

## Stop and ask

- If any existing test has to change, in what it expects or how it
  reaches the code (a renamed unexported function a test calls), stop
  and name the test: keeping a thin wrapper of the old name for a test
  is fine, changing the test is the user's decision.
- If keeping an event's order or an after-lock action exactly as today
  needs the step to look at a write's type, stop and name the case.
- If C7's limit of 30 cannot be met without splitting a step so that its
  N-number comment no longer sits by the rule it explains, stop and say
  which function and its complexity.

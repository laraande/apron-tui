---
name: fix-brief
description: Write the brief, the red reproducing test and the acceptance checklist for an apron-tui bug fix (docs/briefs/fix-<slug>.md), which the brief-to-pr workflow, started by the planner, builds from in the fix's worktree. Use when a later-found bug in `internal/` or `cmd/` is to be fixed from a brief, once the user agrees it should, before any fix code; or when the user types /fix-brief. Not for slices (slice-brief) or tooling and docs PRs.
---

# fix-brief: a fix's brief, its red test and its checklist

A fix brief is the fix's counterpart of a slice brief (slice-brief): what
the builder needs that is not in the repo, and what "fixed" means.
It has no PLAN row and no mockup. What it has instead is a reproducing
test that fails now, committed with the brief, so the bug is proved
before anything is built (docs/PROCESS.md, "Fixes", for the red-test
rule; step 5 says who builds).

The brief is agreed before the build starts (by the planner when every
choice in it is routine: docs/PROCESS.md, "Who decides"), never changed
by the builder, kept after the merge and not edited then, as a slice's.

## 1. Read

First, if the fix's worktree is there already, claim it
(`python3 -I -B .claude/scripts/worktree.py claim <worktree>`, from the
main checkout; if it refuses, stop and tell the user what it printed).

- Where the bug was found (a review finding, a hand check, an issue), and
  the code it is in: enough to name the function, its callers and its
  tests.
- DESIGN and NOTES for what the code is meant to do there; the spec if
  the bug touches the protocol (then the spec-architect, as CLAUDE.md says).

## 2. Write the reproducing test, and see it fail

Write the test the fix must make pass, in the package's `_test.go` file,
and run it: it fails now, for the reason the Symptom gives. A test that
needs an API the fix adds fails to build; that counts as red.

- **A test that reaches the code under test.** For each case the fix
  says returns nil or does nothing (no change, no lock, a lost lock), the
  test sets up the state so the code under test is the one to meet it:
  in the step-1 trial the lost-lock case passed without testing Close at
  all, because the lock was gone before Close ran. Say in the brief what
  each such case must do to be a real test.
- **A case that stays unchanged but that the fix newly reaches gets a
  test too.** When Intended behavior keeps today's behavior for a case
  (an empty value, an unreadable file) and the fix's code now runs on
  it (a new Load, a new branch before it), that case is a new path:
  give it a checklist item with `test` evidence, set up so the case
  reaches the new code. In the first real fix both such cases went
  untested, and dropping the fix's `!= ""` guard passed every test.
- **The NOTES rules on the new path.** Grep NOTES.md for the rules the
  fix's new path reaches (the entries about the records, rooms or states
  it now handles), name each in the brief, and give each a checklist
  item with `test` evidence. The thread-edit fix's new path reached
  N99 (edited mentions), which no item named, and the code and spec
  reviews each found a bug there.
- Only `*_test.go` files and `testdata/` go in the brief's commit, never
  in a protected path (`check_brief.py --staged` refuses anything else
  staged, step 5).
- **A batch** (several bugs in one brief, one fix commit each: step 4,
  "A batch") has each bug's red tests in test files of their own: a new
  file, or one that no other bug's tests change. `fix_lane.py` moves
  whole files, so it can't split one that two bugs share.
  `check_brief.py --staged` runs each bug's tests with the other bugs'
  files set aside: a test that doesn't build makes every test in its
  package red, and proves only its own bug.

## 3. Decide, and ask what is the user's

What the fix changes that a user would notice: a message's exact words,
an exit code, a new warning, what happens on the error. Take your own
recommendation for a routine choice, and ask the user only in the cases
docs/PROCESS.md, "Who decides", lists, together and with a
recommendation each. An F you decided that a user would notice ends with
`(planner, <date>)`, one the user decided with `(user, <date>)`. Settle
the words here (in Intended behavior, quoted), not in a review round: in
the trial a reviewer found the agreed line unclear, a fix round a
question at the brief would have saved. Internal choices stay the
builder's.

A settled text the UI draws (in a box, a row or the status bar; a CLI
command's output is wrapped by the terminal and is not counted) gets its
cells counted against the column it is drawn in, at the narrowest place
it shows: on the phone's 44 columns, and at the cap of each box it is in
(the `*BoxMax` constants and the menus' `maxW` in `internal/ui`, such as
60 for the help overlay and the command popup, 52 for the room menu),
less the borders, the padding and any column before the text. A text
that doesn't fit says how it wraps or is cut, which is settled the same
way. Either way the Checklist gets a golden item at that narrowest
width. fix-help-text-server's agreed `/help` text took 53 cells, was cut
at every width, and only the second code review found it.

A start or threshold value the fix compares with (where a count starts,
which cursor or time a record is measured against) that has more than
one plausible source in the code is such a choice too: name the sources
and pick one, or ask when none is the clear pick. The thread-edit fix
measured moved-in messages against the thread's newest one, and both
reviews found a case where that was wrong: a question the brief could
have asked.

A fix in a path that waits, asks, reads keys, handles signals or has
work in flight gets the tables of slice-brief, "Stateful work": its
states against its inputs, and the orders its events can arrive in,
every cell decided. They go in Intended behavior, after the F list. Draw
them for the whole path the fix touches, not only the case in the
Symptom: fix-login-replace-ctrl-c's brief decided the keys at one
question, and the waits, the second question and the redial beside it
became F5 to F9 in the middle of the PR.

## 4. Write `docs/briefs/fix-<slug>.md`

The slug is the fix's branch name after `fix/`: `fix/state-close-write`
→ `fix-state-close-write`. The format, which `check_brief.py` checks:

````markdown
# fix-state-close-write: a lost final state write says nothing

Agreed: 2026-12-10
Kind: fix

## Symptom

What goes wrong, where (`uiState.Close`, `cmd/apron-tui/state.go`), how it
was found, and its severity. It names, by its whole title in double
quotes, each BACKLOG Bugs entry the fix closes
(`fix-session` hides an entry by it, and the run's checks fail while
`check_brief.py --closed` finds it still listed: the fix deletes its
file, under `docs/backlog/`).
One it closes only in part, which stays (updated), is followed by
`(in part)`; a related entry it does not close is named in another
section.
Any context the builder needs (why this is the
last write) goes here: nothing comes between the header and this section.

## Reproducing test

`TestUIReportsLostStateOnExit` (`cmd/apron-tui/ui_test.go`) fails at the
brief commit:

```
ui_test.go:298: code 0, stderr "": want one line that the state was not saved
```

What it sets up and expects. For each nil or no-op case, what makes the
test reach the code under test. The builder may tighten it, never weaken it.

## Intended behavior

- **F1** `uiState.Close` returns the final write's error; nil when nothing
  changed, with no lock, and after a lost lock.
- **F2** One line per failed server on stderr, after the UI exits
  (planner, 2026-12-10):

  ```text
  apron-tui: <address>: the latest room and read positions were not saved: <error>
  ```

## Code

- `cmd/apron-tui/state.go`: `Close` returns `error` (F1).
- Tests: the reproducing test; which others change.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestUIReportsLostStateOnExit` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | Close returns the write's error; nil in the three cases, each reached | F1 | test |
| C3 | By hand in rex against a local aprond, after the UI is up: ... | F2 | by-hand |

## Out of scope

- What the builder must not fix here, and where it goes instead.

## Stop and ask

- What the builder must not choose: it leaves that part undone and
  returns the question.
````

**A batch** is one brief for 2 to 5 bugs, which `fix-session` groups
(its step 1 has the limits), with one fix commit per bug. A group that
one fix closes is no batch: its brief is the plain one above. In a
batch the Symptom names every entry, and Reproducing test has one
heading per bug, with the whole title of its `docs/BACKLOG.md` entry,
and under it that bug's tests:

```markdown
## Reproducing test

Each fails at the brief commit.

### Bug 1: "`tail '#title'` stays silent after a refused re-listing"

`TestN44_RefusedAfterJoinPromise` (`cmd/apron-tui/promise_test.go`): ...

### Bug 2: "`tail` suggests `--save` after a save refused for a newer file"

`TestN49_RefusedSaveNoSaveHint` (`cmd/apron-tui/save_hint_test.go`): ...
```

The build makes one commit per bug, in this order, and each removes its
own BACKLOG entry: that is how `fix_lane.py` and `rebase.py` know which
commit a bug's tests belong to. A helper or `testdata/` file goes to the
bug whose part names it (or its folder) by its path from the
repository's root, else with the first bug fixed. Put the bugs in the
order they build on each other. A bug that turns out hard while the
brief is written leaves the batch and stays in BACKLOG.

Rules for the parts (slice-brief's rules for the checklist, Stop and
ask, the protected paths, the 80-column lines and "nothing private" hold
as they are):

- **Header lines**: `Agreed:` (`pending`, then the date, step 5) and
  `Kind: fix`. No `Mockup:`.
- **Reproducing test** names each test as `` `TestX` `` (backticks):
  exactly those must fail at the brief commit (`check_brief.py
  --staged` runs them before it, step 5, and `rebase.py` runs them
  there when it rebases the branch), under a plain `go test`: one that
  is red only with a build tag or `-race` is refused.
  Every backticked `TestX` there must be red: name a passing test you
  mention for context without backticks, or in another section. A name
  in a code block is not read.
- **Intended behavior**: `- **F1** ...`, one per behavior the code must
  have; each is the Source of some item. One that a user would notice
  says who decided it (step 3): pr-ready lists the planner's in the PR.
- **NOTES.md**: the builder keeps each entry the fix touches current
  (its text, Tests list and Tracker row), whether the brief names it or
  not.
- **Checklist**: an item with Source `Reproducing test` and `test`
  evidence (fails at the brief commit, passes at HEAD); when a
  reproducing test pins a spec question (`TestNxx_...`; a new
  question's number: `python3 -I -B .claude/scripts/notes_numbers.py
  next`), an item with
  `notes Nxx` evidence (the NOTES entry and its Tracker row name the
  test, in the PR's `docs(notes)` commit), and the Code section says
  so; no `plan` item (no
  PLAN row: the builder is told never to change PLAN.md); an `hc` item if
  what the UI shows changes (one that sees a row something else may move
  without a key names the scenario path that shows it, as in
  slice-brief); a hostile-data item for any new path server bytes take
  to the screen, as in slice-brief.
- **A by-hand item says how**: its setup (what is running, in which pane),
  its timing ("after the UI is up": the hand-check runner can't change a
  file's mode mid-run, and a folder made read-only before the start gives
  a different error), and where the result is read (`echo $?` in a shell
  pane: the runner's pane shows no exit code).

## 5. Check, show, commit

- `python3 -I -B .claude/skills/slice-brief/check_brief.py --draft docs/briefs/fix-<slug>.md`
  until it prints nothing.
- **The read for undecided cases**, for a fix in a stateful path (step
  3): as slice-brief, step 4, says, with its prompt, before the brief is
  agreed.
- Play each existing scenario an `hc` item names, as slice-brief, step 4,
  says ("Play each existing scenario an `hc` item names"), in the fix's
  worktree (made as below, if it isn't there yet). The red test changes
  no product code, so the worktree still builds the base's.
- With every question that is the user's answered, set `Agreed:`
  (`<date> (planner)` when there was none) and check again without
  `--draft`. Don't wait for an OK on the brief as a whole: tell the
  user, in a few lines, what goes wrong today, what the fix does that
  they would notice, and that the build starts.
- Branch and worktree as CLAUDE.md says (`fix/<slug>`, `make worktree
  BRANCH=fix/<slug>`), unless they are there already (step 1 claimed it). Stage
  the brief and the red test alone, run `check_brief.py --staged
  docs/briefs/fix-<slug>.md` (it refuses anything else staged, and
  works only with an `origin/main` ref, to find the PLAN lines the
  branch adds; then it runs each test the brief names, on what is
  staged, and refuses one that is not red: give the command ten
  minutes, since `go test` may build every package first), and
  commit them together as the branch's first commit,
  `docs(briefs): brief for fix-<slug>, with its red test`, with
  no `Co-Authored-By` line naming Claude, no `Claude-Session` line
  and no claude.ai session link in its message, whatever an
  attribution note says (the user's instructions forbid them; the
  push gate refuses a push or `gh pr create` that brings one). That
  commit fails `go test`, on purpose. Never push the branch before
  the test has moved (below).
- **Build** as slice-brief's step 5 says: the planner starts the
  `brief-to-pr` workflow with `kind` `fix`, the fix's worktree, the
  brief's path, the base and `spec` (no `pr`), and when it returns
  saves its result and hands off (a `built` run), so pr-ready, "After a workflow
  run", goes on in the next session.
  A question never ends the run (docs/PROCESS.md, "The workflow",
  rule 1). The builder's rules (`.claude/agents/builder.md`) hold here
  too, and so does the hook that holds the protected paths for every
  `builder` agent (docs/PROCESS.md, "Hooks"), with the planner's read
  of the branch's changed paths when the run returns. There is no
  draft PR and no PLAN row: the builder never changes docs/PLAN.md.
  Its first commit is the
  fix that makes the reproducing test pass (in a batch, one fix commit
  per bug, each making its bug's tests pass); it never makes a fixup of
  the brief commit, and never weakens the test.
- Then `pr-ready`, "After a workflow run". After its fold and
  rebase (step 4: `rebase.py`,
  which checks that the test is still red at the brief commit), and
  before `mark-ready.sh`, move the test into the fix's commit, so that
  every commit passes `go test` (a batch's: each bug's tests into that
  bug's commit, with the same command): `python3 -I -B
  .claude/scripts/fix_lane.py move --worktree <worktree> --base <onto>
  --brief-commit <brief_commit> --brief docs/briefs/fix-<slug>.md`,
  with the `onto` and `brief_commit` of `rebase.py`'s JSON. HEAD's tree
  does not change.
- A brief change follows slice-brief's procedure; its commit may
  change the test too. `check_brief.py --staged` runs the tests only
  for the branch's first brief commit: after a change to the brief's
  named tests or to a test, see each fail yourself before the commit.

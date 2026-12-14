---
name: fix-brief
description: Write the brief, the red reproducing test and the acceptance checklist for an apron-tui bug fix (docs/briefs/fix-<slug>.md), which the slice-build workflow (kind fix) builds from with a Sonnet builder and its validator checks. Use when a later-found bug is to go through slice-build, once the user agrees it should, before any fix code; or when the user types /fix-brief. Not for slices (slice-brief) or tooling and docs PRs.
---

# fix-brief: a fix's brief, its red test and its checklist

A fix brief is the fix's counterpart of a slice brief (slice-brief): what
the Sonnet builder needs that is not in the repo, and what "fixed" means.
It has no PLAN row and no mockup. What it has instead is a reproducing
test that fails now, committed with the brief, so the run can prove the
bug before anything is built (docs/CHAIN.md, "Fixes").

The brief is agreed with the user before the workflow starts, never
changed by it, kept after the merge and not edited then, as a slice's.

## 1. Read

- Where the bug was found (a review finding, a hand check, an issue), and
  the code it is in: enough to name the function, its callers and its
  tests.
- DESIGN and NOTES for what the code is meant to do there; the spec if
  the bug touches the protocol (then the spec-architect, as CLAUDE.md says).

## 2. Write the reproducing test, and see it fail

Write the test the fix must make pass, in the package's `_test.go` file,
and run it: it fails now, for the reason the Symptom gives. A test that
needs an API the fix adds fails to build; that counts as red (the
preflight says which).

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
  in a protected path (check_validation.py refuses anything else).

## 3. Decide with the user

What the fix changes that a user would notice: a message's exact words,
an exit code, a new warning, what happens on the error. Settle the words
here (in Intended behavior, quoted), not in a review round: in the trial
a reviewer found the agreed line unclear, a fix round a question at the
brief would have saved. Internal choices stay the builder's.

A start or threshold value the fix compares with (where a count starts,
which cursor or time a record is measured against) that has more than one
plausible source in the code is the user's choice too: name the sources,
recommend one, and ask. The thread-edit fix measured moved-in messages
against the thread's newest one, and both reviews found a case where
that was wrong: a question the brief could have asked.

## 4. Write `docs/briefs/fix-<slug>.md`

The slug is the fix's branch name after `fix/`: `fix/state-close-write`
→ `fix-state-close-write`. The format, which `check_brief.py` checks:

````markdown
# fix-state-close-write: a lost final state write says nothing

Agreed: 2026-12-10
Kind: fix

## Symptom

What goes wrong, where (`uiState.Close`, `cmd/apron-tui/state.go`), how it
was found, and its severity. Any context the builder needs (why this is the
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
- **F2** One line per failed server on stderr, after the UI exits:
  `apron-tui: <address>: the latest room and read positions were not saved: <error>`.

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

- When the builder must stop instead of choosing.
````

Rules for the parts (slice-brief's rules for the checklist, the
protected paths and "nothing private" hold as they are):

- **Header lines**: `Agreed:` (`pending`, then the date) and `Kind: fix`.
  No `Mockup:`.
- **Reproducing test** names each test as `` `TestX` `` (backticks): the
  preflight runs exactly those at the brief commit and needs each to fail.
  Every backticked `TestX` there must be red: name a passing test you
  mention for context without backticks, or in another section. A name
  in a code block is not read.
- **Intended behavior**: `- **F1** ...`, one per behavior the code must
  have; each is the Source of some item.
- **Checklist**: an item with Source `Reproducing test` and `test`
  evidence (fails at the brief commit, passes at HEAD); when a
  reproducing test pins a spec question (`TestNxx_...`), an item with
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
- Show the user the Symptom, Intended behavior, Checklist and Stop and
  ask; on their OK set `Agreed:` and check again without `--draft`.
- Branch and worktree as CLAUDE.md says (`fix/<slug>`, `make worktree
  BRANCH=fix/<slug>`). Stage the brief and the red test alone, run
  `check_brief.py --staged docs/briefs/fix-<slug>.md` (it refuses
  anything else staged), and commit them together as the branch's
  first commit, `docs(briefs): brief for fix-<slug>, with its
  red test`. That commit fails `go test`, on purpose; the fold moves the
  test into the fix's commit (`fix_lane.py move`), after which every
  commit passes. Never push the branch before the run's fold.
- The workflow's arguments add `kind: 'fix'`; `row` is `fix-<slug>`
  (docs/CHAIN.md, "Starting the workflow"), which also gives `base`
  (the branch's merge-base with origin/main) and the govulncheck check
  right before the start. A brief change follows
  slice-brief's procedure; its commit may change the test too.

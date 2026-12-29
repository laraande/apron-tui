# Review standards

The rules for writing and reviewing code in this repository, adopted
from nit patterns (CONTRIBUTING.md, "Review standards and nits") or
decided by the user.
Reviewers, people and agents, read this before a review; a finding
against one of these rules cites it.

A rule is one line: the rule, the check that enforces it (or "none":
a reviewer looks for it), and the pattern it came from. A made-up
example (no such rule or check exists):

    - Each table case runs in t.Run. Checked by: archtest TestTableCasesInRun. (patterns/table-test-runs-cases-without, adopted 2026-12-20)

Until 2026-12-14 a pattern reached this file when the maintainer
accepted it (`make nits` marked a pattern `due` at three sightings); its
file's status became `adopted <date>: STANDARDS.md` (with the check, if
one was added), or stayed `R<n>` when it came here through a row of the
chain's proposals ledger (docs/chain/proposals.md). A pattern whose only
fix was a line in the build chain's prompts became a chain proposal
instead; a rule here could also reach the chain's builder as a prompt
line, named in its "Checked by".

From 2026-12-14 (chain review) no new patterns and no per-branch nit
files are recorded (what happens to a nit: `pr-ready`, step 3). This file
stays and is still followed; the open patterns were closed as not
pursued.

## Findings

- A cost (CPU, memory, connections) only a hostile or broken server can cause is judged by docs/DESIGN.md §9.10: what is a known gap, what never is, a listed gap made worse. Report a known gap as one, whatever its rating; it is never dropped as a nit. Checked by: none (a reviewer reads §9.10). (decided by the user 2026-12-18)

## Go

- A function that wraps or breaks text to a width has a property test over random text and widths: no line wider than the width, except what its doc comment allows (a word longer than the width alone on its line), with words longer than the width, the smallest width it takes and wide runes among the inputs. Checked by: none (the builder reads this file, `.claude/agents/builder.md`; a reviewer looks for it). (patterns/wrap-edge-case-overflows, adopted 2026-12-12)
- Two functions that decide the same thing (who is you, a path) call one shared helper, never each from its own source (the view's You in one, the server's user id in the other). Checked by: none (a reviewer greps for another place that decides the same thing). (patterns/same-decision-two-sources and patterns/two-parts-compute-same-path, adopted 2026-12-14)

## Tests

- A fix tests each case it newly reaches, the unchanged ones too: a case whose behavior stays the same but whose path now runs through new code (a new load, a new branch or check before it) gets a test set up so the case reaches that code; that test may pass before the fix. Checked by: none (fix-brief step 2 for a fix brief, tools-session step 4a for a hand PR, pr-ready step 3 for a review's fix; a reviewer looks for it). (patterns/case-fix-newly-reaches-test, adopted 2026-12-11)
- A regression test builds the case its comment cites, in that case's shape (the same input kind, the same path): a comment naming one case over a body that tests another is rewritten or the body changed. Checked by: none (a reviewer reads each regression test's comment against its body). (patterns/regression-test-comment-names-case, adopted 2026-12-12)
- A static scan for a path's readers or writers has a test seeding each form the repo uses to name that path (a string literal, a `filepath.Join` of separate names, a constant), found by grep before the tests are written. Checked by: none (a reviewer greps for the forms the tests leave out). (patterns/static-scan-readers-recognizes-some, adopted 2026-12-12)
- A fix to one form of a command or read is checked against each sibling form the code handles nearby, each with its own test; an error reached from more than one state is worded, and tested, for each state. Checked by: none (a reviewer lists the sibling forms and states). (patterns/fix-covers-some-sibling-forms and patterns/error-names-one-cause-of-several, adopted 2026-12-14)

## Scripts and hooks

- A script that acts on remote state (a branch on origin, a pull request) asks for it fresh: from the remote's refs right after a `git fetch --prune`, or from `git ls-remote` or `gh`. Where it reads local refs without a fetch, it says so and how to refresh them. Checked by: none (tools-session step 4b; a reviewer looks for it). (patterns/local-copy-remote-state-taken, adopted 2026-12-12)
- A script that parses git's output takes paths from its `-z` form, never from text lines, and its tests feed it a path with a space, a binary change and a mode-only change. Checked by: none (tools-session step 4b; a reviewer looks for it). (patterns/git-output-parsed-text-handles, adopted 2026-12-12)
- A script or hook that parses a shell builtin (the push and PR gates) has test cases for its look-alike forms: clustered and valued options, its printing and unsetting forms, and an option-like word after an operand (`printf`'s `-v` after the format, which sets nothing). Checked by: none (the gates' docstrings don't say it, so a reviewer looks for it there). (patterns/audit-check-misreads-shell-builtin, adopted 2026-12-12)
- A checker reports every subprocess failure the same way, as a problem line, never as a traceback beside sibling calls that return one (no `check=True` whose `CalledProcessError` reaches the top uncaught). Checked by: none (a reviewer reads each subprocess call of a changed checker). (patterns/script-subprocess-failure-raises-traceback, adopted 2026-12-12)
- A refusal that names a way past it (a command to run, a flag to add) names a step that gets past this case, never one that refuses the same case (`rebase.py --pushed-brief yes` for a branch it also refuses); and when the refusal reaches more than one kind of caller (the planner, a person, a build run's agents), it says which of them takes that step, since not every caller may take every step (the removed chain's audit flagged an agent's fetch, push, rebase or stash). Checked by: none (a reviewer reads each changed refusal against the step it names and who can get the refusal). (patterns/refusal-way-past-caller-may-not-take, adopted 2026-12-14)
- A refusal message names the word or form that matched, so a harmless call refused by a broad guard shows what to change. Checked by: none (a reviewer reads each changed refusal). (patterns/broad-guard-refuses-harmless-call, adopted 2026-12-14)
- A doc or comment that says how bash or zsh reads a form has a test that runs the form in that shell (both, when it names both), not a reading from memory. Checked by: none (a reviewer looks for the test beside each such sentence). (patterns/doc-states-shell-reading-untested, adopted 2026-12-14)
- Each refusal or fallback exit a script or hook documents has a test that reaches it (a missing or failing helper, an option bundle). Checked by: none (a reviewer matches the documented exits to the tests). (patterns/refusal-path-untested, adopted 2026-12-14)

## Docs

- A BACKLOG item goes under the section whose heading it fits: only bugs go under "Bugs", and an item tied to the first release, to the phone reaching the Pi, or to after M5 goes in that section, not under "Any time (small, independent of the milestones)"; a bug or request only a server without `rooms` meets goes under "Servers without `rooms`", support kept for later, the one other section a bug may go in (its intro names the bugs that stay under "Bugs"). Checked by: archtest TestBacklogKinds for "Bugs" (a bug outside it and the roomless section, or another Kind in it); none for the other sections (the BACKLOG intro says it; a reviewer looks for it). (patterns/backlog-item-filed-under-section, adopted 2026-12-11)
- A `.md` line a change adds fits in 80 columns: a reflowed paragraph is rewrapped whole. Table rows, fenced code, lines with a URL, headings, front matter and HISTORY.md's entry lines are exempt, as are protocol/, docs/review/nits/ and the one-line-entry files (patterns, this file, the proposals ledger). Checked by: .claude/hooks/md_line_length.py (make check, mark-ready.sh; not CI), and for every line of a brief and, with --staged, the docs/PLAN.md lines a branch adds, check_brief.py. (patterns/reflowed-paragraph-left-over-long, adopted 2026-12-12)
- A BACKLOG entry has the fields the BACKLOG intro lists for its section, whoever writes it (a person, a skill, the fixer). Checked by: archtest TestBacklogFields. (patterns/new-backlog-item-without-fields, adopted 2026-12-12)
- A change to how something behaves updates, in the same PR, every guide that describes the old behavior (the guides and the records left alone: pr-ready step 0): grep them for its old wording and names. Checked by: none (pr-ready step 0 greps before the reviews, and takes the stale claims the builder listed; a reviewer greps again, and the fixer fixes it whatever its kind). (patterns/user-doc-keeps-claim-change, adopted 2026-12-11)
- A guide points to a rule's home (the homes docs/PROCESS.md lists at its top) instead of restating it. A restatement kept for its reader (a skill an agent reads alone) is checked against its home in every PR that changes either. Checked by: none (a reviewer greps the rule's home for what the guide says). (patterns/guide-restates-rule-claude-md, adopted 2026-12-12)
- A summary or verdict line (a review's, a retro's, a PR's) agrees with each section below it: re-read it against them before the commit, or for a PR description before the PR opens. Checked by: none (a reviewer reads the summary last). (patterns/summary-line-contradicts-detail-below, adopted 2026-12-12)
- Before a change adds, drops or alters a tracked item (a BACKLOG entry, a ledger part) or a step other parts call, grep or list what exists and what calls it, name each one in the PR, and say when a dropped item comes back. Checked by: none (a reviewer greps for the callers and the twin entry). (patterns/two-backlog-items-plan-same, patterns/tracked-items-removed-without-revisit and patterns/proposal-names-one-caller-of-shared-step, adopted 2026-12-14)
- A list of declined or not-worth-doing items gives each item its own reason, checked against that item. Checked by: none (a reviewer reads each reason against its item). (patterns/reason-given-group-items-fits, adopted 2026-12-14)

## Skills

- A skill, doc or prompt that sends its reader to a section names the section as its heading or item reads, in quotes after the file (`docs/PROCESS.md, "Safety"`), and a renamed section takes every reference with it. Checked by: archtest TestDocSectionsExist for quoted names in the living docs and in the scripts and prompts under `.claude/`; TestDocPathsExist for the backticked paths; none for a name without quotes (a reviewer looks for it). (patterns/skill-names-doc-section-repo, adopted 2026-12-12)
- The Docs rule on pointing to a rule's home holds for behavior too: a brief, a fix's description or a proposal that says what a behavior must match names the function or spec rule that holds it, instead of restating it. Checked by: none (a reviewer reads the named function or rule against what the text says). (patterns/proposal-restates-rule-loosely, adopted 2026-12-14)
- A skill's or script's check comes after the last step that writes what it checks, or is repeated there. Checked by: none (a reviewer finds, for each check, the steps that write its input). (patterns/check-runs-before-parts-written, adopted 2026-12-12)

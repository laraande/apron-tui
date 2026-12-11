# Nit patterns

| # | Pattern | Could be prevented by | PRs | Count | Status |
|---|---|---|---|---|---|
| T1 | A comment cites the wrong § for a spec rule | an archtest that checks a cited § exists, or a builder-prompt line to check each § cite against PROTOCOL.md | #162 | 1 | open |
| T2 | A log field in a form you can't read on its own (a bit mask) | a brief or builder-prompt line: log fields by name, never as a number to decode | #162 | 1 | open |
| T3 | An audit check misreads a shell builtin's look-alike forms (clustered or valued options, printing or unsetting forms, `-v` after printf's format) | a line in `.claude/chain/audit_run.py`'s docstring: each builtin a check parses gets test cases for those forms | #168 | 1 | open |
| T4 | A new exception to a rule isn't named where the rule is documented | a pr-ready line: each allow-list entry or exception a PR adds is named where the rule is stated (the docstring, docs/CHAIN.md's audit table) | #168 | 1 | open |
| T5 | An agent design takes a reply in chat as the user's approval | a skill-writing checklist line: who may approve, and through which channel the server can't forge | #169 | 1 | open |
| T6 | A privacy rule names some outputs or data kinds and misses one (a room reply, a `user_id`) | one shared list of private data kinds and outputs that skills cite instead of their own | #169 | 1 | open |
| T7 | A fix brief and its commit say the red test is in the brief commit, after the fold moved it into the fix commit | fix-brief: say "fails at the brief commit; the fold moves it into the fix commit", or the fold rewords the brief commit's subject | #170 | 1 | open |
| T8 | A case the fix newly reaches has no test (a stored file that does not read) | fix-brief rule: a test item for each unchanged case the fix newly reaches | #170 | 1 | open |
| T9 | A table test runs its cases without `t.Run` | a builder-prompt line: each table case in `t.Run`, named | #170 | 1 | open |
| T10 | A doc comment not updated for the behavior the change adds | a builder-prompt line: update the doc comment of each function whose behavior changes | #170, #172 | 2 | open |
| T11 | A test pins behavior a BACKLOG bug entry calls wrong, without saying so | a builder/fixer-prompt line: a test that pins a known bug's behavior names its BACKLOG entry | #170 | 1 | open |
| T12 | A periodic tick runs faster than the text it redraws can change (a 1 s countdown that reads `at 15:04`) | a builder-prompt line: a tick's period follows the finest unit its text shows | #172 | 1 | open |
| T13 | A UI action's call into the session (which client method it makes) has no test; only the asks it records are tested | a brief line: each new UI-to-session call is tested through a fake session | #172 | 1 | open |
| T14 | A wrap or line-break helper's edge case (a word longer than the width) pushes a line past the width | a property test for every wrap helper: no line wider than its width | #172 | 1 | open |
| T15 | Server text cut by runes, which can split a grapheme cluster | an archtest: no `[]rune(` cut of text in `internal/ui`; cut with sanitize's cluster-aware helpers | #172 | 1 | open |
| T16 | A fix gates one reader of shared state, not its sibling (the row's page, but not `loadStamp`) | a fixer-prompt line: when gating a field, grep each of its readers | #172 | 1 | open |
| T17 | A hook's text match misses a form sh rewrites before it runs (a name split by a backslash-newline) | a line in the hooks' docstrings: match against the text after sh's own rewrites (line continuations joined with nothing between), with a test per form | #171 | 1 | open |
| T18 | A broad guard refuses a harmless call with a message that doesn't say what matched | a hooks rule: each refusal message names the word or form that matched | #171 | 1 | open |
| T19 | A commit meant to carry no code (an `amend!` reword) is not checked to carry none | a fold check that an `amend!` commit changes no file (now in slice-build) | #173 | 1 | open |
| T20 | A doc's command runs a bare tool where the Makefile pins its version (govulncheck) | a docs rule: give the make target or the Makefile's pinned command, never the bare tool | #173 | 1 | open |
| T21 | Results merged across an agent's reruns are appended without a dedup (the same question twice) | a script rule: what is merged across reruns is keyed by its item id | #173 | 1 | open |
| T22 | Two parts compute the same path each on their own (the aprond checkout, in the builder prompt and the audit) | one helper both call (here `gates.server_repo`) | #173 | 1 | open |
| T23 | A path guard checks containment one way only (contains the checkout, not inside it) | a line in the audit's docstring: each path guard is tested both ways | #173 | 1 | open |
| T24 | A step that fails after its side effect reports the state as before it (a fold that rewrote the branch, then failed, said "as it was") | a script rule: mark the side effect when it happens (a marker line), and report from the marker, not the exit code | #175 | 1 | open |
| T25 | A retry loop over an external command has no progress check (rebase --continue refused the same way each round) | a script rule: a loop over an external command stops when a round changes nothing | #175 | 1 | open |
| T26 | A script's git inherits user config that reaches outside its scratch (rebase.updateRefs moving other branches) | a script rule: pass `-c <setting>=false` for each git setting that can move refs or run programs, in every rebase it runs, real or rehearsed | #175 | 1 | open |
| T27 | Git output parsed as text handles plain paths and text hunks only (a path with a space, a binary or mode-only change) | a script rule: take paths from git's `-z` output, and test each parser with a space, a binary and a mode change | #175 | 1 | open |
| T28 | A doc's command assumes a folder exists (mktemp in a folder not made yet) | a docs rule: a command that writes under a folder makes it first (`mkdir -p`) | #175 | 1 | open |
| T29 | A commit's docs cite a section that a later commit of the PR adds | pr-ready's commit layout check: each doc section a commit cites exists at that commit | #175 | 1 | open |
| T30 | A local copy of remote state taken as current (a remote-tracking ref of a deleted branch) | a script rule: ask the remote when it was just fetched; use local refs only without a fetch, and say how to refresh them | #175 | 1 | open |
| T31 | A recovery step (skip, continue) taken on a condition broader than the case it is for | a script rule: each recovery step tests the case's own signal (rerere's output), and stops otherwise | #175 | 1 | open |
| T32 | A test relies on the machine it runs on (no repository above the temp folder, a git new enough for a flag) | a test rule: a test builds or names what it needs (a path that doesn't exist, its own repository) and skips with the reason when the tool can't | #176 | 1 | open |
| T33 | An error blames the input for a limit of the tool (a SHA-256 commit id called "not a commit id") | a review line: an error that refuses valid input names the tool's limit, not a fault in the input | #176 | 1 | open |
| T34 | A bug write-up names a cause or an arrival route from log fields without reading the code that set them (a divider "ignored" a cursor it uses only when lower; "live" for a recovery turn) | a bug-report skill line: before drafting, check each claimed cause against the code, and each route against the run's lines around it | #177 | 1 | open |
| T35 | A figure in a write-up left unexplained (2 counted, then 15 unread) | a bug-report skill line: each number in a draft says which step produced it | #177 | 1 | open |
| T36 | A bug sighting added under the wrong bullet (Fix instead of Where seen) | a bug-report skill line: a sighting goes under **Where seen**; **Fix** holds only the route and what the fix covers | #177 | 1 | open |
| T37 | A BACKLOG entry's fix scope widens without its NOTES "Known bug" item and waiting brief | a bug-report skill line: a sighting that widens a fix names the NOTES item and brief to update, in the PR or as a Deferred line | #177 | 1 | open |

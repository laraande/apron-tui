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

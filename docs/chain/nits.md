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
| T10 | A doc comment not updated for the behavior the change adds | a builder-prompt line: update the doc comment of each function whose behavior changes | #170 | 1 | open |
| T11 | A test pins behavior a BACKLOG bug entry calls wrong, without saying so | a builder/fixer-prompt line: a test that pins a known bug's behavior names its BACKLOG entry | #170 | 1 | open |

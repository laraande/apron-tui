# Nit patterns

| # | Pattern | Could be prevented by | PRs | Count | Status |
|---|---|---|---|---|---|
| T1 | A comment cites the wrong § for a spec rule | an archtest that checks a cited § exists, or a builder-prompt line to check each § cite against PROTOCOL.md | #162 | 1 | open |
| T2 | A log field in a form you can't read on its own (a bit mask) | a brief or builder-prompt line: log fields by name, never as a number to decode | #162 | 1 | open |
| T3 | An audit check misreads a shell builtin's look-alike forms (clustered or valued options, printing or unsetting forms, `-v` after printf's format) | a line in `.claude/chain/audit_run.py`'s docstring: each builtin a check parses gets test cases for those forms | #168 | 1 | open |
| T4 | A new exception to a rule isn't named where the rule is documented | a pr-ready line: each allow-list entry or exception a PR adds is named where the rule is stated (the docstring, docs/CHAIN.md's audit table) | #168 | 1 | open |
| T5 | An agent design takes a reply in chat as the user's approval | a skill-writing checklist line: who may approve, and through which channel the server can't forge | #169 | 1 | open |
| T6 | A privacy rule names some outputs or data kinds and misses one (a room reply, a `user_id`) | one shared list of private data kinds and outputs that skills cite instead of their own | #169 | 1 | open |

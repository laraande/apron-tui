# An audit check misreads a shell builtin's look-alike forms (clustered or valued options, printing or unsetting forms, `-v` after printf's format)

- T-number: T3
- Prevented by: a line in `.claude/chain/audit_run.py`'s docstring: each builtin a check parses gets test cases for those forms
- Status: open
- Seen before the move: #168, #179

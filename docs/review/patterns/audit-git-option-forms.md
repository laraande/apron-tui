# An audit check reads a git subcommand's options differently from git (a value inside a cluster, an option before the verb, an abbreviation git refuses, a spelling git rejects pinned by a test)

- Prevented by: a line in `.claude/chain/audit_run.py`'s docstring: each git subcommand a check parses gets test cases checked against a real git run, for clusters, valued options, abbreviations and options before the verb
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

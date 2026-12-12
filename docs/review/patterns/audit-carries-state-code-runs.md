# The audit carries state (a `cd`) out of code that runs in a subshell or may not run (a coprocess, the branch of an `if` not taken)

- T-number: T38
- Prevented by: a line in `.claude/chain/audit_run.py`'s docstring: each construct a parse change reaches gets a test of the cwd and variables after it (a branch, a loop, a subshell)
- Status: open
- Seen before the move: #179

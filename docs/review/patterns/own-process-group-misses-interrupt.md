# A child moved to its own process group (to kill it whole at a deadline) no longer gets the caller's Ctrl-C, and outlives it

- Prevented by: a script rule: a child started with `start_new_session` is killed with its group on any exception, not only on the timeout
- Status: open

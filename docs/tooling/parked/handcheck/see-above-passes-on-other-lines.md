# `see A above B` can pass on lines a check doesn't mean

It compares A's first line with B's last, so a header higher up satisfied a
check of the pending row's name and the scenario passed without the fix (run
wf_c9482ddc-6a3, #426, caught by the reviews; hits: 1). Parked: the check was
rewritten to match its own line; un-parks on a second scenario that passes
without its fix.

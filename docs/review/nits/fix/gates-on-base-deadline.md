# Nits: fix/gates-on-base-deadline

- 1 fixed [error-names-one-cause-of-several]: fold.py's report called a submodule update that ran out of time a go test timeout
- 2 fixed [regression-test-comment-names-case]: the submodules timeout test hung the local-copy try while its comment named the clone from the configured URL
- 3 fixed [case-fix-newly-reaches-test]: no test of update() with its deadline already past
- 4 fixed [own-process-group-misses-interrupt]: a Ctrl-C left the clone running in its own process group
- 5 fixed [list-names-rule-reads-complete]: the submodules docstring named gates.py as the only caller passing a timeout, not fold.py
- 6 fixed [script-subprocess-failure-raises-traceback]: git output that is not UTF-8 would raise a traceback, not a problem line
- 7 fixed [comment-points-removed-record]: the test comment pointed to the BACKLOG entry this branch removes
- 8 fixed [doc-comment-updated-behavior-change]: update()'s docstring left out the interrupt path, and submodules' read as if an interrupt became TimedOut
- 9 fixed [test-poll-loop-no-limit]: the interrupt test's wait for the fake git's child had no limit
- 10 fixed [case-fix-newly-reaches-test]: no test read the fold report's new timeout step

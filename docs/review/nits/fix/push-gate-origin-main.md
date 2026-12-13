# Nits: fix/push-gate-origin-main

- 1 dropped [refusal-way-past-caller-may-not-take]: "run git fetch origin" in the stale-main refusal is a step a run's audit flags; in the chain the planner pushes, outside the run
- 2 fixed [script-git-inherits-user-config]: the gate's ls-remote ran remote.origin.uploadpack and core.sshCommand from the worktree's config
- 3 fixed [exception-not-named-with-rule]: CHAIN.md didn't name the refusal when origin's main can't be read
- 4 fixed [case-fix-newly-reaches-test]: no test of an orphan branch, now measured from main's commit
- 5 fixed [error-names-one-cause-of-several]: any rev-parse failure was reported as "no local origin/main"
- 6 fixed [case-fix-newly-reaches-test]: no test of an origin with no main
- 7 fixed [doc-comment-updated-behavior-change]: origin_main's docstring said no program from the worktree's config runs; a credential helper or askpass may
- 8 dropped [script-subprocess-failure-raises-traceback]: any failure of git config --get in gate_remote reads as "unset", not only exit 1
- 9 fixed [doc-comment-updated-behavior-change]: "read once per push command" is once per hook call
- 10 dropped [regression-test-comment-names-case]: the pushInsteadOf subtest asserts the refusal, not its reason
- 11 fixed [doc-comment-updated-behavior-change]: test comments and messages still said GitHub's main
- 12 dropped [test-leaves-state-shared-fixture]: test_orphan_branch_in_chain leaves m2/orphan in the class's repository

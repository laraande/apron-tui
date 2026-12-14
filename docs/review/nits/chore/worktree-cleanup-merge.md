# Nits: chore/worktree-cleanup-merge

- 1 dropped [guard-released-before-check-passes]: handoff unlocks the worktree before worktree-done checks it (moot: handoff now unlocks on every path)
- 2 fixed [test-condition-cannot-fail]: the run from protocol/ passed on "no worktree has branch", not the main-checkout refusal
- 3 fixed [git-output-parsed-text-handles]: a rename in porcelain's work-tree column garbled the source path
- 4 fixed [same-decision-two-sources]: GH_TOKEN dropped by the make targets but kept by maintain.py's survey
- 5 fixed [user-doc-simpler-than-rule]: CONTRIBUTING's "nothing is left" without ignored files or the lock
- 6 dropped [error-names-one-cause-of-several]: "commits not pushed" when the local branch is only behind the PR head
- 7 dropped [step-fails-after-side-effect]: a remove that fails part way is reported as a plain refusal
- 8 fixed [error-names-one-cause-of-several]: the main-checkout refusal named only a linked worktree, also given for a submodule
- 9 fixed [reflowed-paragraph-left-over-long]: two edited worktree.py docstring lines and a Makefile comment line left unwrapped
- 10 dropped [same-decision-two-sources]: maintain.py's lists 1-5 still run gh with GH_TOKEN, list 6 without (lists 1-5 predate the branch)

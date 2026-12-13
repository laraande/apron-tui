# Nits: fix/gates-dollar-quote

- 1 fixed [doc-comment-updated-behavior-change]: push-gate's module docstring said an unparsed call is refused only if it names push or merge, while one naming git or gh is (a quote after $$ among them)
- 2 fixed [doc-states-shell-reading-untested]: ansi_c_quotes' docstring and the test comments said zsh reads $$' as $ and a $'...' quote; zsh reads the pid and a $'...' quote
- 3 fixed [doc-comment-updated-behavior-change]: commands()' docstring dropped $'...' from the quoting glued_hash misreads, which it still misreads
- 4 fixed [regression-test-comment-names-case]: a push-gate case with an escaped $ sat under the comment about $$'
- 5 dropped [case-fix-newly-reaches-test]: no test walks a cd in both readings (each reading starts again from the start directory)
- 6 fixed [check-repeats-same-input-per-reading]: approve-gate checked each inner text once per reading, without push-gate's dedupe

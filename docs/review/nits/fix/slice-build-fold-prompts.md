# Nits: fix/slice-build-fold-prompts

- 1 fixed [user-doc-simpler-than-rule]: the fixer prompt said worktree.py makes its checkout without the network, where it fetches a submodule commit the local copy lacks
- 2 fixed [exception-not-named-with-rule]: CHAIN.md's audit table named worktree.py scratch's scratch exception as "as the fixer's prompt says", not the exact form the audit accepts
- 3 fixed [fix-covers-some-sibling-forms]: only the exact worktree.py scratch form was checked as a write; other options or word counts still made a checkout unchecked
- 4 fixed [case-fix-newly-reaches-test]: a clustered -IB option was accepted but not tested
- 5 fixed [user-doc-simpler-than-rule]: audit_run.py's top docstring gave the exact form as python3 -I [-B], where the code takes -I with any of -B -E -s -S -u -O

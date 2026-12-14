# Nits: fix/fold-pushed-claim

- 1 fixed [refusal-way-past-caller-may-not-take]: the refusal of a fixup aimed at a pushed commit sent the planner to rebase.py --pushed-brief yes even when origin holds a built commit, which rebase.py refuses
- 2 fixed [check-mimics-tool-rule-loosely]: roots() took a by-name target later in the list, where git's todo list finds only earlier commits
- 3 fixed [check-mimics-tool-rule-loosely]: stripped() skipped Unicode spaces after fixup!, where git skips only space, tab, CR and LF
- 4 fixed [side-effect-before-arguments-checked]: fold.py pushed asked origin before it resolved --base, so a --base naming no commit passed when origin had no branch
- 5 fixed [case-fix-newly-reaches-test]: no test for a squash! of a pushed commit, which the docstring and CHAIN.md list as refused
- 6 dropped [costly-check-before-cheap-guard]: the pushed check runs after the fold's rehearsal (up to 9 minutes); a refusal costs the rehearsal's time, not a wrong result
- 7 fixed [note-names-one-trigger-of-several]: CHAIN.md's "Rebasing a branch" named only a conflict onto origin/main as the reason for --pushed-brief yes, not the fold's new refusal
- 8 fixed [same-decision-two-sources]: the merge refusal said "merge main in by hand", where the docstring and CHAIN.md say to rebase by hand
- 9 dropped [check-mimics-tool-rule-loosely]: roots() lists base..HEAD with merges and in rev-list's order, where git's todo list leaves merges out in topo order; an unpushed merge's subject could change which commit counts as earlier

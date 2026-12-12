# Nits: chore/chain-prompts-sweep-2

- 1 fixed [prompt-line-sent-agent-lacks-input]: the two-reviews label rule went to each single review and the re-check, and contradicted the fixer's "not by the reviewer's label"
- 2 fixed [rule-scope-names-some-kinds]: the label rule named only a slice brief's decisions (B1..), not a fix brief's intended behaviors (F1..)
- 3 fixed [user-doc-keeps-claim-change]: CHAIN.md's fixer row didn't list the new doc-comment and claims lines
- 4 fixed [recovery-step-taken-condition-broader]: the rerun rule's trigger ("the branch already holds an earlier run's commits") also took in a split build's later builders
- 5 fixed [test-twin-checks-less]: the new prompt assertions checked the slice builder only, not the fix builder that also gets the lines
- 6 fixed [prompt-paragraph-reaches-agent-twice]: the code-review agent got the label paragraph twice, once bare and once to pass to the skill
- 7 fixed [user-doc-keeps-claim-change]: CHAIN.md said only a fixer never makes a fixup of the brief commit, after the builder got the same rule
- 8 dropped [doc-generalizes-over-list-some]: the rerun line says the earlier commits were "kept after a brief change", also shown after a paused run with no brief change (same result after the fold)

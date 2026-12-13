# Nits: chore/short-slice-details

- 2 fixed [path-match-not-anchored]: an empty code span in a slice's detail linked to the repo root
- 3 fixed [two-passes-read-markup-differently]: a lone backtick stopped the detail's split for the rest of the cell
- 4 dropped [two-passes-read-markup-differently]: bold across a "; " shows literal `**` (no Status cell uses bold)
- 5 fixed [path-match-not-anchored]: a brief's path inside a longer path or URL was linked
- 6 fixed [guide-restates-rule-claude-md]: the slice-build builder prompt and the validator's plan item kept the old Status rule
- 7 fixed [doc-generalizes-over-list-some]: PLAN.md said the detail is only the brief and criteria while rows also name a mockup or a part's PR
- 8 fixed [guide-restates-rule-claude-md]: the slice-brief skill's clause worded PLAN.md's rule differently
- 9 fixed [skill-names-doc-section-repo]: the skill and plan.go cited "PLAN.md's format notes", which is no heading
- 10 fixed [plan-row-scope-status-left]: row d's cut Status read item 29 as closed with its day-long check still open

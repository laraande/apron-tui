# Nits: chore/skills-standards-sweep-3

- 1 fixed [skill-names-doc-section-repo]: three new pointers to STANDARDS.md sections ("Go", "Scripts and hooks") had no quotes, so the new section check skipped them
- 2 fixed [guide-restates-rule-claude-md]: the builder's wrap prompt line left out the inputs the STANDARDS rule names (long words, the smallest width, wide runes)
- 3 fixed [user-doc-keeps-claim-change]: CONTRIBUTING and the STANDARDS intro said a prompt-line fix goes to the proposals instead, after the wrap rule took both a STANDARDS line and a prompt line
- 4 fixed [user-doc-keeps-claim-change]: the validator's plan item and the builder's PLAN-row sentence missed the scope match slice-brief added
- 5 fixed [user-doc-simpler-than-rule]: slice-brief's plan item said a moved part changes the slice's own row, not the receiving row and "Changes" PLAN asks for
- 6 fixed [check-accepts-keyword-typo]: TestBacklogFields matched field names by prefix ("What the move changes" counted as What)
- 7 dropped [test-twin-checks-less]: TestBacklogFields' fence handling is simpler than the section check's (no ~~~ or longer fences; BACKLOG uses neither)
- 8 fixed [user-doc-keeps-claim-change]: the health README listed the BACKLOG intro as a restating guide after STANDARDS made it a rule's home
- 9 fixed [static-scan-readers-recognizes-some]: the section check skipped a backticked path before the quoted name (MAINTAINING.md's pr-ready "Review table")
- 10 fixed [skill-names-doc-section-repo]: the wrap-helpers BACKLOG chore pointed to "the rule above", which is in STANDARDS.md
- 11 fixed [doc-generalizes-over-list-some]: the section check's comments said a missing path under any top-level folder is reported, but only folders holding a tracked doc count (re-check)
- 12 fixed [skill-names-doc-section-repo]: two unquoted STANDARDS section names next to lines the fix quoted, and the old section name left as a label in test_slice_build.mjs (re-check)

# Nits: docs/doc-audit

- 1 fixed [example-credited-wrong-review]: the entry said #192's reviews found a backlog entry waiting on a decision already made; they found it waiting on the user without the marker
- 2 fixed [rule-scope-names-some-kinds]: the proposed path archtest didn't say what counts as a repo path or exempt the records never edited (journal, ledgers, health reviews, mockups)
- 3 fixed [list-names-rule-reads-complete]: the docs pass named docs/health/README.md but not the repo-health agent that runs the review
- 4 fixed [list-reads-as-either-side]: kind (2)'s list read as the homes or the copies, and left out STANDARDS.md, README.md and the BACKLOG intro
- 5 fixed [new-backlog-item-without-fields]: "Why later" named no PR kind, branch or paths, so tools-session can't list or hide it
- 6 dropped [new-backlog-item-without-fields]: "Done when" leaves T80 and T81 open, and "What" gives no source and date line

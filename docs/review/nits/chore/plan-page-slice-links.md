# Nits: chore/plan-page-slice-links

- 1 fixed [id-regexes-differ]: the Done and Now heading regexes refused an increment named like M3.x
- 2 fixed [loosened-test-drops-invariant]: the real-plan test accepted an increment's slice table under both Now and Done
- 3 fixed [exception-not-named-with-rule]: docs/PLAN.md's format rules didn't say where a done increment's slice table goes
- 4 fixed [same-decision-two-sources]: the real-plan test read "done" as an exact string, the page with statusClass
- 5 fixed [error-names-one-cause-of-several]: a slice row directly under Done was reported as a heading "" that names no increment
- 6 fixed [fix-gates-reader-shared-state]: check_brief no longer found M2.2d4's own row after its cell became **d4**
- 7 fixed [id-regexes-differ]: an off-plan Done row "(M3.x follow-up)" was read as increment M3

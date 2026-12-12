# Nits: chore/pr-ready-event-listen

- 1 fixed [new-step-output-no-lane]: the CI watch could end on a merged or closed PR, and no step said what to do then
- 2 fixed [doc-generalizes-over-list-some]: "ends only when no check is pending" took in checks that register after both required ones have finished
- 3 fixed [wait-reads-before-listener-attaches]: the watch reads the PR before each listen, not after gh's attach line, so a result can come up to 10 minutes late, and the step didn't say so
- 4 fixed [doc-says-new-behavior-works]: CHAIN.md said pr-ready watches "the same way" as the chain's merge watch, which reads more fields and reads again after each attach
- 5 fixed [local-copy-remote-state-taken]: the CI watch compared the PR's head with the local HEAD, so a commit made after the push left it waiting forever
- 6 fixed [doc-generalizes-over-list-some]: CHAIN.md said both pr-ready watches read the head commit; only the CI watch does
- 7 fixed [setup-read-failure-misreported]: a failed first read of the PR's URL left it empty for the whole watch, reported as an older gh
- 8 fixed [exception-not-named-with-rule]: the read of the PR's URL before each loop kept its stderr, and the step didn't say why it is the one read left out
- 9 fixed [reflowed-paragraph-left-over-long]: the edited step 5 paragraph left one line past the wrap

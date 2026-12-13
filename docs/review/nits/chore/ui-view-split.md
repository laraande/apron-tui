# Nits: chore/ui-view-split

- 1 fixed [refactor-reorders-calls-reading-clock]: status asked away() for the hints before the held hint, the reverse of the old order
- 2 dropped [doc-generalizes-over-list-some]: commit 2's message says "one function per mode" where two modes have one (the PR description is reworded)
- 3 fixed [list-names-rule-reads-complete]: fitStatus's doc left out the held hint's second swap and the pause's fit
- 4 fixed [list-names-rule-reads-complete]: the docs of statusLeft and statusHints left out the welcome screen, and "the pause" stood for the count and dnd too
- 5 fixed [type-and-method-share-name]: the statusLeft type renamed statusParts
- 6 fixed [list-names-rule-reads-complete]: the held branch's comment and heldHint's doc left out the menu and the state
- 7 dropped [doc-generalizes-over-list-some]: status's doc says the badge is always leftmost; askStatus's last fallback has none
- 8 dropped [message-states-wrong-measure]: commit 2's message says 255 lines for a 250-line function (the PR description is fixed)
- 9 fixed [refactor-reorders-calls-reading-clock]: selectionHints asked selOut before selRetry, the reverse of the old order (both sync the pane's rows)
- 10 fixed [list-names-rule-reads-complete]: status's doc left out the open question, which askStatus draws
- 11 dropped [reflowed-paragraph-left-over-long]: two rewrapped comments in statusbar.go (fitStatus's and heldHint's docs) have ragged lines

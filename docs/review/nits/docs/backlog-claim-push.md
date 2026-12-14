# Nits: docs/backlog-claim-push

- 1 fixed [rule-scope-names-some-kinds]: `make claim`'s branch kinds left out `design/` and said nothing of other prefixes
- 2 fixed [proposal-names-one-caller-of-shared-step]: the guides to update left out pr-ready and fix-brief, which state the push forms too
- 3 fixed [proposal-restates-rule-loosely]: "however the push was typed" claimed more than the push gate sees (not scripts or aliases)
- 4 fixed [proposal-restates-rule-loosely]: "not only while the chain runs" read as if a chain-only upstream rule existed to widen
- 5 fixed [path-match-not-anchored]: a fix-lane branch told apart by any fix brief on it, not the one its slug names
- 6 fixed [local-copy-remote-state-taken]: the stale-checkout warning and the collision re-check did not say they read origin fresh
- 7 fixed [check-runs-before-parts-written]: `make claim` on a new `fix/` branch, before its brief, would take a fix-lane bug for a tools fix
- 8 fixed [doc-generalizes-over-list-some]: every `m<N>/` branch treated as a slice, though plan branches such as `m2/plan-done` use the prefix

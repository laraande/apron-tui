# Nits: docs/chain-sweep-2026-12-11

- 3 fixed [ledger-row-bumped-keeps-old-text]: the reopened rows R31, R51 and R54 still described the change already on main
- 4 fixed [ledger-row-bumped-keeps-old-text]: R54 was bumped for an ask its old text didn't hold (neighbouring NOTES rules, the threshold source)
- 5 dropped [ledger-row-bumped-keeps-old-text]: R45's second run asks for a higher size factor that no open row holds; the user chose to watch it, so it stays applied
- 6 dropped [rule-scope-names-some-kinds]: chain-sweep step 5's "commit the ledger alone" doesn't name pattern Status lines, which nits.py check needs in the same commit as their rows
- 7 deferred [check-runs-before-parts-written]: a retro written after the sweep started is not in its Swept line; the next sweep reads it

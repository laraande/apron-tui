# Review standards

The rules for writing and reviewing code in this repository, adopted
from nit patterns (CONTRIBUTING.md, "Review standards and nits").
Reviewers, people and agents, read this before a review; a finding
against one of these rules cites it.

A rule is one line: the rule, the check that enforces it (or "none":
a reviewer looks for it), and the pattern it came from:

    - Each table case runs in t.Run. Checked by: archtest TestTableCasesInRun. (patterns/table-test-runs-cases-without, adopted 2026-12-20)

A pattern reaches this file when the maintainer accepts it (`make nits`
marks a pattern `due` at three sightings); its file's status becomes
`adopted <date>: STANDARDS.md` (with the check, if one was added). A
pattern whose fix is a line in the build chain's prompts becomes a chain
proposal (docs/chain/proposals.md) instead.

## Go

None adopted yet.

## Tests

None adopted yet.

## Scripts and hooks

None adopted yet.

## Docs

- A change to how something behaves updates, in the same PR, every guide that describes the old behavior (the guides and the records left alone: pr-ready step 0): grep them for its old wording and names. Checked by: none (pr-ready step 0 and the slice-build builder grep before the reviews; a reviewer greps again, and the fixer fixes it whatever its kind). (patterns/user-doc-keeps-claim-change, adopted 2026-12-11)

## Skills

None adopted yet.

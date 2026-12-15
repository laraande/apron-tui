# A test reads a doc that docs-coupled.txt doesn't list, so a docs-only PR that edits the doc can break the test unseen

- Prevented by: an archtest that finds the docs each Python test opens and checks docs-coupled.txt lists them with that test
- Status: declined 2026-12-14: not pursued (2026-12-14 review)

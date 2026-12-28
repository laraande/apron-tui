# The release archives carry the third-party notices

- **Kind:** chore
- **What:** `internal/ui/gemoji/emoji.json` is gemoji's emoji table (MIT,
  v4.1.0), embedded in the binary; its licence asks that the notice
  travel with copies. A release archive holds the binary and
  `LICENSE`, so the notice at `internal/ui/gemoji/LICENSE` is not in
  it.
- **Proposal:** the release workflow adds the third-party notices
  (gemoji's, and any later one) to each archive, say as
  `THIRD-PARTY-NOTICES`, and README's License section points to it.
- **When:** with the release workflow, before the first release.
- **Done when:** each release archive holds gemoji's notice, checked on
  the four archives of a tagged release.

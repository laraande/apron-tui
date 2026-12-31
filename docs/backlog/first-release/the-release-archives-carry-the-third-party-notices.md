# The release archives carry the third-party notices

- **Kind:** chore
- **What:** `internal/ui/gemoji/emoji.json` is gemoji's emoji table (MIT,
  v4.1.0), embedded in the binary; its licence asks that the notice
  travel with copies. A release archive holds the binary and
  `LICENSE`, so the notice at `internal/ui/gemoji/LICENSE` is not in
  it. The same goes for the Go modules built into the binary, 24 on a Mac
  on 2026-12-31, each with a licence file of its own, and for Go itself.
- **Proposal:** the release workflow adds the third-party notices
  (gemoji's, that of any later file copied into the repository, each
  built-in module's and Go's) to each archive. The modules' are collected
  from what that binary is built from, so that a new one is not
  missed. The file could be `THIRD-PARTY-NOTICES`, and README's License
  section points to it.
- **When:** with the release workflow, before the first release.
- **Done when:** each release archive holds the notices of gemoji, of any
  other file copied into the repository, of Go and of every module in its
  binary, checked on the four archives of a tagged release.

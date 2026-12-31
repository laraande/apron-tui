# Release workflow and the first candidate

- **Kind:** chore
- **What:** there are no tags and no release workflow. CI already
  cross-builds linux/darwin × amd64/arm64 with the commit as the version.
- **Proposal:** a workflow that, on a `v*` tag, builds the four binaries
  with the tag as `main.version` and attaches four archives, each with its
  binary, `LICENSE` and the third-party notices, and their checksums to a
  GitHub release. Homebrew installs it from a tap; apt stays after M5.
  Checksums only catch corruption, so the archives also get build provenance
  (`actions/attest-build-provenance`, pinned by SHA; checked with
  `gh attestation verify`); only the release job has `contents: write`;
  the tap's formula pins each archive's sha256. It lands early enough to
  be tried before the release that matters.
- **Decided** (the user, 2026-12-31):
  - The name stays `apron-tui`.
  - The workflow doesn't write to the Homebrew tap, so no token for it is
    stored ("Release 0.1.0" has how the formula gets there).
  - Release candidates, `v0.1.0-rc.1` and on, come first, as GitHub
    pre-releases. The user pushes the tags.
- **When:** first of this section, once the member list and notifications are
  merged (docs/PLAN.md, "Next").
- **Done when:** `v0.1.0-rc.1` is tagged, its pre-release has the four
  archives and their checksums, `gh attestation verify` passes on each, and
  the one for the Mac starts there.

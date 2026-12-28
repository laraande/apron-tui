# Release workflow and 0.1.0

- **Kind:** chore
- **What:** there are no tags and no release workflow. CI already
  cross-builds linux/darwin × amd64/arm64 with the commit as the version.
- **Proposal:** a workflow that, on a `v*` tag, builds the four binaries
  with the tag as `main.version` and attaches them, with checksums, to a
  GitHub release, and a Homebrew tap; apt stays after M5. Checksums only
  catch corruption, so the binaries also get build provenance
  (`actions/attest-build-provenance`, pinned by SHA; checked with
  `gh attestation verify`); only the release job has `contents: write`;
  the tap's formula pins each binary's sha256. It lands early enough to
  be tried before the release that matters.
- **When:** after the name is chosen and all of M4.1 is merged (the user,
  2026-12-28).
- **Done when:** `v0.1.0` is tagged, the release has the four binaries
  and checksums, and the Pi and the Mac install it from the release and the
  tap, with README saying how.

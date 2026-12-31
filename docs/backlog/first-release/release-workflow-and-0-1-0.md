# Release workflow and 0.1.0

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
  - The tap is `laraande/homebrew-tap`, which exists. The workflow doesn't
    write to it, so no token for it is stored: after a release, a pull
    request there brings the formula with the new checksums, and the user
    merges it.
  - A trial tag, `v0.1.0-rc.1`, comes first, as a GitHub pre-release. The
    user pushes the tags.
  - On the Pi, the user checks only that it installs and starts; the other
    Pi checks stay in M7 (docs/PLAN.md).
- **When:** first of this section; the tag `v0.1.0` comes last (docs/PLAN.md,
  "Next").
- **Done when:** `v0.1.0` is tagged, the release has the four archives
  and checksums, and the Pi and the Mac install it from the release and the
  tap, with README saying how.

# Release 0.1.0

- **Kind:** chore
- **What:** the first release itself: the tag, the Homebrew formula, the
  installs and the README's install section, on top of the release workflow.
- **Decided** (the user, 2026-12-31):
  - The user pushes the tag.
  - The tap is `laraande/homebrew-tap`, which exists. After a release, a pull
    request there brings the formula with the new checksums, and the user
    merges it.
  - On the Pi, the user checks only that it installs and starts; the other
    Pi checks stay in M7 (docs/PLAN.md).
- **Proposal:** a release candidate gets no formula: it is installed from its
  archive, so that `brew install` never gives one.
- **Before the tag:** the user says whether the repository moves to an
  organization first
  (`docs/tooling/parked/other/a-merge-queue-in-an-organization.md`).
- **When:** last of this section, once all of M4 is done (docs/PLAN.md,
  "Next").
- **Done when:** `v0.1.0` is tagged, the release has the four archives
  and checksums, and the Pi and the Mac install it from the release and the
  tap, with README saying how.

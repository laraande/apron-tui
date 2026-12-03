# Mockups on Pages, and this journal
by laraande

The first render slice of the read-only UI (M2.2a) merged, and mockups
moved to GitHub Pages: each pull request that changes one gets a preview,
linked in its description and in a bot comment, and the site opens on this
journal.

## Decisions
- Mockups are shared on GitHub Pages, never as chat artifacts in pull requests.
- CodeQL stays in CI, with no local hook; CI and CodeQL failures are fixed
  without waiting to be asked.
- `tools/` is repo tooling: standard library only, never imported by
  apron-tui, so a tool can become its own module.
- A mockup may go up first as a draft pull request; its code joins the same
  pull request once the mockup is agreed.
- The journal: today first, days in Pacific time, rebuilt on every Pages
  run and nightly, filled in from GitHub back to the first pull request.
- macOS tests run nightly: GitHub cancelled the macOS job of three pushes
  in a row for want of a runner.

## Next
- M2.2b: the welcome screen and shell, starting with its mockup.

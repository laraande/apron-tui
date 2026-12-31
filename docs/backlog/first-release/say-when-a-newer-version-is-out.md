# Say when a newer version is out

- **Kind:** feature
- **What:** apron-tui says when a newer release exists: one line at start,
  `apron-tui 0.2.0 is out (you have 0.1.0)`, and the same in the "About"
  group of the `F1` help, with the release page's address. Today
  `--version` and the help show your version, but nothing says that it is
  old.
- **Proposal:** at most once a day, the UI asks GitHub for the latest
  release, in the background, and keeps the answer in the state folder.
  - The request carries no account, server address or install id. GitHub
    still sees the IP address it comes from.
  - Only a plain `vX.Y.Z` tag is accepted and shown, never other text from
    the answer.
  - A failed check says nothing. Nothing is downloaded or installed.
  - A build with no release version, such as one from source, doesn't
    check.
- **Decided** (the user, 2026-12-30): the check is on by default, with a
  setting that turns it off; the line shows at start; it is built before
  0.1.0.
- **To decide in its brief:** what a release candidate does. Proposal: it
  checks too, and `0.1.0-rc.2` is told that 0.1.0 is out; no build is ever
  told of a candidate.
- **When:** after the release workflow, before 0.1.0 (docs/PLAN.md, "Next"):
  a 0.1.0 without the check can never tell its users about 0.2.0.
- **Done when:** an older release build shows the line at start, once for
  each new version, and keeps it in the help; a current build, a source
  build, one with the setting off and one that is offline show nothing,
  and start no slower; docs/CONFIGURATION.md says what is sent and how to
  turn it off.

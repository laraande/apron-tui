# Backlog

Work that is agreed but not part of the milestones of `CLAUDE.md`
(M0–M5): small items that can be done any time, and items scheduled
after M5. Each item says why it waits and what done means. When one is
picked up, it becomes a PR like any other: tests, reviews, NOTES.md.
Distribution (Homebrew, apt) is also after M5; it is described in
`CLAUDE.md`.

## Any time (small, independent of the milestones)

### Scheduled vulnerability checks

- **What:** govulncheck runs only on PRs and pushes to `main` (`ci.yml`),
  so a vulnerability published between pushes, in a module or in the Go
  standard library of the `go.mod` version, is found only when the next
  PR happens to fail.
- **Proposal:** a weekly workflow that runs govulncheck and uploads
  `govulncheck -format sarif` with `github/codeql-action/upload-sarif`, so
  findings show under Security → Code scanning (the action adds the
  `partialFingerprints` that keep alerts from repeating). PRs keep the
  plain run as the gate.
- **Why later:** CI already blocks a merge with a known vulnerability; this
  only closes the gap between pushes.
- **Done when:** the weekly run uploads to code scanning (seen once in the
  Security tab), and README's Development section names it.

### Dependabot and vulnerability alerts

- **What:** the repository has vulnerability alerts off and no
  `.github/dependabot.yml`, so nothing reports a vulnerable module or
  proposes its fix, and the Actions pinned by SHA are bumped by hand.
- **Proposal:**
  - The user turns on vulnerability alerts and Dependabot security
    updates in the repository settings (Settings → Code security).
  - `.github/dependabot.yml` for `gomod` and `github-actions`, weekly.
    Dependabot does not bump the `go` line in `go.mod`; Go bumps stay
    their own PR (`CLAUDE.md`), flagged by the scheduled govulncheck run.
  - Dependabot PRs go through CI like any other; the user merges them.
- **Why later:** the dependencies are few and CI's govulncheck gates every
  PR; this saves watching for releases by hand.
- **Done when:** alerts are on, Dependabot opens its first PR or reports
  none due, and README's Development section says how its PRs are handled.

### Sign-in conformance in CI

- **What:** `go test -tags conformance ./cmd/apron-conform-adapter` runs the
  spec's `conform_client.py` against `apron-tui` (docs/DESIGN.md §11), but
  only by hand: CI has no `uv`.
- **Proposal:** a CI job on Linux that installs uv with
  `astral-sh/setup-uv` (pinned by commit SHA, like the other Actions) and
  runs the test on PRs that touch the paths listed in docs/CONFORMANCE.md,
  "When to run it" (a `paths` filter with the same list), which includes
  the `protocol` submodule.
- **Why later:** the run takes about 75 s and needs a new Action. Until
  then, CLAUDE.md requires the run before every PR that touches the paths
  in docs/CONFORMANCE.md, "When to run it".
- **Done when:** the job runs on a PR and fails when a conformance test
  fails (checked once by breaking a check on a branch).

## After M5

### Quieter `tail`: no `(updated)` line that repeats the last one

- **What:** `tail` marks a later snapshot `(updated)` when the message has,
  or had, an upload, append, or terminal embed (`classify` in
  `internal/client/classify.go`, N7 (b)); a text edit of such a message is
  `(updated)` too. An upload is published twice: pending, without `url`,
  then finished (§4.8.2, §4.8.4). So every upload prints two lines that
  read the same, as seen on apron-go/10 on 2026-12-01:

  ```text
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp]
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp] (updated)
  ```

- **Proposal:** skip a `(updated)` line when the line `tail` would print,
  without the marker, is the same as the last line it printed for that
  `message_id`. A pending upload that finishes reads the same and is
  skipped. A failed upload (the embed removed, §4.8.2), a text edit, and a
  growing append or terminal embed whose title changes still print.
  `--json` keeps printing every change.
- **First:** capture both snapshots of an upload with `tail --debug` on
  apron-go/10 and record what changes between them as an `observed:` note
  on N7.
- **Why later:** `(updated)` is correct today, just noisy; the milestones
  come first.
- **Done when:** a finished upload prints one line; a failed upload, a text
  edit of a message with an upload, and an append or terminal embed whose
  printed line changes still print a line; tests pin each; N7 and DESIGN
  §8.12 say so.

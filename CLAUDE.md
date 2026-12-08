# apron-tui

Terminal chat client for the Apron chat protocol, in Go. Runs inside terminal
multiplexers (rex), where the browser may be on a different machine from the shell.

Design: `docs/DESIGN.md`. Plan and status: `docs/PLAN.md`. Open spec questions: `NOTES.md`.

## The spec is in `protocol/`

- `protocol/` is a git submodule (github.com/shazow/apron). `protocol/PROTOCOL.md`
  is **normative**. When code and spec disagree, the spec wins.
- When the spec is ambiguous, write the question (with § refs and the interim
  choice) in `NOTES.md` instead of guessing silently.
- Target protocol v11 (`apron-go/11` and the public demo), stay compatible with v10.
  Never use a capability without checking `server.capabilities`; implement the
  section's fallback.
- Cite § numbers in comments where code implements a spec rule.
  Commit messages and PR descriptions don't use §: write "spec 3.2.2" in
  plain words, and only where the reference helps.
- Don't edit files under `protocol/`; update the submodule with
  `git submodule update --remote protocol` and note spec changes in NOTES.md.
- Track spec questions in the `NOTES.md` **Tracker** table throughout:
  - Code that implements an interim answer cites it in a comment (`// N24: ...`).
  - Pin each interim answer with a test named `TestNxx_<behavior>` and put the
    test name in the Tracker row when it's written.
  - New ambiguity → new entry (next free number, never renumber) + Tracker row.
  - Every increment PR: update the Tracker (tests, `observed:` evidence from
    apron-go/11 and the demo for *observe* rows, new rows) and list the changes
    in the PR description.
  - Never post upstream issues to shazow/apron without the user approving the text.
- Use the `spec-architect` subagent to review each increment PR against the spec
  before committing it, and for any bug involving reconnects, history, or snapshots.

## Commands

```sh
git submodule update --init         # fetch the spec
go build ./...                      # build
go test ./...                       # unit tests (must be green before any commit)
go test -race ./...                 # run before every PR
make check                          # CI's checks (gofmt, tidy, vet, test -race, staticcheck, govulncheck), before every PR
make handcheck PR=<n>               # a PR's hand-check scenarios, inside rex; builds and runs the PR's code as you (handcheck/README.md)
go vet ./...
go run ./cmd/apron-tui --help

# Integration test against a local apron-server-go checkout (../apron-server-go)
go test -tags integration ./...

# Spec conformance for sign-in (needs uv)
uv run protocol/tests/conformance/conform_client.py \
  --adapter "go run ./cmd/apron-conform-adapter"
go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter   # both modes (docs/CONFORMANCE.md)
```

Fixtures used by tests: `protocol/tests/fixtures/terminal.json` (terminal
renderer: feed each case whole and one byte at a time; screens must match).

## Git workflow

- Never push to `main`. All changes go through pull requests.
- Commit subjects and PR titles follow Conventional Commits:
  `type(scope): description`. The type and the description start
  lower-case (unless with a name or identifier); no period at the end.
  Types: feat, fix, docs, refactor, test, chore, ci, build, perf,
  style, revert. Scope: the package or command (`proto`, `store`,
  `client`, `auth`, `ui`, `login`, `tail`, `keys`, `conform`, ...), or
  for docs the file's lower-case name (`notes`, `design`, `backlog`,
  `terminals`, `readme`, `claude`), or none.
  A PR title ends with its increment or slice, if any:
  `feat(ui): sidebar (M2.2c)`.
  A change to a command, flag, config or file format that breaks
  existing use gets `!` (`feat(config)!: ...`) and a
  `BREAKING CHANGE:` line in the final trailer block, next to
  Co-Authored-By with no blank line between.
  Exempt: the merge commits GitHub writes, `git revert`'s own
  subjects, and Dependabot's (`build(deps): Bump …`,
  `ci(deps): Bump …`: it capitalizes `Bump` and has no setting
  for it).
- One branch per unit of work: `m0/proto`, `m1/login`, `m2/<slice>` (e.g.
  `m2/sidebar`, for a UI slice), `design/<topic>`, `fix/<topic>`.
- Commit layout, checked before opening a PR: one commit per feature or
  fix, each with its code, tests and docs, and each passing `go test ./...`
  on its own. The NOTES.md Tracker may be one `docs(notes)` commit at the end.
  Fixes from the reviews before the PR is opened go in as fixup commits
  (`git commit --fixup=<sha>`); after the re-check below, fold them in with
  `git rebase --autosquash main`. Fixes after the PR is open are new commits.
- Finish a PR with the `pr-ready` skill: it runs the steps below in order,
  with the checks and reviews in background agents. A hook refuses
  `gh pr create` (except `--draft`) and `gh pr ready` until
  `.claude/hooks/mark-ready.sh` has passed on HEAD. End a work session with
  the `handoff` skill.
- Every PR gets a **code review** and a **security review** before it is opened,
  on the full branch diff against `main`:
  - A mockup for feedback may go up first as a draft PR, with no code yet:
    the code is added to the same PR once the mockup is agreed, and the
    reviews run before it is marked ready.
  - Code review: the `/code-review` skill (level `high`). Fix real findings; for
    any not fixed, say why in the PR.
  - Security review: the `/security-review` skill, checked against the
    Security rules below.
  - Increment PRs (M0.1, M1.2, …) also get the spec-architect review against the spec.
  - Docs-only PRs still get both reviews (they catch wrong security claims).
  - Before the reviews, for a PR that changes code: a hand check. Run the
    change against a local server (aprond from `../apron-server-go`, at its
    commit in handcheck/handcheck.conf (v11), or `3312b89`, its last v10 commit, for v10 behavior; in a rex pane if you have rex),
    exercise what it adds, and say in the PR whether it found anything.
    For a UI change, this is the PR's `handcheck/*.hc` scenario run with
    `make handcheck` (aprond at the commit in `handcheck/handcheck.conf`),
    plus anything it can't check.
  - After fixing findings: a short re-check of the fixup commits, before
    folding them in and opening the PR (fixes can add bugs).
  - A change made after the reviews gets a short review of its own, or
    waits for the next PR. Its result goes in the Reviews section, and the
    CI checks (and the conformance run, if it applies) are run again.
- Before opening a PR, run `make check`: CI's gofmt, `go mod tidy` (no
  diff), `go vet`, `go test -race`, staticcheck and govulncheck, at CI's
  versions. It skips CI's cross-builds and actionlint; on a Mac, also run
  `GOOS=linux go vet ./...`.
- Sign-in conformance: before every PR, run `make conform` (needs uv); CI
  runs it too, on PRs that touch the sign-in paths
  (`.github/workflows/conformance.yml`), so a failure found here saves a
  red PR. It runs the tests if the branch changes the sign-in paths (the
  list is in the Makefile, the workflow and docs/CONFORMANCE.md, kept
  equal by TestSigninPathsInSync), and says so if not. Give the result
  line of each mode (`13 pass, 0 fail, …`) in "how it was tested". What
  the tests check, the expected result, and what to do on a failure:
  `docs/CONFORMANCE.md`.
- Open the PR with `gh pr create`; the description opens with a
  plain-English summary, one short paragraph per feature or fix (what it
  is, why it's needed, whether you'll notice it today), then lists what
  changed, how it was tested, what to try by hand (for a PR that changes
  what the UI shows, a `handcheck/<increment>.hc` scenario with one
  `check` per thing to verify, run with `make handcheck PR=<n>`; `- [ ]`
  checkboxes for what still needs eyes, such as a layout on the phone,
  and for what a scenario can't drive, such as `tail` or `login`), NOTES.md
  changes, and a **Reviews** section summarizing the code, security (and
  spec) review findings and what was done about each.
- A PR that adds or changes a command, flag, or file location updates
  `README.md` (the user guide) in the same PR.
- Go: `go.mod` requires the current stable release (now `go 1.27.4`). When a
  new Go patch or minor release ships, bump it in its own PR (`go mod edit
  -go=<ver>`); CI's setup-go reads the version from `go.mod`.
- CI (`.github/workflows/ci.yml`) must be green: tests on Linux amd64 and
  arm64 (macOS nightly and by hand; PRs and pushes rely on the local run
  on a Mac), staticcheck, govulncheck, and cross-builds for
  linux/darwin × amd64/arm64.
  CodeQL (`codeql.yml`) runs on PRs and weekly. Actions are pinned by commit SHA
  with a `# vX.Y.Z` comment; Dependabot proposes the bumps (README, Development).
- The user merges PRs. Don't merge them yourself.
- Start new work from an up-to-date `main` (`git switch main && git pull`).

## Layout (full table and import rules: docs/DESIGN.md §2)

- `internal/proto` — frame types, request/response matching, dispatch. No UI imports.
- `internal/store` — pure record store: replay rule (later snapshot replaces earlier, §2.3), coverage, unread.
- `internal/client` — connection lifecycle, auth, ping, reconnect, per-room recovery (§4.3.5).
- `internal/auth` — token store keyed by normalized server address (never title); OAuth/PKCE sign-in.
- `internal/persist` — checkpoints and read cursors on disk. `internal/config` — config + flags.
- `internal/sanitize` — the only producer of screen-safe text. `internal/render` — markdown → styled lines.
- `internal/vtembed` — VT emulator wrapper. `internal/livetext` — append/terminal live URLs. `internal/notify` — bell/OSC 9/777.
- `internal/ui` — Bubble Tea models only; talks to client via messages/channels.
- `internal/testutil/fakeserver` — scripted in-process server (tests only).
- `cmd/apron-tui` — `login`, `logout`, `tail`, `keys`, `check`, `config`, `pipe`, default = UI. `cmd/apron-conform-adapter` — conformance driver adapter.
- `tools/` — repo tooling, not part of apron-tui (`tools/pages-index`: the GitHub Pages index). Standard library only, never an import from this module, in code and tests (archtest enforces it): tools may become their own module.
- Config: `~/.config/apron-tui/`; state (tokens, checkpoints, logs): `~/.local/state/apron-tui/`.

## Security rules (non-negotiable)

- Sanitize **every** server-supplied string before display: strip C0/C1 controls,
  ESC sequences, and bidi overrides U+202A–U+202E (§3.5.2, §5.4). Never write
  untrusted bytes straight to the terminal.
- Terminal embed output goes only through the VT emulator into cells. Ignore
  OSC 0–2 (titles) and OSC 52 (clipboard); never auto-open OSC 8 links (§4.8.6).
- Markdown: no raw HTML rendered.
- Tokens: never logged, never in URLs, files mode 0600 (or OS keychain).
- `--debug` frame logs must redact tokens, codes, and code_verifiers.
- Fetch embed/live URLs over https only, without credentials.
- Passkey sign-in: verify OAuth `state`; PKCE S256; loopback redirect plus
  pasted-redirect-URL fallback (§4.12.2).

## Milestones and increments

Deliver in **small PRs**. Each increment is one PR that leaves `main` working,
adds something the user can run or check, and meets the testing standard
below. The detailed acceptance criteria are in `docs/DESIGN.md` §12; each
increment takes the §12 criteria for the code it adds. Don't start the next
increment until the current PR is merged.

The increments (M0.1 … M5), what the user can try after each, and their
status are in `docs/PLAN.md`.

Every criterion in DESIGN §12 belongs to exactly one increment. Each PR lists
the §12 criteria (and finding IDs) it closes; anything in §12 not covered by a
row in `docs/PLAN.md` goes into the row of the code it touches, never dropped.
**Every increment PR** gets the full treatment: code review, security review,
spec-architect review, `go test -race`, and a NOTES.md Tracker update.

Splitting further is fine; merging increments is not. If an increment grows
past ~800 changed lines of non-test code, split it.

**UI work is built in small slices** so it can be iterated on quickly. This
applies to every increment from M2.2 on that adds code to `internal/ui` or
`internal/render` (the rows marked "sliced" in `docs/PLAN.md`). A small M3.x
or M4.x feature may be a single slice.

- Before starting such an increment, propose its slice list and get it
  agreed. The list gives every §12 criterion (and finding ID) of the
  increment to exactly one slice. Example for M2.2: a `render` + markdown
  goldens, b welcome screen and shell, c sidebar and switcher, d message
  pane, e pane state rows, f unread marks.
- The agreed slice list goes into `docs/PLAN.md`; each slice PR updates its
  row (status, PR, criteria closed).
- A criterion whose behavior needs a later increment (e.g. the welcome
  screen's "Enter runs the sign-in" [UX-1] needs M2.3 sign-in) is split:
  the slice takes the part its code can meet, and the list names the slice
  that completes the rest. Never pull a later increment's code forward.
- Each slice is its own PR that runs in rex and says what you should see.
  It gets the full increment treatment (above): code, security, and
  spec-architect reviews, `go test -race`, the NOTES.md Tracker update, the
  §12 criteria it closes, and the testing standard below.
- A slice that adds a key or command marks it working in the binding
  table, so the help overlay lists it; help lists only what works
  (TestHelpListsWorkingBindings).
- Check in after each slice. Feedback may reshape later slices; when it
  does, update the list and move criteria, never drop them. The next slice
  starts once the previous slice's PR is merged, as with increments.

## Testing standard (every PR)

- **Tests come with the code**, in the same PR. No "tests later".
- **Table tests from the spec**: wherever `protocol/tests/fixtures/` or a
  PROTOCOL.md example covers the behavior, test against it directly.
- **Fuzz tests** (`FuzzXxx`) for every parser and every function that takes
  server bytes: frame decoding, sanitize, page validation, paste/redirect
  parsing, the VT pre-filter. Seed corpora are committed so `go test` runs them.
- **Property tests** for invariants (replay order independence; segment and
  checkpoint invariants I1–I4 in `store` and `client`).
- **fakeserver integration tests** for client behavior over a real WebSocket:
  scripted frames, dropped connections, reordered and duplicated records.
- **Spec questions**: each interim answer pinned by a `TestNxx_...` test (see
  the NOTES.md tracker).
- **UI**: teatest / golden snapshots for each new screen state.
- **Coverage**: report `go test -cover` per package in the PR description;
  new logic packages (`proto`, `store`, `sanitize`, `auth`, `client`) aim for
  ≥ 85% statement coverage, and any gap is explained.
- Every bug fix starts with a failing test that reproduces it.
- To check that a test fails without its fix: `git worktree add <scratch
  dir> <earlier commit>`, run `git submodule update --init` in it, copy the
  new test in (only it and what it needs), run `go test -timeout 120s
  -run '^TestX$' ./pkg/`, then `git worktree remove --force <scratch dir>`.
  Never use `git stash` for this.
- Manual check: each PR that changes what the UI shows adds a
  `handcheck/*.hc` scenario, which passes with `make handcheck` (after
  `git fetch origin main`) before the PR opens; the description gives the
  command (`make handcheck PR=<n>`) and what to look at in the report.
  Other PRs that change behavior say exactly what to run by hand and what
  you should see.

**Primary target: Raspberry Pi 5** (`linux/arm64`, Raspberry Pi OS 64-bit /
Debian) running apron-tui inside rex, viewed from a phone or the macOS rex app.
Build with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/apron-tui`.
Performance budgets (VT pre-filter, history paging) must hold **on the Pi**;
it is several times slower per core than the Mac. CI asserts work bounds
(bytes, counts, iterations), not wall-clock time; time budgets are measured on
the Pi by hand in the PR that adds them (DESIGN §12 M4).

Later (after M5): the items in `docs/BACKLOG.md`, and **distribution** through Homebrew (macOS, Linux) and apt
(Debian/Ubuntu/Raspberry Pi OS `.deb` + an apt repository; arm64 first). Builds already cover linux/darwin ×
amd64/arm64 with `CGO_ENABLED=0`; keep it cgo-free so packaging stays simple.

At each increment, report what to try by hand in rex and any spec ambiguities found.

# apron-tui

Terminal chat client for the Apron chat protocol, in Go. Runs inside terminal
multiplexers (rex), where the browser may be on a different machine from the shell.

Design: `docs/DESIGN.md`. Plan and status: `docs/PLAN.md`. Open spec questions: `NOTES.md`.
How work is built and merged: `docs/PROCESS.md`.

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
  - New ambiguity → new entry (the number `python3 -I -B
    .claude/scripts/notes_numbers.py next` prints; never renumber one that is
    on main) + Tracker row.
  - Every increment PR: update the Tracker (tests, `observed:` evidence from
    apron-go/11 and the demo for *observe* rows, new rows) and list the changes
    in the PR description.
  - Never post upstream issues to shazow/apron without the user approving the text.
- Use the `spec-architect` subagent to review each increment PR against the spec
  before it opens, and for any bug involving reconnects, history, or snapshots.

## Commands

```sh
git submodule update --init         # fetch the spec
go build ./...                      # build
go test ./...                       # unit tests (must be green before any push)
python3 -I -B .claude/scripts/racetest.py   # every test with -race, in parts; make check runs it, so don't run both
make check                          # most of CI's checks (gofmt, tidy, vet, test -race, golangci-lint, govulncheck, hooktest if a changed file can affect it) and the .md line length, before every PR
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

- How parallel work is found, taken and merged, for people and agents:
  CONTRIBUTING.md; the maintainer's side: MAINTAINING.md.
- Never push to `main`. All changes go through pull requests.
- Commit subjects and PR titles follow Conventional Commits:
  `type(scope): description`. The type and the description start
  lower-case (unless with a name or identifier); no period at the end.
  Types: feat, fix, docs, refactor, test, chore, ci, build, perf,
  style, revert. Scope: the package or command (`proto`, `store`,
  `client`, `auth`, `ui`, `login`, `tail`, `keys`, `conform`, ...), or
  for docs the file's lower-case name (`notes`, `design`, `backlog`,
  `tooling`, `terminals`, `readme`, `claude`, `history`), or none.
  A PR title ends with its increment or slice, if any:
  `feat(ui): sidebar (M2.2c)`.
  A change to a command, flag, config or file format that breaks
  existing use gets `!` (`feat(config)!: ...`) and a
  `BREAKING CHANGE:` line as the message's last paragraph (its
  trailer block).
  Exempt: the merge commits GitHub writes, `git revert`'s own
  subjects, and Dependabot's (`build(deps): Bump …`,
  `ci(deps): Bump …`: it capitalizes `Bump` and has no setting
  for it).
- One branch per unit of work: `m0/proto`, `m1/login`, `m2/<slice>` (e.g.
  `m2/sidebar`, for a UI slice), `design/<topic>`, `fix/<topic>`,
  `chore/<topic>` (tooling), `docs/<topic>` (docs only).
- Commit layout, checked before opening a PR: one commit per feature or
  fix, each with its code, tests and docs, and each passing `go test ./...`
  on its own. The NOTES.md Tracker may be one `docs(notes)` commit at the end.
  Only the nightly job adds HISTORY.md entries: a PR proposes its own in its
  description.
  Fixes from the reviews are folded into their commits before the PR
  opens, or before the branch is pushed (a tooling or docs branch
  pushed as its claim counts as opened); fixes after that are new
  commits.
- Following main: only the planner rebases a slice or fix branch, with
  `.claude/scripts/rebase.py`, never an agent (docs/PROCESS.md,
  "Rebasing a branch", says when). After a PR opens, merge main in only
  when it is its turn: the ruleset requires an up-to-date branch, and
  only the next PR to merge is updated (CONTRIBUTING.md, "Pull
  requests and CI").
- Finish a PR with the `pr-ready` skill: it holds the steps in order, the
  review table and the PR description template, and runs the checks and
  reviews in background agents. A hook refuses
  `gh pr create` (except `--draft`) and `gh pr ready` until
  `.claude/hooks/mark-ready.sh` has passed on HEAD. End a work session with
  the `handoff` skill.
- A slice or fix is built from its brief (`slice-brief`, `fix-brief`) by
  the `brief-to-pr` workflow the planner starts: one Sonnet builder agent
  in the branch's worktree, then the checks, the reviews and their fixes
  in agents. A question never ends a run (docs/PROCESS.md, "The
  workflow", rule 1). When the run returns, the session hands off and
  `pr-ready` goes on in a fresh session. The slice-build chain was parked on
  2026-12-14 and its machinery removed; its design is archived in
  docs/chain/.
- Reviews depend on the kind of PR, on the full branch diff against
  `main` before it is opened: `pr-ready`'s "Review table" says which
  each kind gets (a product PR, `internal/` or `cmd/`, always a code
  review and a security review against the Security rules below), and
  its step 3 what is done with the findings. For any finding not
  fixed, say why in the PR.
  - A mockup for feedback may go up first as a draft PR, with no code yet:
    the code is added to the same PR once the mockup is agreed, and the
    reviews run before it is marked ready.
  - A PR that changes `internal/` or `cmd/` gets a hand check against
    a local aprond, before the reviews (after them for a branch the
    `brief-to-pr` workflow built, whose run holds the reviews), and
    the PR says whether it found anything (for UI changes, see
    "Manual check" in the Testing standard).
  - A change made after the reviews gets no review of its own
    (`pr-ready`, step 4, says what runs again), and a line in the
    Reviews section.
- `make check` (most of CI's checks, at CI's versions) passes before a PR opens;
  on a Mac, so does `GOOS=linux go vet ./...`. A docs-only PR
  (`.github/scripts/docs-only.sh`: only `*.md` files that
  `docs-coupled.txt` doesn't list, or lists with their tests) runs
  `go test ./internal/archtest` and those tests instead, as CI does;
  `mark-ready.sh` picks which.
- Sign-in conformance: `make conform` (needs uv) before every PR; it runs
  the tests only if the branch changes the sign-in paths. What it checks,
  the expected result, and what to do on a failure: `docs/CONFORMANCE.md`.
- A PR that adds or changes a command, flag, key, setting or file
  location updates its page in the same PR: `docs/GUIDE.md`,
  `docs/COMMANDS.md` or `docs/CONFIGURATION.md`. `README.md` is the
  front page: keep it short.
- Go: `go.mod` requires the current stable release (now `go 1.27.5`). When a
  new Go patch or minor release ships, bump it in its own PR (`go mod edit
  -go=<ver>`); CI's setup-go reads the version from `go.mod`.
- CI (`.github/workflows/ci.yml`) must be green: tests on Linux amd64 and
  arm64 (without `-race` on PRs; macOS nightly and by hand; PRs and pushes
  rely on the local run on a Mac), golangci-lint (staticcheck among its
  linters), hook tests, govulncheck, and cross-builds for
  linux/darwin × amd64/arm64.
  CodeQL (`codeql.yml`) runs on PRs (not docs-only ones), on pushes to main and weekly. Actions are pinned by commit SHA
  with a `# vX.Y.Z` comment; Dependabot proposes the bumps (MAINTAINING.md).
- The user merges PRs. Don't merge them yourself.
- Start new work from an up-to-date `origin/main`, in its own worktree
  (`make worktree BRANCH=<type>/<slug>`; CONTRIBUTING.md).
- New product bugs and requests go to the backlog, each a file of its own
  in the folder its section of docs/BACKLOG.md names; a tooling problem
  (skills, hooks, the workflow, the hand-check runner, CI, the Makefile,
  `tools/`, process docs) that a run or PR really hit goes to the tooling
  backlog the same way, under the rules in docs/TOOLING.md's header;
  docs/PLAN.md changes only when a slice is agreed, in that
  slice's PR (its first PLAN commit also sets each merged slice's row
  still `in review` to `done`) or in a plan PR the maintainer asks for.

## Layout (full table and import rules: docs/DESIGN.md §2)

- `internal/proto` — frame types, request/response matching, dispatch. No UI imports.
- `internal/store` — pure record store: replay rule (later snapshot replaces earlier, §2.3), coverage, unread.
- `internal/client` — connection lifecycle, auth, ping, reconnect, per-room recovery (§4.3.5).
- `internal/addr` — server address helpers: normalization,
  loopback test, label without the query (a leaf).
- `internal/auth` — token store keyed by normalized server address
  (never title); OAuth/PKCE helpers.
- `internal/signin` — the sign-in flow of `login` and the UI: prompts,
  keys, the page, storing the account. `cmd` keeps the flags.
- `internal/persist` — checkpoints and read cursors on disk. `internal/config` — config + flags.
  `internal/safeopen` — the one opener of config and state files, of a
  file to send and of the draft's file back from the editor, and capped
  reader of the first two (a leaf).
- `internal/safeget` — the one GET of a media URL that a server names, and
  the one PUT of a file to a `write_url`.
  `internal/sendfile` — the file `/upload` sends: opened once and checked
  (a regular file, none of apron-tui's own), and its media type.
  `internal/preview` — fetches and decodes a file card's picture, within
  limits.
- `internal/out` — the CLI commands' only writer of server data to
  stdout/stderr. `internal/debuglog` — the `--debug` frame log and
  `reads.log`, redacted; only `cmd` imports it (and `client`'s tests).
- `internal/sanitize` — the only producer of screen-safe text. `internal/render` — markdown → styled lines.
- `internal/vtembed` *(planned)* — VT emulator wrapper.
  `internal/livetext` *(planned)* — append/terminal live URLs.
  `internal/notify` — bell, OSC 52 copy, the desktop's banner (OSC 9, 99, 777).
- `internal/ui` — Bubble Tea models only; talks to client via messages/channels.
- `internal/testutil/fakeserver` — scripted in-process server (tests only).
- `cmd/apron-tui` — `login`, `logout`, `tail`, `keys`, `check`, `servers`,
  `config`, default = UI; `pipe` *(planned)*. `cmd/apron-conform-adapter` —
  conformance driver adapter.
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
- Fetch embed/live URLs over https only (http only when the server address
  itself is loopback), without credentials.
- Passkey sign-in: verify OAuth `state`; PKCE S256; loopback redirect plus
  pasted-redirect-URL fallback (§4.12.2).

## Milestones and increments

Deliver in **small PRs**. An increment is one feature a user could name
(a line in release notes, with its own §12 criteria); a sliced increment
is built as several PRs (below). Each PR leaves `main` working, adds
something the user can run or check, and meets the testing standard below.
The detailed acceptance criteria are in `docs/DESIGN.md` §12; each
increment takes the §12 criteria for the code it adds. Don't start the next
increment until the current increment's last PR is merged, except where
`docs/PLAN.md` names lanes: at most two, each with one slice in progress.

The increments, what the user can try after each, and their status are
in `docs/PLAN.md`. M2.5 there is a tooling milestone: its rows are
tooling PRs (the Tooling row of `pr-ready`'s table), not increments under
the rules of this section.

Every criterion in DESIGN §12 belongs to exactly one increment. Each PR lists
the §12 criteria (and finding IDs) it closes; anything in §12 not covered by a
row in `docs/PLAN.md` goes into the row of the code it touches, never dropped.
**Every increment PR** gets the full treatment: code review, security review,
spec-architect review (at the product depth of pr-ready's "Review table"),
`make check`, and a NOTES.md Tracker update.

Splitting further is fine; merging increments is not. If a PR grows past
~800 changed lines of non-test code, split it.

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
  spec-architect reviews, `make check`, the NOTES.md Tracker update, the
  §12 criteria it closes, and the testing standard below.
- A slice that adds a key or command marks it working in the binding
  table, so the help overlay lists it; help lists only what works
  (TestHelpListsWorkingBindings).
- Check in after each slice. Feedback may reshape later slices; when it
  does, update the list and move criteria, never drop them. The next slice
  starts once the previous slice's PR in its lane (`docs/PLAN.md`) is
  merged, as with increments.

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
  new logic packages (`proto`, `store`, `sanitize`, `addr`, `auth`, `client`)
  aim for ≥ 85% statement coverage, and any gap is explained.
- Every bug fix starts with a failing test that reproduces it.
- To check that a test fails without its fix: `python3 -I -B
  .claude/scripts/worktree.py scratch <scratch dir> <earlier commit>`,
  copy the new test in (only it and what it needs), run
  `go test -timeout 120s -run '^TestX$' ./pkg/`, then `git worktree remove
  --force <scratch dir>`.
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
the Pi by hand in M7 (docs/PLAN.md): Pi compatibility work waits for M5 or
later, and no earlier PR waits for it.

Later (docs/PLAN.md says when): the items in `docs/BACKLOG.md`, and
**distribution** through Homebrew core (macOS, Linux) and apt
(Debian/Ubuntu/Raspberry Pi OS `.deb` + an apt repository; arm64 first).
Release binaries and a Homebrew tap come with the first release
(docs/BACKLOG.md). Builds already cover linux/darwin × amd64/arm64 with
`CGO_ENABLED=0`; keep it cgo-free so packaging stays simple.

At each increment, report what to try by hand in rex and any spec ambiguities found.

# apron-tui

Terminal chat client for the Apron chat protocol, in Go. Runs inside terminal
multiplexers (rex), where the browser may be on a different machine from the shell.

Design: `docs/DESIGN.md`. Open spec questions: `NOTES.md`.

## The spec is in `protocol/`

- `protocol/` is a git submodule (github.com/shazow/apron). `protocol/PROTOCOL.md`
  is **normative**. When code and spec disagree, the spec wins.
- When the spec is ambiguous, write the question (with § refs and the interim
  choice) in `NOTES.md` instead of guessing silently.
- Target protocol v10 (`apron-go/10`), stay compatible with v11 (public demo).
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
    apron-go/10 and the demo for *observe* rows, new rows) and list the changes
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
  Exempt: the merge commits GitHub writes, and `git revert`'s
  own subjects.
- One branch per unit of work: `m0/proto`, `m1/login`, `m2/<slice>` (e.g.
  `m2/sidebar`, for a UI slice), `design/<topic>`, `fix/<topic>`.
- Commit layout, checked before opening a PR: one commit per feature or
  fix, each with its code, tests and docs, and each passing `go test ./...`
  on its own. The NOTES.md Tracker may be one `docs(notes)` commit at the end.
  Fixes from the reviews before the PR is opened go in as fixup commits
  (`git commit --fixup=<sha>`); after the re-check below, fold them in with
  `git rebase --autosquash main`. Fixes after the PR is open are new commits.
- Every PR gets a **code review** and a **security review** before it is opened,
  on the full branch diff against `main`:
  - Code review: the `/code-review` skill (level `high`). Fix real findings; for
    any not fixed, say why in the PR.
  - Security review: the `/security-review` skill, checked against the
    Security rules below.
  - Increment PRs (M0.1, M1.2, …) also get the spec-architect review against the spec.
  - Docs-only PRs still get both reviews (they catch wrong security claims).
  - Before the reviews, for a PR that changes code: a hand check. Run the
    change against a local server (aprond from `../apron-server-go`, at its
    last v10 commit for v10 behavior; in a rex pane if you have rex),
    exercise what it adds, and say in the PR whether it found anything.
  - After fixing findings: a short re-check of the fixup commits, before
    folding them in and opening the PR (fixes can add bugs).
  - A change made after the reviews gets a short review of its own, or
    waits for the next PR. Its result goes in the Reviews section, and the
    CI checks (and the conformance run, if it applies) are run again.
- Before opening a PR, run locally what CI runs: `test -z "$(gofmt -l $(git ls-files '*.go'))"`, `go mod tidy`
  (no diff), `go vet ./...`, `go test -race ./...`,
  `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...`,
  `go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...`.
- Sign-in conformance, required because CI does not run it yet: before every
  PR, run `git diff --name-only main...HEAD -- cmd internal/auth internal/client internal/proto internal/persist internal/config internal/sanitize internal/out protocol go.mod go.sum`.
  If it lists any file, run
  `go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter`
  (needs uv) and give the result line of each mode (`13 pass, 0 fail, …`,
  shown only with `-v`) in "how it was tested". What the tests check, the
  expected result, and what to do on a failure: `docs/CONFORMANCE.md`.
- Open the PR with `gh pr create`; the description opens with a
  plain-English summary, one short paragraph per feature or fix (what it
  is, why it's needed, whether you'll notice it today), then lists what
  changed, how it was tested, what to try by hand in rex, NOTES.md
  changes, and a **Reviews** section summarizing the code, security (and
  spec) review findings and what was done about each.
- A PR that adds or changes a command, flag, or file location updates
  `README.md` (the user guide) in the same PR.
- Go: `go.mod` requires the current stable release (now `go 1.27.4`). When a
  new Go patch or minor release ships, bump it in its own PR (`go mod edit
  -go=<ver>`); CI's setup-go reads the version from `go.mod`.
- CI (`.github/workflows/ci.yml`) must be green: tests on Linux and macOS,
  staticcheck, govulncheck, and cross-builds for linux/darwin × amd64/arm64.
  CodeQL (`codeql.yml`) runs on PRs and weekly. Actions are pinned by commit SHA;
  bump them deliberately.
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
- `cmd/apron-tui` — `login`, `logout`, `tail`, `keys`, `pipe`, default = UI. `cmd/apron-conform-adapter` — conformance driver adapter.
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

| Inc | Scope | What the user can try |
|---|---|---|
| **M0.1** | `internal/proto`: envelope codec, string ids, unknown keys/methods ignored, request/response matcher, dispatch | CI; every PROTOCOL.md example and `protocol/tests/fixtures/wire` decodes |
| **M0.2** | `internal/sanitize` (Line, Block, Ident, URL) + fuzz targets | `go test -run='^$' -fuzz='^FuzzLine$' -fuzztime=30s ./internal/sanitize` (one target at a time) |
| **M0.3** | `internal/store`: replay rule, page validation (N24), coverage segments (I1), `Trim` | CI; `history.json` + replay fixtures pass; `go test -run='^$' -fuzz='^FuzzApplyHistory$' -fuzztime=30s ./internal/store` |
| **M0.4** | `internal/store`: display modes (direct, loading, covered, failed) and local rows | CI; display-mode tests from DESIGN §12 M0 |
| **M0.5** | `internal/store`: byte accounting and eviction (DESIGN §4.6) | CI; I1 holds after eviction |
| **M1.1** | `internal/testutil/fakeserver`; `config` (`servers.toml`); client connect → `server` frame → `guest` auth → ping; live `apron-tui tail --guest <addr> [#room]`; `--debug` log with redaction | **`tail` on the public demo as a guest** |
| **M1.2** | `internal/auth` token store (file 0600, lock); token auth; `--token` / `--token-stdin` / `--save`; `logout` | `tail` on the demo with a token from `/invite-device`; `logout` |
| **M1.3** | Passkey `login` (paste-first + loopback, `--register`), conformance adapter, `apron-tui keys` | **`login` on apron-go/10 with your passkey from the phone/Mac**, then `tail`; `keys` on phone and Mac |
| **M2.1** | Headless reconnect with backoff + per-room recovery + persisted checkpoint (I2–I4, B1/B2); `tail --resume` | With a token: drop wifi / restart `tail --resume`; no lost or doubled messages |
| **M2.2** | `internal/render` (markdown, goldens) + TUI read-only: welcome screen, sidebar, message pane, unread marks — sliced, see below | Run `apron-tui` in rex and watch rooms |
| **M2.3** | Input + send + outbox states (pending/failed/retry), paste handling, in-UI sign-in — sliced | Chat for real |
| **M2.4** | History paging, gap rows, read cursors, reconnect states in the status bar, help overlay, mouse (D2) — sliced | Scroll back; drop the connection; tap on the phone |
| **M3.x** | One PR each: commands + completion; mentions; replies; edit/delete; reactions; threads; typing — sliced | Each feature as it lands |
| **M4.x** | One PR each: upload/append embeds; VT pre-filter + terminal embeds; notifications; member list + status — sliced | Each feature as it lands |
| **M5** | `pipe` | Stream a command into a room |

Every criterion in DESIGN §12 belongs to exactly one increment. Each PR lists
the §12 criteria (and finding IDs) it closes; anything in §12 not covered by a
row above goes into the row of the code it touches, never dropped.
**Every increment PR** gets the full treatment: code review, security review,
spec-architect review, `go test -race`, and a NOTES.md Tracker update.

Splitting further is fine; merging increments is not. If an increment grows
past ~800 changed lines of non-test code, split it.

**UI work is built in small slices** so it can be iterated on quickly. This
applies to every increment from M2.2 on that adds code to `internal/ui` or
`internal/render` (the rows marked "sliced" above). A small M3.x or M4.x
feature may be a single slice.

- Before starting such an increment, propose its slice list and get it
  agreed. The list gives every §12 criterion (and finding ID) of the
  increment to exactly one slice. Example for M2.2: a `render` + markdown
  goldens, b welcome screen, c sidebar, d message pane, e unread marks.
- A criterion whose behavior needs a later increment (e.g. the welcome
  screen's "Enter runs the sign-in" [UX-1] needs M2.3 sign-in) is split:
  the slice takes the part its code can meet, and the list names the slice
  that completes the rest. Never pull a later increment's code forward.
- Each slice is its own PR that runs in rex and says what you should see.
  It gets the full increment treatment (above): code, security, and
  spec-architect reviews, `go test -race`, the NOTES.md Tracker update, the
  §12 criteria it closes, and the testing standard below.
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
- Manual check: each PR description says exactly what to run by hand in rex
  and what you should see.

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

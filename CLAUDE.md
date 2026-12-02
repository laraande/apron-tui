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
- Don't edit files under `protocol/`; update the submodule with
  `git submodule update --remote protocol` and note spec changes in NOTES.md.
- Track spec questions in the `NOTES.md` **Tracker** table throughout:
  - Code that implements an interim answer cites it in a comment (`// N24: ...`).
  - Pin each interim answer with a test named `TestNxx_<behavior>` and put the
    test name in the Tracker row when it's written.
  - New ambiguity → new entry (next free number, never renumber) + Tracker row.
  - Every milestone PR: update the Tracker (tests, `observed:` evidence from
    apron-go/10 and the demo for *observe* rows, new rows) and list the changes
    in the PR description.
  - Never post upstream issues to shazow/apron without the user approving the text.
- Use the `spec-architect` subagent to review each milestone against the spec
  before committing it, and for any bug involving reconnects, history, or snapshots.

## Commands

```sh
git submodule update --init         # fetch the spec
go build ./...                      # build
go test ./...                       # unit tests (must be green before any commit)
go test -race ./...                 # run before finishing a milestone
go vet ./...
go run ./cmd/apron-tui --help

# Integration test against a local apron-server-go checkout (../apron-server-go)
go test -tags integration ./...

# Spec conformance for sign-in (needs uv)
uv run protocol/tests/conformance/conform_client.py \
  --adapter "go run ./cmd/apron-conform-adapter"
```

Fixtures used by tests: `protocol/tests/fixtures/terminal.json` (terminal
renderer: feed each case whole and one byte at a time; screens must match).

## Git workflow

- Never push to `main`. All changes go through pull requests.
- One branch per unit of work: `m0/proto`, `m1/login`, `design/<topic>`, `fix/<topic>`.
- Every PR gets a **code review** and a **security review** before it is opened,
  on the full branch diff against `main`:
  - Code review: the `/code-review` skill (level `high`). Fix real findings; for
    any not fixed, say why in the PR.
  - Security review: the `/security-review` skill, checked against the
    Security rules below.
  - Milestone PRs also get the spec-architect review against the spec.
  - Docs-only PRs still get both reviews (they catch wrong security claims).
- Before opening a PR, run locally what CI runs: `test -z "$(gofmt -l $(git ls-files '*.go'))"`, `go mod tidy`
  (no diff), `go vet ./...`, `go test -race ./...`,
  `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...`,
  `go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...`.
- Open the PR with `gh pr create`; the description lists what changed, how it
  was tested, what to try by hand in rex, NOTES.md changes, and a **Reviews**
  section summarizing the code, security (and spec) review findings and what
  was done about each.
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
- `cmd/apron-tui` — `login`, `logout`, `tail`, `pipe`, default = UI. `cmd/apron-conform-adapter` — conformance driver adapter.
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
| **M0.1** | `internal/proto`: envelope codec, string ids, unknown keys/methods ignored, request/response matcher, dispatch | CI; decoding every PROTOCOL.md example and `tests/fixtures/wire` |
| **M0.2** | `internal/sanitize` (Line, Block, Ident, URL) + fuzz | `go test -fuzz` locally; a `sanitize` demo test printing hostile samples safely |
| **M0.3** | `internal/store`: replay rule, page validation (N24), coverage segments, display modes | CI; `history.json` + replay fixtures pass |
| **M1.1** | `internal/testutil/fakeserver`; client connect → `server` frame → `guest` auth → ping; `apron-tui tail --guest <addr> [#room]` | **`tail` on the public demo as a guest** |
| **M1.2** | Reconnect with backoff + per-room recovery + persisted checkpoint, headless; `tail --resume` | Kill wifi / restart `tail`; no lost or doubled messages |
| **M1.3** | `internal/auth` token store (file 0600, lock) + `--token`/`--token-stdin` + token auth + `logout` | `tail` with a token from the demo's `/invite-device` |
| **M1.4** | Passkey `login` (paste-first + loopback), conformance adapter | **`login` on apron-go/10 with your passkey from the phone/Mac**, then `tail` |
| **M2.1** | TUI read-only: sidebar + message pane for one server, live messages | Run `apron-tui` in rex and watch rooms |
| **M2.2** | Input + send + outbox states (pending/failed/retry) | Chat for real |
| **M2.3** | History paging, gap rows, reconnect states in the status bar, help overlay | Scroll back; drop the connection |
| **M3.x** | One PR each: commands + completion; mentions; replies; edit/delete; reactions; threads; unread + read cursors; typing | Each feature as it lands |
| **M4.x** | One PR each: upload/append embeds; VT pre-filter + terminal embeds; notifications; member list + status | Each feature as it lands |
| **M5** | `pipe` | Stream a command into a room |

Splitting further is fine; merging increments is not. If an increment grows
past ~800 changed lines of non-test code, split it.

## Testing standard (every PR)

- **Tests come with the code**, in the same PR. No "tests later".
- **Table tests from the spec**: wherever `protocol/tests/fixtures/` or a
  PROTOCOL.md example covers the behavior, test against it directly.
- **Fuzz tests** (`FuzzXxx`) for every parser and every function that takes
  server bytes: frame decoding, sanitize, page validation, paste/redirect
  parsing, the VT pre-filter. Seed corpora are committed so `go test` runs them.
- **Property tests** for invariants (replay order independence, coverage I1–I4).
- **fakeserver integration tests** for client behavior over a real WebSocket:
  scripted frames, dropped connections, reordered and duplicated records.
- **Spec questions**: each interim answer pinned by a `TestNxx_...` test (see
  the NOTES.md tracker).
- **UI**: teatest / golden snapshots for each new screen state.
- **Coverage**: report `go test -cover` per package in the PR description;
  new logic packages (`proto`, `store`, `sanitize`, `auth`, `client`) aim for
  ≥ 85% statement coverage, and any gap is explained.
- Every bug fix starts with a failing test that reproduces it.
- Manual check: each PR description says exactly what to run by hand in rex
  and what you should see.

**Primary target: Raspberry Pi 5** (`linux/arm64`, Raspberry Pi OS 64-bit /
Debian) running apron-tui inside rex, viewed from a phone or the macOS rex app.
Build with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/apron-tui`.
Measure performance budgets (VT pre-filter, history paging) on the Pi, not
only on the Mac; it is several times slower per core.

Later (after M5): **distribution** through Homebrew (macOS, Linux) and apt
(Debian/Ubuntu/Raspberry Pi OS `.deb` + an apt repository; arm64 first). Builds already cover linux/darwin ×
amd64/arm64 with `CGO_ENABLED=0`; keep it cgo-free so packaging stays simple.

At each milestone, report what to try by hand in rex and any spec ambiguities found.

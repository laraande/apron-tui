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

## Milestones

Commit after each; tests green before moving on.

- **M0** protocol package + unit tests (frame parsing, replay rule, unknown keys).
- **M1** `login` (passkey page + paste fallback, guest, `--token`) and headless
  `apron-tui tail <addr> [#room]`; proven on the demo server as guest and on the
  user's server with a passkey.
- **M2** TUI shell: sidebar, message pane, input, send, history paging, reconnect + recovery.
- **M3** Commands, completion, mentions, replies, edit/delete, reactions, threads,
  unread + read cursors, typing.
- **M4** Embeds incl. live terminal rendering; notifications; member list/status.
- **M5** `apron-tui pipe [--room R] -- <cmd>`: stream a command's output into a room
  as a terminal embed (§4.8.3/§4.8.6).

Later (after M5): **distribution** through Homebrew (macOS, Linux) and apt
(Debian/Ubuntu `.deb` + an apt repository). Builds already cover linux/darwin ×
amd64/arm64 with `CGO_ENABLED=0`; keep it cgo-free so packaging stays simple.

At each milestone, report what to try by hand in rex and any spec ambiguities found.

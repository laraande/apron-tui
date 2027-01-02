# Short names for the commands in README.md, CONTRIBUTING.md and CLAUDE.md.
# Each recipe can be run by hand, without make.

# golangci-lint is pinned in lint/go.mod (Dependabot bumps it); it reads
# .golangci.yml and runs staticcheck among its linters.
GOLANGCI_LINT := go run -modfile=lint/go.mod github.com/golangci/golangci-lint/v2/cmd/golangci-lint
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0
PKGSITE := golang.org/x/pkgsite/cmd/pkgsite@v0.8.0
# A change to any of these needs the sign-in conformance run. The same list is
# the paths filter of .github/workflows/conformance.yml and in docs/CONFORMANCE.md;
# TestSigninPathsInSync (internal/archtest) keeps the three the same.
SIGNIN_PATHS := cmd internal/addr internal/auth internal/client internal/proto internal/store internal/persist internal/config internal/sanitize internal/render internal/out internal/debuglog internal/notify internal/safeopen internal/signin internal/preview internal/safeget protocol go.mod go.sum

# A bare make builds ./apron-tui, as README's "Try it" does; make help
# lists the targets.
.DEFAULT_GOAL := build

.PHONY: build help check lint hooktest conform handcheck handcheck-close try try-close worktree worktree-done worktree-prune docs roi pi

build:
	go build -o apron-tui ./cmd/apron-tui

help:
	@echo "make, make build          ./apron-tui for this machine (go build -o apron-tui ./cmd/apron-tui)"
	@echo "make check                what CI runs: gofmt, go mod tidy, vet, go test -race (in UTC; a pull request's CI leaves out -race), archtest uncached, golangci-lint, govulncheck, hooktest (skipped when no changed file can affect it); and, not in CI, the .md line length"
	@echo "make lint                 golangci-lint, at the version in lint/go.mod, with .golangci.yml"
	@echo "make hooktest             the tests of the Claude Code hooks and skill scripts in .claude/"
	@echo "make conform              sign-in conformance, if this branch changes sign-in code against main (needs uv)"
	@echo "make handcheck            the hand-check scenarios this checkout adds or changes, as it is"
	@echo "make handcheck PR=73      the scenarios pull request 73 adds or changes, built at its head (no switch)"
	@echo "    HC=handcheck/x.hc     one scenario of this checkout instead; HCFLAGS=-step to pause"
	@echo "    RUNNER=pr             with the pull request's own runner (it adds a scenario command); never publishable"
	@echo "    COMMENT=yes|no        post the report on the pull request without asking (default: ask)"
	@echo "    PUBLISH=yes|no        publish a publishable report to Pages, with the comment, without asking (default: ask)"
	@echo "make handcheck-close      close the hand-check window a run here used (hc-<slug>), stop its server and remove its run folder; PR=73 or WINDOW=<label> as for the run"
	@echo "make try PR=73            pull request 73 running in a rex tab of its own (try-pr73), set up to try by hand"
	@echo "    HC=<file>             with this setup scenario instead of the pull request's handcheck/try-*.hc, or handcheck/try.hc"
	@echo "make try-close PR=73      close that tab, stop its server and remove its run folder"
	@echo "make worktree BRANCH=fix/x  a new branch from origin/main in ../apron-tui-x, protocol/ from the local copy"
	@echo "    DIR=<dir>             another directory for it"
	@echo "make worktree-done BRANCH=fix/x  in the main checkout: remove fix/x's worktree and branch once its PR has merged and nothing is left in it"
	@echo "make worktree-prune       in the main checkout: offer, one by one, each branch worktree worktree-done would remove,"
	@echo "                          a lock left by a session that is gone aside,"
	@echo "                          then (in rex) each hand-check window whose PRs merged or closed, to close"
	@echo "make docs                 the package comments as web pages, for a browser on this machine: how internal/ui and internal/client work; DOCS_PORT=<port> if 6060 is taken"
	@echo "make roi                  the maintainer's machine: measure the last 28 days for the site's tooling ROI page and push the numbers to gh-pages"
	@echo "make pi                   the Raspberry Pi build: ./apron-tui-linux-arm64"

# racetest.py is go test -race ./... in UTC, with internal/ui's tests in parts
# side by side; it says why. A test that passes only in UTC shows in a plain
# go test ./..., in local time, as archtest's second run and the hook tests are.
# archtest runs again uncached: it lists the files it scans with git
# ls-files, which the test cache does not track, so the -race run's cached
# pass can miss a new non-Go file.
check:
	python3 -I -B .claude/hooks/md_line_length.py origin/main
	@files=$$(gofmt -l $$(git ls-files '*.go')); if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi
	go mod tidy
	git diff --exit-code go.mod go.sum
	go vet ./...
	python3 -I -B .claude/scripts/racetest.py
	go test -count=1 ./internal/archtest
	$(MAKE) --no-print-directory lint
	go run $(GOVULNCHECK) ./...
	python3 -I -B .claude/scripts/hooktest.py --since origin/main

# lint/go.mod is tidy and on the Go version of go.mod (a Go bump changes both).
lint:
	go -C lint mod tidy -diff
	@want=$$(sed -n 's/^go //p' go.mod); got=$$(sed -n 's/^go //p' lint/go.mod); \
	if [ "$$want" != "$$got" ]; then echo "lint/go.mod says go $$got, go.mod go $$want: bump them together"; exit 1; fi
	$(GOLANGCI_LINT) run ./...

# The tests of the Claude Code hooks and skill scripts (python3, standard
# library only), the test files side by side. Always all of them, as in CI;
# make check skips them when no changed file can affect them (hooktest.py).
hooktest:
	python3 -I -B .claude/scripts/hooktest.py

conform:
	@changed=$$(git diff --name-only main...HEAD -- $(SIGNIN_PATHS)) || exit 1; \
	if [ -z "$$changed" ]; then \
		echo "conform: this branch changes no sign-in code against main; not needed"; \
	else \
		go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter; \
	fi

handcheck:
	$(if $(filter-out pr,$(RUNNER)),$(error RUNNER=$(RUNNER): only RUNNER=pr (with PR=<n>)))
	$(if $(and $(RUNNER),$(if $(PR),,x)),$(error RUNNER=pr needs PR=<n>))
	go run ./tools/handcheck $(if $(RUNNER),with-pr-runner $(PR)) $(if $(PR),-pr $(PR)) $(if $(COMMENT),-comment $(COMMENT)) $(if $(PUBLISH),-publish $(PUBLISH)) $(HCFLAGS) $(HC)

# The branch's hand-check window (hc-<slug>), every pane in it, by-hand
# ones too: closing them stops the server (rex window close would not),
# and its run folder is removed.
handcheck-close:
	go run ./tools/handcheck close $(if $(PR),-pr $(PR)) $(if $(WINDOW),-window $(WINDOW))

# A pull request running in a rex window of its own, for a person to use
# (handcheck/README.md, "Trying a pull request yourself").
try:
	$(if $(PR),,$(error usage: make try PR=<n> [HC=<setup.hc>]))
	go run ./tools/handcheck try -pr $(PR) $(HCFLAGS) $(HC)

try-close:
	$(if $(PR),,$(error usage: make try-close PR=<n>))
	go run ./tools/handcheck close -window try-pr$(PR)

# A new branch's worktree from origin/main, protocol/ from the local copy
# (.claude/scripts/worktree.py). DIR defaults to ../apron-tui-<last part of BRANCH>.
# Only the make command line sets BRANCH and DIR: a DIR exported in the
# shell is not taken. The values reach the shell through the environment,
# never pasted into the recipe. The fetch prunes, so a branch GitHub
# deleted on merge can be made again. A failed fetch only warns: the worktree
# then starts from the origin/main this checkout already has.
# Then it names the rex tab after the branch, if the tab is free
# (session_title.py; docs/PROCESS.md, "Session names").
worktree: export WT_BRANCH = $(if $(filter command line,$(origin BRANCH)),$(BRANCH))
worktree: export WT_DIR = $(if $(filter command line,$(origin DIR)),$(DIR),../apron-tui-$(notdir $(BRANCH)))
worktree:
	$(if $(WT_BRANCH),,$(error usage: make worktree BRANCH=<type>/<slug> [DIR=<dir>]))
	@git fetch -q --prune origin || echo "make worktree: git fetch origin failed; starting from the origin/main this checkout has" >&2; \
	python3 -I -B .claude/scripts/worktree.py add "$$WT_BRANCH" "$$WT_DIR" && \
	python3 -I -B .claude/hooks/session_title.py worktree "$$WT_BRANCH"

# Remove a branch's worktree and the branch once its pull request has
# merged, after the checks .claude/scripts/worktree.py lists (done), or offer
# each such worktree, and each that only the lock of a session that is gone
# keeps (prune). Run in the main checkout: worktree.py refuses
# a linked worktree, whose copy of it is a branch's, and a submodule. Only
# the make command line sets BRANCH, which reaches the script through the
# environment. gh runs without GH_TOKEN, so it uses the keyring's sign-in
# (as make roi). worktree-prune then, in a rex terminal, offers to close
# each hand-check window whose pull requests have all merged or closed
# (handcheck stale -close), whatever the worktrees' outcome; its exit is
# the worse of the two.
worktree-done: export WT_BRANCH = $(if $(filter command line,$(origin BRANCH)),$(BRANCH))
worktree-done:
	$(if $(WT_BRANCH),,$(error usage: make worktree-done BRANCH=<type>/<slug>))
	@env -u GH_TOKEN python3 -I -B .claude/scripts/worktree.py done "$$WT_BRANCH"

worktree-prune:
	@env -u GH_TOKEN python3 -I -B .claude/scripts/worktree.py prune; s=$$?; \
	if [ -n "$$REX_BLOCK" ]; then env -u GH_TOKEN go run ./tools/handcheck stale -close || s=1; fi; \
	exit $$s

# The site's tooling ROI page (roi.html): tools/roi measures the last 28
# days (today and the 27 before) from what only the maintainer's machine
# has (Claude Code's session transcripts, the chain's retros) and the pull
# requests (gh pr list lists at most 100 files of each:
# .github/scripts/roi-files.sh fetches the whole list of a bigger one, up
# to GitHub's 3000, and a pull request still counted on fewer files than
# it has is named on stderr), and
# .github/scripts/roi-push.sh puts the days on gh-pages under data/roi
# (dates and numbers only). Then the Pages workflow runs on main to redraw
# the page; if it cannot start, the page redraws on its next run. gh runs
# without GH_TOKEN, so it uses the keyring's sign-in. The temp directory
# is left in $TMPDIR: it holds only the public pull request lists and the
# numbers pushed. The retros are in ~/.local/state/apron-tui-tools/runs; a
# machine that still has them in the app's state folder, under chain/runs,
# moves that folder there once.
ROI_ZONE := America/Los_Angeles
roi:
	@env -u GH_TOKEN gh auth status >/dev/null 2>&1 || { echo "make roi: gh is not signed in (env -u GH_TOKEN gh auth status); run gh auth login" >&2; exit 1; }
	@tmp=$$(mktemp -d) && \
	since=$$(TZ=$(ROI_ZONE) date -v-27d +%F 2>/dev/null || TZ=$(ROI_ZONE) date -d '27 days ago' +%F) && \
	env -u GH_TOKEN gh pr list --state all --limit 1000 --json number,title,createdAt,mergedAt,state,headRefName,changedFiles,files > "$$tmp/prs.json" && \
	.github/scripts/roi-files.sh "$$tmp/prs.json" "$$tmp/files" && \
	go run ./tools/roi -projects "$$HOME/.claude/projects" -match apron-tui -runs "$$HOME/.local/state/apron-tui-tools/runs" \
		-prs "$$tmp/prs.json" -files "$$tmp/files" -kinds .github/roi-kinds.json -since "$$since" -zone $(ROI_ZONE) -out "$$tmp/roi" && \
	.github/scripts/roi-push.sh "$$tmp/roi" && \
	{ env -u GH_TOKEN gh workflow run pages.yml --ref main || echo "make roi: warning: could not start the Pages workflow; roi.html redraws on its next run" >&2; }

# The package comments of this checkout in a browser, as pkg.go.dev shows
# them. It listens on this machine only; Ctrl+C stops it. The port is not
# 8080, aprond's default. GOPRIVATE keeps pkgsite from asking deps.dev about
# this module each time one of its pages is opened.
DOCS_PORT := 6060
DOCS_URL := http://localhost:$(DOCS_PORT)/github.com/laraande/apron-tui/internal
docs:
	@echo "The maps of the code, once the server listens (Ctrl+C stops it):"
	@echo "  $(DOCS_URL)/ui"
	@echo "  $(DOCS_URL)/client"
	GOPRIVATE=github.com/laraande/apron-tui go run $(PKGSITE) -http localhost:$(DOCS_PORT) .

pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o apron-tui-linux-arm64 ./cmd/apron-tui

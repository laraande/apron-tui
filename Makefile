# Short names for the commands in CLAUDE.md. Each target is plain go and
# git commands, so they still work without make.

# golangci-lint is pinned in lint/go.mod (Dependabot bumps it); it reads
# .golangci.yml and runs staticcheck among its linters.
GOLANGCI_LINT := go run -modfile=lint/go.mod github.com/golangci/golangci-lint/v2/cmd/golangci-lint
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0
# A change to any of these needs the sign-in conformance run. The same list is
# the paths filter of .github/workflows/conformance.yml and in docs/CONFORMANCE.md;
# TestSigninPathsInSync (internal/archtest) keeps the three the same.
SIGNIN_PATHS := cmd internal/auth internal/client internal/proto internal/store internal/persist internal/config internal/sanitize internal/out internal/debuglog internal/notify protocol go.mod go.sum

.PHONY: help check lint hooktest nits conform handcheck worktree worktree-done worktree-prune merge-drivers approve roi pi

help:
	@echo "make check                what CI runs: gofmt, go mod tidy, vet, go test -race, archtest uncached, golangci-lint, govulncheck, hooktest; and, not in CI, the .md line length"
	@echo "make lint                 golangci-lint, at the version in lint/go.mod, with .golangci.yml"
	@echo "make hooktest             the tests of the Claude Code hooks and skill scripts in .claude/"
	@echo "make nits                 every nit pattern's sightings, most first; \"due\" = open at three (docs/review/)"
	@echo "make conform              sign-in conformance, if this branch changes sign-in code against main (needs uv)"
	@echo "make handcheck            the hand-check scenarios this checkout adds or changes, as it is"
	@echo "make handcheck PR=73      the scenarios pull request 73 adds or changes, built at its head (no switch)"
	@echo "    HC=handcheck/x.hc     one scenario of this checkout instead; HCFLAGS=-step to pause"
	@echo "    RUNNER=pr             with the pull request's own runner (it adds a scenario command); never publishable"
	@echo "    COMMENT=yes|no        post the report on the pull request without asking (default: ask)"
	@echo "    PUBLISH=yes|no        publish a publishable report to Pages, with the comment, without asking (default: ask)"
	@echo "make worktree BRANCH=fix/x  a new branch from origin/main in ../apron-tui-x, protocol/ from the local copy"
	@echo "    DIR=<dir>             another directory for it"
	@echo "make worktree-done BRANCH=fix/x  in the main checkout: remove fix/x's worktree and branch once its PR has merged and nothing is left in it"
	@echo "make worktree-prune       in the main checkout: offer, one by one, each branch worktree worktree-done would remove"
	@echo "make merge-drivers        set up the docs/BACKLOG.md merge driver in this repository's git config (make worktree runs it)"
	@echo "make approve              you, typed as ! make approve in the main checkout: approve the slice-build arguments the planner wrote, for one run"
	@echo "    WT=<worktree>         when more than one worktree has pending arguments"
	@echo "make roi                  the maintainer's machine: measure the last 28 days for the site's tooling ROI page and push the numbers to gh-pages"
	@echo "make pi                   the Raspberry Pi build: ./apron-tui-linux-arm64"

# archtest runs again uncached: it lists the files it scans with git
# ls-files, which the test cache does not track, so the -race run's cached
# pass can miss a new non-Go file.
check:
	python3 -I -B .claude/hooks/md_line_length.py origin/main
	@files=$$(gofmt -l $$(git ls-files '*.go')); if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi
	go mod tidy
	git diff --exit-code go.mod go.sum
	go vet ./...
	go test -race ./...
	go test -count=1 ./internal/archtest
	$(MAKE) --no-print-directory lint
	go run $(GOVULNCHECK) ./...
	$(MAKE) --no-print-directory hooktest

# lint/go.mod is tidy and on the Go version of go.mod (a Go bump changes both).
lint:
	go -C lint mod tidy -diff
	@want=$$(sed -n 's/^go //p' go.mod); got=$$(sed -n 's/^go //p' lint/go.mod); \
	if [ "$$want" != "$$got" ]; then echo "lint/go.mod says go $$got, go.mod go $$want: bump them together"; exit 1; fi
	$(GOLANGCI_LINT) run ./...

# The tests of the Claude Code hooks and skill scripts (python3, standard library only),
# and of the slice-build workflow's paths (node, no packages).
hooktest:
	python3 -I -B -m unittest discover -s .claude/hooks -p 'test_*.py'
	python3 -I -B -m unittest discover -s .claude/skills/slice-brief -p 'test_*.py'
	python3 -I -B -m unittest discover -s .claude/chain -p 'test_*.py'
	node .claude/chain/test_slice_build.mjs

# CONTRIBUTING.md, "Review standards and nits".
nits:
	@python3 -I -B .claude/chain/nits.py count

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

# A new branch's worktree from origin/main, protocol/ from the local copy
# (.claude/chain/worktree.py). DIR defaults to ../apron-tui-<last part of BRANCH>.
# Only the make command line sets BRANCH and DIR: a DIR exported in the
# shell is not taken. The values reach the shell through the environment,
# never pasted into the recipe. The fetch prunes, so a branch GitHub
# deleted on merge can be made again. A failed fetch only warns: the worktree
# then starts from the origin/main this checkout already has.
# It sets up the merge driver first (merge-drivers, below), so every
# worktree merges docs/BACKLOG.md by entry.
worktree: export WT_BRANCH = $(if $(filter command line,$(origin BRANCH)),$(BRANCH))
worktree: export WT_DIR = $(if $(filter command line,$(origin DIR)),$(DIR),../apron-tui-$(notdir $(BRANCH)))
worktree:
	$(if $(WT_BRANCH),,$(error usage: make worktree BRANCH=<type>/<slug> [DIR=<dir>]))
	python3 -I -B .claude/chain/backlog_merge.py install
	@git fetch -q --prune origin || echo "make worktree: git fetch origin failed; starting from the origin/main this checkout has" >&2; \
	python3 -I -B .claude/chain/worktree.py add "$$WT_BRANCH" "$$WT_DIR"

# Remove a branch's worktree and the branch once its pull request has
# merged, after the checks .claude/chain/worktree.py lists (done), or offer
# each such worktree (prune). Run in the main checkout: worktree.py refuses
# a linked worktree, whose copy of it is a branch's, and a submodule. Only
# the make command line sets BRANCH, which reaches the script through the
# environment. gh runs without GH_TOKEN, so it uses the keyring's sign-in
# (as make roi).
worktree-done: export WT_BRANCH = $(if $(filter command line,$(origin BRANCH)),$(BRANCH))
worktree-done:
	$(if $(WT_BRANCH),,$(error usage: make worktree-done BRANCH=<type>/<slug>))
	@env -u GH_TOKEN python3 -I -B .claude/chain/worktree.py done "$$WT_BRANCH"

worktree-prune:
	@env -u GH_TOKEN python3 -I -B .claude/chain/worktree.py prune

# The merge driver .gitattributes names for docs/BACKLOG.md, in the shared
# git config, so every worktree has it: the main checkout's copy of
# .claude/chain/backlog_merge.py, by absolute path, never a branch's.
merge-drivers:
	python3 -I -B .claude/chain/backlog_merge.py install

# The user approves the slice-build arguments the planner wrote, for one
# run (.claude/chain/approve.py; docs/CHAIN.md, "Starting the workflow").
# Typed as `! make approve` in the main checkout (approve.py refuses a
# linked worktree, whose copies are a branch's), so it runs as the
# user's command: .claude/hooks/approve-gate.py refuses the usual forms
# of it from Claude's own tools. WT
# reaches the script through the environment, never pasted into the recipe.
approve: export AP_WT = $(if $(filter command line,$(origin WT)),$(WT))
approve:
	@python3 -I -B .claude/chain/approve.py approve $${AP_WT:+--worktree "$$AP_WT"}

# The site's tooling ROI page (roi.html): tools/roi measures the last 28
# days (today and the 27 before) from what only the maintainer's machine
# has (Claude Code's session transcripts, the chain's retros) and the pull
# requests (gh pr list lists at most 100 files of each; the whole list of a
# bigger one comes from gh api --paginate, into files/<number>.json), and
# .github/scripts/roi-push.sh puts the days on gh-pages under data/roi
# (dates and numbers only). Then the Pages workflow runs on main to redraw
# the page; if it cannot start, the page redraws on its next run. gh runs
# without GH_TOKEN, so it uses the keyring's sign-in. The temp directory
# is left in $TMPDIR: it holds only the public pull request lists and the
# numbers pushed.
ROI_ZONE := America/Los_Angeles
roi:
	@env -u GH_TOKEN gh auth status >/dev/null 2>&1 || { echo "make roi: gh is not signed in (env -u GH_TOKEN gh auth status); run gh auth login" >&2; exit 1; }
	@tmp=$$(mktemp -d) && \
	since=$$(TZ=$(ROI_ZONE) date -v-27d +%F 2>/dev/null || TZ=$(ROI_ZONE) date -d '27 days ago' +%F) && \
	env -u GH_TOKEN gh pr list --state all --limit 1000 --json number,title,createdAt,mergedAt,state,headRefName,changedFiles,files > "$$tmp/prs.json" && \
	cut=$$(python3 -I -B -c 'import json, sys; [print(int(p["number"])) for p in json.load(open(sys.argv[1])) if int(p.get("changedFiles") or 0) > len(p.get("files") or [])]' "$$tmp/prs.json") && \
	mkdir "$$tmp/files" && \
	for n in $$cut; do env -u GH_TOKEN gh api --paginate "repos/{owner}/{repo}/pulls/$$n/files" > "$$tmp/files/$$n.json" || exit 1; done && \
	go run ./tools/roi -projects "$$HOME/.claude/projects" -match apron-tui -runs "$$HOME/.local/state/apron-tui/chain/runs" \
		-prs "$$tmp/prs.json" -files "$$tmp/files" -kinds .github/roi-kinds.json -since "$$since" -zone $(ROI_ZONE) -out "$$tmp/roi" && \
	.github/scripts/roi-push.sh "$$tmp/roi" && \
	{ env -u GH_TOKEN gh workflow run pages.yml --ref main || echo "make roi: warning: could not start the Pages workflow; roi.html redraws on its next run" >&2; }

pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o apron-tui-linux-arm64 ./cmd/apron-tui

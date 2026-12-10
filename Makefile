# Short names for the commands in CLAUDE.md. Each target is plain go and
# git commands, so they still work without make.

STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0
# A change to any of these needs the sign-in conformance run. The same list is
# the paths filter of .github/workflows/conformance.yml and in docs/CONFORMANCE.md;
# TestSigninPathsInSync (internal/archtest) keeps the three the same.
SIGNIN_PATHS := cmd internal/auth internal/client internal/proto internal/store internal/persist internal/config internal/sanitize internal/out internal/debuglog internal/notify protocol go.mod go.sum

.PHONY: help check hooktest conform handcheck pi

help:
	@echo "make check                what CI runs: gofmt, go mod tidy, vet, go test -race, staticcheck, govulncheck, hooktest"
	@echo "make hooktest             the tests of the Claude Code hooks and skill scripts in .claude/"
	@echo "make conform              sign-in conformance, if this branch changes sign-in code against main (needs uv)"
	@echo "make handcheck            the hand-check scenarios this checkout adds or changes, as it is"
	@echo "make handcheck PR=73      the scenarios pull request 73 adds or changes, built at its head (no switch)"
	@echo "    HC=handcheck/x.hc     one scenario of this checkout instead; HCFLAGS=-step to pause"
	@echo "    RUNNER=pr             with the pull request's own runner (it adds a scenario command); never publishable"
	@echo "    COMMENT=yes|no        post the report on the pull request without asking (default: ask)"
	@echo "    PUBLISH=yes|no        publish a publishable report to Pages, with the comment, without asking (default: ask)"
	@echo "make pi                   the Raspberry Pi build: ./apron-tui-linux-arm64"

check:
	@files=$$(gofmt -l $$(git ls-files '*.go')); if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi
	go mod tidy
	git diff --exit-code go.mod go.sum
	go vet ./...
	go test -race ./...
	go run $(STATICCHECK) ./...
	go run $(GOVULNCHECK) ./...
	$(MAKE) --no-print-directory hooktest

# The tests of the Claude Code hooks and skill scripts (python3, standard library only),
# and of the slice-build workflow's paths (node, no packages).
hooktest:
	python3 -I -B -m unittest discover -s .claude/hooks -p 'test_*.py'
	python3 -I -B -m unittest discover -s .claude/skills/slice-brief -p 'test_*.py'
	python3 -I -B -m unittest discover -s .claude/chain -p 'test_*.py'
	node .claude/chain/test_slice_build.mjs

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

pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o apron-tui-linux-arm64 ./cmd/apron-tui

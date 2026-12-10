//go:build tools

// Package lint pins golangci-lint, in a module of its own so that its
// dependencies stay out of apron-tui's module graph (and govulncheck).
// A blank import, not a go.mod tool directive: a tool directive leaves
// the requirement marked indirect, and Dependabot bumps only direct
// requirements. Run it with `make lint`.
package lint

import _ "github.com/golangci/golangci-lint/v2/cmd/golangci-lint"

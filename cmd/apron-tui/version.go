package main

import (
	"runtime/debug"
	"strings"
	"time"
)

// version is set at build time with -ldflags "-X main.version=...". It is
// the short form, which goes to a server (client.Config.Agent), into the
// config.toml that apron-tui makes and into a `keys --record` file. What a
// person looks up, and reads.log, get versionText.
var version = unsetVersion

// unsetVersion is version in a build that did not set it.
const unsetVersion = "dev"

// readBuildInfo is debug.ReadBuildInfo; tests replace it.
var readBuildInfo = debug.ReadBuildInfo

// versionText is the version as --version, the help and reads.log give it.
func versionText() string {
	bi, _ := readBuildInfo() // nil without build info
	return describeVersion(version, bi)
}

// describeVersion is v, or, for a build that did not set it, what Go
// recorded of the build: the module's version for `go install
// <module>@<version>`, which knows no commit, and for a build in a
// checkout the commit, its day (UTC), and "modified" when the checkout had
// uncommitted changes or untracked files. Go records no commit for `go run`,
// with -buildvcs=false, or outside a checkout: v alone.
func describeVersion(v string, bi *debug.BuildInfo) string {
	if v != unsetVersion || bi == nil {
		return v
	}
	set := map[string]string{}
	for _, s := range bi.Settings {
		set[s.Key] = s.Value
	}
	// Go gives the module a version only from its own repository. Source
	// unpacked in another one is "(devel)", with that one's commit.
	m, rev := bi.Main.Version, set["vcs.revision"]
	if m == "" || m == "(devel)" {
		return v
	}
	if rev == "" {
		return m
	}
	parts := []string{rev[:min(len(rev), 12)]}
	if t, err := time.Parse(time.RFC3339, set["vcs.time"]); err == nil {
		parts = append(parts, t.UTC().Format(time.DateOnly))
	}
	if set["vcs.modified"] == "true" {
		parts = append(parts, "modified")
	}
	return v + " (" + strings.Join(parts, ", ") + ")"
}

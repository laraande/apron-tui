package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The paths that sign-in depends on are written in three places: SIGNIN_PATHS
// in the Makefile (make conform), the pull_request paths filter of
// .github/workflows/conformance.yml (CI), and docs/CONFORMANCE.md, "When to
// run it" (the command and one bullet per path saying why). The workflow
// cannot read the Makefile, so this test keeps them the same.
func TestSigninPathsInSync(t *testing.T) {
	root := repoRoot(t)
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	makefile := makefileSigninPaths(t, read("Makefile"))
	if len(makefile) == 0 {
		t.Fatal("Makefile: no SIGNIN_PATHS")
	}
	want := sorted(makefile)

	check := func(where string, got []string) {
		t.Helper()
		if g := sorted(got); !slices.Equal(g, want) {
			t.Errorf("%s lists %q; the Makefile's SIGNIN_PATHS is %q", where, g, want)
		}
	}
	check(".github/workflows/conformance.yml paths", workflowPaths(t, read(".github/workflows/conformance.yml")))
	doc := read("docs/CONFORMANCE.md")
	check("docs/CONFORMANCE.md git diff command", docDiffPaths(t, doc))
	check("docs/CONFORMANCE.md bullets", docBulletPaths(doc))
}

func makefileSigninPaths(t *testing.T, s string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^SIGNIN_PATHS\s*:=\s*(.*)$`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("Makefile: no SIGNIN_PATHS := line")
	}
	return strings.Fields(m[1])
}

// workflowPaths reads the list under "paths:" in the pull_request trigger,
// turning a "D/**" pattern back into the directory D.
func workflowPaths(t *testing.T, s string) []string {
	t.Helper()
	var paths []string
	in := false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "paths:" {
			in = true
			continue
		}
		if !in {
			continue
		}
		if !strings.HasPrefix(trimmed, "- ") {
			break
		}
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		if i := strings.Index(item, " #"); i >= 0 {
			item = strings.TrimSpace(item[:i])
		}
		item = strings.Trim(item, `"'`)
		paths = append(paths, strings.TrimSuffix(item, "/**"))
	}
	if !in {
		t.Fatal("conformance.yml: no paths: list")
	}
	return paths
}

func docDiffPaths(t *testing.T, s string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^git diff --name-only main\.\.\.HEAD -- (.*)$`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("docs/CONFORMANCE.md: no git diff command")
	}
	return strings.Fields(m[1])
}

// docBulletPaths reads the paths named at the start of each bullet in the
// first list after the git diff command: "- `a`, `b`: why".
func docBulletPaths(s string) []string {
	_, rest, ok := strings.Cut(s, "git diff --name-only main...HEAD -- ")
	if !ok {
		return nil
	}
	head := regexp.MustCompile("^- ((?:`[^`]+`(?:, )?)+):")
	name := regexp.MustCompile("`([^`]+)`")
	var paths []string
	started := false
	for _, line := range strings.Split(rest, "\n") {
		if strings.HasPrefix(line, "- ") {
			started = true
			if m := head.FindStringSubmatch(line); m != nil {
				for _, n := range name.FindAllStringSubmatch(m[1], -1) {
					paths = append(paths, n[1])
				}
			}
			continue
		}
		if started && line != "" && !strings.HasPrefix(line, "  ") {
			break // the end of the list
		}
	}
	return paths
}

func sorted(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

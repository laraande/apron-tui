package archtest

import (
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
// turning a "D/**" pattern back into the directory D. Blank and comment
// lines inside the list are skipped; the workflow file's own path is
// dropped (the filter has it so that a change to the workflow runs it).
func workflowPaths(t *testing.T, s string) []string {
	t.Helper()
	const self = ".github/workflows/conformance.yml"
	var paths []string
	state := 0 // 0: before pull_request:, 1: before its paths:, 2: in the list
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case state == 0 && trimmed == "pull_request:":
			state = 1
		case state == 1 && trimmed == "paths:":
			state = 2
		case state == 2 && (trimmed == "" || strings.HasPrefix(trimmed, "#")):
		case state == 2 && strings.HasPrefix(trimmed, "- "):
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			if i := strings.Index(item, " #"); i >= 0 {
				item = strings.TrimSpace(item[:i])
			}
			item = strings.Trim(item, `"'`)
			if item != self {
				paths = append(paths, strings.TrimSuffix(item, "/**"))
			}
		case state == 2:
			return paths
		}
	}
	if state != 2 {
		t.Fatal("conformance.yml: no paths: list under pull_request:")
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

// TestSigninPathsCoverSignin checks that SIGNIN_PATHS names every package
// sign-in depends on, so that a change to one runs the conformance tests.
// Sign-in is cmd/apron-conform-adapter, internal/auth, internal/client,
// internal/signin (login.go imports it), and
// the files of cmd/apron-tui that do not import internal/ui (login, tail,
// check, and the code they share; keys and the UI's entry point are left
// out, as is everything only the UI imports). Their packages and everything
// they import from this module must fall under a listed path.
func TestSigninPathsCoverSignin(t *testing.T) {
	root := repoRoot(t)
	b, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	listed := makefileSigninPaths(t, string(b))

	deps := map[string][]string{}
	for _, p := range listPackages(t) {
		deps[p.ImportPath] = p.Deps
	}
	var seeds []string
	for _, rel := range []string{"cmd/apron-conform-adapter", "internal/auth", "internal/client"} {
		seeds = append(seeds, module+"/"+rel)
	}
	ui := module + "/internal/ui"
	files, err := filepath.Glob(filepath.Join(root, "cmd", "apron-tui", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var cmdFiles int
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		var imports []string
		usesUI := false
		for _, is := range af.Imports {
			path, _ := strconv.Unquote(is.Path.Value)
			usesUI = usesUI || path == ui
			imports = append(imports, path)
		}
		if usesUI {
			continue
		}
		cmdFiles++
		seeds = append(seeds, imports...)
	}
	if cmdFiles == 0 {
		t.Fatal("cmd/apron-tui: no sign-in files found")
	}

	need := map[string]bool{}
	for _, s := range seeds {
		if !strings.HasPrefix(s, module+"/") {
			continue
		}
		if _, ok := deps[s]; !ok {
			t.Fatalf("go list does not know %s", s)
		}
		for _, d := range append([]string{s}, deps[s]...) {
			if strings.HasPrefix(d, module+"/") {
				need[strings.TrimPrefix(d, module+"/")] = true
			}
		}
	}
	for _, rel := range sorted(slices.Collect(maps.Keys(need))) {
		if !slices.ContainsFunc(listed, func(l string) bool { return rel == l || strings.HasPrefix(rel, l+"/") }) {
			t.Errorf("sign-in depends on %s, which SIGNIN_PATHS (Makefile) does not list; add it there, to conformance.yml and to docs/CONFORMANCE.md", rel)
		}
	}
}

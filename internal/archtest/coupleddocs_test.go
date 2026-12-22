package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// coupledList is the list of markdown paths that are not docs-only
// (.github/scripts/docs-only.sh): a pull request changing only other
// *.md files runs just this package in CI, so a doc read by any other
// test must be on it.
const coupledList = ".github/scripts/docs-coupled.txt"

// TestCoupledDocsListed fails when a Go file outside this package names a
// tracked .md file, or a directory holding one, that no pattern of
// docs-coupled.txt matches. A name is a string literal ending in .md or
// naming a folder (pathLike), resolved from the file's directory, as a test
// runs, and from the repo root (so filepath.Join("..", "..", "README.md")
// is found by its last literal). Paths built from bare directory names, and the Python tests,
// are not seen; the full CI on each push to main is their backstop.
func TestCoupledDocsListed(t *testing.T) {
	files := sourceFiles(t)
	list, err := os.ReadFile(filepath.Join(repoRoot(t), coupledList))
	if err != nil {
		t.Fatal(err)
	}
	patterns := coupledPatterns(t, string(list))
	reads := docReads(t, files)

	// The scan must find the readers known when it was written, so a
	// broken scan cannot pass by finding nothing.
	for _, known := range []string{"README.md", "docs/CONFIGURATION.md", "docs/PLAN.md", "docs/TERMINALS.md", "docs/health", "docs/journal"} {
		if !slices.ContainsFunc(reads, func(r docRead) bool { return r.target == known }) {
			t.Errorf("the scan did not find the read of %s; is it broken?", known)
		}
	}

	for _, r := range reads {
		for _, md := range r.docs {
			if !slices.ContainsFunc(patterns, func(re *regexp.Regexp) bool { return re.MatchString(md) }) {
				t.Errorf("%s: %q names %s, which %s does not list: a docs-only pull request would not run this test",
					r.pos, r.lit, md, coupledList)
			}
		}
	}
}

// TestCoupledCommands fails when a line of docs-coupled.txt names no
// command, or when a Go package reads a doc whose line (the first that
// matches it, as docs-only.sh takes) neither runs the full CI nor names
// the package (./<dir>) in its command: a docs-only pull request changing
// that doc would skip the test that reads it.
func TestCoupledCommands(t *testing.T) {
	files := sourceFiles(t)
	list, err := os.ReadFile(filepath.Join(repoRoot(t), coupledList))
	if err != nil {
		t.Fatal(err)
	}
	lines := coupledLines(t, string(list))
	for _, l := range lines {
		if l.command == "" {
			t.Errorf("%s: %q names no command (the tests that read it, or full)", coupledList, l.pattern)
		}
	}
	for _, r := range docReads(t, files) {
		pkg := "./" + path.Dir(r.pos.Filename)
		for _, md := range r.docs {
			i := slices.IndexFunc(lines, func(l coupledLine) bool { return l.re.MatchString(md) })
			if i < 0 {
				continue // TestCoupledDocsListed reports it
			}
			l := lines[i]
			if l.command != "full" && !slices.Contains(strings.Fields(l.command), pkg) {
				t.Errorf("%s: %q reads %s, but its line in %s (%s) runs %q, which does not name %s",
					r.pos, r.lit, md, coupledList, l.pattern, l.command, pkg)
			}
		}
	}
}

// TestCoupledPatterns pins the translation of the shell case patterns.
func TestCoupledPatterns(t *testing.T) {
	ps := coupledPatterns(t, "# c\n\n  README.md  full \ndocs/chain/*\tmake hooktest\n*/testdata/*\na?.md go test ./x\n")
	match := func(p string) bool {
		return slices.ContainsFunc(ps, func(re *regexp.Regexp) bool { return re.MatchString(p) })
	}
	for _, p := range []string{"README.md", "docs/chain/x.md", "docs/chain/a/b.md", "tools/x/testdata/y/z.md", "ab.md"} {
		if !match(p) {
			t.Errorf("%s: not matched", p)
		}
	}
	for _, p := range []string{"docs/README.md", "README.mdx", "docs/chainx/a.md", "testdata/a.md", "abc.md", "a.md", "# c",
		"README.md  full", "full", "make"} {
		if match(p) {
			t.Errorf("%s: matched", p)
		}
	}
	got := coupledLines(t, "README.md  full \ndocs/chain/*\tmake  hooktest\n*/testdata/*\n")
	want := [][2]string{{"README.md", "full"}, {"docs/chain/*", "make  hooktest"}, {"*/testdata/*", ""}}
	if len(got) != len(want) {
		t.Fatalf("%d lines, want %d: %v", len(got), len(want), got)
	}
	for i, l := range got {
		if [2]string{l.pattern, l.command} != want[i] {
			t.Errorf("line %d: %q %q, want %q", i, l.pattern, l.command, want[i])
		}
	}
}

func TestPathLike(t *testing.T) {
	for s, want := range map[string]bool{
		"README.md": true, "../../docs/TERMINALS.md": true, "../../docs/health": true, "docs/health/": true,
		"testdata/health": true, "../": false, "./": false, "tools/": false, "./handcheck/": false,
		"docs": false, "/abs/docs/x": false, "a b/c": false, "XDG_CONFIG_HOME={config}/../..": false,
		"x/../y": false, "": false,
	} {
		if got := pathLike(s); got != want {
			t.Errorf("pathLike(%q) = %v, want %v", s, got, want)
		}
	}
}

// coupledLine is one line of docs-coupled.txt: a shell case pattern, as
// an anchored regexp where * matches any run, / included, and ? one
// character, and the command that the rest of the line gives (trimmed;
// "full" for the full CI).
type coupledLine struct {
	pattern, command string
	re               *regexp.Regexp
}

// coupledLines parses docs-coupled.txt as docs-only.sh does: each line
// trimmed, blank and # lines skipped, the pattern up to the first space
// or tab.
func coupledLines(t *testing.T, list string) []coupledLine {
	t.Helper()
	var out []coupledLine
	for line := range strings.Lines(list) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p, cmd := line, ""
		if i := strings.IndexAny(line, " \t"); i >= 0 {
			p, cmd = line[:i], strings.TrimSpace(line[i:])
		}
		if strings.ContainsAny(p, `[]\`) {
			t.Fatalf("%s: %q: only * and ? are supported", coupledList, p)
		}
		re := regexp.QuoteMeta(p)
		re = strings.ReplaceAll(re, `\*`, `.*`)
		re = strings.ReplaceAll(re, `\?`, `.`)
		out = append(out, coupledLine{p, cmd, regexp.MustCompile("^" + re + "$")})
	}
	if len(out) == 0 {
		t.Fatalf("%s: no patterns", coupledList)
	}
	return out
}

// coupledPatterns is the patterns of coupledLines.
func coupledPatterns(t *testing.T, list string) []*regexp.Regexp {
	t.Helper()
	var out []*regexp.Regexp
	for _, l := range coupledLines(t, list) {
		out = append(out, l.re)
	}
	return out
}

// notReads is the literals, by file, that name a doc as data and never
// read it: TestCoupledDocsListed skips them.
var notReads = map[[2]string]bool{
	// TestFileType and TestMeasure classify, and fill, a fake tree.
	{"tools/repo-health/health_test.go", "docs/PLAN.md"}: true,
	// The mockup test creates the folder it writes a mockup into.
	{"internal/render/mockup_test.go", "../../docs/mockups"}: true,
}

// relPath is a relative path of plain names: letters, digits, . _ - and /.
var relPath = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// pathLike reports whether s looks like a path to a doc or to a folder of
// docs: a relative path of plain names that ends in .md, or that has two
// names once its leading ./ and ../ are gone ("../../docs/health", not
// "../" or "tools/", which name a folder of the code itself).
func pathLike(s string) bool {
	if !relPath.MatchString(s) || strings.HasPrefix(s, "/") {
		return false
	}
	if strings.HasSuffix(s, ".md") {
		return true
	}
	rest := s
	for {
		switch {
		case strings.HasPrefix(rest, "./"):
			rest = rest[2:]
		case strings.HasPrefix(rest, "../"):
			rest = rest[3:]
		default:
			names := strings.FieldsFunc(rest, func(r rune) bool { return r == '/' })
			return len(names) >= 2 && !slices.Contains(names, "..") && !slices.Contains(names, ".")
		}
	}
}

type docRead struct {
	pos    token.Position
	lit    string   // the string literal
	target string   // what it resolved to: a .md file or a directory
	docs   []string // the tracked .md files that target is or holds
}

// docReads finds the string literals of the Go files outside this
// package that resolve to a tracked .md file or a directory holding one.
func docReads(t *testing.T, files map[string][]byte) []docRead {
	t.Helper()
	under := map[string][]string{} // a directory ("." excluded) -> the .md files below it
	mds := map[string]bool{}
	for f := range files {
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		mds[f] = true
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			under[d] = append(under[d], f)
		}
	}

	var reads []docRead
	fset := token.NewFileSet()
	for _, f := range slices.Sorted(maps.Keys(files)) {
		if !strings.HasSuffix(f, ".go") || strings.HasPrefix(f, "internal/archtest/") {
			continue
		}
		file, err := parser.ParseFile(fset, f, files[f], parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !pathLike(s) || notReads[[2]string{f, s}] {
				return true
			}
			// As the test runs (from its package) or from the repo root.
			for _, d := range []string{path.Dir(f), "."} {
				c := path.Join(d, s)
				switch {
				case mds[c]:
					reads = append(reads, docRead{fset.Position(lit.Pos()), s, c, []string{c}})
					return true
				case len(under[c]) > 0:
					reads = append(reads, docRead{fset.Position(lit.Pos()), s, c, slices.Sorted(slices.Values(under[c]))})
					return true
				}
			}
			return true
		})
	}
	return reads
}

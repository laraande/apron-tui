package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Each file gets the first type that matches, in docs/health/README.md's
// order.
func TestFileType(t *testing.T) {
	for rel, want := range map[string]string{
		"internal/render/testdata/mockup.html.tmpl": TestData,
		"internal/ui/testdata/x.go":                 TestData,
		"internal/ui/x.golden":                      TestData,
		"testdata/notes.md":                         TestData,
		"tools/pages-index/main.go":                 Tooling,
		"tools/pages-index/index_test.go":           Tooling,
		"internal/client/integration_test.go":       Integration, // by its build tag
		"internal/testutil/fakeserver/f.go":         TestInfra,
		"internal/archtest/imports_test.go":         TestInfra,
		"internal/ui/shell_test.go":                 UnitTests,
		"cmd/apron-tui/main.go":                     Production,
		"docs/mockups/health.html":                  Website,
		"tools/pages-index/style.tmpl":              Website,
		".github/workflows/ci.yml":                  CI,
		"docs/PLAN.md":                              Docs,
		"README.md":                                 Docs,
		"go.mod":                                    "",
		"LICENSE":                                   "",
		".gitignore":                                "",
	} {
		var b []byte
		if strings.HasPrefix(rel, "internal/client/integration") {
			b = []byte("//go:build integration\n\npackage client\n")
		}
		if got := fileType(rel, b); got != want {
			t.Errorf("fileType(%q) = %q, want %q", rel, got, want)
		}
	}
	// The tag must be its own line, and only those two.
	for _, src := range []string{"// see //go:build integration\n", "//go:build linux\n", "//go:build integrations\n"} {
		if got := fileType("internal/x/a_test.go", []byte(src)); got != UnitTests {
			t.Errorf("%q: %q", src, got)
		}
	}
}

func TestCodeLines(t *testing.T) {
	src := "package x\n\n// a comment\n\t// indented\n/* block\n   comment */\nfunc f() {} // trailing\n  \r\n"
	if got := codeLines([]byte(src)); got != 4 { // package, /* block, comment */, func
		t.Errorf("codeLines = %d, want 4", got)
	}
	if got := codeLines([]byte("a\u2028b\fc\n")); got != 1 { // only "\n" ends a line
		t.Errorf("codeLines with U+2028 and form feed = %d, want 1", got)
	}
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, c := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A tree with each type: the sums, the packages and the biggest files.
func TestWalkMeasure(t *testing.T) {
	root := writeTree(t, map[string]string{
		"internal/a/a.go":              "package a\n\n// doc\nfunc A() {}\n", // 2 code lines, 4 raw
		"internal/a/a_test.go":         "package a\nfunc T() {}\nvar x = 1\n",
		"internal/b/b.go":              "package b\n",
		"internal/b/testdata/f.txt":    "1\n2\n",
		"internal/onlytests/x_test.go": "package x\n",
		"protocol/PROTOCOL.md":         "not counted\n",
		"docs/PLAN.md":                 "a\nb\nc", // no final newline: 2, like wc -l
		"go.mod":                       "module m\n",
	})
	if err := os.Symlink(filepath.Join(root, "internal/a/a.go"), filepath.Join(root, "internal/link.go")); err != nil {
		t.Fatal(err)
	}
	files, err := Walk(root)
	if err != nil {
		t.Fatal(err)
	}
	s := Measure(files)
	want := map[string]int{Production: 3, UnitTests: 4, TestData: 2, Docs: 2}
	if !reflect.DeepEqual(s.Lines, want) {
		t.Errorf("lines %v, want %v", s.Lines, want)
	}
	wantPkgs := []Package{{"internal/a", 2, 3}, {"internal/b", 1, 0}}
	if !reflect.DeepEqual(s.Packages, wantPkgs) {
		t.Errorf("packages %v, want %v", s.Packages, wantPkgs)
	}
	if want := []Size{{"internal/a/a.go", 4}, {"internal/b/b.go", 1}}; !reflect.DeepEqual(s.Biggest, want) {
		t.Errorf("biggest %v, want %v", s.Biggest, want)
	}
}

const (
	duplOut   = "found 2 clones:\n  b.go:9,12\n  a.go:1,4\n\nfound 3 clones:\n  c.go:1,2\n  d.go:3,4\n  e.go:5,6\n\nFound total 2 clone groups.\n"
	cycloOut  = "52 main tailWith cmd/apron-tui/tail.go:89:1\n1 main f cmd/apron-tui/x.go:3:1\nAverage: 26.5\n"
	cognitOut = "44 main loginWith cmd/apron-tui/login.go:128:1\n70 main (*pageSignIn).wait cmd/apron-tui/signin.go:642:1\n"
)

func TestParseTools(t *testing.T) {
	var s Snapshot
	if err := parseDupl(duplOut, &s); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"a.go:1,4", "b.go:9,12"}, {"c.go:1,2", "d.go:3,4", "e.go:5,6"}}; !reflect.DeepEqual(s.Clones, want) {
		t.Errorf("clones %v", s.Clones)
	}
	if err := parseCyclo(cycloOut, &s); err != nil || s.Funcs != 2 || s.Cyclo != 26.5 {
		t.Errorf("cyclo: %v %d %v", err, s.Funcs, s.Cyclo)
	}
	if err := parseCognit(cognitOut, &s); err != nil {
		t.Fatal(err)
	}
	want := []Hot{{70, "main", "(*pageSignIn).wait", "cmd/apron-tui/signin.go:642"}, {44, "main", "loginWith", "cmd/apron-tui/login.go:128"}}
	if !reflect.DeepEqual(s.Hot, want) {
		t.Errorf("hot %v", s.Hot)
	}
	var e Snapshot
	if err := parseCyclo("Average: NaN\n", &e); err != nil || e.Funcs != 0 || e.Cyclo != 0 {
		t.Errorf("no functions: %v %+v", err, e)
	}
}

// A line the pinned version would not write is an error, never a zero.
func TestParseToolsUnexpected(t *testing.T) {
	for name, c := range map[string]struct {
		parse func(string, *Snapshot) error
		out   string
	}{
		"dupl line":      {parseDupl, "Found total 0 clone groups.\nsomething else\n"},
		"dupl no total":  {parseDupl, "found 2 clones:\n  a.go:1,2\n"},
		"dupl total off": {parseDupl, "Found total 1 clone groups.\n"},
		"cyclo line":     {parseCyclo, "x\nAverage: 1\n"},
		"cyclo no avg":   {parseCyclo, "1 p f a.go:1:1\n"},
		"cognit line":    {parseCognit, "70 main f\n"},
	} {
		if err := c.parse(c.out, &Snapshot{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestRun(t *testing.T) {
	root := writeTree(t, map[string]string{"cmd/x/main.go": "package main\nfunc main() {}\n", "cmd/x/main_test.go": "package main\n"})
	var list bytes.Buffer
	if err := run([]string{"-root", root, "-list"}, &list); err != nil || list.String() != "cmd/x/main.go\n" {
		t.Fatalf("-list: %q %v", list.String(), err)
	}
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	d, c, g := write("d", duplOut), write("c", cycloOut), write("g", cognitOut)
	var out bytes.Buffer
	if err := run([]string{"-root", root, "-date", "2026-12-04", "-commit", "2d68865", "-dupl", d, "-cyclo", c, "-cognit", g}, &out); err != nil {
		t.Fatal(err)
	}
	var s Snapshot
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.Date != "2026-12-04" || s.Commit != "2d68865" || s.Lines[Production] != 2 || s.Lines[UnitTests] != 1 || len(s.Clones) != 2 || len(s.Hot) != 2 {
		t.Errorf("snapshot %+v", s)
	}
	for name, args := range map[string][]string{
		"no root":    {"-list"},
		"extra":      {"-root", root, "-list", "x"},
		"bad date":   {"-root", root, "-date", "4 Dec", "-commit", "2d68865", "-dupl", d, "-cyclo", c, "-cognit", g},
		"bad commit": {"-root", root, "-date", "2026-12-04", "-commit", "HEAD", "-dupl", d, "-cyclo", c, "-cognit", g},
		"no tools":   {"-root", root, "-date", "2026-12-04", "-commit", "2d68865"},
		"missing":    {"-root", root, "-date", "2026-12-04", "-commit", "2d68865", "-dupl", d, "-cyclo", c, "-cognit", filepath.Join(dir, "none")},
		"bad output": {"-root", root, "-date", "2026-12-04", "-commit", "2d68865", "-dupl", c, "-cyclo", c, "-cognit", g},
		"bad flag":   {"-nope"},
		"no dir":     {"-root", filepath.Join(dir, "none"), "-list"},
	} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

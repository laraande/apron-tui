// Package archtest enforces the import rules of docs/DESIGN.md §2.
package archtest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/laraande/apron-tui"

type pkg struct {
	ImportPath string   `json:"ImportPath"`
	Standard   bool     `json:"Standard"`
	Imports    []string `json:"Imports"`
	Deps       []string `json:"Deps"`
	// Of the package's _test.go files, in the package and in package x_test.
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

func listPackages(t *testing.T) []pkg {
	t.Helper()
	cmd := exec.Command("go", "list", "-json=ImportPath,Standard,Imports,Deps,TestImports,XTestImports", module+"/...")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	var pkgs []pkg
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		err := json.UnmarshalDecode(dec, &p)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	if len(pkgs) == 0 {
		t.Fatal("go list returned no packages")
	}
	return pkgs
}

// short returns "proto" for module/internal/proto, "" outside internal/.
func short(path string) string {
	rest, ok := strings.CutPrefix(path, module+"/internal/")
	if !ok {
		return ""
	}
	return strings.SplitN(rest, "/", 2)[0]
}

func isStd(path string) bool {
	first := strings.SplitN(path, "/", 2)[0]
	return !strings.Contains(first, ".")
}

func isCharm(path string) bool {
	return strings.HasPrefix(path, "github.com/charmbracelet/") || strings.HasPrefix(path, "charm.land/")
}

// allowedImports holds, for each package of apron-tui, the packages of this
// module its non-test files import: the lists of docs/DESIGN.md §2. They
// are exact, so a new import, or one no longer used, is a change to both.
// Packages under tools/ have no list: TestToolsStandalone lets them import
// nothing of this module.
var allowedImports = map[string][]string{
	"cmd/apron-conform-adapter": {"internal/addr", "internal/auth", "internal/client", "internal/out", "internal/sanitize"},
	"cmd/apron-tui": {
		"internal/addr", "internal/auth", "internal/client", "internal/config", "internal/debuglog",
		"internal/notify", "internal/out", "internal/persist", "internal/proto", "internal/sanitize", "internal/sendfile", "internal/signin",
		"internal/store", "internal/ui",
	},
	"internal/addr":         nil,
	"internal/archtest":     nil,
	"internal/auth":         {"internal/addr", "internal/persist"},
	"internal/client":       {"internal/addr", "internal/auth", "internal/preview", "internal/proto", "internal/safeget", "internal/sanitize", "internal/store"},
	"internal/config":       {"internal/safeopen"},
	"internal/debuglog":     {"internal/addr", "internal/persist", "internal/sanitize"},
	"internal/preview/exif": nil,
	"internal/notify":       {"internal/sanitize"},
	"internal/out":          {"internal/render", "internal/sanitize"},
	"internal/persist":      {"internal/safeopen"},
	"internal/preview":      {"internal/preview/exif", "internal/safeget"},
	"internal/proto":        nil,
	"internal/render":       {"internal/sanitize"},
	"internal/safeget":      {"internal/addr", "internal/sanitize"},
	"internal/safeopen":     nil,
	"internal/sanitize":     nil,
	"internal/sendfile":     {"internal/preview/exif", "internal/safeopen"},
	"internal/signin": {
		"internal/addr", "internal/auth", "internal/client", "internal/notify", "internal/out", "internal/proto",
		"internal/render", "internal/sanitize",
	},
	"internal/store":               {"internal/proto"},
	"internal/testutil/fakeserver": nil,
	"internal/testutil/hostile":    nil,
	"internal/ui": {
		"internal/addr", "internal/client", "internal/config", "internal/notify", "internal/proto",
		"internal/render", "internal/safeget", "internal/safeopen", "internal/sanitize", "internal/sendfile", "internal/store",
	},
}

// importListErrors compares the packages with their lists: an import a list
// does not hold, a listed import the package does not have, a package with
// no list, and a list with no package.
func importListErrors(pkgs []pkg, lists map[string][]string) []string {
	var msgs []string
	found := map[string]bool{}
	for _, p := range pkgs {
		name := strings.TrimPrefix(p.ImportPath, module+"/")
		if strings.HasPrefix(name, "tools/") {
			continue
		}
		found[name] = true
		allowed, ok := lists[name]
		if !ok {
			msgs = append(msgs, fmt.Sprintf("%s has no import list; add one to allowedImports and docs/DESIGN.md §2", name))
			continue
		}
		var got []string
		for _, imp := range p.Imports {
			if rel, ok := strings.CutPrefix(imp, module+"/"); ok {
				got = append(got, rel)
			}
		}
		for _, imp := range got {
			if !slices.Contains(allowed, imp) {
				msgs = append(msgs, fmt.Sprintf("%s imports %s, which its list does not hold; if it should, add it to allowedImports and docs/DESIGN.md §2", name, imp))
			}
		}
		for _, imp := range allowed {
			if !slices.Contains(got, imp) {
				msgs = append(msgs, fmt.Sprintf("%s no longer imports %s; take it out of allowedImports and docs/DESIGN.md §2", name, imp))
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(lists)) {
		if !found[name] {
			msgs = append(msgs, fmt.Sprintf("%s has an import list but no package; take it out of allowedImports and docs/DESIGN.md §2", name))
		}
	}
	return msgs
}

func TestImportLists(t *testing.T) {
	for _, msg := range importListErrors(listPackages(t), allowedImports) {
		t.Error(msg)
	}
}

// Each kind of difference is found.
func TestImportListsSeeded(t *testing.T) {
	lists := map[string][]string{"internal/a": {"internal/b"}, "internal/b": nil}
	a := pkg{ImportPath: module + "/internal/a", Imports: []string{"fmt", module + "/internal/b"}}
	b := pkg{ImportPath: module + "/internal/b", Imports: []string{"golang.org/x/net/idna"}}
	for _, tc := range []struct {
		name string
		pkgs []pkg
		want string // "" for none
	}{
		{"as listed", []pkg{a, b}, ""},
		{"an import not listed", []pkg{a, {ImportPath: b.ImportPath, Imports: []string{a.ImportPath}}}, "internal/b imports internal/a"},
		{"a listed import not used", []pkg{{ImportPath: a.ImportPath}, b}, "internal/a no longer imports internal/b"},
		{"a package without a list", []pkg{a, b, {ImportPath: module + "/internal/c"}}, "internal/c has no import list"},
		{"a list without a package", []pkg{a}, "internal/b has an import list but no package"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := importListErrors(tc.pkgs, lists)
			if tc.want == "" {
				if len(got) != 0 {
					t.Errorf("got %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], tc.want) {
				t.Errorf("got %q, want one starting %q", got, tc.want)
			}
		})
	}
}

// The rules of docs/DESIGN.md §2 on Charm, and on what a package reaches
// through others; allowedImports holds what each imports itself.
func TestImportRules(t *testing.T) {
	charmOK := map[string]bool{"ui": true, "render": true, "vtembed": true, "notify": true}
	core := map[string]bool{"proto": true, "store": true, "addr": true, "auth": true, "persist": true, "client": true, "livetext": true, "safeget": true, "preview": true, "sendfile": true}
	noUI := map[string]bool{"ui": true, "render": true, "vtembed": true}

	for _, p := range listPackages(t) {
		name := short(p.ImportPath)
		// No Charm import outside ui, render, vtembed, notify (§12 M0).
		// cmd/ counts as outside: it reaches Charm through ui.
		for _, imp := range p.Imports {
			if isCharm(imp) && !charmOK[name] {
				t.Errorf("%s imports %s; only ui, render, vtembed, notify may", p.ImportPath, imp)
			}
		}
		if core[name] {
			for _, dep := range p.Deps {
				if noUI[short(dep)] {
					t.Errorf("%s depends on %s (§2: core packages import nothing from ui, render, vtembed)", p.ImportPath, dep)
				}
				if isCharm(dep) {
					t.Errorf("%s depends on %s (§2: core packages import no Charm package)", p.ImportPath, dep)
				}
			}
		}
		if name == "proto" {
			if !strings.Contains(strings.Join(p.Deps, " "), "encoding/json/v2") {
				t.Errorf("proto deps %v lack encoding/json/v2; the listing is wrong", p.Deps)
			}
			for _, dep := range p.Deps {
				if !isStd(dep) {
					t.Errorf("proto depends on %s; it may import only the standard library (§2)", dep)
				}
			}
		}
	}
}

// ui talks to client through commands and events (docs/DESIGN.md §2, §3):
// no non-test file of it names proto.Conn or proto.NewConn, or dot-imports
// proto, which would hide the name.
func TestUIHasNoConn(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repoRoot(t), "internal", "ui", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		n++
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range connUses(t, path, src) {
			t.Error(msg)
		}
	}
	if n == 0 {
		t.Fatal("no files in internal/ui")
	}
}

// connUses names each use of proto.Conn or proto.NewConn in src, matched by
// import path (an alias does not hide it), and a dot import of proto.
func connUses(t *testing.T, path string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var msgs []string
	names := map[string]bool{} // what the file calls proto
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != module+"/internal/proto" {
			continue
		}
		name := "proto"
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			msgs = append(msgs, fmt.Sprintf("%s: dot import of proto; import it by name", fset.Position(imp.Pos())))
			continue
		}
		names[name] = true
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if ok && names[x.Name] && (sel.Sel.Name == "Conn" || sel.Sel.Name == "NewConn") {
			msgs = append(msgs, fmt.Sprintf("%s: ui uses proto.%s; it talks to client through commands and events (docs/DESIGN.md §2)", fset.Position(sel.Pos()), sel.Sel.Name))
		}
		return true
	})
	return msgs
}

func TestConnUsesSeeded(t *testing.T) {
	const path = module + "/internal/proto"
	for _, tc := range []struct {
		name, src string
		want      int
	}{
		{"the type", `import "` + path + `"; var _ *proto.Conn`, 1},
		{"the constructor", `import "` + path + `"; var _ = proto.NewConn`, 1},
		{"alias", `import p "` + path + `"; var _ *p.Conn`, 1},
		{"dot import", `import . "` + path + `"; var _ *Conn`, 1},
		{"another proto type", `import "` + path + `"; var _ proto.User`, 0},
		{"another package's Conn", `import "net"; var _ net.Conn`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := connUses(t, "x.go", []byte("package x; "+tc.src))
			if len(got) != tc.want {
				t.Errorf("%d findings, want %d: %q", len(got), tc.want, got)
			}
		})
	}
}

// isStandard reports a standard-library import path: its first element has
// no dot (golang.org/x/... and github.com/... do).
func isStandard(path string) bool {
	return !strings.Contains(strings.SplitN(path, "/", 2)[0], ".")
}

// Tools (docs/DESIGN.md §2) are repo tooling that may move to a module of
// their own: a package under tools/ uses only the standard library, in
// its code and its tests, and nothing outside tools/ imports one.
func TestToolsStandalone(t *testing.T) {
	tools := module + "/tools/"
	found := false
	for _, p := range listPackages(t) {
		if !strings.HasPrefix(p.ImportPath, tools) {
			for _, imp := range slices.Concat(p.Deps, p.TestImports, p.XTestImports) {
				if strings.HasPrefix(imp, tools) {
					t.Errorf("%s depends on %s: nothing outside tools/ may use a tool", p.ImportPath, imp)
				}
			}
			continue
		}
		found = true
		for _, list := range [][]string{p.Deps, p.TestImports, p.XTestImports} {
			for _, imp := range list {
				// A package x_test file imports the package itself.
				if !isStandard(imp) && imp != p.ImportPath {
					t.Errorf("%s imports %s: tools use only the standard library (they may move to their own module; DESIGN §2)", p.ImportPath, imp)
				}
			}
		}
	}
	if !found {
		t.Error("no package under tools/: has the directory moved? Update this test and DESIGN §2")
	}
}

// internal/testutil (docs/DESIGN.md §2) is for tests: only a _test.go file
// or another testutil package imports one. hostile imports only the
// standard library, so the tests of any package, sanitize's too, can use
// it without a cycle.
func TestTestutilOnlyInTests(t *testing.T) {
	testutil := module + "/internal/testutil/"
	hostile := testutil + "hostile"
	found := false
	for _, p := range listPackages(t) {
		if p.ImportPath == hostile {
			found = true
			for _, imp := range p.Imports {
				if !isStandard(imp) {
					t.Errorf("%s imports %s; it may import only the standard library", p.ImportPath, imp)
				}
			}
		}
		if strings.HasPrefix(p.ImportPath, testutil) {
			continue
		}
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, testutil) {
				t.Errorf("%s imports %s outside its tests", p.ImportPath, imp)
			}
		}
	}
	if !found {
		t.Errorf("%s not found; the package list is wrong", hostile)
	}
}

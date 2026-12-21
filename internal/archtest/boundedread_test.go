package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The config and state files are read only through internal/safeopen,
// which refuses a file that is not regular without blocking on it and
// reads at most a given size. No non-test file of the packages that read
// them calls os.ReadFile, io.ReadAll, ioutil.ReadFile, ioutil.ReadAll or
// fs.ReadFile, or dot-imports their packages: each reads with no cap.
// Packages are matched by import path, so an alias does not hide a call.
func TestReadsAreBounded(t *testing.T) {
	root := repoRoot(t)
	for _, pkg := range []string{"config", "persist", "auth"} {
		dir := filepath.Join(root, "internal", pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var files int
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			files++
			checkBoundedReads(t, filepath.Join(dir, name))
		}
		if files == 0 {
			t.Fatalf("no files in internal/%s", pkg)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "internal", "safeopen")); err != nil {
		t.Errorf("internal/safeopen: %v; the bounded reader lives there", err)
	}
}

func checkBoundedReads(t *testing.T, path string) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range unboundedReads(t, path, src) {
		t.Error(msg)
	}
}

// unboundedReads names each uncapped read in src: a call of a forbidden
// function, matched by import path (an alias does not hide it), and a dot
// import of a package that has one (which would hide the call's package).
func unboundedReads(t *testing.T, path string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	forbidden := map[string]bool{
		"os.ReadFile":        true,
		"io.ReadAll":         true,
		"io/ioutil.ReadFile": true,
		"io/ioutil.ReadAll":  true,
		"io/fs.ReadFile":     true,
	}
	var msgs []string
	names := map[string]string{} // local name -> import path
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			for fn := range forbidden {
				if strings.HasPrefix(fn, p+".") {
					msgs = append(msgs, fmt.Sprintf("%s: dot import of %s hides an uncapped read; import it by name", fset.Position(imp.Pos()), p))
					break
				}
			}
			continue
		}
		names[name] = p
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if p, ok := names[x.Name]; ok && forbidden[p+"."+sel.Sel.Name] {
			msgs = append(msgs, fmt.Sprintf("%s: %s.%s reads with no cap; read through internal/safeopen", fset.Position(sel.Pos()), p, sel.Sel.Name))
		}
		return true
	})
	return msgs
}

// The scan finds each form: each forbidden function, by its own name and
// under an alias, and a dot import; io.ReadAll is refused even on a
// LimitReader (safeopen.ReadCapped is the one capped read). An unrelated
// selector, or a local named like a package not imported, passes.
func TestUnboundedReadsSeeded(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      int
	}{
		{"os.ReadFile", `import "os"; var _, _ = os.ReadFile("x")`, 1},
		{"io.ReadAll", `import ("io"; "os"); var _, _ = io.ReadAll(os.Stdin)`, 1},
		{"ioutil.ReadFile", `import "io/ioutil"; var _, _ = ioutil.ReadFile("x")`, 1},
		{"ioutil.ReadAll", `import ("io/ioutil"; "os"); var _, _ = ioutil.ReadAll(os.Stdin)`, 1},
		{"fs.ReadFile", `import ("io/fs"; "os"); var _, _ = fs.ReadFile(os.DirFS("."), "x")`, 1},
		{"alias", `import o "os"; var _, _ = o.ReadFile("x")`, 1},
		{"dot import", `import . "os"; var _, _ = ReadFile("x")`, 1},
		{"dot import of io", `import . "io"`, 1},
		{"ReadAll on a LimitReader, still refused", `import ("io"; "os"); var _, _ = io.ReadAll(io.LimitReader(os.Stdin, 1))`, 1},
		{"same name elsewhere", `import "bytes"; var _ = bytes.NewReader(nil).ReadByte`, 0},
		{"shadowed package name", `type t struct{}; func (t) ReadFile() {}; var os t; var _ = os.ReadFile`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := unboundedReads(t, "x.go", []byte("package x; "+tc.src))
			if len(got) != tc.want {
				t.Errorf("%d findings, want %d: %q", len(got), tc.want, got)
			}
		})
	}
}

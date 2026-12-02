package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// repoRoot is the module root, two levels above this file.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// V-S-5 (docs/DESIGN.md §2): no file under cmd/ writes to stdout or stderr
// except through internal/out. Checked on the syntax tree of every non-test
// file:
//
//   - os.Stdout and os.Stderr appear only in func main, which hands them to
//     run;
//   - no fmt.Print*, fmt.Fprint*, print, or println;
//   - no import of log (its default logger writes to stderr).
func TestCmdWritesOnlyThroughOut(t *testing.T) {
	root := filepath.Join(repoRoot(t), "cmd")
	var files int
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files++
		checkCmdFile(t, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no files under cmd/")
	}
}

func checkCmdFile(t *testing.T, path string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "log" {
			t.Errorf("%s imports log; write through internal/out", fset.Position(imp.Pos()))
		}
	}
	for _, decl := range f.Decls {
		inMain := false
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "main" && f.Name.Name == "main" {
			inMain = true
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if pkgIs(n.X, "os") && (n.Sel.Name == "Stdout" || n.Sel.Name == "Stderr") && !inMain {
					t.Errorf("%s: os.%s outside func main; write through internal/out", fset.Position(n.Pos()), n.Sel.Name)
				}
				if pkgIs(n.X, "fmt") && (strings.HasPrefix(n.Sel.Name, "Print") || strings.HasPrefix(n.Sel.Name, "Fprint")) {
					t.Errorf("%s: fmt.%s; write through internal/out", fset.Position(n.Pos()), n.Sel.Name)
				}
			case *ast.CallExpr:
				if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "print" || id.Name == "println") {
					t.Errorf("%s: %s; write through internal/out", fset.Position(n.Pos()), id.Name)
				}
			}
			return true
		})
	}
}

func pkgIs(x ast.Expr, name string) bool {
	id, ok := x.(*ast.Ident)
	return ok && id.Name == name
}

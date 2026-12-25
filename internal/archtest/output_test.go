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

// V-S-5 (docs/DESIGN.md §2): no file under cmd/, nor of internal/signin (the
// sign-in login runs), writes to stdout or stderr except through
// internal/out. Checked on the syntax tree of every non-test file:
//
//   - os.Stdout and os.Stderr appear only in func main, which hands them to
//     run; os.NewFile and syscall.Write appear nowhere;
//   - no fmt.Print*, fmt.Fprint*, print, or println;
//   - no import of log or log/slog (their default loggers write to stderr).
//
// Packages are matched by import path, so an alias does not hide a call.
func TestCmdWritesOnlyThroughOut(t *testing.T) {
	for _, dir := range []string{"cmd", "internal/signin"} {
		var files int
		err := filepath.WalkDir(filepath.Join(repoRoot(t), dir), func(path string, d os.DirEntry, err error) error {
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
			t.Fatalf("no files under %s/", dir)
		}
	}
}

func checkCmdFile(t *testing.T, path string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{} // local name -> import path
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p == "log" || p == "log/slog" {
			t.Errorf("%s imports %s; write through internal/out", fset.Position(imp.Pos()), p)
		}
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[name] = p
	}
	pkgIs := func(x ast.Expr, path string) bool {
		id, ok := x.(*ast.Ident)
		return ok && names[id.Name] == path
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
				if (pkgIs(n.X, "os") && n.Sel.Name == "NewFile") || (pkgIs(n.X, "syscall") && n.Sel.Name == "Write") {
					t.Errorf("%s: %s; write through internal/out", fset.Position(n.Pos()), n.Sel.Name)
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

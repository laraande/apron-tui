package signin

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Nothing takes from the keys channel but input and, while its step is the
// current one, a prompt (docs/DESIGN.md §7.1).
func TestOnlyInputAndPromptsReadKeys(t *testing.T) {
	files := map[string]bool{"input.go": true, "paste.go": true}
	prompts := map[string]bool{"ask": true, "askReplace": true, "attempt": true, "PromptToken": true}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range entries {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				var from ast.Expr
				switch x := n.(type) {
				case *ast.UnaryExpr:
					if x.Op == token.ARROW {
						from = x.X
					}
				case *ast.RangeStmt:
					from = x.X
				}
				if from == nil {
					return true
				}
				var b bytes.Buffer
				if err := printer.Fprint(&b, fset, from); err != nil {
					t.Fatal(err)
				}
				if s := b.String(); s != "k.Keys" && !strings.HasSuffix(s, "keys") && !strings.HasSuffix(s, ".input()") {
					return true
				}
				seen++
				if !files[name] && !prompts[fn.Name.Name] {
					t.Errorf("%s: %s takes from %s", fset.Position(n.Pos()), fn.Name.Name, b.String())
				}
				return true
			})
		}
	}
	if seen < 4 {
		t.Errorf("found %d receives: the scan no longer sees them", seen)
	}
}
